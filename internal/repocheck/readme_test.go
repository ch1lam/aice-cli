package repocheck

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var markdownLinkTarget = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// readmeShape is the language-independent structure of a README: heading
// levels in order, code fences, table rows and link targets.
type readmeShape struct {
	headings []int
	fences   int
	rows     int
	links    []string
}

func shapeOf(markdown string) readmeShape {
	var shape readmeShape
	for line := range strings.SplitSeq(markdown, "\n") {
		switch {
		case strings.HasPrefix(line, "```"):
			shape.fences++
		case strings.HasPrefix(line, "#"):
			shape.headings = append(shape.headings, len(line)-len(strings.TrimLeft(line, "#")))
		case strings.HasPrefix(line, "|"):
			shape.rows++
		}
	}
	for _, m := range markdownLinkTarget.FindAllStringSubmatch(markdown, -1) {
		target := strings.TrimPrefix(m[1], "./")
		// In-page anchors are translated headings; the two READMEs link each other.
		if strings.HasPrefix(target, "#") || target == "README.md" || target == "README-zh.md" {
			continue
		}
		shape.links = append(shape.links, target)
	}
	slices.Sort(shape.links)
	return shape
}

func TestReadmeTranslationsMatch(t *testing.T) {
	root := repoRoot(t)
	read := func(name string) readmeShape {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return shapeOf(string(data))
	}
	en, zh := read("README.md"), read("README-zh.md")
	const fix = "; README.md and README-zh.md are translations: change both in the same change"
	if !slices.Equal(en.headings, zh.headings) {
		t.Errorf("heading levels differ: %v vs %v%s", en.headings, zh.headings, fix)
	}
	if en.fences != zh.fences || en.rows != zh.rows {
		t.Errorf("code fences %d vs %d, table rows %d vs %d%s", en.fences, zh.fences, en.rows, zh.rows, fix)
	}
	if !slices.Equal(en.links, zh.links) {
		t.Errorf("link targets differ:\n  README.md:    %v\n  README-zh.md: %v%s", en.links, zh.links, fix)
	}
}
