package deps_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ch1lam/aice-cli/internal/deps"
)

var semver = regexp.MustCompile(`\b\d+\.\d+\.\d+\b`)

// TestDocumentedHelperVersionsMatchPins keeps the helper versions that guides
// and provenance notes quote equal to the pins in this package. Files about
// one helper are checked whole; other guides line by line where the line
// names the helper.
func TestDocumentedHelperVersionsMatchPins(t *testing.T) {
	root := filepath.Join("..", "..")
	browser := []string{deps.AgentBrowserVersion}
	cua := []string{deps.CuaDriverVersion, deps.CuaMinimumVersion}
	whole := map[string][]string{
		"docs/browser.md":                      browser,
		"internal/deps/agentbrowser/VENDOR.md": browser,
		"docs/desktop.md":                      cua,
		"internal/deps/cua/VENDOR.md":          cua,
	}
	byLine := []string{"README.md", "README-zh.md", "docs/installation.md", "docs/collaboration.md", "docs/configuration.md", "docs/mcp.md"}
	check := func(file string, line int, text string, allowed []string) {
		for _, version := range semver.FindAllString(text, -1) {
			if !slices.Contains(allowed, version) {
				t.Errorf("%s:%d quotes version %s; the pin is %v", file, line, version, allowed)
			}
		}
	}
	read := func(file string) []string {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(string(data), "\n")
	}
	for file, allowed := range whole {
		for i, text := range read(file) {
			check(file, i+1, text, allowed)
		}
	}
	for _, file := range byLine {
		for i, text := range read(file) {
			lower := strings.ToLower(text)
			switch {
			case strings.Contains(lower, "agent-browser"):
				check(file, i+1, text, browser)
			case strings.Contains(lower, "cua"):
				check(file, i+1, text, cua)
			}
		}
	}
}
