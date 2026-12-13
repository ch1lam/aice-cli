package interaction

import (
	"context"
	"errors"
	"time"

	"github.com/ch1lam/aice-cli/internal/llm"
)

// RunInput contains one initial prompt for an interactive Agent run.
type RunInput struct {
	Prompt string
	Images []llm.ImageContent
	// Files are explicit references parsed by the frontend before expanding literal pastes.
	Files []string
	// Skills are explicit catalog names selected by the frontend.
	Skills []string
	// Notification starts a run without user input: its prompt is the AICE
	// notification of background tasks that finished. Prompt, Images, Files
	// and Skills must be empty. The run does nothing when no task waits to be
	// reported, as when a run already took it.
	Notification bool
}

// ActiveRun is one prepared Agent run. Its implementation owns accepted input
// and decides when steering and follow-ups enter the Agent Loop.
type ActiveRun interface {
	Run(ctx context.Context) error
	Deliver(ctx context.Context, delivery Delivery) error
}

// Runner prepares one prompt and its ordered frontend-event bridge.
type Runner interface {
	NewRun(ctx context.Context, input RunInput, sink EventSink) (ActiveRun, error)
}

// SideThreadStatus is the lifecycle state of one ephemeral /btw thread.
type SideThreadStatus uint8

const (
	// SideThreadUnknown is the unset state and is never returned by a live
	// registry.
	SideThreadUnknown SideThreadStatus = iota
	// SideThreadRunning means an answer is in flight.
	SideThreadRunning
	// SideThreadWritable means a follow-up question may still be asked.
	SideThreadWritable
	// SideThreadReadOnly means the follow-up window closed but the thread
	// remains viewable until it expires.
	SideThreadReadOnly
)

// SideThread is a defensive metadata snapshot of one ephemeral side thread.
// Values are copied at snapshot time; the registry owns the live state.
type SideThread struct {
	ID    uint64
	Title string
	// Status is computed against the registry clock at snapshot time.
	Status SideThreadStatus
	// LastActiveAt is when the thread's most recent answer terminated, or
	// when the thread was created before its first answer.
	LastActiveAt time.Time
}

// Side-thread lifecycle failures. These are expected conditions, so
// callers must match them with errors.Is rather than string comparison.
var (
	// ErrSideThreadNotFound indicates the id does not exist: never created,
	// already closed, or expired.
	ErrSideThreadNotFound = errors.New("side thread not found")
	// ErrSideThreadBusy indicates the thread's previous answer is still
	// running.
	ErrSideThreadBusy = errors.New("side thread is already answering")
	// ErrSideThreadReadOnly indicates the thread's follow-up window closed.
	ErrSideThreadReadOnly = errors.New("side thread is read-only")
	// ErrSideThreadLimit indicates the maximum number of live threads.
	ErrSideThreadLimit = errors.New("side thread limit reached")
	// ErrSideThreadConcurrencyLimit indicates the maximum number of
	// simultaneously answering threads is already active.
	ErrSideThreadConcurrencyLimit = errors.New("too many side answers running")
	// ErrSideThreadRunning indicates the thread cannot be closed while an
	// answer is in flight.
	ErrSideThreadRunning = errors.New("side thread is still answering")
)

// SideThreadManager owns the in-memory registry of ephemeral /btw threads.
// The registry is the single authority for thread lifetimes, idle windows,
// expiry, and limits; frontends only render its snapshots and ask it to
// create, open, or close threads.
type SideThreadManager interface {
	// SideThreads lists every live thread, most recently active first.
	// Expired threads are permanently deleted as part of the listing. The
	// returned slice and entries are defensive copies.
	SideThreads() []SideThread
	// CreateSideThread creates a new thread from its first question: it
	// freezes the accepted parent context at this moment and returns a
	// Runner prepared for the first interaction. The runner gates its
	// actual start against run-start limits through the registry.
	CreateSideThread(prompt string) (SideThread, Runner, error)
	// OpenSideThread looks up a live thread and returns its metadata plus
	// the Runner used for follow-up interactions. Run-start validation
	// (read-only, expiry, concurrency) still happens when the runner
	// actually starts, so a frontend cannot bypass it by holding a runner.
	OpenSideThread(id uint64) (SideThread, Runner, error)
	// CloseSideThread permanently deletes a thread. A thread with an answer
	// in flight is refused with ErrSideThreadRunning.
	CloseSideThread(id uint64) error
}

// DisplayModel identifies the model shown by an interactive frontend.
type DisplayModel struct {
	ID       string
	Provider string
}

// DisplayThinking is the reasoning level shown by an interactive frontend.
// The empty value represents the provider default.
type DisplayThinking string

const (
	DisplayThinkingDefault DisplayThinking = ""
	DisplayThinkingOff     DisplayThinking = "off"
	DisplayThinkingMinimal DisplayThinking = "minimal"
	DisplayThinkingLow     DisplayThinking = "low"
	DisplayThinkingMedium  DisplayThinking = "medium"
	DisplayThinkingHigh    DisplayThinking = "high"
	DisplayThinkingXHigh   DisplayThinking = "xhigh"
	DisplayThinkingMax     DisplayThinking = "max"
)

// DisplayUsage is one flattened usage snapshot for an interactive frontend.
type DisplayUsage struct {
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	TotalCost        float64
}

// CacheHitRate returns cache reads as a fraction of all prompt tokens. It is
// unknown until a cache read or write is reported: zero cannot distinguish a
// miss from a provider that reports no cache telemetry.
func (u DisplayUsage) CacheHitRate() (float64, bool) {
	if u.CacheReadTokens <= 0 && u.CacheWriteTokens <= 0 {
		return 0, false
	}
	prompt := u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	return float64(u.CacheReadTokens) / float64(prompt), true
}

// DisplayThroughput accumulates measured generation in this process. Duration
// runs from each model call's first streamed content to its last stream event;
// calls without a measurable span or reported output are excluded.
type DisplayThroughput struct {
	OutputTokens int64
	Duration     time.Duration
}

// TokensPerSecond returns the output rate over measured generation time.
func (t DisplayThroughput) TokensPerSecond() (float64, bool) {
	if t.OutputTokens <= 0 || t.Duration <= 0 {
		return 0, false
	}
	return float64(t.OutputTokens) / t.Duration.Seconds(), true
}

// DisplayContext describes current context occupancy, separately from billed usage.
// Window == 0 means the effective capacity is unknown; Known describes Tokens.
type DisplayContext struct {
	Tokens    int64
	Window    int64
	Known     bool
	Estimated bool
}

// RuntimeState contains request settings and Session snapshots refreshed after
// an application command or Agent run.
type RuntimeState struct {
	SessionID        string
	Model            DisplayModel
	Thinking         DisplayThinking
	APIKeyConfigured bool
	// PermissionMode is "default" or "auto".
	PermissionMode string
	Usage          DisplayUsage
	// Throughput is measured, not recorded: it starts empty after /new or
	// resume and covers only main-run model calls made since then.
	Throughput DisplayThroughput
	Context    DisplayContext
	// BackgroundTasks counts background tasks still running at the snapshot.
	BackgroundTasks int
	// SessionChanged reports that the active Session branch changed, so a
	// frontend must discard its visible branch transcript.
	SessionChanged bool
	// Transcript replaces the visible branch when non-nil. Ownership transfers
	// to the frontend; it is not repeated on ordinary run updates.
	Transcript *Transcript
}

// TaskKind names what a background task runs.
type TaskKind uint8

const (
	// TaskShell is a background shell command.
	TaskShell TaskKind = iota + 1
	// TaskSubagent is a background subagent, which Agents also follows.
	TaskSubagent
)

// TaskInfo is one running background task as a frontend shows it.
type TaskInfo struct {
	ID          string
	Kind        TaskKind
	Command     string
	Description string
	Started     time.Time
}

// BackgroundTasks lets a frontend follow background tasks between runs.
type BackgroundTasks interface {
	// Tasks lists the running tasks in start order.
	Tasks() []TaskInfo
	// StopTask asks a task to end on the person's behalf without waiting; its
	// completion reaches the agent as usual, with the reason.
	StopTask(id string) error
	// TaskOutput returns the end of a task's output, marked when earlier
	// output was left out.
	TaskOutput(id string) (string, error)
	// AwaitCompletion returns once a finished task waits to be reported, at
	// once if one already does, or with ctx's error when ctx ends. A frontend
	// that is idle then starts a Notification run.
	AwaitCompletion(ctx context.Context) error
}

// RuntimeStateProvider reports settings changed by an application command.
type RuntimeStateProvider interface {
	RuntimeState() RuntimeState
}

// EventKind identifies one translated Agent lifecycle event.
type EventKind uint8

const (
	EventUnknown EventKind = iota
	EventAssistantStart
	EventAssistantDelta
	EventAssistantEnd
	EventToolStart
	EventToolEnd
	EventSteer
	EventFollowUp
	// EventNotification is an AICE notification entering the run; Input.Text
	// is its summary.
	EventNotification
	EventRetryStart
	EventRetryEnd
	EventAgentEnd
	// EventProviderTool is a step the model provider ran inside its
	// response, such as hosted web search. It is already finished and
	// passed no Guard; Tool is its complete display.
	EventProviderTool
)

// DeltaKind identifies one streamed assistant content update.
type DeltaKind uint8

const (
	DeltaUnknown DeltaKind = iota
	DeltaText
	DeltaThinking
	DeltaToolCall
)

// Delta is one streamed assistant content update. ToolIndex is local to one
// assistant message; Arguments contains raw incremental JSON for display only.
// ToolEnd replaces the preview with the complete Tool fields, not execution.
type Delta struct {
	Kind      DeltaKind
	Delta     string
	ToolIndex int
	Tool      ToolDisplay
	Arguments string
	ToolEnd   bool
}

// AssistantDisplay is the complete assistant output of one model turn.
// StopReason and Usage are set on EventAssistantEnd.
type AssistantDisplay struct {
	Text       string
	Thinking   string
	Concludes  bool
	StopReason llm.StopReason
	Usage      llm.Usage
}

// ToolDisplay is one tool execution shown by a frontend. Detail is the raw
// tool input already extracted for display by the application bridge. Content
// is write input; HasContent distinguishes an empty file from absent input.
// Arguments are the complete call arguments, set on tool start. For a tool
// call, Kind and Locations come from the Guard's normalized actions: on start
// from the call, on end from the actions recorded with the result. A
// provider-run step (EventProviderTool) passed no Guard; it has Kind fetch and
// no Locations.
type ToolDisplay struct {
	Output     ToolOutputDisplay
	Diff       DiffDisplay
	Truncation TruncationDisplay
	// Evidence is nil when no sources were recorded; a pointer keeps the
	// display value comparable for frontend cache keys.
	Evidence *EvidenceDisplay
	// Review is set when auto mode decided the call.
	Review *ReviewDisplay
	ID     string
	Name   string
	Detail string
	// Description is a bash call's stated reason for its command, Detail,
	// as agent text with the command visible beside it; a provider-run step
	// carries a fixed label instead.
	Description string
	Failed      bool
	Content     string
	HasContent  bool
	Arguments   []byte
	Kind        ToolKind
	Locations   []ToolLocation
}

// ReviewDisplay is an automatic permission decision on a tool call.
type ReviewDisplay struct {
	Blocked bool
	Reason  string
}

// ToolOutputDisplay is a bounded, immutable projection of a tool result.
// Available distinguishes an empty result from a result that was not supplied.
// Truncated describes this display projection, not the source tool's limits.
type ToolOutputDisplay struct {
	Text      string
	Available bool
	Truncated bool
}

// DiffDisplay contains only a tool-produced completed mutation view.
// Its zero value leaves legacy results unchanged.
type DiffDisplay struct {
	Text       string
	Truncated  bool
	Added      int
	Removed    int
	StatsKnown bool
}

// SourceDisplay is one external source recorded by a web tool. Kinds lists the
// evidence kinds obtained from it (excerpt, document, summary, snippet).
type SourceDisplay struct {
	Title string
	URL   string
	Kinds []string
}

// EvidenceDisplay is the value-only projection of a tool result's recorded
// sources. Its zero value means no evidence was recorded, including legacy
// results. Text is untrusted external content; frontends must escape it.
type EvidenceDisplay struct {
	Sources  []SourceDisplay
	Warnings []string
}

// TruncationDisplay carries source counts independently of model-facing text.
// Reason is a display label selected by the application, empty when unreported.
type TruncationDisplay struct {
	// Hint supplies tool-specific continuation guidance when source offsets do not apply.
	Hint            string
	Reason          string
	OutputLines     int
	OutputBytes     int
	NextOffset      int
	TotalLines      int
	TotalLinesKnown bool
	RequiresBash    bool
}

// RetryDisplay is one model-call retry status.
type RetryDisplay struct {
	Attempt    int
	MaxRetries int
	Delay      time.Duration
	Succeeded  bool
}

// InputDisplay identifies one queued user input accepted by the Agent Loop.
type InputDisplay struct {
	ID   string
	Text string
}

// Event is one Agent lifecycle event translated for interactive frontends.
// Fields are populated according to Kind.
type Event struct {
	Kind    EventKind
	Context *DisplayContext
	// Usage and Throughput, when set, are the Session's totals after an
	// event that may change them, so a long run shows them as they grow.
	Usage      *DisplayUsage
	Throughput *DisplayThroughput
	Delta      Delta
	Assistant  AssistantDisplay
	Tool       ToolDisplay
	Input      InputDisplay
	Retry      RetryDisplay
	Err        error
	// LimitReached is set on EventAgentEnd when the run stopped at a run
	// limit (turns, token or time budget, no progress, Guard denials).
	LimitReached bool
}

// EventSink receives translated lifecycle events in order. Returning an error
// stops the Agent run immediately.
type EventSink func(ctx context.Context, event Event) error

// Command describes one application command exposed by an interactive
// frontend.
type Command struct {
	// SkillName inserts an attached skill reference instead of running a command.
	SkillName string
	// Interactive requests transient prompts during command execution.
	Interactive  bool
	Name         string
	Description  string
	ArgumentHint string
	SecretPrompt string
	Menu         *CommandMenu
	// Panel, when set, is the view a frontend opens for the bare command
	// instead of running it. Panel commands stay out of prompt history.
	Panel *Panel
}

// PanelView names one application view a frontend can open.
type PanelView string

const (
	PanelSettings PanelView = "settings"
	PanelUsage    PanelView = "usage"
	PanelResume   PanelView = "resume"
)

// Panel targets one view. Tab selects a multi-tab view's first tab; Focus
// selects one setting field, or the first field of a group such as "mcp";
// FocusAction opens that field's action.
type Panel struct {
	View        PanelView
	Tab         int
	Focus       string
	FocusAction bool
}

// CommandMenu describes one interactive choice level.
type CommandMenu struct {
	Title   string
	Options []CommandOption
}

// CommandOption is one selectable value. A nested menu creates another choice
// level; a leaf supplies the final arguments to the command runner.
type CommandOption struct {
	Label       string
	Description string
	Arguments   string
	Current     bool
	// UseSavedCredential executes the selected command without prompting for a
	// replacement secret. It is intended for menu actions that switch to an
	// already configured provider.
	UseSavedCredential bool
	// LoginMethod starts account authorization instead of secret entry.
	LoginMethod string
	Menu        *CommandMenu
}

// CommandRequest is one interactive command invocation, including menu selections.
type CommandRequest struct {
	Name               string
	Arguments          string
	Secret             string
	UseSavedCredential bool
	LoginMethod        string
	Auth               *AuthInteraction
	// CustomEndpoint and CustomModel are collected by the Custom login form,
	// never parsed from command arguments or the API key. Empty keeps the
	// current effective value.
	CustomEndpoint string
	CustomModel    string
}

// AuthPrompt is transient account-login UI, never conversation history.
type AuthPrompt struct {
	// Menu and InputLabel also serve interactive browser command prompts.
	Menu         *CommandMenu
	InputLabel   string
	Title        string
	URL          string
	Code         string
	Instructions string
	AllowInput   bool
	// PublicInput opts non-secret setup fields into visible editing. The
	// default remains hidden for credentials and authorization callbacks.
	PublicInput bool
}

// AuthInteraction connects one cancellable command to its frontend. Notify
// must honor ctx; Input carries manual callback input, never model prompts.
type AuthInteraction struct {
	Notify func(context.Context, AuthPrompt) error
	Input  <-chan string
}

// CommandRunner executes application-owned interactive commands.
type CommandRunner interface {
	SlashCommands() []Command
	RunSlashCommand(ctx context.Context, request CommandRequest) (string, error)
}

// GuardOption is one selectable choice in a guard confirmation prompt.
type GuardOption struct {
	ID     string // stable identifier assigned by the requester
	Label  string // self-contained, user-facing scope description
	Detail string // optional secondary line, may be empty
	Deny   bool   // true when choosing this option denies the action
}

// GuardReply is the user's answer to one GuardRequest.
type GuardReply struct {
	OptionID string
	Feedback string // optional note to the model; meaningful only for deny options
}

// GuardRequest is one interactive guard confirmation sent from the agent loop
// to the frontend. The frontend must send one GuardReply on Reply.
type GuardRequest struct {
	ID string
	// Title optionally replaces the prompt title derived from the fields below.
	Title string
	// Agent names the subagent that asks, such as "bg-000002 · find callers";
	// empty for the main agent. A background subagent may ask while no run
	// is active.
	Agent    string
	ToolName string
	Reason   string
	RuleID   string
	Command  string
	// Description is the agent's own one-line reason for Command. It is
	// untrusted: a frontend shows it beside the full command, never instead.
	Description string
	Path        string
	Highlight   string
	Options     []GuardOption
	Done        <-chan struct{} // closed when the request is answered or cancelled
	Reply       chan GuardReply
}

// GuardRequester exposes the channel of pending guard confirmations for the
// interactive TUI to consume.
type GuardRequester interface {
	GuardRequests() <-chan GuardRequest
}

// FileCompletion is an editable path suggestion; it carries no file contents.
type FileCompletion struct {
	Path      string
	Directory bool
}

// FileCompleter supplies bounded, permission-aware name search to the frontend.
type FileCompleter interface {
	CompleteFiles(context.Context, string) ([]FileCompletion, error)
}
