package app

import (
	"fmt"

	"github.com/ch1lam/aice-cli/internal/agent"
	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/interaction"
	"github.com/ch1lam/aice-cli/internal/llm"
	"github.com/ch1lam/aice-cli/internal/provider/custom"
)

// contextWindowOverride is the context_windows entry for model, or zero.
func contextWindowOverride(model llm.Model, configuration config.Config) int64 {
	return configuration.ContextWindows[string(model.Provider)+"/"+model.ID]
}

// applyContextWindow gives model its context_windows override. Every model a
// Session holds has been through it, so displays read model.ContextWindow.
func applyContextWindow(model llm.Model, configuration config.Config) llm.Model {
	if window := contextWindowOverride(model, configuration); window > 0 {
		model.ContextWindow = window
	}
	return model
}

func contextWindowInformation(model llm.Model, configuration config.Config) string {
	window := model.ContextWindow
	if window <= 0 {
		return fmt.Sprintf("Context window: unknown (local budget %d; configure context_windows)", window)
	}
	source := "provider catalog default"
	if model.Provider == custom.ProviderID {
		source = "custom fallback default"
	}
	if contextWindowOverride(model, configuration) > 0 {
		source = "context_windows override"
	}
	return fmt.Sprintf("Context window: %d tokens (%s)", window, source)
}

func (s *interactiveSession) contextSnapshot() interaction.DisplayContext {
	settings := s.settingsSnapshot()
	return s.contextSnapshotFor(settings.model, settings.systemPrompt)
}

func (s *interactiveSession) contextSnapshotFor(model llm.Model, systemPrompt string) interaction.DisplayContext {
	history, err := s.conversation.sideSnapshot()
	if err != nil {
		return interaction.DisplayContext{Window: model.ContextWindow}
	}
	return contextDisplay(model, systemPrompt, s.tools, history)
}

func contextDisplay(
	model llm.Model,
	systemPrompt string,
	tools []agent.Tool,
	history []llm.AgentMessage,
) interaction.DisplayContext {
	display := interaction.DisplayContext{Window: model.ContextWindow}
	// An untouched conversation displays zero until its first input is accepted.
	if len(history) == 0 {
		display.Known = true
		display.Estimated = true
		return display
	}
	messages, err := llm.AgentMessagesToMessages(history)
	if err != nil {
		return display
	}
	boundedResults := llm.BoundToolResultViews(messages, llm.ResultViewBudget(model.ContextWindow))
	definitions := make([]llm.ToolDefinition, len(tools))
	for index, tool := range tools {
		definitions[index] = tool.Definition()
	}
	estimate := llm.EstimateContextTokens(llm.Request{
		Model: model, SystemPrompt: systemPrompt, Tools: definitions, Messages: messages,
		ReestimateContext: boundedResults,
	})
	display.Tokens = estimate.Tokens
	display.Known = true
	display.Estimated = estimate.LastUsageIndex < 0 || estimate.TrailingTokens > 0
	return display
}
