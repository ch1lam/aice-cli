package app

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/interaction"
	"github.com/ch1lam/aice-cli/internal/llm"
	"github.com/ch1lam/aice-cli/internal/tui"
)

func TestInteractiveUnavailableModelRequiresSelection(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"test-key", ""} {
		name := "with credential"
		if key == "" {
			name = "without credential"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			configuration := config.Config{Provider: "deepseek", Model: "removed-model", APIKeys: map[string]string{"deepseek": key}, Paths: authTestPaths(t), ContextWindows: map[string]int64{"deepseek/removed-model": 4096}}
			service := &recordingModel{response: "done"}
			constructions := 0
			unblockSave := blockSettingsWrites(t, configuration.Paths)
			command, err := newTestCommand(t, dependencies{
				loadConfig: func(config.LoadOptions) (config.Config, error) { return configuration, nil },
				newModel: func(c config.Config) (llm.Streamer, error) {
					constructions++
					if c.Model != "deepseek-flash" {
						t.Fatalf("constructed model with %q", c.Model)
					}
					return service, nil
				},
				runTUI: func(ctx context.Context, frontend interaction.Frontend, options tui.Options) error {
					runner := frontend.Runner
					if options.Context.Window != 4096 {
						t.Fatalf("startup context window = %d, want the configured override", options.Context.Window)
					}
					if options.Model.ID != "removed-model" || !strings.Contains(options.StartupNotice, "/model") {
						t.Fatalf("startup model/notice = %q/%q", options.Model.ID, options.StartupNotice)
					}
					s := runner.(*interactiveSession)
					assertBlocked := func() {
						t.Helper()
						// A missing attachment would report a file error if selection did not gate preparation first.
						active, err := runner.NewRun(ctx, interaction.RunInput{Prompt: "hello", Files: []string{"missing-file"}}, nil)
						if active != nil || err == nil || !strings.Contains(err.Error(), "/model") {
							t.Fatalf("NewRun = %v, %v", active, err)
						}
						if s.conversation.store != nil {
							t.Fatal("rejected prompt created Session storage")
						}
						if _, _, err := s.CreateSideThread("side question"); err == nil || !strings.Contains(err.Error(), "/model") {
							t.Fatalf("side error = %v", err)
						}
						if _, err := s.runInitCommand(ctx); err == nil || !strings.Contains(err.Error(), "/model") {
							t.Fatalf("init error = %v", err)
						}
					}
					assertBlocked()
					if constructions != 0 || len(savedPreferences(t, configuration.Paths)) != 0 {
						t.Fatal("startup constructed or saved a replacement")
					}
					for _, option := range s.modelMenu().Options {
						if option.Current {
							t.Fatal("unavailable model selected a menu default")
						}
					}
					if _, err := s.slashModel(ctx, interaction.CommandRequest{Name: "model", Arguments: "deepseek-flash"}); err == nil {
						t.Fatal("failed save accepted")
					}
					assertBlocked()
					unblockSave()
					if _, err := s.slashModel(ctx, interaction.CommandRequest{Name: "model", Arguments: "deepseek-flash"}); err != nil {
						return err
					}
					if saved := savedPreferences(t, configuration.Paths); saved[string(config.SettingModel)] != "deepseek-flash" || len(saved) != 1 || s.RuntimeState().Model.ID != "deepseek-flash" {
						t.Fatal("selection was not saved and published")
					}
					if key == "" {
						_, err := runner.NewRun(ctx, interaction.RunInput{Prompt: "hello"}, nil)
						if err == nil || !strings.Contains(err.Error(), "API key") {
							t.Fatalf("missing credential error = %v", err)
						}
						if constructions != 0 {
							t.Fatal("constructed provider without credential")
						}
						return nil
					}
					return runInteractive(ctx, runner, "hello", nil)
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			command.SetIn(strings.NewReader(""))
			command.SetOut(io.Discard)
			command.SetArgs([]string{"--workspace", t.TempDir(), "--no-approve"})
			if err := command.ExecuteContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			if key != "" && (len(service.requests) != 1 || service.requests[0].Model.ID != "deepseek-flash") {
				t.Fatalf("requests = %#v", service.requests)
			}
		})
	}
}

func TestPrintUnavailableModelListsProviderChoices(t *testing.T) {
	t.Parallel()
	command, err := newTestCommand(t, dependencies{
		loadConfig: func(config.LoadOptions) (config.Config, error) {
			return config.Config{Provider: "deepseek", Model: "removed-model"}, nil
		},
		newModel: func(config.Config) (llm.Streamer, error) { t.Fatal("constructed unavailable model"); return nil, nil },
		runTUI: func(context.Context, interaction.Frontend, tui.Options) error {
			t.Fatal("print opened TUI")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	command.SetOut(io.Discard)
	command.SetArgs([]string{"--workspace", t.TempDir(), "--print", "hello"})
	err = command.ExecuteContext(t.Context())
	if err == nil || !strings.Contains(err.Error(), "available: deepseek-flash, deepseek-v4-pro") {
		t.Fatalf("print error = %v", err)
	}
}

func TestModelAvailabilityIsProviderScoped(t *testing.T) {
	t.Parallel()
	for _, providerID := range []string{"opencode-go", "custom"} {
		t.Run(providerID, func(t *testing.T) {
			model, _, err := resolveModelSettings(defaultProviders(), config.Config{Provider: providerID, Model: "deepseek-v4-pro"})
			if err != nil || model.ID != "deepseek-v4-pro" {
				t.Fatalf("model/error = %q/%v", model.ID, err)
			}
		})
	}
}
