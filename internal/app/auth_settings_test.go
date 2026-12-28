package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/interaction"
	"github.com/ch1lam/aice-cli/internal/provider/codex"
)

func TestAccountLoginPreservesPartialCommit(t *testing.T) {
	for _, outcome := range []string{"success", "cancel", "preference failure"} {
		t.Run(outcome, func(t *testing.T) {
			paths := authTestPaths(t)
			s := newLoginTestSession(paths)
			if outcome == "preference failure" {
				blockSettingsWrites(t, paths)
			}
			s.application.dependencies.codexInteractiveLogin = func(context.Context, bool, codex.LoginInteraction) (config.CodexCredentials, error) {
				if _, err := s.beginPreparation(); !errors.Is(err, interaction.ErrSettingsBusy) {
					t.Fatalf("login did not hold its settings reservation: %v", err)
				}
				if outcome == "cancel" {
					return config.CodexCredentials{}, context.Canceled
				}
				return config.CodexCredentials{AccessToken: "synthetic-private-token", RefreshToken: "synthetic-private-refresh", AccountID: "fixture", ExpiresAt: time.Now().Add(time.Hour)}, nil
			}
			request := interaction.CommandRequest{Name: "login", Arguments: "openai-codex", LoginMethod: "browser", Auth: &interaction.AuthInteraction{Notify: func(context.Context, interaction.AuthPrompt) error { return nil }}}
			result, err := s.RunSettingsAction(t.Context(), 0, request)
			output := result.Output
			loaded, loadErr := config.LoadFiles(paths, config.LoadOptions{})
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			switch outcome {
			case "success":
				if err != nil || !loaded.CodexCredentials.Configured() || loaded.Provider != "openai-codex" || s.runtime.configuration.Provider != "openai-codex" || s.runtime.loop == nil {
					t.Fatalf("login did not publish saved preferences: %v", err)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) || loaded.CodexCredentials.Configured() || loaded.Provider == "openai-codex" || s.runtime.configuration.Provider != "deepseek" || s.runtime.loop != nil {
					t.Fatalf("canceled login changed credential or runtime: %v", err)
				}
			case "preference failure":
				if err == nil || !strings.Contains(err.Error(), "account credential saved") || !loaded.CodexCredentials.Configured() || loaded.Provider == "openai-codex" || s.runtime.configuration.Provider != "deepseek" || s.runtime.loop != nil {
					t.Fatalf("credential-only commit was lost or incorrectly published: %v", err)
				}
			}
			if _, reason := s.settingsStatus(); reason != "" {
				t.Fatalf("login leaked reservation: %s", reason)
			}
			if strings.Contains(output, "synthetic-private") {
				t.Fatal("credential exposed in output")
			}
		})
	}
}
