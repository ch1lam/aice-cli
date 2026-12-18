package repocheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

var (
	headingPattern  = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	linkPattern     = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	testNamePattern = regexp.MustCompile(`\b((?:Test|Benchmark)[A-Z][A-Za-z0-9_]*)`)
	testFuncPattern = regexp.MustCompile(`(?m)^func ((?:Test|Benchmark)[A-Za-z0-9_]*)\(`)
)

// githubAnchor mirrors GitHub's heading slugs: lower case, punctuation other
// than '-' and '_' removed, spaces turned into hyphens.
func githubAnchor(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(heading)) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

func walkFiles(t *testing.T, root, suffix string, visit func(rel string, data string)) {
	t.Helper()
	walkRepo(t, root, func(rel, path string) error {
		if !strings.HasSuffix(path, suffix) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		visit(rel, strings.ReplaceAll(string(data), "\r\n", "\n"))
		return nil
	})
}

func anchorsOf(markdown string) map[string]bool {
	anchors := map[string]bool{}
	seen := map[string]int{}
	fenced := false
	for _, line := range strings.Split(markdown, "\n") {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if fenced {
			continue
		}
		if m := headingPattern.FindStringSubmatch(line); m != nil {
			anchor := githubAnchor(m[1])
			if n := seen[anchor]; n > 0 {
				anchors[anchor+"-"+string(rune('0'+n))] = true
			} else {
				anchors[anchor] = true
			}
			seen[anchor]++
		}
	}
	return anchors
}

// TestMarkdownReferencesResolve keeps relative links, heading anchors and the
// test or benchmark names that Markdown cites in step with the repository.
func TestMarkdownReferencesResolve(t *testing.T) {
	root := repoRoot(t)
	docs := map[string]string{}
	walkFiles(t, root, ".md", func(rel, data string) { docs[rel] = data })
	var tests []string
	walkFiles(t, root, "_test.go", func(_ string, data string) {
		for _, m := range testFuncPattern.FindAllStringSubmatch(data, -1) {
			tests = append(tests, m[1])
		}
	})
	anchors := map[string]map[string]bool{}
	for rel, data := range docs {
		anchors[rel] = anchorsOf(data)
	}
	for rel, data := range docs {
		for _, m := range linkPattern.FindAllStringSubmatch(data, -1) {
			target := m[1]
			if strings.Contains(target, ":") || strings.HasPrefix(target, "<") {
				continue // absolute URL or autolink
			}
			path, fragment, _ := strings.Cut(target, "#")
			resolved := rel
			if path != "" {
				resolved = filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(rel), path)))
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(resolved))); err != nil {
					t.Errorf("%s links to %s, which does not exist", rel, target)
					continue
				}
			}
			if fragment != "" && strings.HasSuffix(resolved, ".md") && !anchors[resolved][fragment] {
				t.Errorf("%s links to %s, but %s has no heading with anchor #%s", rel, target, resolved, fragment)
			}
		}
		for _, m := range testNamePattern.FindAllStringSubmatch(data, -1) {
			found := false
			for _, name := range tests {
				if strings.HasPrefix(name, m[1]) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s cites %s, but no test or benchmark name starts with it", rel, m[1])
			}
		}
	}
}
