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

type runtimeChange struct {
	web       *webState
	mcp       bool
	reconnect []string
}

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
