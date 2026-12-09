package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ch1lam/aice-cli/internal/agent"
	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/interaction"
	"github.com/ch1lam/aice-cli/internal/web"
)

// webIntro is shown at the top of /web prompts.
const webIntro = "Web search uses the first usable entry in web.search.priority: native searches on the model's provider for models that support it, " +
	"outside AICE's permission checks; a service answers the web_search tool. web_fetch reaches public sites through the standard proxy environment, " +
	"and both web tools use the existing network policy. Manual configuration lives under \"web\" in the global settings file."

func (s *interactiveSession) webMenu() *interaction.CommandMenu {
	settings := s.settingsSnapshot().configuration.Web
	return &interaction.CommandMenu{Title: "Web search and fetch", Options: []interaction.CommandOption{
		{Label: "Status", Description: "Effective sources, priority and reasons", Arguments: "status"},
		{Label: "Add search instance…", Description: "Configure an Exa or DeepSeek search account and append it to the priority list", Arguments: "add"},
		{Label: "Set instance credential…", Description: "Replace the API key or environment reference of an instance", Arguments: "credential"},
		{Label: "Remove instance…", Description: "Delete an instance and its priority entry", Arguments: "remove"},
		{Label: "Move source up…", Arguments: "up"},
		{Label: "Move source down…", Arguments: "down"},
		{Label: "Remove source from priority…", Description: "native may be removed too; an empty list allows no search", Arguments: "drop"},
		{Label: "Add source to priority…", Description: "Append native or a configured instance", Arguments: "append"},
		{Label: "Web search: " + onOff(settings.SearchEnabled) + " (toggle)", Arguments: "search"},
		{Label: "Web fetch: " + onOff(settings.FetchEnabled) + " (toggle)", Description: "Standard proxy environment, no authentication, HTML/text/Markdown only", Arguments: "fetch"},
	}}
}

// runWebSettings gives both frontends one reservation and completion rule.
// Credential-only commits refresh drafts without invalidating prepared runners.
// Slash status stays readable during a response; Settings retains its idle check.
func (s *interactiveSession) runWebSettings(ctx context.Context, revision *uint64, action string, ui *interaction.AuthInteraction) (interaction.SettingsActionResult, error) {
	action = strings.TrimSpace(action)
	if revision == nil && (action == "" || action == "status") {
		result, err := s.runWebAction(ctx, action, ui)
		return interaction.SettingsActionResult{Output: result.output}, err
	}
	return s.runReserved(revision, func() (actionResult, error) { return s.runWebAction(ctx, action, ui) })
}

func (s *interactiveSession) runWebAction(ctx context.Context, action string, ui *interaction.AuthInteraction) (actionResult, error) {
	if action == "" || action == "status" {
		return actionResult{output: s.webStatus()}, nil
	}
	switch action {
	case "search":
		enabled := !s.settingsSnapshot().configuration.Web.SearchEnabled
		return s.saveWeb(ctx, config.WebPatch{SearchEnabled: &enabled}, "Web search: "+onOff(enabled)+" (saved)")
	case "fetch":
		enabled := !s.settingsSnapshot().configuration.Web.FetchEnabled
		return s.saveWeb(ctx, config.WebPatch{FetchEnabled: &enabled}, "Web fetch: "+onOff(enabled)+" (saved)")
	}
	if ui == nil || ui.Notify == nil {
		return actionResult{}, fmt.Errorf("app: /web %s requires the interactive menu", action)
	}
	switch action {
	case "add":
		return s.webAddInstance(ctx, ui)
	case "credential":
		return s.webSetCredential(ctx, ui)
	case "remove":
		return s.webRemoveInstance(ctx, ui)
	case "up", "down", "drop":
		return s.webReorder(ctx, ui, action)
	case "append":
		return s.webAppendSource(ctx, ui)
	default:
		return actionResult{}, fmt.Errorf("app: unknown web action %q", action)
	}
}

func (s *interactiveSession) webStatus() string {
	s.stateMu.RLock()
	state := s.web
	s.stateMu.RUnlock()
	return "Web\n" + interaction.DetailsText(s.webDetails(state))
}

func (s *interactiveSession) webDetails(state webState) []interaction.Detail {
	details := state.statusDetails()
	if path := s.settingsSnapshot().configuration.Paths.GlobalSettings; path != "" {
		details = append(details, interaction.Detail{Key: "Configured in", Value: path + " (\"web\" object)", Tone: interaction.ToneReference})
	}
	return details
}

// webSourcesField manages search instances; priority, switches and limits
// are ordinary rows beside it.
func (s *interactiveSession) webSourcesField(reason string) interaction.SettingField {
	s.stateMu.RLock()
	state := s.web
	s.stateMu.RUnlock()
	status, tone := state.sourceSummary()
	menu := &interaction.CommandMenu{Title: "Search sources", Options: []interaction.CommandOption{
		{Label: "Add search instance…", Description: "Configure an Exa or DeepSeek search account and append it to the priority list", Arguments: "add"},
	}}
	if len(state.settings.Services) > 0 {
		menu.Options = append(menu.Options,
			interaction.CommandOption{Label: "Set instance credential…", Description: "Replace the API key or environment reference", Arguments: "credential"},
			interaction.CommandOption{Label: "Remove instance…", Description: "Delete an instance and its priority entry", Arguments: "remove"})
	}
	return interaction.SettingField{ID: "web.sources", Category: "tools", Label: "Search sources", Keywords: []string{"exa", "deepseek", "search", "service"},
		Description: "Search instances and the source that answers web_search; reorder sources in Search priority.",
		Kind:        interaction.SettingAction, Value: interaction.SettingValue{Text: status}, Tone: tone, Details: s.webDetails(state),
		Action: &interaction.Command{Name: "web", Interactive: true, Menu: menu}, Applies: interaction.SettingDomainAction, DisabledReason: reason}
}

func webPrompt(ctx context.Context, ui *interaction.AuthInteraction, prompt interaction.AuthPrompt) (string, error) {
	if prompt.Instructions == "" {
		prompt.Instructions = webIntro
	}
	if err := ui.Notify(ctx, prompt); err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case value, ok := <-ui.Input:
		if !ok {
			return "", fmt.Errorf("app: web settings input closed")
		}
		return value, nil
	}
}

func webMenuPrompt(ctx context.Context, ui *interaction.AuthInteraction, title, instructions string, options []interaction.CommandOption) (string, error) {
	if len(options) == 0 {
		return "", fmt.Errorf("app: %s: nothing to choose", strings.ToLower(title))
	}
	return webPrompt(ctx, ui, interaction.AuthPrompt{Title: title, Instructions: instructions, Menu: &interaction.CommandMenu{Title: title, Options: options}})
}

// nextInstanceID picks a free identifier so the user never types one into a
// hidden prompt; the ID can be renamed in the settings file.
func nextInstanceID(provider string, existing map[string]config.WebService) string {
	if _, taken := existing[provider+"-main"]; !taken {
		return provider + "-main"
	}
	for index := 2; ; index++ {
		id := fmt.Sprintf("%s-%d", provider, index)
		if _, taken := existing[id]; !taken {
			return id
		}
	}
}

// saveWebCredential updates the cached auth-store value once replacement commits.
func (s *interactiveSession) saveWebCredential(ctx context.Context, paths config.Paths, id, secret string) error {
	save := config.SaveWebCredentialFile
	if s.application != nil && s.application.dependencies.saveWebCredential != nil {
		save = s.application.dependencies.saveWebCredential
	}
	if err := save(ctx, paths, id, secret); err != nil {
		return err
	}
	s.stateMu.Lock()
	s.configuration = s.configuration.WithWebCredential(id, secret)
	s.stateMu.Unlock()
	return nil
}

func (s *interactiveSession) webAddInstance(ctx context.Context, ui *interaction.AuthInteraction) (actionResult, error) {
	options := make([]interaction.CommandOption, len(webProviders))
	for index, provider := range webProviders {
		options[index] = interaction.CommandOption{Label: provider.label, Description: provider.baseURL, Arguments: provider.id}
	}
	choice, err := webMenuPrompt(ctx, ui, "Add search instance", "Choose the search service.", options)
	if err != nil {
		return actionResult{}, err
	}
	provider, ok := webProviderByID(choice)
	if !ok {
		return actionResult{}, fmt.Errorf("app: unknown search provider %q", choice)
	}
	credentialCommitted := false
	current := s.settingsSnapshot().configuration
	id := nextInstanceID(provider.id, current.Web.Services)
	choice, err = webMenuPrompt(ctx, ui, "Add "+provider.label+" instance "+id,
		"Endpoint: "+provider.baseURL+" (edit base_url in settings.json for a gateway). Choose where the API key comes from.",
		[]interaction.CommandOption{
			{Label: "Enter an API key now (saved to the auth store)", Arguments: "key"},
			{Label: "Read the key from environment variable " + provider.keyEnv, Arguments: "env"},
		})
	if err != nil {
		return actionResult{}, err
	}
	service := config.WebServiceSettings{Provider: provider.id, API: provider.api}
	credentialNote := ""
	secret := ""
	switch choice {
	case "env":
		service.Credential = config.WebCredentialRef{Env: provider.keyEnv}
	case "key":
		secret, err = webPrompt(ctx, ui, interaction.AuthPrompt{Title: provider.label + " API key for " + id, AllowInput: true, InputLabel: provider.label + " API key (input hidden)"})
		if err != nil {
			return actionResult{}, err
		}
		secret = strings.TrimSpace(secret)
		if secret == "" || strings.ContainsAny(secret, "\r\n") {
			return actionResult{}, fmt.Errorf("app: %s API key must be one non-empty line", provider.label)
		}
		service.Credential = config.WebCredentialRef{AuthRef: config.WebAuthRefPrefix + id}
	default:
		return actionResult{}, fmt.Errorf("app: unknown credential choice %q", choice)
	}
	if secret != "" {
		if err := s.saveWebCredential(ctx, current.Paths, id, secret); err != nil {
			return actionResult{}, fmt.Errorf("app: save %s credential: %w", provider.label, err)
		}
		credentialCommitted = true
		credentialNote = "credential saved to " + current.Paths.GlobalAuth
	}
	priority := append(slices.Clone(current.Web.Priority), web.ServiceEntry(id))
	result, err := s.saveWeb(ctx, config.WebPatch{Services: map[string]*config.WebServiceSettings{id: &service}, Priority: &priority},
		fmt.Sprintf("Added %s instance %s and appended %s to the priority list.", provider.label, id, web.ServiceEntry(id)))
	result.committed = result.committed || credentialCommitted
	if err != nil {
		if credentialNote != "" {
			return result, fmt.Errorf("%s, but the instance was not saved and the current Session is unchanged: %w", credentialNote, err)
		}
		return result, err
	}
	if credentialNote != "" {
		result.output += "\n" + credentialNote
	}
	return result, nil
}

func (s *interactiveSession) webInstanceChoice(ctx context.Context, ui *interaction.AuthInteraction, title string) (string, error) {
	current := s.settingsSnapshot().configuration.Web
	options := make([]interaction.CommandOption, 0, len(current.Services))
	for _, id := range current.ServiceIDs() {
		service := current.Services[id]
		options = append(options, interaction.CommandOption{Label: id, Description: service.Provider + " · " + service.CredentialDescription(), Arguments: id})
	}
	return webMenuPrompt(ctx, ui, title, "", options)
}

func (s *interactiveSession) webSetCredential(ctx context.Context, ui *interaction.AuthInteraction) (actionResult, error) {
	id, err := s.webInstanceChoice(ctx, ui, "Choose instance")
	if err != nil {
		return actionResult{}, err
	}
	credentialCommitted := false
	current := s.settingsSnapshot().configuration
	service, ok := current.Web.Services[id]
	if !ok {
		return actionResult{}, fmt.Errorf("app: instance %q is not configured", id)
	}
	provider, ok := webProviderByID(service.Provider)
	if !ok {
		return actionResult{}, fmt.Errorf("app: instance %q uses unsupported provider %q", id, service.Provider)
	}
	keyEnv := provider.keyEnv
	choice, err := webMenuPrompt(ctx, ui, "Credential for "+id, "", []interaction.CommandOption{
		{Label: "Enter a new API key (saved to the auth store)", Arguments: "key"},
		{Label: "Read the key from environment variable " + keyEnv, Arguments: "env"},
	})
	if err != nil {
		return actionResult{}, err
	}
	updated := config.WebServiceSettings{Provider: service.Provider, API: service.API, BaseURL: service.BaseURL, Options: service.Options}
	if !service.Enabled {
		enabled := false
		updated.Enabled = &enabled
	}
	note := ""
	switch choice {
	case "env":
		updated.Credential = config.WebCredentialRef{Env: keyEnv}
	case "key":
		secret, err := webPrompt(ctx, ui, interaction.AuthPrompt{Title: "API key for " + id, AllowInput: true, InputLabel: "API key (input hidden)"})
		if err != nil {
			return actionResult{}, err
		}
		secret = strings.TrimSpace(secret)
		if secret == "" || strings.ContainsAny(secret, "\r\n") {
			return actionResult{}, fmt.Errorf("app: API key must be one non-empty line")
		}
		if err := s.saveWebCredential(ctx, current.Paths, id, secret); err != nil {
			return actionResult{}, fmt.Errorf("app: save credential: %w", err)
		}
		credentialCommitted = true
		updated.Credential = config.WebCredentialRef{AuthRef: config.WebAuthRefPrefix + id}
		note = "credential saved to " + current.Paths.GlobalAuth
	default:
		return actionResult{}, fmt.Errorf("app: unknown credential choice %q", choice)
	}
	result, err := s.saveWeb(ctx, config.WebPatch{Services: map[string]*config.WebServiceSettings{id: &updated}}, "Updated credential reference for "+id+".")
	result.committed = result.committed || credentialCommitted
	if err != nil {
		if note != "" {
			return result, fmt.Errorf("%s, but the instance was not updated and the current Session is unchanged: %w", note, err)
		}
		return result, err
	}
	if note != "" {
		result.output += "\n" + note
	}
	return result, nil
}

func (s *interactiveSession) webRemoveInstance(ctx context.Context, ui *interaction.AuthInteraction) (actionResult, error) {
	id, err := s.webInstanceChoice(ctx, ui, "Remove instance")
	if err != nil {
		return actionResult{}, err
	}
	current := s.settingsSnapshot().configuration
	service, ok := current.Web.Services[id]
	if !ok {
		return actionResult{}, fmt.Errorf("app: instance %q is not configured", id)
	}
	priority := slices.DeleteFunc(slices.Clone(current.Web.Priority), func(entry string) bool { return entry == web.ServiceEntry(id) })
	result, err := s.saveWeb(ctx, config.WebPatch{Services: map[string]*config.WebServiceSettings{id: nil}, Priority: &priority}, "Removed instance "+id+".")
	if err != nil {
		return actionResult{}, err
	}
	if service.Credential.AuthRef != "" {
		if err := s.saveWebCredential(ctx, current.Paths, id, ""); err != nil {
			result.output += "\nStored credential could not be removed: " + err.Error()
			return result, nil
		}
		result.output += "\nStored credential removed from " + current.Paths.GlobalAuth
	}
	return result, nil
}

func (s *interactiveSession) webReorder(ctx context.Context, ui *interaction.AuthInteraction, action string) (actionResult, error) {
	current := s.settingsSnapshot().configuration.Web
	options := make([]interaction.CommandOption, 0, len(current.Priority))
	for index, entry := range current.Priority {
		options = append(options, interaction.CommandOption{Label: fmt.Sprintf("%d. %s", index+1, entry), Arguments: entry})
	}
	titles := map[string]string{"up": "Move source up", "down": "Move source down", "drop": "Remove source from priority"}
	entry, err := webMenuPrompt(ctx, ui, titles[action], "", options)
	if err != nil {
		return actionResult{}, err
	}
	priority := slices.Clone(current.Priority)
	index := slices.Index(priority, entry)
	if index < 0 {
		return actionResult{}, fmt.Errorf("app: %q is not in the priority list", entry)
	}
	switch action {
	case "up":
		if index == 0 {
			return actionResult{output: entry + " is already first."}, nil
		}
		priority[index-1], priority[index] = priority[index], priority[index-1]
	case "down":
		if index == len(priority)-1 {
			return actionResult{output: entry + " is already last."}, nil
		}
		priority[index+1], priority[index] = priority[index], priority[index+1]
	case "drop":
		priority = slices.Delete(priority, index, index+1)
	}
	return s.saveWeb(ctx, config.WebPatch{Priority: &priority}, "Priority: "+formatPriority(priority))
}

func (s *interactiveSession) webAppendSource(ctx context.Context, ui *interaction.AuthInteraction) (actionResult, error) {
	current := s.settingsSnapshot().configuration.Web
	var options []interaction.CommandOption
	if !slices.Contains(current.Priority, web.PriorityNative) {
		options = append(options, interaction.CommandOption{Label: web.PriorityNative, Description: web.NativeCandidate().Detail, Arguments: web.PriorityNative})
	}
	for _, id := range current.ServiceIDs() {
		if entry := web.ServiceEntry(id); !slices.Contains(current.Priority, entry) {
			options = append(options, interaction.CommandOption{Label: entry, Description: current.Services[id].Provider, Arguments: entry})
		}
	}
	entry, err := webMenuPrompt(ctx, ui, "Add source to priority", "", options)
	if err != nil {
		return actionResult{}, err
	}
	priority := append(slices.Clone(current.Priority), entry)
	return s.saveWeb(ctx, config.WebPatch{Priority: &priority}, "Priority: "+formatPriority(priority))
}

func formatPriority(priority []string) string {
	if len(priority) == 0 {
		return "[] (no search source allowed)"
	}
	return strings.Join(priority, ", ")
}

// saveWeb persists one patch, publishes the new snapshot and rebinds the web
// tools for the next run. A failed save leaves the current snapshot untouched.
func (s *interactiveSession) saveWeb(ctx context.Context, patch config.WebPatch, message string) (actionResult, error) {
	if s.application == nil {
		return actionResult{}, fmt.Errorf("app: application is required")
	}
	current := s.settingsSnapshot().configuration
	candidate, err := current.WithWebPatch(patch)
	if err != nil {
		return actionResult{}, err
	}
	prepared, err := s.prepareWebSettings(candidate)
	if err != nil {
		return actionResult{}, err
	}
	if _, err := s.application.dependencies.saveWebSettings(ctx, current.Paths, patch); err != nil {
		prepared.state.closeBackend()
		return actionResult{}, fmt.Errorf("app: save web settings; current Session unchanged: %w", err)
	}
	s.publishWebSettings(prepared)
	s.stateMu.RLock()
	state := s.web
	s.stateMu.RUnlock()
	lines := []string{message, "Applies to the next response."}
	if state.configErr != nil {
		lines = append(lines, "Web search unavailable: "+state.configErr.Error())
	} else if state.binding.Kind != web.BindingNone {
		summary, _ := state.sourceSummary()
		lines = append(lines, "Search source: "+summary)
	} else if state.settings.SearchEnabled {
		lines = append(lines, "Search source: none — "+state.binding.Reason)
	}
	return actionResult{output: strings.Join(lines, "\n"), committed: true, resourcesChanged: true}, nil
}

// preparedWeb owns replacement resources until publication or failed-save cleanup.
type preparedWeb struct {
	configuration config.Config
	state         webState
	tools         []agent.Tool
	systemPrompt  string
	loop          *agent.Loop
}

func (s *interactiveSession) prepareWebSettings(configuration config.Config) (preparedWeb, error) {
	current := s.settingsSnapshot()
	state := bindWeb(s.application.webBackends(), configuration.Web)
	if state.configErr != nil {
		state.closeBackend()
		return preparedWeb{}, fmt.Errorf("app: prepare web search: %w", state.configErr)
	}
	if state.fetchErr != nil {
		state.closeBackend()
		return preparedWeb{}, fmt.Errorf("app: prepare web fetch: %w", state.fetchErr)
	}
	tools, systemPrompt, err := s.sessionTools(configuration, state)
	if err != nil {
		state.closeBackend()
		return preparedWeb{}, err
	}
	loop := current.loop
	if current.modelErr == nil && providerConfigured(s.providers, configuration) {
		loop, err = s.sessionLoop(configuration, tools)
		if err != nil {
			state.closeBackend()
			return preparedWeb{}, err
		}
	}
	return preparedWeb{configuration: configuration, state: state, tools: tools, systemPrompt: systemPrompt, loop: loop}, nil
}

func (s *interactiveSession) publishWebSettings(prepared preparedWeb) {
	s.stateMu.Lock()
	old := s.web
	s.web = prepared.state
	s.configuration = prepared.configuration
	s.tools = prepared.tools
	s.systemPrompt = prepared.systemPrompt
	s.loop = prepared.loop
	s.stateMu.Unlock()
	if s.guard != nil {
		s.guard.SetSearchTarget(prepared.state.searchTarget)
	}
	old.closeBackend()
}
