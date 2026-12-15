// Package anthropic translates between AICE's provider-neutral LLM contracts
// and the Anthropic Messages protocol.
package anthropic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/packages/ssestream"

	"github.com/ch1lam/aice-cli/internal/api/streamcore"
	"github.com/ch1lam/aice-cli/internal/buildinfo"
	"github.com/ch1lam/aice-cli/internal/llm"
)

// API identifies the Anthropic Messages wire protocol.
const API llm.API = "anthropic-messages"

// Config contains transport settings resolved by a provider.
type Config struct {
	APIKey string
	// OAuthToken selects the native subscription compatibility protocol.
	// It is mutually exclusive with APIKey and never inferred from the environment.
	OAuthToken string
	BaseURL    string
	HTTPClient *http.Client
}

// Adapter implements AICE's model stream contract with the official Anthropic
// SDK. Provider credentials and defaults are passed explicitly so Anthropic
// environment variables cannot accidentally override another provider.
type Adapter struct {
	client       anthropicsdk.Client
	subscription bool
}

// New constructs an Anthropic Messages adapter.
func New(config Config) (*Adapter, error) {
	config.APIKey = strings.TrimSpace(config.APIKey)
	config.OAuthToken = strings.TrimSpace(config.OAuthToken)
	if config.APIKey == "" && config.OAuthToken == "" {
		return nil, errors.New("anthropic: API key is required unless an OAuth token is supplied")
	}
	if config.APIKey != "" && config.OAuthToken != "" {
		return nil, errors.New("anthropic: API key and OAuth token are mutually exclusive")
	}
	if err := streamcore.ValidateBaseURL(config.BaseURL); err != nil {
		return nil, fmt.Errorf("anthropic: %w", err)
	}

	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithBaseURL(config.BaseURL),
		option.WithMaxRetries(0),
	}
	if config.OAuthToken != "" {
		opts = append(opts, option.WithAuthToken(config.OAuthToken),
			option.WithHeader("anthropic-beta", "claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,fine-grained-tool-streaming-2025-05-14"),
			option.WithHeader("x-app", "cli"), option.WithQuery("beta", "true"))
	} else {
		opts = append(opts, option.WithAPIKey(config.APIKey))
	}
	if config.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(config.HTTPClient))
	}

	identity := buildinfo.UserAgent()
	if config.OAuthToken != "" {
		// Subscription compatibility follows Pi's native OAuth request identity.
		// API-key providers retain AICE's own identity.
		identity = subscriptionUserAgent
	}
	opts = append(opts, option.WithHeader("User-Agent", identity))

	return &Adapter{client: anthropicsdk.NewClient(opts...), subscription: config.OAuthToken != ""}, nil
}

// Stream starts one model request. The returned stream owns the SDK response
// body and must be closed by the caller.
func (a *Adapter) Stream(ctx context.Context, request llm.Request) (llm.Stream, error) {
	if err := streamcore.CheckRequest(ctx, request, API); err != nil {
		return nil, fmt.Errorf("anthropic: %w", err)
	}

	params, err := requestParams(request)
	if err != nil {
		return nil, err
	}
	var names map[string]string
	if a.subscription {
		names, err = subscriptionParams(&params)
		if err != nil {
			return nil, err
		}
	}

	source := a.client.Messages.NewStreaming(ctx, params)
	if err := source.Err(); err != nil {
		return nil, fmt.Errorf(
			"anthropic: start message stream: %w",
			normalizeProviderError(err),
		)
	}

	return &stream{
		core:      streamcore.NewStream(request.Model),
		source:    source,
		blocks:    make(map[int]*blockState),
		toolNames: names,
	}, nil
}

func requestParams(request llm.Request) (anthropicsdk.MessageNewParams, error) {
	maxTokens, err := streamcore.ResolveMaxTokens(request)
	if err != nil {
		return anthropicsdk.MessageNewParams{}, fmt.Errorf("anthropic: %w", err)
	}

	messages, err := messageParams(request.Messages, request.Model, request.WebSearch != nil)
	if err != nil {
		return anthropicsdk.MessageNewParams{}, err
	}
	if len(messages) == 0 {
		return anthropicsdk.MessageNewParams{}, errors.New("anthropic: at least one message is required")
	}

	tools, err := toolParams(request.Tools)
	if err != nil {
		return anthropicsdk.MessageNewParams{}, err
	}
	if request.WebSearch != nil {
		hosted, err := webSearchToolParam(request.Model, *request.WebSearch)
		if err != nil {
			return anthropicsdk.MessageNewParams{}, err
		}
		tools = append(tools, hosted)
	}

	params := anthropicsdk.MessageNewParams{
		MaxTokens: maxTokens,
		Messages:  messages,
		Model:     anthropicsdk.Model(request.Model.ID),
		Tools:     tools,
	}
	if request.SystemPrompt != "" {
		params.System = []anthropicsdk.TextBlockParam{{Text: request.SystemPrompt}}
	}
	if request.Options.Temperature != nil {
		params.Temperature = anthropicsdk.Float(*request.Options.Temperature)
	}
	if err := applyThinking(&params, request.Model, request.Options.Thinking); err != nil {
		return anthropicsdk.MessageNewParams{}, err
	}

	return params, nil
}

func applyThinking(
	params *anthropicsdk.MessageNewParams,
	model llm.Model,
	level llm.ThinkingLevel,
) error {
	if level == llm.ThinkingLevelUnknown {
		return nil
	}
	effort, supported := model.ThinkingLevelMap.WireValue(level)
	if !supported {
		return fmt.Errorf(
			"anthropic: model %q does not support thinking level %q",
			model.ID,
			level,
		)
	}
	if level == llm.ThinkingLevelOff {
		disabled := anthropicsdk.NewThinkingConfigDisabledParam()
		params.Thinking.OfDisabled = &disabled
		return nil
	}
	// The Anthropic protocol has no minimal effort level. An unmapped
	// canonical minimal level collapses to low; an explicit model mapping
	// above remains authoritative.
	if effort == string(llm.ThinkingLevelMinimal) {
		effort = string(llm.ThinkingLevelLow)
	}
	params.Thinking = anthropicsdk.ThinkingConfigParamOfEnabled(1_024)
	if model.ThinkingFormat == llm.ThinkingFormatAdaptive {
		params.Thinking = anthropicsdk.ThinkingConfigParamUnion{
			OfAdaptive: &anthropicsdk.ThinkingConfigAdaptiveParam{},
		}
	}
	if model.SupportsReasoningEffort {
		params.OutputConfig.Effort = anthropicsdk.OutputConfigEffort(effort)
	}
	return nil
}

// messageParams converts the history. webSearch reports that the request
// declares the server tool, without which recorded search steps are dropped.
func messageParams(
	messages []llm.Message,
	target llm.Model,
	webSearch bool,
) ([]anthropicsdk.MessageParam, error) {
	result := make([]anthropicsdk.MessageParam, 0, len(messages))
	for messageIndex, message := range messages {
		var (
			role    llm.Role
			content []llm.ContentPart
			blocks  []anthropicsdk.ContentBlockParamUnion
			replay  bool
		)
		switch value := message.(type) {
		case llm.UserMessage:
			if err := value.Validate(); err != nil {
				return nil, fmt.Errorf("anthropic: message %d: %w", messageIndex, err)
			}
			role = value.Role
			content = value.Content
		case llm.AssistantMessage:
			if err := value.Validate(); err != nil {
				return nil, fmt.Errorf("anthropic: message %d: %w", messageIndex, err)
			}
			role = value.Role
			content = assistantContentForModel(value, target)
			replay = webSearch && streamcore.SameModel(value, target)
		case llm.ToolResultMessage:
			if err := value.Validate(); err != nil {
				return nil, fmt.Errorf("anthropic: message %d: %w", messageIndex, err)
			}
			role = value.Role
			block, err := toolResultBlockParam(value)
			if err != nil {
				return nil, fmt.Errorf("anthropic: message %d: %w", messageIndex, err)
			}
			blocks = []anthropicsdk.ContentBlockParamUnion{block}
		case nil:
			return nil, fmt.Errorf("anthropic: message %d is nil", messageIndex)
		default:
			return nil, fmt.Errorf(
				"anthropic: message %d has unsupported type %T",
				messageIndex,
				message,
			)
		}

		if blocks == nil {
			blocks = make([]anthropicsdk.ContentBlockParamUnion, 0, len(content))
		}
		for partIndex, part := range streamcore.DescribeImages(content) {
			if part.Type == llm.ContentTypeWebSearch && role == llm.RoleAssistant {
				searched, err := webSearchBlockParams(part, replay)
				if err != nil {
					return nil, fmt.Errorf("anthropic: message %d content %d: %w", messageIndex, partIndex, err)
				}
				blocks = append(blocks, searched...)
				continue
			}
			block, err := contentBlockParam(role, part)
			if err != nil {
				return nil, fmt.Errorf(
					"anthropic: message %d content %d: %w",
					messageIndex,
					partIndex,
					err,
				)
			}
			blocks = append(blocks, block)
		}

		if len(blocks) == 0 && role == llm.RoleAssistant {
			// Nothing to replay, such as a turn of only dropped search steps.
			continue
		}
		var converted anthropicsdk.MessageParam
		switch role {
		case llm.RoleUser, llm.RoleToolResult:
			converted = anthropicsdk.NewUserMessage(blocks...)
		case llm.RoleAssistant:
			converted = anthropicsdk.NewAssistantMessage(blocks...)
		default:
			return nil, fmt.Errorf("anthropic: message %d has unsupported role %q", messageIndex, role)
		}

		// Anthropic represents tool results as user content blocks and requires all
		// results for one assistant tool-use turn in the immediately following user
		// message. Provider-neutral history stores one ToolResultMessage per result,
		// so coalesce adjacent messages after role translation.
		if len(result) > 0 && result[len(result)-1].Role == converted.Role {
			result[len(result)-1].Content = append(result[len(result)-1].Content, blocks...)
			continue
		}
		result = append(result, converted)
	}
	return result, nil
}

func assistantContentForModel(
	message llm.AssistantMessage,
	target llm.Model,
) []llm.ContentPart {
	if streamcore.SameModel(message, target) {
		return message.Content
	}
	return streamcore.ProjectThinkingToText(message.Content)
}

func contentBlockParam(role llm.Role, part llm.ContentPart) (anthropicsdk.ContentBlockParamUnion, error) {
	switch part.Type {
	case llm.ContentTypeText:
		return anthropicsdk.NewTextBlock(part.Text), nil
	case llm.ContentTypeThinking:
		if role != llm.RoleAssistant {
			return anthropicsdk.ContentBlockParamUnion{}, errors.New("thinking content requires an assistant role")
		}
		if part.Redacted {
			return anthropicsdk.NewRedactedThinkingBlock(part.Text), nil
		}
		return anthropicsdk.NewThinkingBlock(part.Signature, part.Text), nil
	case llm.ContentTypeImage:
		if part.Image == nil {
			return anthropicsdk.ContentBlockParamUnion{}, errors.New("image payload is required")
		}
		return anthropicsdk.NewImageBlockBase64(
			part.Image.MIMEType,
			base64.StdEncoding.EncodeToString(part.Image.Data),
		), nil
	case llm.ContentTypeToolCall:
		if role != llm.RoleAssistant {
			return anthropicsdk.ContentBlockParamUnion{}, errors.New("tool call requires an assistant role")
		}
		if part.ToolCall == nil {
			return anthropicsdk.ContentBlockParamUnion{}, errors.New("tool call payload is required")
		}
		if !json.Valid(part.ToolCall.Arguments) {
			return anthropicsdk.ContentBlockParamUnion{}, errors.New("tool call arguments are not valid JSON")
		}
		return anthropicsdk.NewToolUseBlock(
			part.ToolCall.ID,
			part.ToolCall.Arguments,
			part.ToolCall.Name,
		), nil
	default:
		return anthropicsdk.ContentBlockParamUnion{}, fmt.Errorf("unsupported content type %q", part.Type)
	}
}

func toolResultBlockParam(result llm.ToolResultMessage) (anthropicsdk.ContentBlockParamUnion, error) {
	content := make([]anthropicsdk.ToolResultBlockParamContentUnion, 0, len(result.Content))
	for index, part := range streamcore.DescribeImages(llm.ToolResultModelContent(result.Content, result.Details, result.IsError)) {
		switch part.Type {
		case llm.ContentTypeText:
			content = append(content, anthropicsdk.ToolResultBlockParamContentUnion{OfText: &anthropicsdk.TextBlockParam{Text: part.Text}})
		case llm.ContentTypeImage:
			block, err := contentBlockParam(llm.RoleUser, part)
			if err != nil {
				return anthropicsdk.ContentBlockParamUnion{}, err
			}
			content = append(content, anthropicsdk.ToolResultBlockParamContentUnion{OfImage: block.OfImage})
		default:
			return anthropicsdk.ContentBlockParamUnion{}, fmt.Errorf("tool result content %d has unsupported type %q", index, part.Type)
		}
	}

	if len(content) == 0 {
		content = append(content, anthropicsdk.ToolResultBlockParamContentUnion{
			OfText: &anthropicsdk.TextBlockParam{},
		})
	}

	return anthropicsdk.ContentBlockParamUnion{
		OfToolResult: &anthropicsdk.ToolResultBlockParam{
			ToolUseID: result.ToolCallID,
			Content:   content,
			IsError:   anthropicsdk.Bool(result.IsError),
		},
	}, nil
}

func toolParams(tools []llm.ToolDefinition) ([]anthropicsdk.ToolUnionParam, error) {
	result := make([]anthropicsdk.ToolUnionParam, 0, len(tools))
	for _, tool := range tools {
		var schema anthropicsdk.ToolInputSchemaParam
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			return nil, fmt.Errorf("anthropic: tool %q input schema: %w", tool.Name, err)
		}

		converted := anthropicsdk.ToolUnionParamOfTool(schema, tool.Name)
		if tool.Description != "" {
			converted.OfTool.Description = anthropicsdk.String(tool.Description)
		}
		result = append(result, converted)
	}
	return result, nil
}

// contentTypeServerResult marks a server tool result block, which joins the
// web_search part of the server_tool_use block it answers.
const contentTypeServerResult llm.ContentType = "server_tool_result"

type blockState struct {
	type_ llm.ContentType
	// raw is a server tool block's start JSON.
	raw              string
	text             strings.Builder
	signature        strings.Builder
	redacted         bool
	toolCall         llm.ToolCall
	initialArguments json.RawMessage
}

func (s *blockState) PartialContent() (llm.ContentPart, bool) {
	switch s.type_ {
	case llm.ContentTypeText:
		return streamcore.PartialText(s.text.String(), ""), true
	case llm.ContentTypeThinking:
		return streamcore.PartialThinking(s.text.String(), s.signature.String(), s.redacted), true
	case llm.ContentTypeToolCall:
		return streamcore.PartialToolCall(s.toolCall, s.text.String(), s.initialArguments)
	default:
		return llm.ContentPart{}, false
	}
}

type stream struct {
	core      *streamcore.Stream
	source    *ssestream.Stream[anthropicsdk.MessageStreamEventUnion]
	blocks    map[int]*blockState
	stop      llm.StopReason
	toolNames map[string]string
	// searches holds completed server_tool_use steps by ID until their
	// result block arrives.
	searches map[string]*serverSearch
}

// serverSearch is a hosted search step and the content index of its
// server_tool_use block.
type serverSearch struct {
	index int
	call  llm.WebSearchCall
}

func (s *stream) Next() (llm.Event, error) {
	return s.core.Next(s)
}

func (s *stream) Advance() bool {
	return s.source.Next()
}

func (s *stream) Translate() ([]llm.Event, error) {
	return s.translate(s.source.Current())
}

func (s *stream) Finish() streamcore.Terminal {
	if err := s.source.Err(); err != nil {
		return streamcore.ReadFailure("anthropic", normalizeProviderError(err))
	}
	return streamcore.UnexpectedEOF("anthropic")
}

func (s *stream) Close() error {
	if err := s.core.Close(s.source.Close); err != nil {
		return fmt.Errorf("anthropic: %w", err)
	}
	return nil
}

func normalizeProviderError(err error) error {
	return streamcore.SDKError(err, func(apiErr *anthropicsdk.Error) (int, string, *http.Response) {
		return apiErr.StatusCode, string(apiErr.Type()), apiErr.Response
	})
}

func (s *stream) translate(event anthropicsdk.MessageStreamEventUnion) ([]llm.Event, error) {
	switch value := event.AsAny().(type) {
	case anthropicsdk.MessageStartEvent:
		s.core.Message.ResponseID = value.Message.ID
		if responseModel := string(value.Message.Model); responseModel != "" &&
			responseModel != s.core.Message.ModelID {
			s.core.Message.ResponseModelID = responseModel
		}
		s.mergeUsage(value.Message.Usage)
		return []llm.Event{{Type: llm.EventTypeStart}}, nil
	case anthropicsdk.ContentBlockStartEvent:
		return s.startBlock(int(value.Index), value.ContentBlock)
	case anthropicsdk.ContentBlockDeltaEvent:
		return s.deltaBlock(int(value.Index), value.Delta)
	case anthropicsdk.ContentBlockStopEvent:
		return s.stopBlock(int(value.Index))
	case anthropicsdk.MessageDeltaEvent:
		s.mergeDeltaUsage(value.Usage)
		s.stop = stopReason(value.Delta.StopReason)
		return []llm.Event{s.core.UsageEvent()}, nil
	case anthropicsdk.MessageStopEvent:
		if len(s.blocks) != 0 {
			return nil, errors.New("anthropic: message stopped with incomplete content blocks")
		}
		return []llm.Event{s.core.Done(s.stop)}, nil
	default:
		return nil, fmt.Errorf("anthropic: unsupported stream event %q", event.Type)
	}
}

func (s *stream) startBlock(
	index int,
	block anthropicsdk.ContentBlockStartEventContentBlockUnion,
) ([]llm.Event, error) {
	if s.core.Parts.Has(index) {
		return nil, fmt.Errorf("anthropic: content block %d started twice", index)
	}

	state := &blockState{}
	var events []llm.Event
	switch value := block.AsAny().(type) {
	case anthropicsdk.TextBlock:
		state.type_ = llm.ContentTypeText
		state.text.WriteString(value.Text)
		events = append(events, llm.Event{Type: llm.EventTypeTextStart, ContentIndex: index})
		if value.Text != "" {
			events = append(events, llm.Event{
				Type:         llm.EventTypeTextDelta,
				ContentIndex: index,
				Delta:        value.Text,
			})
		}
	case anthropicsdk.ThinkingBlock:
		state.type_ = llm.ContentTypeThinking
		state.text.WriteString(value.Thinking)
		state.signature.WriteString(value.Signature)
		events = append(events, llm.Event{Type: llm.EventTypeThinkingStart, ContentIndex: index})
		if value.Thinking != "" {
			events = append(events, llm.Event{
				Type:         llm.EventTypeThinkingDelta,
				ContentIndex: index,
				Delta:        value.Thinking,
			})
		}
	case anthropicsdk.RedactedThinkingBlock:
		state.type_ = llm.ContentTypeThinking
		state.redacted = true
		state.text.WriteString(value.Data)
		events = append(events, llm.Event{Type: llm.EventTypeThinkingStart, ContentIndex: index})
	case anthropicsdk.ServerToolUseBlock:
		// The provider runs the tool; the step is reported with its result.
		state.type_ = llm.ContentTypeWebSearch
		state.raw = block.RawJSON()
	case anthropicsdk.WebSearchToolResultBlock, anthropicsdk.WebFetchToolResultBlock:
		state.type_ = contentTypeServerResult
		state.raw = block.RawJSON()
	case anthropicsdk.ToolUseBlock:
		state.type_ = llm.ContentTypeToolCall
		state.toolCall.ID = value.ID
		state.toolCall.Name = value.Name
		if original, ok := s.toolNames[value.Name]; ok {
			state.toolCall.Name = original
		}
		state.initialArguments = append(json.RawMessage(nil), value.Input...)
		events = append(events, llm.Event{
			Type:         llm.EventTypeToolCallStart,
			ContentIndex: index,
			ToolCallDelta: &llm.ToolCallDelta{
				ID:   value.ID,
				Name: state.toolCall.Name,
			},
		})
	default:
		return nil, fmt.Errorf("anthropic: unsupported content block %q", block.Type)
	}

	s.blocks[index] = state
	s.core.Parts.Partial(index, state)
	return events, nil
}

func (s *stream) deltaBlock(
	index int,
	delta anthropicsdk.RawContentBlockDeltaUnion,
) ([]llm.Event, error) {
	state, exists := s.blocks[index]
	if !exists {
		return nil, fmt.Errorf("anthropic: delta for unknown content block %d", index)
	}

	switch value := delta.AsAny().(type) {
	case anthropicsdk.TextDelta:
		if state.type_ != llm.ContentTypeText {
			return nil, fmt.Errorf("anthropic: text delta for non-text content block %d", index)
		}
		state.text.WriteString(value.Text)
		return []llm.Event{{
			Type:         llm.EventTypeTextDelta,
			ContentIndex: index,
			Delta:        value.Text,
		}}, nil
	case anthropicsdk.ThinkingDelta:
		if state.type_ != llm.ContentTypeThinking || state.redacted {
			return nil, fmt.Errorf("anthropic: thinking delta for incompatible content block %d", index)
		}
		state.text.WriteString(value.Thinking)
		return []llm.Event{{
			Type:         llm.EventTypeThinkingDelta,
			ContentIndex: index,
			Delta:        value.Thinking,
		}}, nil
	case anthropicsdk.SignatureDelta:
		if state.type_ != llm.ContentTypeThinking || state.redacted {
			return nil, fmt.Errorf("anthropic: signature delta for incompatible content block %d", index)
		}
		state.signature.WriteString(value.Signature)
		return nil, nil
	case anthropicsdk.InputJSONDelta:
		if state.type_ == llm.ContentTypeWebSearch {
			state.text.WriteString(value.PartialJSON)
			return nil, nil
		}
		if state.type_ != llm.ContentTypeToolCall {
			return nil, fmt.Errorf("anthropic: tool input delta for non-tool content block %d", index)
		}
		state.text.WriteString(value.PartialJSON)
		return []llm.Event{{
			Type:         llm.EventTypeToolCallDelta,
			ContentIndex: index,
			ToolCallDelta: &llm.ToolCallDelta{
				ArgumentsDelta: value.PartialJSON,
			},
		}}, nil
	case anthropicsdk.CitationsDelta:
		// Citations point into server tool results; the answer text stands
		// without them and replays without them.
		if state.type_ != llm.ContentTypeText {
			return nil, fmt.Errorf("anthropic: citations delta for non-text content block %d", index)
		}
		return nil, nil
	default:
		return nil, fmt.Errorf("anthropic: unsupported content delta %q", delta.Type)
	}
}

func (s *stream) stopBlock(index int) ([]llm.Event, error) {
	state, exists := s.blocks[index]
	if !exists {
		return nil, fmt.Errorf("anthropic: stop for unknown content block %d", index)
	}
	delete(s.blocks, index)

	var (
		content llm.ContentPart
		event   llm.Event
	)
	switch state.type_ {
	case llm.ContentTypeText:
		content = llm.NewTextContent(state.text.String()).Part()
		event = llm.Event{Type: llm.EventTypeTextEnd, ContentIndex: index}
	case llm.ContentTypeThinking:
		thinking := llm.NewThinkingContent(state.text.String(), state.signature.String())
		thinking.Redacted = state.redacted
		content = thinking.Part()
		event = llm.Event{Type: llm.EventTypeThinkingEnd, ContentIndex: index}
	case llm.ContentTypeToolCall:
		call, err := streamcore.FinishToolCall(state.toolCall, state.text.String(), state.initialArguments)
		if err != nil {
			return nil, fmt.Errorf("anthropic: %w", err)
		}
		content = llm.ContentPart{Type: llm.ContentTypeToolCall, ToolCall: &call}
		event = llm.Event{
			Type:         llm.EventTypeToolCallEnd,
			ContentIndex: index,
			ToolCall:     &call,
		}
	case llm.ContentTypeWebSearch:
		call, err := serverToolUse(state.raw, state.text.String())
		if err != nil {
			return nil, err
		}
		if s.searches == nil {
			s.searches = make(map[string]*serverSearch)
		}
		s.searches[call.ID] = &serverSearch{index: index, call: call}
		// A paused turn can end before the result; the step replays as is.
		s.core.Parts.Complete(index, llm.NewWebSearchPart(call))
		return nil, nil
	case contentTypeServerResult:
		var answered struct {
			ToolUseID string `json:"tool_use_id"`
		}
		if err := json.Unmarshal([]byte(state.raw), &answered); err != nil {
			return nil, fmt.Errorf("anthropic: decode server tool result: %w", err)
		}
		search, ok := s.searches[answered.ToolUseID]
		if !ok {
			return nil, fmt.Errorf("anthropic: server tool result for unknown call %q", answered.ToolUseID)
		}
		delete(s.searches, answered.ToolUseID)
		if err := addServerToolResult(&search.call, state.raw); err != nil {
			return nil, err
		}
		content := llm.NewWebSearchPart(search.call)
		s.core.Parts.Complete(search.index, content)
		return []llm.Event{{Type: llm.EventTypeWebSearch, ContentIndex: search.index, Content: &content}}, nil
	default:
		return nil, fmt.Errorf("anthropic: content block %d has unknown type %q", index, state.type_)
	}
	s.core.Parts.Complete(index, content)
	event.Content = &content
	return []llm.Event{event}, nil
}

func (s *stream) mergeUsage(usage anthropicsdk.Usage) {
	s.core.Usage = streamcore.RecomputeTotal(s.core.Pricing, llm.Usage{
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		ReasoningTokens:  usage.OutputTokensDetails.ThinkingTokens,
		CacheReadTokens:  usage.CacheReadInputTokens,
		CacheWriteTokens: usage.CacheCreationInputTokens,
	})
}

func (s *stream) mergeDeltaUsage(usage anthropicsdk.MessageDeltaUsage) {
	if usage.JSON.InputTokens.Valid() {
		s.core.Usage.InputTokens = usage.InputTokens
	}
	if usage.JSON.OutputTokens.Valid() {
		s.core.Usage.OutputTokens = usage.OutputTokens
	}
	if usage.JSON.OutputTokensDetails.Valid() {
		s.core.Usage.ReasoningTokens = usage.OutputTokensDetails.ThinkingTokens
	}
	if usage.JSON.CacheReadInputTokens.Valid() {
		s.core.Usage.CacheReadTokens = usage.CacheReadInputTokens
	}
	if usage.JSON.CacheCreationInputTokens.Valid() {
		s.core.Usage.CacheWriteTokens = usage.CacheCreationInputTokens
	}
	s.core.Usage = streamcore.RecomputeTotal(s.core.Pricing, s.core.Usage)
}

func stopReason(reason anthropicsdk.StopReason) llm.StopReason {
	switch reason {
	case anthropicsdk.StopReasonEndTurn, anthropicsdk.StopReasonStopSequence:
		return llm.StopReasonStop
	case anthropicsdk.StopReasonMaxTokens:
		return llm.StopReasonLength
	case anthropicsdk.StopReasonToolUse:
		return llm.StopReasonToolUse
	case anthropicsdk.StopReasonPauseTurn:
		return llm.StopReasonPause
	case anthropicsdk.StopReasonRefusal:
		return llm.StopReasonRefusal
	default:
		return llm.StopReasonUnknown
	}
}
