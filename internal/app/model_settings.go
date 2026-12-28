package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/llm"
	"github.com/ch1lam/aice-cli/internal/provider/claudesubscription"
	"github.com/ch1lam/aice-cli/internal/provider/codex"
)

// Model selection operations commit under the caller's settings reservation.
// They do not acquire a second reservation. The returned flag reports whether
// startup sources override any preference saved here.
func (s *interactiveSession) selectProvider(ctx context.Context, value string) (overridden bool, err error) {
	if !supportedProvider(s.providers, value) {
		return false, fmt.Errorf(
			"app: unsupported provider %q; available: %s",
			value,
			strings.Join(knownProviders(s.providers), ", "),
		)
	}
	configuration := s.settingsSnapshot().configuration
	configuration.Provider = value
	if value == string(codex.ProviderID) {
		configuration.CodexCredentials, err = config.LoadCodexCredentials(configuration.Paths)
		if err != nil {
			return false, err
		}
	}
	if value == string(claudesubscription.ProviderID) {
		configuration.ClaudeSubscriptionCredentials, err = config.LoadClaudeSubscriptionCredentials(configuration.Paths)
		if err != nil {
			return false, err
		}
	}
	model := providerModel(s.providers, value, configuration.Model)
	changes := map[config.Setting]string{config.SettingProvider: value}
	if model.ID != configuration.Model {
		changes[config.SettingModel] = model.ID
	}
	configuration.Model = model.ID
	next, err := configuration.WithSettings(changes)
	if err != nil {
		return false, err
	}
	next.Model = model.ID
	// Unlike a model choice, a provider choice must be ready to run.
	if !providerConfigured(s.providers, next) {
		return false, credentialNotConfiguredError(s.providers, next)
	}
	if err := s.commitRuntime(next, runtimeChange{liftsMCPBlock: true}, saveSettings(ctx, next.Paths, changes)); err != nil {
		return false, err
	}
	return next.SavedValuesOverridden(changes), nil
}

func (s *interactiveSession) selectModel(ctx context.Context, value string) (overridden bool, err error) {
	settings := s.settingsSnapshot()
	providerID := activeProvider(settings.model, settings.configuration)
	if _, exists := modelForProvider(s.providers, providerID, value); !exists {
		return false, fmt.Errorf(
			"app: unsupported model %q; available: %s",
			value,
			strings.Join(modelIDsForProvider(s.providers, providerID), ", "),
		)
	}
	configuration := settings.configuration
	configuration.Model = value
	changes := map[config.Setting]string{config.SettingModel: value}
	next, err := configuration.WithSettings(changes)
	if err != nil {
		return false, err
	}
	if err := s.commitRuntime(next, runtimeChange{liftsMCPBlock: true}, saveSettings(ctx, next.Paths, changes)); err != nil {
		return false, err
	}
	return next.SavedValuesOverridden(changes), nil
}

func (s *interactiveSession) selectThinking(ctx context.Context, value string) (overridden bool, err error) {
	level := llm.ThinkingLevel(value)
	settings := s.settingsSnapshot()
	if _, _, err := resolveModelSettings(s.providers, config.Config{
		Provider: settings.configuration.Provider,
		Model:    settings.model.ID,
		Thinking: level,
	}); err != nil {
		return false, err
	}
	changes := map[config.Setting]string{config.SettingThinking: value}
	next, err := settings.configuration.WithSettings(changes)
	if err != nil {
		return false, err
	}
	if err := s.commitRuntime(next, runtimeChange{}, saveSettings(ctx, next.Paths, changes)); err != nil {
		return false, err
	}
	return next.SavedValuesOverridden(changes), nil
}
