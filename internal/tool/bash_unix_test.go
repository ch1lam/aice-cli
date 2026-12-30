//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package tool_test

import (
	"regexp"
	"strconv"
	"syscall"
	"testing"
)

// Returning a foreground result does not stop a child left running with &.
func TestBashExecuteLeavesBackgroundedChildRunning(t *testing.T) {
	t.Parallel()
	workspace, _ := newWorkspace(t)
	bash := newBash(t, workspace)
	result, err := bash.Execute(t.Context(), toolCall(t, "bash", map[string]any{
		"command": `sleep 20 & echo "pid=$!"`,
	}))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	text := resultText(t, result)
	match := regexp.MustCompile(`pid=(\d+)`).FindStringSubmatch(text)
	if match == nil {
		t.Fatalf("Execute() text = %q, want the child's pid", text)
	}
	pid, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatalf("child %d did not outlive the command: %v", pid, err)
	}
}
