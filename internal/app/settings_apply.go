package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/interaction"
)

func privateSettingsPatch(request interaction.SettingsRequest) (config.SettingsPatch, error) {
	patch := config.SettingsPatch{}
	for _, change := range request.Changes {
		value := change.Value
		if change.Unset && (value.Kind != "" || value.Text != "" || value.Bool || value.Int != 0 || value.Duration != 0 || value.Contexts != nil || value.List != nil) {
			return patch, fmt.Errorf("unset cannot carry a value")
		}
		if !change.Unset {
			if err := value.Validate(); err != nil {
				return patch, err
			}
		}
		if value.List != nil {
			return patch, fmt.Errorf("app: scalar preference cannot contain a list")
		}
		private := config.SettingValue{Kind: config.ValueKind(value.Kind), Text: value.Text, Bool: value.Bool, Int: value.Int, Duration: value.Duration}
		for _, entry := range value.Contexts {
			private.Windows = append(private.Windows, config.ContextWindow{Provider: entry.Provider, Model: entry.Model, Tokens: entry.Tokens})
		}
		patch.Changes = append(patch.Changes, config.SettingChange{ID: config.Setting(change.ID), Unset: change.Unset, Value: private})
	}
	return patch, nil
}

func (s *interactiveSession) ApplySettings(ctx context.Context, request interaction.SettingsRequest) (result interaction.SettingsResult, returnErr error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if len(request.Changes) == 0 {
		return result, fmt.Errorf("app: setting change is required")
	}

	shared := false
	timing := interaction.SettingRestart
	for _, change := range request.Changes {
		_, _, _, applies, _ := settingPresentation(change.ID)
		if applies != interaction.SettingRestart {
			shared = true
			timing = applies
		}
	}
	if err := s.beginSettingsOperation(&request.Revision, shared); err != nil {
		return result, err
	}
	defer func() {
		if returnErr != nil {
			result.FieldErrors = map[string]string{}
			for _, change := range request.Changes {
				result.FieldErrors[change.ID] = returnErr.Error()
			}
		}
		var warnings []string
		result.Revision, warnings = s.endSettingsOperation(result.Committed, result.Committed && shared)
		result.Warnings = append(result.Warnings, warnings...)
	}()
	return s.applySettingsReserved(ctx, request, shared, timing)
}

// applySettingsReserved shares the ordinary prepare/save/publish path with
// domain setup. Its caller must own exactly one settings operation reservation.
func (s *interactiveSession) applySettingsReserved(ctx context.Context, request interaction.SettingsRequest, shared bool, timing interaction.SettingTiming) (result interaction.SettingsResult, returnErr error) {
	result.Applies = timing
	if strings.HasPrefix(request.Changes[0].ID, "web.") {
		return s.applyWebRequest(ctx, request)
	}
	patch, err := privateSettingsPatch(request)
	if err != nil {
		return result, err
	}
	// Model commands and the panel use the same domain operation. Their
	// menus are presentation only; current candidates are revalidated here.
	if len(request.Changes) == 1 && !request.Changes[0].Unset {
		change := request.Changes[0]
		if (change.ID == "provider" || change.ID == "model" || change.ID == "thinking") && change.Value.Text != "" {
			if change.Value.Kind != interaction.SettingEnum || change.Value.Bool || change.Value.Int != 0 || change.Value.Duration != 0 || len(change.Value.Contexts) != 0 {
				return result, fmt.Errorf("app: invalid model selection value")
			}
			value, err := settingSelectionValue(change.ID, change.Value.Text)
			if err != nil {
				return result, err
			}
			switch change.ID {
			case "provider":
				_, err = s.selectProvider(ctx, value)
			case "model":
				_, err = s.selectModel(ctx, value)
			case "thinking":
				_, err = s.selectThinking(ctx, value)
			}
			result.Committed, result.Applied = err == nil, err == nil
			if err == nil {
				c := s.settingsSnapshot().configuration
				if c.SavedValuesOverridden(map[config.Setting]string{config.Setting(change.ID): change.Value.Text}) {
					result.Warnings = append(result.Warnings, "Flag, environment or project settings may override this preference on the next startup")
				}
			}
			return result, err
		}
	}
	current := s.settingsSnapshot()
	candidate, err := current.configuration.WithPatch(patch)
	if err != nil {
		return result, err
	}
	model, options, modelErr := resolveModelSettings(s.providers, candidate)
	changesModel := false
	for _, change := range request.Changes {
		if change.ID == "provider" || change.ID == "model" || change.ID == "thinking" || change.ID == "context_windows" || strings.HasSuffix(change.ID, "_base_url") {
			changesModel = true
		}
	}
	if modelErr != nil && changesModel {
		return result, modelErr
	}
	loop := current.loop
	tools := current.tools
	if shared && !providerConfigured(s.providers, candidate) {
		loop = nil
	}
	if shared && modelErr == nil && s.application != nil && providerConfigured(s.providers, candidate) {
		loop, err = s.sessionLoop(candidate, tools)
		if err != nil {
			return result, err
		}
	}
	changesMode := slices.ContainsFunc(request.Changes, func(change interaction.SettingChange) bool { return change.ID == "permission_mode" })
	yolo := s.guardAdapter != nil && s.guardAdapter.yolo
	if changesMode && yolo && candidate.PermissionMode == config.PermissionModeAuto {
		return result, fmt.Errorf("--yolo cannot be combined with permission mode auto")
	}
	if err := config.SaveSettingsPatch(ctx, candidate.Paths, patch); err != nil {
		return result, err
	}
	result.Committed = true
	if changesMode && s.guardAdapter != nil && s.guardAdapter.auto != nil {
		if err := s.guardAdapter.setPermissionMode(candidate.PermissionMode); err != nil {
			return result, err
		}
	}
	s.stateMu.Lock()
	s.runtime.configuration = candidate
	if shared {
		s.runtime.loop = loop
		if modelErr == nil {
			s.runtime.model = applyContextWindow(model, candidate)
			s.runtime.options = options
			s.runtime.modelErr = nil
		}
	}
	s.stateMu.Unlock()
	if shared {
		result.Applied = true
	}
	return result, nil
}

func (s *interactiveSession) RunSettingsAction(ctx context.Context, revision uint64, request interaction.CommandRequest) (interaction.SettingsActionResult, error) {
	return s.settingsAction(ctx, &revision, request)
}

// settingsAction runs one domain action. Slash entries pass a nil revision.
func (s *interactiveSession) settingsAction(ctx context.Context, revision *uint64, request interaction.CommandRequest) (result interaction.SettingsActionResult, returnErr error) {
	switch request.Name {
	case "mcp":
		return s.runMCPSettings(ctx, revision, request)
	case "browser":
		return s.runBrowserSettings(ctx, revision, request.Arguments, request.Auth)
	case "web":
		return s.runWebSettings(ctx, revision, request.Arguments, request.Auth)
	case "login":
		return s.runLoginSettings(ctx, revision, request)
	}
	switch request.Name {
	case "trust", "desktop":
	default:
		return result, fmt.Errorf("unsupported settings action %s", request.Name)
	}
	if err := s.beginSettingsOperation(revision, request.Name != "trust"); err != nil {
		return result, err
	}
	if request.Name == "trust" {
		returnErr = s.saveProjectTrustSelection(request.Arguments)
		if returnErr == nil {
			result.Output = savedProjectTrustMessage
		}
		result.Revision, result.Warnings = s.endSettingsOperation(returnErr == nil, false)
		return result, returnErr
	}
	if request.Name == "desktop" {
		result, returnErr = s.runDesktopSettings(ctx, request)
		var warnings []string
		changed := result.Committed || len(result.External) > 0
		result.Revision, warnings = s.endSettingsOperation(changed, changed)
		result.Warnings = append(result.Warnings, warnings...)
		return result, returnErr
	}
	return result, returnErr
}
