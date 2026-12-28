package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ch1lam/aice-cli/internal/agent"
	"github.com/ch1lam/aice-cli/internal/config"
	"github.com/ch1lam/aice-cli/internal/skill"
	"github.com/ch1lam/aice-cli/internal/tool"
	"github.com/ch1lam/aice-cli/internal/trust"
)

const (
	maxProjectPromptBytes = 64 * 1024

	globalSystemPromptFile     = "SYSTEM.md"
	globalAppendPromptFile     = "APPEND_SYSTEM.md"
	projectAppendBoundaryLabel = "Project instructions from %s:\n"
	projectAgentsBoundaryLabel = "Project guidance from %s:\n"
)

// instructions is the instruction text a run reads from disk once, at
// startup. system is the SYSTEM.md base, empty when the built-in default
// applies; guidance holds AGENTS.md and APPEND_SYSTEM.md with their labels.
type instructions struct {
	system   string
	guidance string
}

// readInstructions reads the instruction files for one run. The base comes
// from the project SYSTEM.md when trusted, then the global SYSTEM.md. The
// project AGENTS.md follows when trusted, then APPEND_SYSTEM.md using the same
// precedence so explicit instructions win. Project files are only read when
// the trust decision allows it; global user files are always eligible.
func readInstructions(
	workspace *tool.Workspace,
	configuration config.Config,
	decision trust.Decision,
) (instructions, error) {
	trusted := decision == trust.DecisionTrusted
	var read instructions
	var err error
	read.system, err = resolvePromptBase(workspace, configuration, trusted)
	if err != nil {
		return instructions{}, err
	}
	agentsContent, agentsPath, _, err := readProjectPromptWithPath(workspace, trust.AgentsFile, trusted)
	if err != nil {
		return instructions{}, err
	}
	if agentsContent != "" {
		read.guidance += "\n\n" + fmt.Sprintf(projectAgentsBoundaryLabel, agentsPath) + agentsContent
	}
	appendContent, appendPath, err := resolvePromptAppend(workspace, configuration, trusted)
	if err != nil {
		return instructions{}, err
	}
	if appendContent != "" {
		read.guidance += "\n\n" + fmt.Sprintf(projectAppendBoundaryLabel, appendPath) + appendContent
	}
	return read, nil
}

// systemPrompt composes the system prompt over tools: the base, or the
// built-in default that lists the tools, then the guidance. A non-empty skill
// catalog is appended last as a name+description list so a custom SYSTEM.md
// still receives it.
func (i instructions) systemPrompt(tools []agent.Tool, workspace *tool.Workspace, catalog skill.Catalog) string {
	base := i.system
	if base == "" {
		base = buildDefaultSystemPrompt(tools, workspace.Path())
	}
	return appendSkillsPrompt(base+i.guidance, catalog)
}

// resolvePromptBase reads the base system prompt following Pi's SYSTEM.md
// discovery: project when trusted, then global. Neither present yields "".
func resolvePromptBase(
	workspace *tool.Workspace,
	configuration config.Config,
	trusted bool,
) (string, error) {
	content, ok, err := readProjectPrompt(workspace, trust.SystemFile, trusted)
	if err != nil || ok {
		return content, err
	}
	content, _, err = readGlobalPrompt(configuration, globalSystemPromptFile)
	return content, err
}

// resolvePromptAppend picks the appended project instructions following Pi's
// APPEND_SYSTEM.md discovery: project when trusted, then global.
func resolvePromptAppend(
	workspace *tool.Workspace,
	configuration config.Config,
	trusted bool,
) (string, string, error) {
	content, path, ok, err := readProjectPromptWithPath(workspace, trust.AppendSystemFile, trusted)
	if err != nil {
		return "", "", err
	}
	if ok {
		return content, path, nil
	}
	content, path, ok, err = readGlobalPromptWithPath(configuration, globalAppendPromptFile)
	if err != nil {
		return "", "", err
	}
	if ok {
		return content, path, nil
	}
	return "", "", nil
}

// readProjectPrompt reads a workspace-rooted prompt source. It is only read
// when trusted; a missing or blank file yields present=false. A present file
// must be a regular, valid UTF-8 file at most maxProjectPromptBytes or the run
// fails closed. The os.Root handle prevents symlink escape and parent
// traversal.
func readProjectPrompt(
	workspace *tool.Workspace,
	rel string,
	trusted bool,
) (string, bool, error) {
	content, _, ok, err := readProjectPromptWithPath(workspace, rel, trusted)
	return content, ok, err
}

func readProjectPromptWithPath(
	workspace *tool.Workspace,
	rel string,
	trusted bool,
) (content, path string, present bool, err error) {
	if workspace == nil {
		return "", "", false, fmt.Errorf("app: workspace is required")
	}
	if !trusted {
		return "", "", false, nil
	}
	root, err := os.OpenRoot(workspace.PhysicalPath())
	if err != nil {
		return "", "", false, fmt.Errorf("app: open workspace root: %w", err)
	}
	defer root.Close()

	content, present, err = readPromptFile(root, rel, workspace.PhysicalPath())
	return content, filepath.Join(workspace.PhysicalPath(), rel), present, err
}

func readGlobalPrompt(
	configuration config.Config,
	name string,
) (string, bool, error) {
	content, _, present, err := readGlobalPromptWithPath(configuration, name)
	return content, present, err
}

func readGlobalPromptWithPath(
	configuration config.Config,
	name string,
) (string, string, bool, error) {
	globalDir := filepath.Dir(configuration.Paths.GlobalSettings)
	path := filepath.Join(globalDir, name)
	content, present, err := readPromptFile(nil, path, "")
	return content, path, present, err
}

// readPromptFile reads one prompt source. A rooted source is confined to its
// os.Root; an unrooted source is an absolute path (global user files). The
// display base prefixes the path in boundary labels.
func readPromptFile(
	root *os.Root,
	rel string,
	base string,
) (string, bool, error) {
	var file *os.File
	var err error
	if root != nil {
		file, err = root.Open(rel)
	} else {
		file, err = os.Open(rel)
	}
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("app: open %s: %w", displayPath(base, rel), err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return "", false, fmt.Errorf("app: inspect %s: %w", displayPath(base, rel), err)
	}
	if !info.Mode().IsRegular() {
		return "", false, fmt.Errorf(
			"app: %s is not a regular file",
			displayPath(base, rel),
		)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxProjectPromptBytes+1))
	if err != nil {
		return "", false, fmt.Errorf("app: read %s: %w", displayPath(base, rel), err)
	}
	if len(data) > maxProjectPromptBytes {
		return "", false, fmt.Errorf(
			"app: %s exceeds %d bytes",
			displayPath(base, rel),
			maxProjectPromptBytes,
		)
	}
	if !utf8.Valid(data) {
		return "", false, fmt.Errorf(
			"app: %s is not valid UTF-8",
			displayPath(base, rel),
		)
	}
	content := strings.TrimSpace(string(data))
	return content, content != "", nil
}

func displayPath(base, rel string) string {
	if base == "" {
		return rel
	}
	return filepath.Join(base, rel)
}
