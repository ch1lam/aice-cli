package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ch1lam/aice-cli/internal/agent"
	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/interaction"
	"github.com/ch1lam/aice-cli/internal/llm"
	"github.com/ch1lam/aice-cli/internal/provider/deepseek"
	"github.com/ch1lam/aice-cli/internal/provider/opencode"
)

// The panel and slash entry points must preserve the same selection and
// persistence behavior, including failure before publication.
func TestModelSettingsEntryPoints(t *testing.T) {
	t.Parallel()
	for _, selection := range []struct {
		name, field, input, provider, model string
		requested, effective                llm.ThinkingLevel
		changes                             map[config.Setting]string
		rebuild                             bool
		wantError                           string
	}{
		{
			name: "provider fallback", field: "provider", input: "deepseek",
			provider: "deepseek", model: deepseek.DefaultModel().ID,
			requested: llm.ThinkingLevelXHigh, effective: llm.ThinkingLevelHigh,
			changes: map[config.Setting]string{config.SettingProvider: "deepseek", config.SettingModel: deepseek.DefaultModel().ID}, rebuild: true,
		},
		{
			name: "model preserves requested thinking", field: "model", input: opencode.DefaultModel().ID,
			provider: "opencode-go", model: opencode.DefaultModel().ID,
			requested: llm.ThinkingLevelXHigh, effective: llm.ThinkingLevelMax,
			changes: map[config.Setting]string{config.SettingModel: opencode.DefaultModel().ID},
		},
		{
			name: "thinking trims input", field: "thinking", input: " \t low \n",
			provider: "opencode-go", model: "gpt-5.6-luna",
			requested: llm.ThinkingLevelLow, effective: llm.ThinkingLevelLow,
			changes: map[config.Setting]string{config.SettingThinking: "low"},
		},
		{name: "embedded whitespace", field: "model", input: "two models", wantError: "app: usage: /model <model>"},
		{name: "unsupported provider", field: "provider", input: "missing", wantError: "unsupported provider"},
		{name: "unsupported model", field: "model", input: "missing", wantError: "unsupported model"},
		{name: "unsupported thinking", field: "thinking", input: "extreme", wantError: "unsupported thinking level"},
	} {
		for _, entry := range []string{"slash", "settings"} {
			for _, persistence := range []string{"saved", "save failure"} {
				if selection.wantError != "" && persistence != "saved" {
					continue
				}
				t.Run(selection.name+"/"+entry+"/"+persistence, func(t *testing.T) {
					t.Parallel()
					configuration := config.Config{
						Provider: "opencode-go", Model: "gpt-5.6-luna", Thinking: llm.ThinkingLevelXHigh,
						APIKeys: map[string]string{"deepseek": "synthetic-key", "opencode-go": "synthetic-key"},
						Paths:   authTestPaths(t),
					}
					if persistence == "save failure" {
						blockSettingsWrites(t, configuration.Paths)
					}
					model, options, err := resolveModelSettings(defaultProviders(), configuration)
					if err != nil {
						t.Fatal(err)
					}
					originalLoop := new(agent.Loop)
					s := &interactiveSession{runtime: runtimeSnapshot{configuration: configuration, model: model, options: options, loop: originalLoop}, providers: defaultProviders()}
					rebuilds := 0
					s.application = &application{dependencies: dependencies{
						providers: defaultProviders(),
						newModel: func(c config.Config) (llm.Streamer, error) {
							rebuilds++
							if c.Provider != selection.provider || c.Model != selection.model || c.APIKeys[c.Provider] == "" {
								t.Errorf("rebuild configuration = %s/%s, want selected provider with credential", c.Provider, c.Model)
							}
							return &recordingModel{}, nil
						},
					}}
					var output string
					var result interaction.SettingsResult
					if entry == "slash" {
						output, err = s.RunSlashCommand(t.Context(), interaction.CommandRequest{Name: selection.field, Arguments: selection.input})
					} else {
						result, err = s.ApplySettings(t.Context(), interaction.SettingsRequest{Changes: []interaction.SettingChange{{ID: selection.field, Value: interaction.SettingValue{Kind: interaction.SettingEnum, Text: selection.input}}}})
					}
					revision, reason := s.settingsStatus()
					if reason != "" {
						t.Fatalf("operation reservation leaked: %s", reason)
					}
					if selection.wantError != "" || persistence == "save failure" {
						if err == nil || (selection.wantError != "" && !strings.Contains(err.Error(), selection.wantError)) {
							t.Fatalf("error = %v", err)
						}
						if revision != 0 || result.Committed || result.Applied || !reflect.DeepEqual(s.runtime.configuration, configuration) || s.runtime.loop != originalLoop || !reflect.DeepEqual(s.runtime.model, model) || !reflect.DeepEqual(s.runtime.options, options) {
							t.Fatal("failed selection published state")
						}
						if len(savedPreferences(t, configuration.Paths)) != 0 {
							t.Fatal("failed selection saved preferences")
						}
						if selection.wantError != "" && rebuilds != 0 {
							t.Fatal("invalid input prepared")
						}
						if entry == "settings" && result.FieldErrors[selection.field] != err.Error() {
							t.Fatal("panel lost field error")
						}
						return
					}
					wantSaved := map[string]any{}
					for setting, value := range selection.changes {
						wantSaved[string(setting)] = value
					}
					if saved := savedPreferences(t, configuration.Paths); err != nil || revision != 1 || !reflect.DeepEqual(saved, wantSaved) {
						t.Fatalf("save error=%v revision=%d saved=%v", err, revision, saved)
					}
					if s.runtime.configuration.Provider != selection.provider || s.runtime.model.ID != selection.model || s.runtime.configuration.Model != selection.model || s.runtime.configuration.Thinking != selection.requested || s.runtime.options.Thinking != selection.effective {
						t.Fatalf("selection = %s/%s requested=%s effective=%s", s.runtime.configuration.Provider, s.runtime.model.ID, s.runtime.configuration.Thinking, s.runtime.options.Thinking)
					}
					if (rebuilds == 1) != selection.rebuild || (s.runtime.loop != originalLoop) != selection.rebuild {
						t.Fatalf("unexpected loop replacement: %d", rebuilds)
					}
					if entry == "settings" {
						if !result.Committed || !result.Applied || result.Revision != 1 {
							t.Fatalf("panel result = %+v", result)
						}
						output = strings.Join(result.Warnings, "\n")
					} else if !strings.Contains(output, "Set "+selection.field+" to "+strings.TrimSpace(selection.input)) {
						t.Fatalf("selection message = %q", output)
					}
				})
			}
		}
	}
}
