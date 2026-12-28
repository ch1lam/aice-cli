package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/guard"
	"github.com/ch1lam/aice-cli/internal/interaction"
	"github.com/ch1lam/aice-cli/internal/llm"
	"github.com/ch1lam/aice-cli/internal/provider/deepseek"
	"github.com/ch1lam/aice-cli/internal/tui"
)

// runtimeFixture starts interactive Sessions over one set of settings files
// and one workspace. Every model service it builds records into recorder.
type runtimeFixture struct {
	t         *testing.T
	paths     config.Paths
	workspace string
	recorder  *sharedRecorder
	// modelFails makes building a model service fail.
	modelFails atomic.Bool
}

const runtimeFixtureSettings = `{"provider":"deepseek","model":"` + deepseek.ModelV4Flash + `","thinking":"low",` +
	`"web":{"search":{"enabled":true,"priority":["service:exa-main","native"]},` +
	`"services":{"exa-main":{"provider":"exa","api":"exa-rest","credential":{"auth_ref":"web_services.exa-main"}}}}}`

func newRuntimeFixture(t *testing.T) *runtimeFixture {
	t.Helper()
	f := &runtimeFixture{t: t, paths: authTestPaths(t), workspace: t.TempDir(), recorder: &sharedRecorder{}}
	writeConfigFixture(t, f.paths.GlobalSettings, runtimeFixtureSettings)
	for provider, key := range map[string]string{"deepseek": "synthetic-deepseek-key", "anthropic": "synthetic-anthropic-key"} {
		if err := config.SaveAPIKeyFile(f.paths, provider, key); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// start runs one interactive startup and hands its Session to run.
func (f *runtimeFixture) start(run func(context.Context, *interactiveSession)) {
	t := f.t
	t.Helper()
	search := &fakeWireBackend{}
	backends := testWebBackends(search, &fakeFetch{})
	backends.search["exa"] = fakeSearchFactory(search, "exa-rest")
	command, err := newTestCommand(t, dependencies{
		loadConfig: func(options config.LoadOptions) (config.Config, error) {
			return config.LoadFiles(workspacePaths(f.paths, options), options)
		},
		saveAPIKey: func(provider, key string) (string, error) {
			return f.paths.GlobalAuth, config.SaveAPIKeyFile(f.paths, provider, key)
		},
		newModel: func(config.Config) (llm.Streamer, error) {
			if f.modelFails.Load() {
				return nil, errors.New("synthetic model service failure")
			}
			return f.recorder, nil
		},
		webBackends: backends,
		runTUI: func(ctx context.Context, frontend interaction.Frontend, _ tui.Options) error {
			run(ctx, frontend.Runner.(*interactiveSession))
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	command.SetArgs([]string{"--workspace", f.workspace, "--no-approve", "--no-dep-install", "--no-update-check"})
	command.SetIn(strings.NewReader(""))
	command.SetOut(io.Discard)
	command.SetErr(io.Discard)
	if err := command.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// sharedRecorder answers every model service built during a test, so the
// request a Session sends is recorded whichever Loop sends it.
type sharedRecorder struct {
	mu       sync.Mutex
	requests []llm.Request
}

func (r *sharedRecorder) Stream(_ context.Context, request llm.Request) (llm.Stream, error) {
	if stream, ok := titleAnswer(request); ok {
		return stream, nil
	}
	r.mu.Lock()
	r.requests = append(r.requests, request)
	r.mu.Unlock()
	return textEventStream(request.Model, "answer", llm.Usage{}, llm.StopReasonStop), nil
}

func (r *sharedRecorder) recorded() []llm.Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.requests)
}

// settingsEntryPoint is one way a frontend changes settings. observable is
// false for a change that alters nothing a run uses.
type settingsEntryPoint struct {
	name       string
	observable bool
	change     func(context.Context, *testing.T, *interactiveSession) error
}

func settingsEntryPoints() []settingsEntryPoint {
	action := func(ctx context.Context, s *interactiveSession, request interaction.CommandRequest) error {
		revision, _ := s.settingsStatus()
		_, err := s.RunSettingsAction(ctx, revision, request)
		return err
	}
	apply := func(ctx context.Context, s *interactiveSession, changes ...interaction.SettingChange) error {
		revision, _ := s.settingsStatus()
		_, err := s.ApplySettings(ctx, interaction.SettingsRequest{Revision: revision, Changes: changes})
		return err
	}
	slash := func(ctx context.Context, s *interactiveSession, name, arguments string) error {
		_, err := s.RunSlashCommand(ctx, interaction.CommandRequest{Name: name, Arguments: arguments})
		return err
	}
	addMCP := func(ctx context.Context, t *testing.T, s *interactiveSession) error {
		return action(ctx, s, interaction.CommandRequest{Name: "mcp", Arguments: "add", Auth: mcpTestInput(t, "docs", `{"transport":"http","url":"https://example.com/mcp"}`)})
	}
	return []settingsEntryPoint{
		{"/model", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return slash(ctx, s, "model", deepseek.ModelV4Pro)
		}},
		{"/provider", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return slash(ctx, s, "provider", "anthropic")
		}},
		{"/thinking", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return slash(ctx, s, "thinking", "high")
		}},
		{"/login with an API key", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return action(ctx, s, interaction.CommandRequest{Name: "login", Arguments: "anthropic", Secret: "replacement-anthropic-key"})
		}},
		{"settings apply model selection", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return apply(ctx, s, interaction.SettingChange{ID: "model", Value: interaction.SettingValue{Kind: interaction.SettingEnum, Text: deepseek.ModelV4Pro}})
		}},
		{"settings apply next-run settings", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return apply(ctx, s,
				interaction.SettingChange{ID: "context_windows", Value: interaction.SettingValue{Kind: interaction.SettingContexts, Contexts: []interaction.ContextWindowSetting{{Provider: "deepseek", Model: deepseek.ModelV4Flash, Tokens: 64_000}}}},
				interaction.SettingChange{ID: "thinking", Value: interaction.SettingValue{Kind: interaction.SettingEnum, Text: "high"}},
				interaction.SettingChange{ID: "max_turns", Value: interaction.SettingValue{Kind: interaction.SettingInt, Int: 7}})
		}},
		{"settings apply restart setting", false, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return apply(ctx, s, interaction.SettingChange{ID: "no_update_check", Value: interaction.SettingValue{Kind: interaction.SettingBool, Bool: false}})
		}},
		{"settings apply web settings", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return apply(ctx, s, interaction.SettingChange{ID: "web.fetch.enabled", Value: interaction.SettingValue{Kind: interaction.SettingBool, Bool: false}})
		}},
		{"MCP add", true, addMCP},
		{"MCP deny", true, func(ctx context.Context, t *testing.T, s *interactiveSession) error {
			if err := addMCP(ctx, t, s); err != nil {
				return err
			}
			return action(ctx, s, interaction.CommandRequest{Name: "mcp", Arguments: "deny user:docs", Auth: mcpTestInput(t, "confirm")})
		}},
		{"/web toggle", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			return slash(ctx, s, "web", "fetch")
		}},
		{"/web credential", true, func(ctx context.Context, _ *testing.T, s *interactiveSession) error {
			_, ui := newScriptedUI("exa-main", "key", "synthetic-search-key")
			return action(ctx, s, interaction.CommandRequest{Name: "web", Arguments: "credential", Auth: ui})
		}},
	}
}

// runtimeObservation is what a person or the model service can observe of a
// Session's runtime: the status line, the Settings rows that describe the
// model, tools and limits, the Guard's web_search decision, and the request
// and context display of the next prompt.
type runtimeObservation struct {
	state    interaction.RuntimeState
	fields   map[string]string
	search   guard.Decision
	request  llm.Request
	requests int
	context  *interaction.DisplayContext
}

// observeRuntime reads the published runtime, then sends one prompt and
// records the requests it produces.
func observeRuntime(ctx context.Context, t *testing.T, s *interactiveSession, recorder *sharedRecorder) runtimeObservation {
	t.Helper()
	observed := runtimeObservation{state: s.RuntimeState(), fields: map[string]string{}}
	read, err := s.ReadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range read.Fields {
		// A credential row names where the credential came from, which a
		// change made in this Session reports as a runtime selection.
		if field.Category == "models" || field.Category == "limits" || field.Category == "tools" {
			if !strings.HasPrefix(field.ID, "account.") {
				observed.fields[field.ID] = field.Effective + " | " + field.Description
			}
		}
	}
	result, err := s.guard.Check(ctx, llm.ToolCall{ID: "search", Name: "web_search", Arguments: []byte(`{"query":"pin"}`)})
	if err != nil {
		t.Fatal(err)
	}
	observed.search = result.Decision
	before := len(recorder.recorded())
	sink := func(_ context.Context, event interaction.Event) error {
		if event.Context != nil {
			observed.context = event.Context
		}
		return nil
	}
	if err := runInteractive(ctx, s, "pin", sink); err != nil {
		t.Fatal(err)
	}
	requests := recorder.recorded()[before:]
	if len(requests) == 0 {
		t.Fatal("the prompt sent no request")
	}
	observed.request, observed.requests = requests[len(requests)-1], len(requests)
	return observed
}

// TestSettingsChangesPublishWhatAFreshStartDerives pins every settings entry
// point a frontend calls: after the change, what the Session shows and sends
// equals what a new Session started from the saved files shows and sends.
func TestSettingsChangesPublishWhatAFreshStartDerives(t *testing.T) {
	for _, entry := range settingsEntryPoints() {
		t.Run(entry.name, func(t *testing.T) {
			f := newRuntimeFixture(t)
			// Each Session sends its first prompt from an empty history.
			var before, changed, fresh runtimeObservation
			f.start(func(ctx context.Context, s *interactiveSession) {
				before = observeRuntime(ctx, t, s, f.recorder)
			})
			f.start(func(ctx context.Context, s *interactiveSession) {
				if err := entry.change(ctx, t, s); err != nil {
					t.Fatal(err)
				}
				changed = observeRuntime(ctx, t, s, f.recorder)
			})
			f.start(func(ctx context.Context, s *interactiveSession) {
				fresh = observeRuntime(ctx, t, s, f.recorder)
			})
			if observable := len(runtimeDifferences(changed, before)) > 0; observable != entry.observable {
				t.Fatalf("change observable = %t, want %t", observable, entry.observable)
			}
			for _, difference := range runtimeDifferences(changed, fresh) {
				t.Errorf("after the change, unlike a fresh start: %s", difference)
			}
		})
	}
}

// TestFailedMCPUpdateBlocksRunsUntilAnMCPChangeSucceeds pins the Session
// after an MCP change was saved but could not be published: runs stay blocked
// until an MCP change succeeds. Model, provider, credential, thinking, web,
// Settings and MCP deny changes all keep the block.
func TestFailedMCPUpdateBlocksRunsUntilAnMCPChangeSucceeds(t *testing.T) {
	resumes := map[string]bool{"MCP add": true}
	for _, entry := range settingsEntryPoints() {
		if entry.name == "MCP deny" {
			// Deny the service whose update was saved but not published.
			entry.change = func(ctx context.Context, t *testing.T, s *interactiveSession) error {
				revision, _ := s.settingsStatus()
				_, err := s.RunSettingsAction(ctx, revision, interaction.CommandRequest{Name: "mcp", Arguments: "deny user:first", Auth: mcpTestInput(t, "confirm")})
				return err
			}
		}
		t.Run(entry.name, func(t *testing.T) {
			f := newRuntimeFixture(t)
			f.start(func(ctx context.Context, s *interactiveSession) {
				f.modelFails.Store(true)
				revision, _ := s.settingsStatus()
				_, err := s.RunSettingsAction(ctx, revision, interaction.CommandRequest{Name: "mcp", Arguments: "add", Auth: mcpTestInput(t, "first", `{"transport":"http","url":"https://example.com/first"}`)})
				f.modelFails.Store(false)
				if err == nil {
					t.Fatal("MCP publication did not fail")
				}
				if _, err := s.NewRun(ctx, interaction.RunInput{Prompt: "blocked"}, nil); err == nil || !strings.Contains(err.Error(), "MCP runtime update failed") {
					t.Fatalf("NewRun after the failed update = %v", err)
				}
				if err := entry.change(ctx, t, s); err != nil {
					t.Fatal(err)
				}
				_, err = s.NewRun(ctx, interaction.RunInput{Prompt: "after"}, nil)
				if resumed := err == nil; resumed != resumes[entry.name] {
					t.Fatalf("runs resumed = %t, want %t (%v)", resumed, resumes[entry.name], err)
				}
				if err != nil && !strings.Contains(err.Error(), "MCP runtime update failed") {
					t.Fatalf("NewRun after the change = %v, want the MCP block", err)
				}
			})
		})
	}
}

// TestSettingsChangesKeepStartupInstructions pins that instruction files are
// read once, at startup: settings changes recompose the system prompt over
// the new tools from the instruction text read then, not from the files.
func TestSettingsChangesKeepStartupInstructions(t *testing.T) {
	f := newRuntimeFixture(t)
	instructions := filepath.Join(filepath.Dir(f.paths.GlobalSettings), "APPEND_SYSTEM.md")
	if err := os.WriteFile(instructions, []byte("startup instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.start(func(ctx context.Context, s *interactiveSession) {
		before := observeRuntime(ctx, t, s, f.recorder).request.SystemPrompt
		if !strings.Contains(before, "startup instructions") || !strings.Contains(before, "- web_fetch:") {
			t.Fatalf("startup system prompt lacks its instructions or web_fetch:\n%s", before)
		}
		if err := os.WriteFile(instructions, []byte("edited instructions"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, entry := range settingsEntryPoints() {
			if entry.name == "MCP add" || entry.name == "/web toggle" {
				if err := entry.change(ctx, t, s); err != nil {
					t.Fatalf("%s: %v", entry.name, err)
				}
			}
		}
		after := observeRuntime(ctx, t, s, f.recorder).request.SystemPrompt
		if !strings.Contains(after, "startup instructions") || strings.Contains(after, "edited instructions") {
			t.Fatalf("system prompt after settings changes does not carry the startup instructions:\n%s", after)
		}
		if strings.Contains(after, "- web_fetch:") {
			t.Fatalf("system prompt after turning web fetch off still lists web_fetch:\n%s", after)
		}
	})
}

// runtimeDifferences lists what differs between two observations. Request
// messages carry timestamps, so only what settings decide is compared.
func runtimeDifferences(got, want runtimeObservation) []string {
	var differences []string
	differ := func(format string, args ...any) { differences = append(differences, fmt.Sprintf(format, args...)) }
	if !reflect.DeepEqual(got.state, want.state) {
		differ("RuntimeState %+v, want %+v", got.state, want.state)
	}
	if !maps.Equal(got.fields, want.fields) {
		for id, value := range want.fields {
			if got.fields[id] != value {
				differ("Settings row %s %q, want %q", id, got.fields[id], value)
			}
		}
		differ("Settings rows %d, want %d", len(got.fields), len(want.fields))
	}
	if got.search != want.search {
		differ("web_search Guard decision %v, want %v", got.search, want.search)
	}
	if !reflect.DeepEqual(got.context, want.context) {
		differ("context display %+v, want %+v", got.context, want.context)
	}
	if got.requests != want.requests {
		differ("model requests per prompt %d, want %d", got.requests, want.requests)
	}
	if !reflect.DeepEqual(got.request.Model, want.request.Model) {
		differ("request model %+v, want %+v", got.request.Model, want.request.Model)
	}
	if got.request.SystemPrompt != want.request.SystemPrompt {
		differ("request system prompt differs")
	}
	if !reflect.DeepEqual(got.request.Tools, want.request.Tools) {
		differ("request tools %v, want %v", requestToolNames(got.request.Tools), requestToolNames(want.request.Tools))
	}
	if !reflect.DeepEqual(got.request.Options, want.request.Options) || !reflect.DeepEqual(got.request.WebSearch, want.request.WebSearch) {
		differ("request options %+v and web search %+v, want %+v and %+v", got.request.Options, got.request.WebSearch, want.request.Options, want.request.WebSearch)
	}
	return differences
}

func requestToolNames(tools []llm.ToolDefinition) []string {
	names := make([]string, len(tools))
	for index, definition := range tools {
		names[index] = definition.Name
	}
	return names
}
