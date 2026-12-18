package repocheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// approvedDependencies is the record of direct dependencies the owner
// approved, with the reason and license. A new direct dependency needs a
// concrete reason, a maintenance/license review and explicit user approval
// before it is added here. Versions live in go.mod.
var approvedDependencies = map[string]string{
	"github.com/anthropics/anthropic-sdk-go":    "Anthropic Messages protocol adapter; MIT",
	"github.com/openai/openai-go/v3":            "OpenAI Responses and Chat Completions protocol adapters; Apache-2.0",
	"github.com/modelcontextprotocol/go-sdk":    "MCP transport behind mcpclient; Apache-2.0/MIT transition, see internal/deps/cua/VENDOR.md",
	"github.com/coder/acp-go-sdk":               "Agent Client Protocol types and stdio connection; Apache-2.0",
	"github.com/creativeprojects/go-selfupdate": "GitHub release lookup, checksum validation and executable replacement; MIT",
	"github.com/Masterminds/semver/v3":          "release version parsing and comparison; MIT",
	"github.com/spf13/cobra":                    "CLI commands and flags; Apache-2.0",
	"github.com/spf13/pflag":                    "CLI flags behind cobra; BSD-3-Clause",
	"github.com/spf13/viper":                    "instance-local settings precedence registry; MIT",
	"charm.land/bubbletea/v2":                   "TUI runtime; MIT",
	"charm.land/bubbles/v2":                     "TUI input widgets; MIT",
	"charm.land/lipgloss/v2":                    "TUI layout; MIT",
	"charm.land/glamour/v2":                     "TUI Markdown rendering; MIT",
	"github.com/charmbracelet/x/ansi":           "ANSI-aware width and truncation; MIT",
	"github.com/yuin/goldmark":                  "Markdown structure, including nested and streaming code blocks; MIT",
	"mvdan.cc/sh/v3":                            "Bash AST for command and path checks; MIT",
	"gopkg.in/yaml.v3":                          "Agent Skill frontmatter; MIT",
	"golang.org/x/text":                         "Unicode normalization for read-path matching; BSD-3-Clause",
	"golang.org/x/image":                        "BMP/WebP decoding; BSD-3-Clause",
	"golang.org/x/net":                          "HTML parsing, charset and IDNA; BSD-3-Clause",
	"golang.org/x/sys":                          "Windows file locks and process control, platform-specific Cua installation; BSD-3-Clause",
}

func directRequirements(t *testing.T, gomod string) []string {
	t.Helper()
	var direct []string
	block := false
	for _, line := range strings.Split(gomod, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "require (":
			block = true
			continue
		case block && line == ")":
			block = false
			continue
		case strings.HasPrefix(line, "require "):
			line = strings.TrimPrefix(line, "require ")
		case !block:
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && !strings.Contains(line, "// indirect") {
			direct = append(direct, fields[0])
		}
	}
	return direct
}

func TestDirectDependenciesAreApproved(t *testing.T) {
	gomod, err := os.ReadFile(filepath.Join(repoRoot(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	direct := directRequirements(t, string(gomod))
	for _, path := range direct {
		if _, ok := approvedDependencies[path]; !ok {
			t.Errorf("go.mod requires %s directly, but it is not in approvedDependencies: a new direct dependency needs a concrete reason, a license review and explicit user approval before it is recorded there", path)
		}
	}
	for path := range approvedDependencies {
		if !slices.Contains(direct, path) {
			t.Errorf("approvedDependencies lists %s, which go.mod no longer requires directly; delete the entry", path)
		}
	}
}
