package app

import (
	"context"
	"fmt"
	"time"

	"github.com/ch1lam/aice-cli/internal/agent"
	"github.com/ch1lam/aice-cli/internal/buildinfo"
	"github.com/ch1lam/aice-cli/internal/interaction"
	"github.com/ch1lam/aice-cli/internal/llm"
	"github.com/ch1lam/aice-cli/internal/session"
	"github.com/ch1lam/aice-cli/internal/tool"
)

// runScope holds the per-run bindings shared by Print and interactive main
// runs: model Session identity, the MCP catalog, and stored result readback.
type runScope struct {
	mcp   mcpRunBinding
	store *session.Store
}

// bindRunScope binds the run's context. memory supplies results when no Store
// exists.
func bindRunScope(
	ctx context.Context,
	store *session.Store,
	mcp *mcpOwner,
	model llm.Model,
	memory func() []llm.AgentMessage,
) (context.Context, runScope, error) {
	ctx, err := modelSessionContext(ctx, store)
	if err != nil {
		return nil, runScope{}, err
	}
	ctx, run, err := mcp.bindRun(ctx, model)
	if err != nil {
		return nil, runScope{}, err
	}
	return withResultReader(ctx, store, memory), runScope{mcp: run, store: store}, nil
}

func (r runScope) close() { r.mcp.Close() }

// input returns the RunInput fields every main run derives from its frozen
// settings and this scope.
func (r runScope) input(model llm.Model, systemPrompt string, options llm.StreamOptions, history []llm.AgentMessage, prompt llm.UserMessage) agent.RunInput {
	return agent.RunInput{
		ResultViewTokens: llm.ResultViewBudget(model.ContextWindow),
		Catalog:          r.mcp.Catalog(),
		PinnedTools:      r.mcp.pins,
		InitialTools:     r.mcp.initial,
		Model:            model,
		SystemPrompt:     systemPrompt + r.mcp.summary,
		History:          history,
		Prompt:           prompt,
		Options:          options,
		RequestRecorder:  runConfigRecorder(r.store),
	}
}

// mainInput is input plus what every main run takes from its runtime and
// background tasks: provider-hosted web search and task notifications.
func (r runScope) mainInput(runtime runtimeSnapshot, tasks *tool.Tasks, history []llm.AgentMessage, prompt llm.UserMessage) agent.RunInput {
	input := r.input(runtime.model, runtime.systemPrompt, runtime.options, history, prompt)
	input.WebSearch = runtime.web.webSearch()
	input.Notifications = taskNotifications(tasks)
	return input
}

// runPolicy is what a frontend decides for its runs and their subagents:
// who answers Guard asks, the limits every Loop keeps, how subagents get a
// model service, and whether a frontend follows them.
type runPolicy struct {
	// ask answers Guard asks through a person; nil denies them, as in Print,
	// which has no one to ask.
	ask    agent.GuardAskHandler
	limits agent.RunLimits
	// shareChildService initializes the subagents' model when a run first
	// resolves it, so every child shares its service and one that cannot be
	// created fails the agent call before a child starts. Otherwise each
	// child Loop creates its own service.
	shareChildService bool
	// publish delivers subagent runs to a frontend that follows them; nil
	// when none does. describe projects their tool calls for it.
	publish  func(context.Context, interaction.AgentUpdate)
	describe toolDescriber
}

// newRunLoop builds a Loop on model under policy, creating the model's
// service when it has none.
func (a *application) newRunLoop(model configuredModel, tools []agent.Tool, guard agent.Guard, policy runPolicy) (*agent.Loop, error) {
	if err := a.initializeConfiguredModel(&model); err != nil {
		return nil, err
	}
	loop, err := agent.NewLoop(model.service, tools, agent.WithGuard(guard), agent.WithGuardAskHandler(policy.ask), agent.WithRunLimits(policy.limits))
	if err != nil {
		return nil, fmt.Errorf("app: create agent loop: %w", err)
	}
	return loop, nil
}

// runConfigRecorder persists each distinct request configuration before the
// call it governs, so every assistant message can be rebuilt from the Session.
func runConfigRecorder(store *session.Store) agent.RequestRecorder {
	if store == nil {
		return nil
	}
	return func(ctx context.Context, config llm.RequestConfig) (string, error) {
		record, err := session.NewRunConfig(buildinfo.Build(), config, time.Now().UnixMilli())
		if err != nil {
			return "", err
		}
		return record.ID, store.AppendRunConfig(ctx, record)
	}
}
