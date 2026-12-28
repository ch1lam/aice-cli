package app

import (
	"errors"
	"fmt"

	"github.com/ch1lam/aice-cli/internal/agent"
	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/llm"
	"github.com/ch1lam/aice-cli/internal/provider"
)

// runtimeSnapshot is the settings-derived runtime of a run: the configuration
// and everything derived from it. An interactive Session publishes one at a
// time through commitRuntime; a run, a side thread or a Settings read keeps
// the copy it took.
type runtimeSnapshot struct {
	configuration config.Config
	// mcp and web are the resources their own settings replace; tools and
	// systemPrompt are composed over them.
	mcp          *mcpOwner
	web          webState
	tools        []agent.Tool
	systemPrompt string
	// mcpErr is an MCP change that was saved but could not be published. It
	// blocks runs over the capabilities it left behind until an MCP change
	// succeeds.
	mcpErr  error
	model   llm.Model
	options llm.StreamOptions
	// modelErr blocks runs; loop is nil while it does or while no
	// credential is configured.
	modelErr error
	loop     *agent.Loop
}

// configured is the model this runtime runs on, without a service yet.
func (r runtimeSnapshot) configured() configuredModel {
	return configuredModel{configuration: r.configuration, model: r.model, options: r.options}
}

// settingsSnapshot returns a copy of the published runtime: its tools, model
// and options are the caller's own.
func (s *interactiveSession) settingsSnapshot() runtimeSnapshot {
	if s == nil {
		return runtimeSnapshot{}
	}
	s.stateMu.RLock()
	snapshot := s.runtime
	s.stateMu.RUnlock()
	snapshot.tools = append([]agent.Tool(nil), snapshot.tools...)
	snapshot.model = snapshot.model.Clone()
	snapshot.options = cloneStreamOptions(snapshot.options)
	return snapshot
}

// runtimeChange is what a settings commit replaces besides the configuration.
// Only the settings that own a resource replace it, and only then are tools
// and the system prompt recomposed, from the instructions read at startup.
type runtimeChange struct {
	// web is the state a web setting bound; nil keeps the published one.
	web *webState
	// mcp brings the MCP owner to the configuration, restarting the
	// services named in reconnect.
	mcp       bool
	reconnect []string
}

// commitRuntime is the one way the published runtime changes: it replaces it
// with the one configuration implies. It derives the runtime before calling
// save, so a change that cannot run saves nothing; save persists the change
// and applies whatever must precede publication. MCP changes pass no save,
// being saved already: a runtime that cannot be derived is then published
// with runs blocked, so a saved narrower policy never leaves an older
// runtime executable.
func (s *interactiveSession) commitRuntime(configuration config.Config, change runtimeChange, save func() error) error {
	current := s.settingsSnapshot()
	base := current
	if change.mcp {
		base.mcpErr = nil
	}
	var err error
	if change.web != nil || change.mcp {
		if change.web != nil {
			base.web = *change.web
		}
		base.tools, base.systemPrompt, err = s.sessionTools(configuration, base.web)
	}
	next := base
	if err == nil {
		next, err = s.deriveRuntime(configuration, base)
	}
	if change.mcp {
		next.mcp, err = s.reconfigureMCP(current.mcp, configuration, change.reconnect, err)
	}
	if err == nil && save != nil {
		err = save()
	}
	if err != nil {
		if change.web != nil {
			change.web.closeBackend()
		}
		if save != nil {
			return err
		}
		next = current
		next.configuration = configuration
		next.mcpErr = fmt.Errorf("MCP runtime update failed; restart AICE: %w", err)
		next.modelErr, next.loop = next.mcpErr, nil
	}
	s.stateMu.Lock()
	s.runtime = next
	s.stateMu.Unlock()
	s.guard.SetSearchTarget(next.web.searchTarget)
	if err == nil && change.web != nil {
		current.web.closeBackend()
	}
	return err
}

// deriveRuntime derives the model, its options and the Loop configuration
// implies over base's MCP owner, web state, tools and system prompt. A base
// blocked by a failed MCP change stays blocked.
func (s *interactiveSession) deriveRuntime(configuration config.Config, base runtimeSnapshot) (runtimeSnapshot, error) {
	next := base
	next.configuration = configuration
	next.model, next.options, next.modelErr = resolveRunModel(s.providers, configuration)
	if next.mcpErr != nil {
		next.modelErr = next.mcpErr
	}
	next.loop = nil
	if next.modelErr != nil || !providerConfigured(s.providers, configuration) {
		return next, nil
	}
	loop, err := s.sessionLoop(configuration, next.tools)
	if err != nil {
		return runtimeSnapshot{}, err
	}
	next.loop = loop
	return next, nil
}

// resolveRunModel resolves the model and options configuration selects. An
// unavailable model resolves to a placeholder that keeps its name for
// display, with the error that blocks runs until another model is selected.
func resolveRunModel(providers []provider.Provider, configuration config.Config) (llm.Model, llm.StreamOptions, error) {
	model, options, err := resolveModelSettings(providers, configuration)
	var unavailable *unavailableModelError
	if errors.As(err, &unavailable) {
		model = applyContextWindow(llm.Model{ID: unavailable.model, Provider: llm.ProviderID(unavailable.provider)}, configuration)
		options = llm.StreamOptions{Thinking: llm.ThinkingLevelOff}
	}
	return model, options, err
}

// reconfigureMCP brings owner to configuration even when the runtime over it
// could not be derived (err), so changed services lose their connections and
// grants either way. Without an owner it creates one for a derived runtime.
func (s *interactiveSession) reconfigureMCP(owner *mcpOwner, configuration config.Config, reconnect []string, err error) (*mcpOwner, error) {
	if err == nil && (s.guard == nil || s.guardAdapter == nil) {
		err = fmt.Errorf("MCP Guard is unavailable")
	}
	if owner != nil {
		cleanupErr, applyErr := owner.reconfigure(configuration.MCP, reconnect...)
		if cleanupErr != nil {
			s.settingsWarning(fmt.Errorf("owned MCP connection cleanup failed"))
		}
		return owner, errors.Join(err, applyErr)
	}
	if err != nil {
		return nil, err
	}
	if s.application == nil {
		return nil, fmt.Errorf("MCP application is unavailable")
	}
	return s.application.newConfiguredMCPOwner(configuration, s.guard, s.guardAdapter.yolo)
}

// sessionTools composes the Session base tools with web and optional
// capabilities for configuration, and the system prompt over them from the
// instructions read at startup.
func (s *interactiveSession) sessionTools(configuration config.Config, web webState) ([]agent.Tool, string, error) {
	tools, err := composeTools(s.baseTools, web, configuration)
	if err != nil {
		return nil, "", err
	}
	return tools, s.instructions.systemPrompt(tools, s.workspace, s.skills), nil
}

// sessionLoop builds a Loop over tools that keeps the Session's
// workspace-scoped Guard, its memory-only grants and its Ask handler.
func (s *interactiveSession) sessionLoop(configuration config.Config, tools []agent.Tool) (*agent.Loop, error) {
	if s == nil || s.application == nil {
		return nil, fmt.Errorf("app: application is required")
	}
	return s.application.newRunLoop(configuredModel{configuration: configuration}, tools, s.guardAdapter, s.runPolicy(configuration))
}

// runPolicy is the Session's for its runs: the person answers Guard asks,
// configuration sets the limits, and a frontend that follows subagents
// receives them.
func (s *interactiveSession) runPolicy(configuration config.Config) runPolicy {
	return runPolicy{ask: s.handleGuardAsk, limits: runLimits(configuration), publish: s.agentPublisher(), describe: s.toolDescriber()}
}
