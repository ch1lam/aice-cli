package repocheck

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A "Documented in docs/<file>.md#<anchor>" comment in a Go file names the
// guide section that describes its behavior. The section changes with the
// file, so the guide cannot silently go stale.
var docPointerPattern = regexp.MustCompile(`Documented in ((?:docs/)?[\w.-]+\.md)#([\w-]+)`)

type docPointer struct{ doc, anchor string }

func docPointers(t *testing.T, root string) map[string][]docPointer {
	t.Helper()
	pointers := map[string][]docPointer{}
	walkRepo(t, root, func(rel, path string) error {
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range docPointerPattern.FindAllStringSubmatch(string(data), -1) {
			pointers[rel] = append(pointers[rel], docPointer{doc: m[1], anchor: m[2]})
		}
		return nil
	})
	return pointers
}

// sectionLines returns the 1-based line range of the heading with anchor and
// its body, up to the next heading of the same or a higher level.
func sectionLines(markdown, anchor string) (first, last int, ok bool) {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	level, fenced := 0, false
	seen := map[string]int{}
	for i, line := range lines {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		m := headingPattern.FindStringSubmatch(line)
		if fenced || m == nil {
			continue
		}
		depth := len(line) - len(strings.TrimLeft(line, "#"))
		if level > 0 && depth <= level {
			return first, i, true
		}
		slug := githubAnchor(m[1])
		if n := seen[slug]; n > 0 {
			slug = fmt.Sprintf("%s-%d", slug, n)
		}
		seen[githubAnchor(m[1])]++
		if level == 0 && slug == anchor {
			first, level = i+1, depth
		}
	}
	return first, len(lines), level > 0
}

func TestDocPointersResolve(t *testing.T) {
	root := repoRoot(t)
	for file, pointers := range docPointers(t, root) {
		for _, p := range pointers {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p.doc)))
			if err != nil {
				t.Errorf("%s points to %s, which cannot be read: %v", file, p.doc, err)
				continue
			}
			if _, _, ok := sectionLines(string(data), p.anchor); !ok {
				t.Errorf("%s points to %s#%s, which has no such heading", file, p.doc, p.anchor)
			}
		}
	}
}

var hunkPattern = regexp.MustCompile(`(?m)^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)

// TestChangedCodeUpdatesItsDocs runs when AICE_DOC_BASE names the base the
// change is compared with (CI sets it for pull requests; locally use
// AICE_DOC_BASE=main). A changed file whose pointer section did not change
// fails unless a commit in the range carries a "Docs-unchanged: <reason>"
// trailer explaining why the section is still true.
func TestChangedCodeUpdatesItsDocs(t *testing.T) {
	base := os.Getenv("AICE_DOC_BASE")
	if base == "" {
		t.Skip("set AICE_DOC_BASE to the base branch or commit to check a change")
	}
	root := repoRoot(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %s: %v", strings.Join(args, " "), err)
		}
		return string(out)
	}
	mergeBase := strings.TrimSpace(git("merge-base", base, "HEAD"))
	if strings.Contains(git("log", "--format=%B", mergeBase+"..HEAD"), "Docs-unchanged:") {
		t.Skip("a commit in the range explains why documented sections are unchanged")
	}
	changed := map[string]bool{}
	for _, file := range strings.Fields(git("diff", "--name-only", mergeBase)) {
		changed[file] = true
	}
	for file, pointers := range docPointers(t, root) {
		if !changed[file] {
			continue
		}
		for _, p := range pointers {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p.doc)))
			if err != nil {
				t.Fatal(err)
			}
			first, last, _ := sectionLines(string(data), p.anchor)
			touched := false
			for _, h := range hunkPattern.FindAllStringSubmatch(git("diff", "-U0", mergeBase, "--", p.doc), -1) {
				start, _ := strconv.Atoi(h[1])
				count := 1
				if h[2] != "" {
					count, _ = strconv.Atoi(h[2])
				}
				if start <= last && start+max(count, 1)-1 >= first {
					touched = true
				}
			}
			if !touched {
				t.Errorf("%s changed but %s#%s (lines %d-%d) did not: correct that section if the change made it false, or add a \"Docs-unchanged: <reason>\" trailer to a commit", file, p.doc, p.anchor, first, last)
			}
		}
	}
}
