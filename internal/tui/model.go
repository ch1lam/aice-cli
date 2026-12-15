package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ch1lam/aice-cli/internal/interaction"
)

const (
	minimumWidth       = 24
	minimumViewport    = 1
	maximumEventBatch  = 64
	inputMaximumHeight = 6
	// inputMaximumContentHeight caps composer content in visual rows.
	// MaxHeight only limits the visible viewport (6 rows with scrolling);
	// MaxContentHeight is the content gate that silently truncates pastes.
	// It must stay huge (not 0): 0 falls back to the legacy MaxHeight
	// logical-line guard and blocks Enter after 6 lines. 10000 matches the
	// upstream textarea maxLines order so normal pastes are effectively
	// unlimited while pathological input stays bounded.
	inputMaximumContentHeight = 10000
	maximumCommandRows        = 6
	maximumPromptHistory      = 100
	defaultPlaceholder        = "Ask about this workspace..."
)

type entryKind uint8

const (
	entryUser entryKind = iota + 1
	entryAssistant
	entryTool
	entryError
	entryNotice
	entryCommand
)

// toolState is a tool card's lifecycle. Streamed write arguments prepare a
// card that is not executed; only the Agent's tool start makes it running, and
// only its end, or finishRun for a lost end, settles it.
type toolState uint8

const (
	toolRunning toolState = iota
	toolPreparing
	toolSucceeded
	toolFailed
)

func (s toolState) done() bool { return s == toolSucceeded || s == toolFailed }

func toolResult(failed bool) toolState {
	if failed {
		return toolFailed
	}
	return toolSucceeded
}

type transcriptEntry struct {
	sourceID            string
	kind                entryKind
	text                string
	thinking            string
	presentation        *assistantPresentation
	complete            bool
	processID           int
	conclusion          bool
	toolPreviewRevision uint64
	writePreview        *writePreview
	toolIndex           int
	toolAssistant       int
	toolExpanded        bool
	toolOutput          interaction.ToolOutputDisplay
	toolID              string
	toolName            string
	toolDetail          string
	toolDescription     string // bash: the agent's stated reason, shown folded; provider steps: a fixed label
	toolState           toolState
	toolTruncation      interaction.TruncationDisplay
	toolDiff            interaction.DiffDisplay
	// toolEvidence is an immutable projection assigned once on completion; the
	// pointer keeps transcriptEntry comparable for viewport cache versions.
	toolEvidence *interaction.EvidenceDisplay
	// toolReview is auto mode's decision, when it made one.
	toolReview *interaction.ReviewDisplay
	// toolAgent is the state of the subagent an agent call started.
	toolAgent agentStatus
}

type processGroup struct {
	id        int
	collapsed bool
	manual    bool
	startedAt time.Time
	elapsed   time.Duration
}

type transcriptViewPart struct {
	content string
	tool    bool
}

type model struct {
	settings                 *settingsPanel
	settingsTab              int
	settingsGeneration       uint64
	runSettingsAction        func(*settingsAction, uint64) tea.Cmd
	settingsPositions        map[int]int
	readUsage                func(uint64) (tea.Cmd, context.CancelFunc)
	readSettings             func(uint64) (tea.Cmd, context.CancelFunc)
	writeSettings            func(uint64, interaction.SettingsRequest) tea.Cmd
	reading                  *sessionReading
	readSession              func(uint64, string, string) (tea.Cmd, context.CancelFunc)
	renameSession            func(uint64, string, string) (tea.Cmd, context.CancelFunc)
	sessionID                string
	sessionPicker            *sessionPicker
	sessionQueryGeneration   uint64
	sessionPreviewGeneration uint64
	searchSessions           func(uint64, string) (tea.Cmd, context.CancelFunc)
	previewSession           func(uint64, string, string) (tea.Cmd, context.CancelFunc)
	completeFiles            func(uint64, string) (tea.Cmd, context.CancelFunc)
	fileCompletion           fileCompletionState
	requests                 chan<- runRequest
	controllerDone           <-chan struct{}
	sideRequests             chan<- runRequest
	sideControllerDone       <-chan struct{}
	updates                  <-chan runUpdate
	prepareDelivery          func(interaction.ActiveRun, interaction.Delivery, composerDraft) (tea.Cmd, context.CancelFunc)
	deliveryPending          bool
	cancelDelivery           context.CancelFunc
	side                     sidePanelState
	guardRequests            <-chan interaction.GuardRequest
	guard                    guardPanel
	questionRequests         <-chan interaction.QuestionPrompt
	question                 *questionPanel

	viewport  transcriptViewport
	selection transcriptSelection
	// viewportStale marks transcript items deferred while a drag owns the
	// screen. Streaming batches skip layout until the gesture settles, then
	// release and clear paths pay one catch-up refresh instead of one per
	// batch. It is only ever true while entries changed mid-gesture.
	viewportStale  bool
	folds          map[foldTarget]bool
	pointer        transcriptPointer
	composerActive bool
	input          composerInput
	spinner        spinner.Model
	help           help.Model
	keys           keyMap
	currentModel   interaction.DisplayModel
	thinking       interaction.DisplayThinking
	// permissionMode is "default" (shown as manual) or "auto";
	// setPermissionMode switches it.
	permissionMode    string
	setPermissionMode func(string) tea.Cmd
	// tasks are the running background tasks; pollTasks fetches them after a
	// delay, and taskPollPending marks the one scheduled poll. stopTask and
	// readTaskOutput serve the panel's shell tasks.
	tasks           []interaction.TaskInfo
	pollTasks       func(time.Duration) tea.Cmd
	taskPollPending bool
	stopTask        func(id string) tea.Cmd
	readTaskOutput  func(id string, delay time.Duration) tea.Cmd
	// awaitTasks waits for a finished task to report while the view is idle;
	// taskWaitPending marks the one wait in flight.
	awaitTasks      func() tea.Cmd
	taskWaitPending bool
	// agentUpdates delivers subagent runs, which agents shows in start order.
	agentUpdates <-chan interaction.AgentUpdate
	agents       []*agentView
	// panelFocus moves the keyboard from the composer to the subagent panel
	// below it, where panelSelected names the selected child. stopAgent stops
	// a background child; the first x only arms stopArmed with its ID.
	panelFocus            bool
	panelSelected         string
	panelStopArmed        string
	stopAgent             func(id string) tea.Cmd
	apiKeyConfigured      bool
	sessionUsage          interaction.DisplayUsage
	throughput            interaction.DisplayThroughput
	contextShowFraction   bool
	contextPressed        bool
	workspacePress        *tea.Mouse
	openDirectory         func(string) tea.Cmd
	contextHoverConfirmed bool
	contextUsage          interaction.DisplayContext
	usageAnimation        usageAnimation
	welcomeAnimation      welcomeAnimation
	welcomeTip            welcomeTip
	updateCheck           tea.Cmd
	welcomeUpdate         welcomeUpdateStatus
	workingDirectory      string
	version               string
	entries               []transcriptEntry
	processGroups         []processGroup
	commands              []interaction.Command
	flow                  *commandFlow
	commandDraft          *composerDraft
	pendingDeliveries     []pendingDelivery

	promptHistory []string
	historyIndex  int
	historyDraft  string
	// pastes owns text and image payloads behind inline placeholder tokens.
	pastes           []pasteAttachment
	clipboard        tea.Cmd
	clipboardRead    clipboardRead
	clearQuitPending bool
	// inputNotice is idle feedback shown above the composer; status labels
	// only an active run's activity row.
	inputNotice string
	run         runState

	inputGeneration  uint64
	chrome           chromeMeasurements
	capture          pointerCapture
	width            int
	height           int
	assistantEntry   int
	activeProcessID  int
	nextProcessID    int
	commandSelection int
	commandDismissed bool
	controllerClosed bool
	status           string
	copyNotice       bool
	copyGeneration   uint64
	nextDeliveryID   uint64
	steerRailFrame   uint8
	thinkingShimmer  uint64
}

func newModel(
	requests chan<- runRequest,
	controllerDone <-chan struct{},
	externalCommands ...interaction.Command,
) model {
	input := textarea.New()
	// Selection edits bypass the composer's atomic attachment boundaries.
	// Keep these opt-in until selections can preserve those spans; Ctrl+G
	// remains AICE's external-editor shortcut.
	for _, binding := range []*key.Binding{
		&input.KeyMap.SelectCharacterForward, &input.KeyMap.SelectCharacterBackward,
		&input.KeyMap.SelectWordForward, &input.KeyMap.SelectWordBackward,
		&input.KeyMap.SelectLineUp, &input.KeyMap.SelectLineDown,
		&input.KeyMap.SelectAll, &input.KeyMap.CopySelection,
	} {
		binding.SetEnabled(false)
	}
	input.Prompt = ""
	input.Placeholder = defaultPlaceholder
	input.ShowLineNumbers = false
	input.DynamicHeight = true
	input.MinHeight = 1
	input.MaxHeight = inputMaximumHeight
	input.MaxContentHeight = inputMaximumContentHeight
	input.SetHeight(1)
	input.SetWidth(80)
	inputStyles := textarea.DefaultDarkStyles()
	inputStyles.Focused.Base = bodyStyle
	inputStyles.Focused.Text = bodyStyle
	inputStyles.Focused.CursorLine = bodyStyle
	inputStyles.Focused.CursorLineNumber = mutedStyle
	inputStyles.Focused.EndOfBuffer = mutedStyle
	inputStyles.Focused.LineNumber = mutedStyle
	inputStyles.Focused.Placeholder = mutedStyle
	inputStyles.Blurred.Base = bodyStyle
	inputStyles.Blurred.Text = bodyStyle
	inputStyles.Blurred.CursorLine = bodyStyle
	inputStyles.Blurred.CursorLineNumber = mutedStyle
	inputStyles.Blurred.EndOfBuffer = mutedStyle
	inputStyles.Blurred.LineNumber = mutedStyle
	inputStyles.Blurred.Placeholder = mutedStyle
	inputStyles.Cursor.Color = secondaryColor
	input.SetStyles(inputStyles)
	input.Focus()
	// Render the caret with the real terminal cursor instead of a drawn one.
	// The real cursor is positioned by View() via tea.View.Cursor, and it is
	// what anchors the IME candidate window to the composer.
	input.SetVirtualCursor(false)

	view := newTranscriptViewport()

	activity := spinner.New(
		spinner.WithSpinner(spinner.MiniDot),
		spinner.WithStyle(infoStyle),
	)
	helpView := help.New()
	helpView.ShortSeparator = "  "
	helpView.Styles.ShortKey = lipgloss.NewStyle().Bold(true).Foreground(secondaryColor)
	helpView.Styles.ShortDesc = mutedStyle
	helpView.Styles.ShortSeparator = lipgloss.NewStyle().Foreground(subtleColor)
	helpView.Styles.FullKey = helpView.Styles.ShortKey
	helpView.Styles.FullDesc = helpView.Styles.ShortDesc
	helpView.Styles.FullSeparator = helpView.Styles.ShortSeparator

	return model{
		requests:       requests,
		controllerDone: controllerDone,
		viewport:       view,
		input:          composerInput{Model: input},
		spinner:        activity,
		help:           helpView,
		keys:           newKeyMap(),
		commands:       slashCommandCatalog(externalCommands),
		assistantEntry: -1,
		historyIndex:   -1,
		side: sidePanelState{
			threads: map[uint64]*sideThreadState{},
		},
		status: "Ready",
		chrome: chromeMeasurements{header: 2, composer: 3, footer: 1},
		// The welcome animation starts running at construction; Init() emits
		// its first tick. It pauses once the run starts and resumes on /clear.
		welcomeAnimation: welcomeAnimation{running: true, generation: 1},
	}
}

func (m model) Init() tea.Cmd {
	commands := []tea.Cmd{m.welcomeAnimation.tick()}
	if m.updateCheck != nil {
		commands = append(commands, m.updateCheck)
	}
	if m.guardRequests != nil {
		commands = append(commands, waitForGuardRequest(m.guardRequests))
	}
	if m.questionRequests != nil {
		commands = append(commands, waitForQuestionPrompt(m.questionRequests))
	}
	if m.taskWaitPending {
		commands = append(commands, m.awaitTasks())
	}
	if m.agentUpdates != nil {
		commands = append(commands, waitForAgentUpdates(m.agentUpdates))
	}
	return tea.Batch(commands...)
}

func (m model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	before := m.inputIdentity()
	beforeHelp := m.expandedHelpLayout()
	m.beginInputEvent(message)
	next, command := m.update(message)
	updated := next.(model)
	updated.restoreCommandDraftIfIdle()
	transition := updated.finishInputTransition(before)
	if beforeHelp != updated.expandedHelpLayout() {
		updated.resizeLayout()
		updated.refreshViewport(false)
	}
	updated.finishPointerEvent(message)
	// Backstop for clear paths without an explicit settle (keypress
	// cancellation, blur, outside clicks): run the deferred catch-up once so
	// the live viewport never shows pre-gesture items after the stream ends.
	updated.settleDeferredViewport()
	return updated, tea.Batch(command, transition)
}

func (m model) update(message tea.Msg) (tea.Model, tea.Cmd) {
	if m.reading != nil && !readerMessage(message) {
		// The live model keeps running underneath a reader: its timers,
		// checks and waits must reach it, not the reader that replaced it.
		next, command := m.reading.previous.update(message)
		live := next.(model)
		m.reading.previous = &live
		if m.reading.agent != "" {
			m.followAgent(live)
		}
		return m, command
	}
	switch message := message.(type) {
	case tea.KeyPressMsg:
		return m.routeKey(message)
	case tea.PasteMsg:
		return m.routePaste(message)
	case tea.KeyReleaseMsg:
		return m, nil
	}
	switch message := message.(type) {
	case settingsActionPrompt:
		return m.applySettingActionPrompt(message)
	case settingsActionDone:
		return m.applySettingActionDone(message)
	case settingsReadResult:
		return m.applySettingsRead(message)
	case settingsSaveResult:
		return m.applySettingsSave(message)
	case permissionModeResult:
		return m.applyPermissionMode(message), nil
	case inputComponentResult:
		if message.generation != m.inputGeneration || message.owner != m.inputIdentity() {
			return m, nil
		}
		if m.settingsVisible() {
			return m.handleSettings(message.message)
		}
		if m.sessionPickerVisible() {
			return m.handleSessionPicker(message.message)
		}
		if m.composerInputEnabled() {
			command := m.updateInput(message.message)
			return m, command
		}
		return m, nil
	case sessionRenameResult:
		return m.applySessionRename(message)
	case sessionReadingResult:
		return m.applySessionReading(message)
	case sessionSearchResult:
		return m.applySessionSearch(message)
	case sessionPreviewResult:
		return m.applySessionPreview(message)
	case directoryOpenedMsg:
		if message.err != nil {
			m.inputNotice = message.err.Error()
			m.resizeLayout()
			m.refreshViewport(false)
		}
		return m, nil
	case clipboardResult:
		m.clipboardRead.pending = false
		if m.clipboardRead.discard {
			m.clipboardRead.discard = false
			return m, nil
		}
		if m.side.isVisible != m.clipboardRead.inSide || m.side.activeID != m.clipboardRead.sideID {
			return m, nil
		}
		return m.applyClipboard(message)
	case copyNoticeExpiredMsg:
		if uint64(message) == m.copyGeneration {
			m.copyNotice = false
		}
		return m, nil
	case guardExpiredMsg:
		if m.guard.request != nil && m.guard.request.Reply == message.reply {
			m.sendGuardReply("", "")
			return m, m.nextGuardWait()
		}
		return m, nil
	case questionPromptMsg:
		m.workspacePress = nil
		if message.prompt.Request.ID != "" {
			return m, m.openQuestion(message.prompt)
		}
		return m, m.nextQuestionWait()
	case questionExpiredMsg:
		if m.question != nil && m.question.prompt.Reply == message.reply {
			m.closeQuestion()
			return m, m.nextQuestionWait()
		}
		return m, nil
	case guardRequestMsg:
		m.workspacePress = nil
		if message.req != nil {
			select {
			case <-message.req.Done:
				return m, m.nextGuardWait()
			default:
			}
			m.guard = newGuardPanel(message.req)
			m.selection.clear()
			m.input.Blur()
			m.resizeLayout()
			m.refreshViewport(true)
			return m, waitForGuardExpiry(message.req)
		}
		return m, nil
	case tea.WindowSizeMsg:
		m.workspacePress = nil
		m.contextPressed = false
		m.selection.clear()
		m.width = message.Width
		m.height = message.Height
		m.resizeSessionPicker()
		m.resizeSettings()
		m.resizeLayout()
		m.refreshViewport(false)
		if m.reading != nil && m.reading.directory {
			m.showTurnDirectory()
		}
		return m, nil
	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg, tea.BlurMsg:
		return m.routePointer(message)
	case editorFinishedMsg:
		m = m.applyEditorResult(message)
		m.refreshViewport(false)
		return m, nil
	case fileCompletionResult:
		if message.generation == m.fileCompletion.generation {
			m.fileCompletion.pending = false
			m.fileCompletion.items = message.items
			if message.err != nil {
				m.fileCompletion.items = nil
			}
			m.fileCompletion.selection = 0
			m.resizeLayout()
			m.refreshViewport(false)
		}
		return m, nil
	case deliveryResult:
		return m.applyDeliveryResult(message)
	case runStartedMsg:
		m.updates = message.updates
		return m, tea.Batch(waitForRunUpdates(message.updates), m.spinner.Tick)
	case runUnavailableMsg:
		m.controllerClosed = true
		m.restoreSubmittedInput()
		command := m.finishRun(errors.New("TUI run controller stopped"))
		return m, command
	case runBatchMsg:
		return m.applyRunBatch(message)
	case sideRunStartedMsg:
		if message.isNew {
			if pending := m.side.newPending; pending != nil &&
				pending.question == message.question {
				pending.ch = message.updates
			}
		} else if thread := m.side.thread(message.threadID); thread != nil &&
			thread.isRunning && thread.updates == nil {
			thread.updates = message.updates
		}
		return m, tea.Batch(
			waitForSideRunUpdates(message.updates),
			m.spinner.Tick,
		)
	case sideRunUnavailableMsg:
		m.side.closed = true
		if message.isNew {
			m.side.newPending = nil
			m.side.newDraft = message.question
		} else if thread := m.side.thread(message.threadID); thread != nil {
			thread.isRunning = false
			thread.updates = nil
			thread.draft = message.question
		}
		m.side.notice = "The BTW side-thread controller stopped"
		if m.side.isVisible {
			m.input.SetValue(message.question)
			m.input.CursorEnd()
			if m.composerInputEnabled() {
				m.input.Focus()
			} else {
				m.input.Blur()
			}
		}
		m.resizeLayout()
		m.refreshViewport(true)
		return m, nil
	case sideRunBatchMsg:
		return m.applySideRunBatch(message)
	case updateCheckMsg:
		m.updateCheck = nil
		m.welcomeUpdate = welcomeUpdateStatus{latest: message.result.Latest}
		if message.err != nil {
			m.welcomeUpdate.state = welcomeUpdateFailed
		} else {
			switch message.result.Status {
			case interaction.UpdateCheckStatusDisabled:
				m.welcomeUpdate.state = welcomeUpdateDisabled
			case interaction.UpdateCheckStatusDevelopment:
				m.welcomeUpdate.state = welcomeUpdateDevelopment
			case interaction.UpdateCheckStatusCurrent:
				m.welcomeUpdate.state = welcomeUpdateCurrent
			case interaction.UpdateCheckStatusAvailable:
				m.welcomeUpdate.state = welcomeUpdateAvailable
			default:
				m.welcomeUpdate.state = welcomeUpdateFailed
			}
		}
		m.refreshViewport(false)
		return m, nil
	case usageAnimationTickMsg:
		return m, m.usageAnimation.Update(message)
	case backgroundTasksMsg:
		return m.applyBackgroundTasks(message)
	case taskStopMsg:
		return m.applyTaskStop(message)
	case taskOutputMsg:
		return m.applyTaskOutput(message)
	case taskCompletionMsg:
		return m.wakeForTasks(message)
	case agentStopMsg:
		return m.applyAgentStop(message)
	case agentUpdatesMsg:
		return m.applyAgentUpdates(message)
	case welcomeTickMsg:
		active := len(m.entries) == 0 && !m.run.running()
		command := m.welcomeAnimation.Update(message, active)
		if command != nil && m.welcomeTipsVisible() && m.guard.request == nil {
			m.welcomeTip.advance(message.at)
		} else if message.generation == m.welcomeAnimation.generation {
			m.welcomeTip.nextAt = time.Time{}
		}
		if active {
			// The logo lives inside the viewport, so its color sweep needs
			// the transcript content re-rendered on every tick.
			m.refreshViewport(false)
		}
		return m, command
	case spinner.TickMsg:
		var command tea.Cmd
		m.spinner, command = m.spinner.Update(message)
		if m.run.running() || m.side.anyRunning() || len(m.runningAgents()) > 0 || len(m.shellTasks()) > 0 {
			m.thinkingShimmer++
			hasPendingSteer := m.hasPendingSteer()
			if hasPendingSteer {
				m.steerRailFrame = (m.steerRailFrame + 1) % 4
			}
			durationChanged := m.updateActiveProcessDuration(message.Time)
			refreshMain := m.run.running() &&
				(m.showsActivitySpinner() || durationChanged || hasPendingSteer)
			refreshSide := false
			if m.side.isVisible {
				if thread := m.side.activeThread(); thread != nil && thread.isRunning {
					refreshSide = true
				}
			}
			if refreshMain || refreshSide {
				m.refreshViewport(false)
			}
			return m, command
		}
		return m, nil
	}

	// Private paste replies arrive in inputComponentResult; unrelated messages,
	// including cursor blinks (every input uses the real terminal cursor),
	// never rebuild editor layout.
	return m, nil
}

func (m model) View() tea.View {
	if m.inputContext().domain == inputGuard {
		return m.terminalView(m.guardView(max(m.width-2*m.horizontalPadding(), 1)))
	}
	width := m.layoutWidth()
	var transcript string
	if m.selection.active {
		// The frozen snapshot owns the frame: reuse the gesture highlight
		// cache instead of building the live viewport this overwrote.
		transcript = m.selection.highlightedView()
	} else {
		transcript = m.viewport.viewWithCodeHover(m.hoveredFold(), m.hoveredCode())
	}
	frame := []string{
		m.headerView(width),
		transcript,
		m.commandMenuView(width),
	}
	// The Q&A dialog and answer input share one frame: the question owns the
	// top edge, and the composer continues its walls and closes the bottom.
	if dialog := m.questionDialogView(width); dialog != "" {
		frame = append(frame, dialog)
	}
	frame = append(frame, m.composerView(width))
	if panel := m.panelView(width); panel != "" {
		frame = append(frame, panel)
	}
	frame = append(frame, m.footerView(width))
	content := lipgloss.JoinVertical(lipgloss.Left, frame...)

	return m.terminalView(content)
}

func (m model) terminalView(content string) tea.View {
	// Paint the canvas, including empty cells, instead of changing the host's
	// default colors with OSC 10/11. Terminal-owned overlays such as IME
	// composition must not share mutable palette state with the app theme.
	content = lipgloss.NewStyle().
		Foreground(primaryTextColor).
		Background(inkBlackColor).
		Width(m.width).
		Height(m.height).
		Padding(m.verticalPadding(), m.horizontalPadding()).
		Render(content)
	// Nested styles reset SGR without restoring their parent's colors. Reapply
	// the canvas defaults after resets; explicit panel/selection colors follow
	// those resets and still take precedence.
	content = restoreCanvasColors(content)
	// Resolve canvas colors before composition: the compositor merges SGR
	// resets with other attributes, so textual reset restoration must run first.
	content = m.overlayCopyNotice(content, m.width)
	content, pickerCursor := m.overlaySessionPicker(content)
	content, settingsCursor := m.overlaySettings(content)
	view := tea.NewView(content)
	view.AltScreen = true
	view.WindowTitle = "AICE"
	view.MouseMode = tea.MouseModeAllMotion
	view.ReportFocus = true
	if m.settingsVisible() {
		view.Cursor = settingsCursor
	} else if m.sessionPickerVisible() {
		view.Cursor = pickerCursor
	} else if !m.secretEntry() && !m.authActive() && m.guard.request == nil && m.question == nil {
		// Anchor the real terminal cursor on the composer caret. The IME
		// candidate window follows the terminal cursor, and Bubble Tea's
		// renderer hides the cursor around every updated frame and restores
		// it here, so repaints (such as the welcome logo sweep) no longer
		// drag the input method away from the input field. Guard confirmation
		// replaces the composer, so its caret must not keep leaking through.
		if cursor := m.input.Cursor(); cursor != nil {
			m.positionComposerCursor(&cursor.Position, m.layoutWidth())
			view.Cursor = cursor
		}
	}
	return view
}

// Resolve defaults before layers become cells; nested styled spans can reset
// their parent background as well as foreground.
func restoreCanvasColors(content string) string {
	colors := ansi.Style{}.ForegroundColor(primaryTextColor).BackgroundColor(inkBlackColor).String()
	restore := strings.NewReplacer(
		"\x1b[m", "\x1b[m"+colors,
		"\x1b[0m", "\x1b[0m"+colors,
		"\x1b[39m", ansi.Style{}.ForegroundColor(primaryTextColor).String(),
		"\x1b[49m", ansi.Style{}.BackgroundColor(inkBlackColor).String(),
	)
	return colors + restore.Replace(content) + "\x1b[0m"
}

// positionComposerCursor translates the input field's internal cursor
// position into screen coordinates. The composer frame is bottom-aligned
// (header, transcript, command menu, composer, subagent panel, footer) and may carry a
// pending-queue notice above the input field, both of which offset the caret.
func (m model) positionComposerCursor(position *tea.Position, width int) {
	style := composerFocusedStyle
	if !m.input.Focused() {
		style = composerBlurredStyle
	}
	contentWidth := max(width-style.GetHorizontalFrameSize(), 1)
	parts := m.composerParts(contentWidth)
	// The input field is the last part; earlier parts sit above it.
	top := 0
	for index := 0; index < len(parts)-1; index++ {
		// Height already counts the row terminated by the join separator.
		top += lipgloss.Height(parts[index])
	}
	position.X += m.horizontalPadding() + style.GetMarginLeft() +
		style.GetPaddingLeft() +
		style.GetBorderLeftSize()
	position.Y += top +
		style.GetMarginTop() +
		style.GetPaddingTop() +
		style.GetBorderTopSize()
	position.Y += m.screenLayout().composer.y
}

// clearInputOrQuit consumes the first press even when the editor is empty.
// Only a consecutive press on an empty editor exits; shutdown belongs to Run.
func (m model) clearInputOrQuit() (model, tea.Cmd, bool) {
	if m.clearQuitPending && m.input.Value() == "" && len(m.pastes) == 0 {
		return m, tea.Quit, true
	}
	m.inputGeneration++
	m.input.Reset()
	m.pastes = nil
	m.inputNotice = ""
	m.historyIndex = -1
	m.historyDraft = ""
	m.commandSelection = 0
	m.commandDismissed = false
	// A clipboard helper already in flight must not refill the cleared draft.
	m.clipboardRead.discard = m.clipboardRead.pending
	m.clearQuitPending = true
	if m.side.isVisible {
		if thread := m.side.activeThread(); thread != nil {
			thread.draft = ""
		} else {
			m.side.newDraft = ""
		}
	}
	return m.settleCommand(false, nil)
}

func (m *model) updateInput(message tea.Msg) tea.Cmd {
	if _, pasted := message.(tea.PasteMsg); pasted {
		m.clearQuitPending = false
		m.composerActive = true
	}
	if m.authActive() {
		if paste, ok := message.(tea.PasteMsg); ok {
			value := strings.TrimSpace(paste.Content)
			if len(value)+len(m.input.Value()) <= 65536 {
				m.input.InsertString(value)
			}
			return nil
		}
		var command tea.Cmd
		m.input, command = m.input.Update(message)
		return m.scopeInputCommand(command)
	}

	// A bracketed paste arrives whole: collapse it before the textarea can
	// truncate it against the content-height gate, so no pasted line is lost.
	if paste, ok := message.(tea.PasteMsg); ok && !m.secretEntry() {
		if exceedsPasteThreshold(paste.Content) {
			m.insertPastePlaceholder(paste.Content)
			m.commandSelection = 0
			m.commandDismissed = false
			m.historyIndex = -1
			m.historyDraft = ""
			m.syncCommandCompletion()
			m.resizeLayout()
			return nil
		}
	}
	previousValue := m.input.Value()
	previousRow, previousCol := m.input.Line(), m.input.Column()
	var command tea.Cmd
	m.input, command = m.input.Update(message)
	command = m.scopeInputCommand(command)
	nextValue := m.input.Value()
	if nextValue != previousValue {
		// Clipboard pastes and other large inserts that bypass PasteMsg
		// still collapse in place, keeping surrounding text in order.
		if before, added, after := splitInputChange(previousValue, nextValue); !m.secretEntry() &&
			exceedsPasteThreshold(added) {
			// The pre-collapse viewport sync no longer matches the
			// shortened content; the collapse re-syncs below.
			command = m.collapseLargeInsert(before, added, after)
		}
		m.dropOrphanPasteAttachments()
		m.commandSelection = 0
		m.commandDismissed = false
		// Editing recalled text turns it back into a fresh draft: arrow keys
		// move the cursor for local changes instead of switching history.
		m.historyIndex = -1
		m.historyDraft = ""
	}
	m.snapCursorOutOfPasteToken(previousRow, previousCol)
	m.syncCommandCompletion()
	if nextValue != previousValue && m.commandMenuOpen() {
		m.resetCommandOptionSelection()
	}
	completion := m.requestFileCompletion()
	m.resizeLayout()
	return tea.Batch(command, completion)
}
