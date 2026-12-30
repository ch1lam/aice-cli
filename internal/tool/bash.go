package tool

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ch1lam/aice-cli/internal/llm"
)

const (
	defaultBashTimeout = 120 * time.Second
	maxBashTimeout     = 10 * time.Minute
	bashProperties     = `
    "command": {"type": "string", "description": "Bash command to execute"},
    "description": {"type": "string", "description": "One short sentence, in the language of the user's messages, saying why this command runs and what it does for the task; shown to the user when they confirm it"},
    "timeout": {"type": "number", "exclusiveMinimum": 0, "maximum": 600, "description": "Timeout in seconds (default: 120, maximum: 600)"}`
	bashBackgroundProperty = `,
    "run_in_background": {"type": "boolean", "description": "Start the command as a background task and return its id at once, without a timeout. Use for servers, watchers and long builds instead of & or nohup."}`
	bashSchemaEnd = `
  },
  "required": ["command", "description"],
  "additionalProperties": false
}`
)

// Bash executes a shell command in the workspace.
type Bash struct {
	workspace *Workspace
	shellPath string
	wsl       bool
	// tasks enables run_in_background; nil or WSL leaves it out.
	tasks *Tasks
}

// BashShells is the caller-resolved shell selection. Native, an absolute
// path, is used when set. Otherwise the WSL launchers are probed in order and
// NativeErr explains the missing native shell if none of them works.
type BashShells struct {
	Native    string
	NativeErr error
	WSL       []string
}

// NewBash constructs a bash tool. Non-nil tasks enable background commands
// with native Bash.
func NewBash(ctx context.Context, workspace *Workspace, shells BashShells, tasks *Tasks) (*Bash, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if workspace == nil || workspace.path == "" {
		return nil, fmt.Errorf("tool: workspace is required")
	}
	if !supportsProcessTreeTermination() {
		return nil, fmt.Errorf("tool: bash is unsupported because process-tree termination is unavailable")
	}
	if shells.Native == "" {
		nativeErr := shells.NativeErr
		if nativeErr == nil {
			nativeErr = errors.New("native Bash is not configured")
		}
		return newWSLBash(ctx, workspace, shells.WSL, nativeErr)
	}
	if !filepath.IsAbs(shells.Native) {
		return nil, fmt.Errorf("tool: bash executable path must be absolute")
	}
	return &Bash{workspace: workspace, shellPath: shells.Native, tasks: tasks}, nil
}

// SupportsBackground reports whether run_in_background is offered.
func (b *Bash) SupportsBackground() bool {
	return b.tasks != nil && !b.wsl
}

// Definition returns the model-facing bash contract.
func (b *Bash) Definition() llm.ToolDefinition {
	description := "Execute a Bash command in the working directory with bounded time and output."
	if b.wsl {
		description += " Runs in WSL with the Windows workspace mapped as the working directory; use WSL paths for command arguments."
	}
	schema := `{
  "type": "object",
  "properties": {` + bashProperties
	definition := llm.ToolDefinition{
		Name:          "bash",
		Description:   description,
		PromptSnippet: "Execute bash commands (ls, grep, find, etc.)",
	}
	if b.SupportsBackground() {
		schema += bashBackgroundProperty
		definition.PromptGuidelines = []string{
			"Start long-running commands (servers, watchers, long builds or tests) with run_in_background instead of & or nohup; you are told when a task finishes, so do not poll it with sleep",
			"Use task_output with wait when your next step needs a background command's result, and stop tasks you no longer need with task_kill before finishing",
		}
	}
	definition.InputSchema = jsonSchema(schema + bashSchemaEnd)
	return definition
}

// Execute runs one command with the host process environment.
func (b *Bash) Execute(ctx context.Context, call llm.ToolCall) (llm.ToolResult, error) {
	type arguments struct {
		Command string `json:"command"`
		// Description is shown to the user, never executed; a missing one
		// does not fail the call.
		Description     string  `json:"description"`
		Timeout         float64 `json:"timeout"`
		RunInBackground bool    `json:"run_in_background"`
	}
	args, err := decodeArguments[arguments](ctx, call, "bash")
	if err != nil {
		return llm.ToolResult{}, err
	}
	if strings.TrimSpace(args.Command) == "" {
		return llm.ToolResult{}, fmt.Errorf("tool \"bash\": command is required")
	}
	if args.RunInBackground {
		return b.startTask(call, args.Command, args.Description, args.Timeout)
	}
	timeout := defaultBashTimeout
	if args.Timeout < 0 {
		return llm.ToolResult{}, fmt.Errorf("tool \"bash\": timeout must be positive")
	}
	if args.Timeout > 0 {
		timeout = time.Duration(args.Timeout * float64(time.Second))
	}
	if timeout <= 0 || timeout > maxBashTimeout {
		return llm.ToolResult{}, fmt.Errorf("tool \"bash\": timeout must not exceed 600 seconds")
	}

	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	output := newBashOutputWriter(maxOutputBytes - 256)
	var runErr error
	if b.wsl {
		script := wslWorkingDirectory(b.workspace.Path()) + args.Command
		runErr = runWSLCommand(commandCtx, b.shellPath, b.workspace.Path(), script, output)
	} else {
		// Raw shell text intentionally reaches bash at this tool boundary.
		command := exec.CommandContext(commandCtx, b.shellPath, "--noprofile", "--norc", "-c", args.Command)
		command.Dir = b.workspace.Path()
		command.Stdout = output
		command.Stderr = output
		configureProcess(command)
		cleanup, err := startProcessTree(command)
		if err != nil {
			return llm.ToolResult{}, fmt.Errorf("tool \"bash\": start command: %w", err)
		}
		runErr = command.Wait()
		cleanup()
	}
	text := output.String()
	if err := ctx.Err(); err != nil {
		return llm.ToolResult{}, err
	}
	// Only a command that exited 0 reports ErrWaitDelay, even if the timeout
	// passed while its output drained.
	if errors.Is(runErr, exec.ErrWaitDelay) {
		status := "exit code: 0; a child process still held the output, so anything it prints later is lost"
		if b.SupportsBackground() {
			status += "; start long-running commands with run_in_background instead of &"
		}
		return textResult(call, appendStatus(text, status), false), nil
	}
	if errors.Is(commandCtx.Err(), context.DeadlineExceeded) {
		text = appendStatus(text, fmt.Sprintf("command timed out after %s", timeout))
		return textResult(call, text, true), nil
	}
	if runErr == nil {
		return textResult(call, appendStatus(text, "exit code: 0"), false), nil
	}
	var exitError *exec.ExitError
	if errors.As(runErr, &exitError) {
		return textResult(
			call,
			appendStatus(text, fmt.Sprintf("exit code: %d", exitError.ExitCode())),
			true,
		), nil
	}
	return llm.ToolResult{}, fmt.Errorf("tool \"bash\": execute command: %w", runErr)
}

// startTask launches a background task and returns its id immediately.
func (b *Bash) startTask(call llm.ToolCall, command, description string, timeout float64) (llm.ToolResult, error) {
	if !b.SupportsBackground() {
		return llm.ToolResult{}, fmt.Errorf("tool \"bash\": run_in_background is unavailable with this shell")
	}
	if timeout != 0 {
		return llm.ToolResult{}, fmt.Errorf("tool \"bash\": background tasks take no timeout; stop them with task_kill")
	}
	status, err := b.tasks.start(b.shellPath, b.workspace.Path(), command, description)
	if err != nil {
		return llm.ToolResult{}, fmt.Errorf("tool \"bash\": %w", err)
	}
	return textResult(call, fmt.Sprintf(
		"Started background task %s. Output file: %s\n"+
			"You will be told when it finishes. Use task_output to wait for it or see recent output, and task_kill to stop it.",
		status.ID, status.OutputPath,
	), false), nil
}

func appendStatus(output, status string) string {
	if output == "" {
		return "[" + status + "]"
	}
	return strings.TrimRight(output, "\n") + "\n[" + status + "]"
}

type boundedWriter struct {
	mu        sync.Mutex
	collector *textCollector
}

func newBoundedWriter(limit int) *boundedWriter {
	return &boundedWriter{collector: newTextCollector(limit)}
}

func (w *boundedWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.collector.WriteString(string(data))
	return len(data), nil
}

func (w *boundedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.collector.String()
}

var _ io.Writer = (*boundedWriter)(nil)
