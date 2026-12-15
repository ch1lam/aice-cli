package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/ch1lam/aice-cli/internal/interaction"
	"github.com/charmbracelet/x/ansi"
)

func TestToolPathFoldsInHeader(t *testing.T) {
	for _, name := range []string{"read", "ls", "find", "grep", "edit", "write"} {
		for _, target := range []struct{ path, base string }{
			{"/workspace/internal/main.go", "main.go"},
			{"/workspace/internal/", "internal"},
			{`C:\workspace\目录\main.go`, "main.go"},
			{"/workspace/my  files/中文.go", "中文.go"},
			{"/", "/"},
		} {
			t.Run(name+target.path, func(t *testing.T) {
				m := newModel(nil, nil)
				m.width = 100
				entry := transcriptEntry{toolName: name, toolDetail: target.path, toolState: toolSucceeded}
				collapsed := ansi.Strip(m.toolHeaderView(entry))
				if !strings.HasSuffix(collapsed, "  "+target.base) {
					t.Fatalf("collapsed header = %q", collapsed)
				}
				if ansi.Strip(m.toolHeaderStyled(entry, true)) != collapsed {
					t.Fatal("hover changed collapsed path")
				}
				entry.toolExpanded = true
				if got := ansi.Strip(m.toolHeaderView(entry)); !strings.HasSuffix(got, "  "+target.path) {
					t.Fatalf("expanded header lost full path: %q", got)
				}
				if strings.Contains(ansi.Strip(m.toolBodyView(entry)), target.path) {
					t.Fatal("path duplicated in body")
				}
			})
		}
	}
}

func TestBashDescriptionHeadsCardAndBodyKeepsCommand(t *testing.T) {
	m := newModel(nil, nil)
	m.width = 100
	entry := transcriptEntry{toolName: "bash", toolDetail: "rm -rf build", toolDescription: "Remove the stale build output", toolState: toolSucceeded}
	header := ansi.Strip(m.toolHeaderView(entry))
	if !strings.HasSuffix(header, "  Remove the stale build output") || strings.Contains(header, "rm -rf") {
		t.Fatalf("header = %q, want the description only", header)
	}
	if body := ansi.Strip(m.toolBodyView(entry)); !strings.Contains(body, "rm -rf build") {
		t.Fatalf("body lost the command: %q", body)
	}
	entry.toolDescription = ""
	if header := ansi.Strip(m.toolHeaderView(entry)); !strings.Contains(header, "rm -rf build") {
		t.Fatalf("undescribed header = %q, want the command", header)
	}
}

func TestReadOutputCodePanel(t *testing.T) {
	for _, width := range []int{28, 50, 100} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := newModel(nil, nil)
			m.width = width
			entry := transcriptEntry{toolName: "read", toolDetail: "src/main.go", toolState: toolSucceeded, toolExpanded: true,
				toolOutput: interaction.ToolOutputDisplay{Available: true, Text: "package main\n\nfunc main() {\n\tprintln(\"hello\\n\")\n}\n"}}
			view := m.toolBodyView(entry)
			plain := ansi.Strip(view)
			if strings.ContainsAny(plain, "╭╰│") || !strings.Contains(plain, "package") {
				t.Fatalf("missing code panel: %s", plain)
			}
			for _, row := range strings.Split(view, "\n") {
				if ansi.StringWidth(row) != m.contentWidth() {
					t.Fatalf("panel overflows at width %d: %q", width, row)
				}
			}
			assertToolBackground(t, view)
			if width == 100 {
				if !strings.Contains(plain, `println("hello\n")`) || strings.Contains(plain, `hello\\n`) {
					t.Fatalf("code punctuation changed: %s", plain)
				}
				// Glamour's keyword foreground differs from plain output styling.
				if !strings.Contains(view, "\x1b[38;2;255;107;107m") {
					t.Fatalf("Go keyword not highlighted: %q", view)
				}
			}
		})
	}
}

func TestToolCodeBackgroundCoversMarkdownAndWrappedRows(t *testing.T) {
	source := "# AICE\n\n<p align=\"center\">\n  ![badge](https://example.com/" + strings.Repeat("long/", 30) + ")\n</p>\n\n```sh\nprintf hello\n```"
	view := newCodeBlock(source, "md").layout(codeBlockOptions{width: 48}).view()
	assertToolBackground(t, view)
	for _, row := range strings.Split(view, "\n") {
		if ansi.StringWidth(row) != 48 {
			t.Fatalf("non-rectangular code block: %q", row)
		}
	}
}

// Inspect SGR state at every text span, including spaces. Stripping ANSI alone
// misses transparent holes after syntax highlighting resets its background.
func assertToolBackground(t *testing.T, view string) {
	t.Helper()
	sgr := regexp.MustCompile(`\x1b\[([0-9;]*)m`)
	for _, row := range strings.Split(view, "\n") {
		painted, cursor := false, 0
		for _, match := range sgr.FindAllStringSubmatchIndex(row, -1) {
			if match[0] > cursor && !painted {
				t.Fatalf("transparent text or padding: %q", row[cursor:match[0]])
			}
			params := strings.Split(row[match[2]:match[3]], ";")
			for i := 0; i < len(params); i++ {
				code, _ := strconv.Atoi(params[i])
				switch {
				case code == 0 || code == 49:
					painted = false
				case code == 38 || code == 48:
					if code == 48 {
						painted = true
					}
					if i+1 < len(params) && params[i+1] == "5" {
						i += 2
					} else {
						i += 4
					}
				case code >= 40 && code <= 47, code >= 100 && code <= 107:
					painted = true
				}
			}
			cursor = match[1]
		}
		if cursor < len(row) && !painted {
			t.Fatalf("transparent trailing padding: %q", row[cursor:])
		}
	}
}

func TestMutationHeaderStatsAndCompletedWriteView(t *testing.T) {
	m := newModel(nil, nil)
	m.width = 100
	for _, name := range []string{"edit", "write"} {
		entry := transcriptEntry{toolName: name, toolDetail: "src/main.go", toolState: toolSucceeded,
			toolDiff: interaction.DiffDisplay{Text: "@@ -1 +1 @@\n-old\n+new\n", Added: 99, Removed: 33, StatsKnown: true, Truncated: true}}
		if got := ansi.Strip(m.toolHeaderView(entry)); !strings.Contains(got, "main.go  +99 -33") {
			t.Fatalf("missing full counts: %s", got)
		}
		entry.writePreview = &writePreview{}
		entry.writePreview.setContent(interaction.ToolDisplay{Content: "UNCOMMITTED_PREVIEW", HasContent: true})
		entry.toolExpanded = true
		body := ansi.Strip(m.toolBodyView(entry))
		if strings.Contains(body, "UNCOMMITTED_PREVIEW") || !strings.Contains(body, "+new") {
			t.Fatalf("completed write must show recorded diff: %s", body)
		}
		entry.toolState = toolFailed
		if got := ansi.Strip(m.toolHeaderView(entry)); strings.Contains(got, "+99") {
			t.Fatal("failed mutation claimed successful counts")
		}
	}
}

func TestToolBodyShowsOutputLimitsAndEscapesControls(t *testing.T) {
	m := newModel(nil, nil)
	m.width = 80
	entry := transcriptEntry{toolState: toolSucceeded, toolOutput: interaction.ToolOutputDisplay{
		Available: true, Text: "\x1b]52;c;evil\a\u202e\n" + strings.Repeat("row\n", 2100),
	}}
	view := ansi.Strip(m.toolBodyView(entry))
	if strings.ContainsAny(view, "\x1b\a\u202e") || !strings.Contains(view, `\x1b]52`) {
		t.Fatal("output controls were not escaped")
	}
	if strings.Count(view, "row\n") > 1999 || !strings.Contains(view, "output display limit reached") {
		t.Fatal("missing output bounds")
	}
	entry.toolOutput = interaction.ToolOutputDisplay{Available: true}
	if !strings.Contains(m.toolBodyView(entry), "empty output") {
		t.Fatal("empty output not distinguished")
	}
	entry.toolOutput.Available = false
	if !strings.Contains(m.toolBodyView(entry), "output unavailable") {
		t.Fatal("missing output not distinguished")
	}
}

func TestToolLineCountLivesInHeadingAboveSpacedCopyRow(t *testing.T) {
	m := testModel(t, 80, 40)
	source := "first\n\nlast\n"
	m.entries = []transcriptEntry{{kind: entryTool, toolName: "read", toolDetail: "file.txt", toolState: toolSucceeded,
		toolOutput: interaction.ToolOutputDisplay{Available: true, Text: source}}}
	m.setFoldExpanded(foldTarget{kind: foldTool, id: 0}, true)
	m.viewport.setItems(m.foldedToolItems(0))
	m.viewport.GotoTop()
	rows := strings.Split(ansi.Strip(m.viewport.View()), "\n")
	if !strings.Contains(rows[0], "file.txt  (3 lines)") || strings.TrimSpace(rows[1]) != "" ||
		!strings.HasPrefix(strings.TrimSpace(rows[2]), "txt") || !strings.HasSuffix(strings.TrimSpace(rows[2]), "[Copy]") || !strings.Contains(rows[3], "first") {
		t.Fatalf("expected heading, blank gap, Copy row, then source: %q", rows[:4])
	}
	mouse := codeButtonMouse(t, m, source)
	m = updateModel(t, m, tea.MouseClickMsg(mouse))
	_, command := m.Update(tea.MouseReleaseMsg(mouse))
	assertClipboard(t, command, source)
	// Standalone tool entries follow the same spacing contract.
	entry := m.entries[0]
	entry.toolExpanded = true
	view := ansi.Strip(m.transcriptEntryItem(0, entry, false, transcriptStandalone).content().view)
	if !strings.HasSuffix(strings.TrimSpace(strings.Split(view, "\n")[0]), "(3 lines)") || strings.Contains(view, "3 lines ·") {
		t.Fatalf("unexpected standalone summary: %s", view)
	}
}

func TestToolLineCountUsesBoundedSource(t *testing.T) {
	entry := transcriptEntry{toolOutput: interaction.ToolOutputDisplay{Available: true, Text: strings.Repeat("row\n", 2100)}}
	if got := ansi.Strip(toolLineStats(entry)); got != "  (2000 lines · partial)" {
		t.Fatalf("bounded count = %q", got)
	}
	p := &writePreview{content: strings.Repeat("row\n", 20), known: true}
	entry = transcriptEntry{writePreview: p}
	if got := ansi.Strip(toolLineStats(entry)); got != "  (10 lines · partial)" {
		t.Fatalf("preview count = %q", got)
	}
	entry.toolExpanded = true
	if got := ansi.Strip(toolLineStats(entry)); got != "  (20 lines)" {
		t.Fatalf("expanded preview count = %q", got)
	}
	panel := ansi.Strip(p.contentView(80, true).view)
	if strings.Contains(panel, "lines") || !strings.Contains(strings.Split(panel, "\n")[0], "[Copy]") {
		t.Fatal("preview duplicated the title count or removed the Copy row")
	}
}

func TestProviderToolHeaderShowsItsLabel(t *testing.T) {
	t.Parallel()
	m := newModel(make(chan runRequest, 1), make(chan struct{}))
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m.applyAgentEvent(interaction.Event{Kind: interaction.EventProviderTool, Tool: interaction.ToolDisplay{
		ID: "search-1", Name: "web_search", Detail: "go release notes", Description: "run by the model provider", Kind: interaction.ToolKindFetch,
	}})
	entry := m.entries[len(m.entries)-1]
	if header := ansi.Strip(m.toolHeaderView(entry)); !strings.Contains(header, "go release notes") || !strings.HasSuffix(header, "run by the model provider") {
		t.Fatalf("provider step header = %q", header)
	}
}
