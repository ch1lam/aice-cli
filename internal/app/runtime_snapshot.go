package app

import (
	"errors"
	"fmt"

	"github.com/ch1lam/aice-cli/internal/agent"
	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/llm"
	"github.com/ch1lam/aice-cli/internal/provider"
)

type runtimeSnapshot struct {
	configuration config.Config
	mcp           *mcpOwner
	web           webState
	tools         []agent.Tool
	systemPrompt  string
	mcpErr        error
	model         llm.Model
	options       llm.StreamOptions
	modelErr      error
	loop          *agent.Loop
}

func (r runtimeSnapshot) configured() configuredModel {
	return configuredModel{configuration: r.configuration, model: r.model, options: r.options}
}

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

func (s *interactiveSession) commitRuntime(configuration config.Config, web *webState, save func() error) error {
	current := s.settingsSnapshot()
	base, derive := current, s.deriveRuntime
	if web != nil {
		base.web, derive = *web, s.recomposeRuntime
	}
	next, err := derive(configuration, base)
	if err == nil {
		err = save()
	}
	if err != nil {
		if web != nil {
			web.closeBackend()
		}
		return err
	}
	s.publishRuntime(next)
	if web != nil {
		current.web.closeBackend()
	}
	return nil
}

func (s *interactiveSession) publishSavedMCP(configuration config.Config, reconnect ...string) error {
	current := s.settingsSnapshot()
	base := current
	base.mcpErr = nil
	next, err := s.recomposeRuntime(configuration, base)
	if err == nil && (s.guard == nil || s.guardAdapter == nil) {
		err = fmt.Errorf("MCP Guard is unavailable")
	}
	if current.mcp != nil {
		err = errors.Join(err, s.reconfigureMCP(current.mcp, configuration, reconnect))
	} else if err == nil {
		next.mcp, err = s.newMCPOwner(configuration)
	}
	return s.publishOrBlock(current, next, configuration, err)
}

func (s *interactiveSession) publishSavedMCPDeny(configuration config.Config) error {
	current := s.settingsSnapshot()
	next, err := s.deriveRuntime(configuration, current)
	return s.publishOrBlock(current, next, configuration, err)
}

func (s *interactiveSession) publishOrBlock(current, next runtimeSnapshot, configuration config.Config, err error) error {
	if err != nil {
		next = current
		next.configuration = configuration
		next.mcpErr = fmt.Errorf("MCP runtime update failed; restart AICE: %w", err)
		next.modelErr, next.loop = next.mcpErr, nil
	}
	s.publishRuntime(next)
	return err
}

func (s *interactiveSession) publishRuntime(next runtimeSnapshot) {
	s.stateMu.Lock()
	s.runtime = next
	s.stateMu.Unlock()
	s.guard.SetSearchTarget(next.web.searchTarget)
}

func (s *interactiveSession) recomposeRuntime(configuration config.Config, base runtimeSnapshot) (runtimeSnapshot, error) {
	var err error
	base.tools, base.systemPrompt, err = s.sessionTools(configuration, base.web)
	if err != nil {
		return runtimeSnapshot{}, err
	}
	return s.deriveRuntime(configuration, base)
}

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

func resolveRunModel(providers []provider.Provider, configuration config.Config) (llm.Model, llm.StreamOptions, error) {
	model, options, err := resolveModelSettings(providers, configuration)
	var unavailable *unavailableModelError
	if errors.As(err, &unavailable) {
		model = applyContextWindow(llm.Model{ID: unavailable.model, Provider: llm.ProviderID(unavailable.provider)}, configuration)
		options = llm.StreamOptions{Thinking: llm.ThinkingLevelOff}
	}
	return model, options, err
}

func (s *interactiveSession) reconfigureMCP(owner *mcpOwner, configuration config.Config, reconnect []string) error {
	cleanupErr, applyErr := owner.reconfigure(configuration.MCP, reconnect...)
	if cleanupErr != nil {
		s.settingsWarning(fmt.Errorf("owned MCP connection cleanup failed"))
	}
	return applyErr
}

func (s *interactiveSession) newMCPOwner(configuration config.Config) (*mcpOwner, error) {
	if s.application == nil {
		return nil, fmt.Errorf("MCP application is unavailable")
	}
	return s.application.newConfiguredMCPOwner(configuration, s.guard, s.guardAdapter.yolo)
}

func (s *interactiveSession) sessionTools(configuration config.Config, web webState) ([]agent.Tool, string, error) {
	tools, err := composeTools(s.baseTools, web, configuration)
	if err != nil {
		return nil, "", err
	}
	return tools, s.instructions.systemPrompt(tools, s.workspace, s.skills), nil
}

func (s *interactiveSession) sessionLoop(configuration config.Config, tools []agent.Tool) (*agent.Loop, error) {
	if s == nil || s.application == nil {
		return nil, fmt.Errorf("app: application is required")
	}
	return s.application.newRunLoop(configuredModel{configuration: configuration}, tools, s.guardAdapter, s.runPolicy(configuration))
}

func (s *interactiveSession) runPolicy(configuration config.Config) runPolicy {
	return runPolicy{ask: s.handleGuardAsk, limits: runLimits(configuration), publish: s.agentPublisher(), describe: s.toolDescriber()}
}
