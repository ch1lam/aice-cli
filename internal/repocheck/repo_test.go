// Package repocheck holds repository-wide checks for rules that would
// otherwise live only in prose: package boundaries, approved dependencies,
// formatting, documentation links, credential-free default tests and README
// translation parity. A failure names the rule it enforces.
package repocheck

import (
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/ch1lam/aice-cli/"

// goPackage is one directory's non-test Go source.
type goPackage struct {
	dir     string // slash-separated, relative to the repository root
	name    string
	doc     bool
	imports map[string][]string // import path -> files importing it
	inits   []string
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repository root not found from %s: %v", root, err)
	}
	return root
}

// walkRepo visits the files of this module, skipping hidden, generated and
// fixture directories and nested modules such as evaluation task fixtures.
func walkRepo(t *testing.T, root string, visit func(rel, path string) error) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			rel, _ := filepath.Rel(root, path)
			return visit(filepath.ToSlash(rel), path)
		}
		if path == root {
			return nil
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == "jobs" || name == "testdata" || name == "node_modules" || name == "__pycache__" {
			return filepath.SkipDir
		}
		if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func loadPackages(t *testing.T, root string) map[string]*goPackage {
	t.Helper()
	packages := map[string]*goPackage{}
	fset := token.NewFileSet()
	walkRepo(t, root, func(_, path string) error {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		dir := filepath.ToSlash(rel)
		pkg := packages[dir]
		if pkg == nil {
			pkg = &goPackage{dir: dir, name: file.Name.Name, imports: map[string][]string{}}
			packages[dir] = pkg
		}
		pkg.doc = pkg.doc || file.Doc != nil && strings.HasPrefix(file.Doc.Text(), "Package "+file.Name.Name+" ")
		base := filepath.Base(path)
		for _, spec := range file.Imports {
			value, _ := strconv.Unquote(spec.Path.Value)
			pkg.imports[value] = append(pkg.imports[value], base)
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "init" {
				pkg.inits = append(pkg.inits, base)
			}
		}
		return nil
	})
	return packages
}

func within(dir, prefix string) bool {
	return dir == prefix || strings.HasPrefix(dir, prefix+"/")
}

// importRules are the package boundaries that keep control flow, wire
// formats and presentation at their owners. Paths are module-relative.
var importRules = []struct {
	pkg    string   // the package and its subpackages
	only   []string // when set, the only AICE packages it may import
	deny   []string // AICE packages (and subpackages) it may not import
	reason string
}{
	{pkg: "cmd/aice", only: []string{"internal/app", "internal/cli"}, reason: "cmd/aice is a minimal entry point; app owns assembly and cli owns exit codes"},
	{pkg: "internal/agent", only: []string{"internal/llm"}, reason: "the Agent Loop imports only llm; Guard, recorder and catalog are injected consumer-owned interfaces"},
	{pkg: "internal/provider", deny: []string{"internal/agent"}, reason: "providers own catalogs and credentials, not Loop control"},
	{pkg: "internal/api", deny: []string{"internal/agent"}, reason: "protocol adapters translate llm contracts, not Loop control"},
	{pkg: "internal/tui", deny: []string{"internal/agent", "internal/tool", "internal/session", "internal/provider", "internal/api", "internal/app"}, reason: "app translates Agent events into interaction types; TUI imports only canonical value types"},
	{pkg: "internal/acp", deny: []string{"internal/agent", "internal/session", "internal/app"}, reason: "ACP derives protocol state from interaction contracts"},
	{pkg: "internal/llm", deny: []string{"internal/agent", "internal/provider", "internal/api", "internal/app"}, reason: "llm owns canonical contracts consumed by everything else"},
}

// sdkOwners confines third-party SDK types to the package that translates them.
var sdkOwners = map[string][]string{
	"github.com/anthropics/anthropic-sdk-go":    {"internal/api/anthropic"},
	"github.com/openai/openai-go/v3":            {"internal/api/openairesponses", "internal/api/openaicompletions"},
	"github.com/modelcontextprotocol/go-sdk":    {"internal/mcpclient"},
	"github.com/coder/acp-go-sdk":               {"internal/acp"},
	"github.com/creativeprojects/go-selfupdate": {"internal/update"},
	"github.com/Masterminds/semver/v3":          {"internal/update"},
}

func TestPackageBoundaries(t *testing.T) {
	packages := loadPackages(t, repoRoot(t))
	for _, pkg := range packages {
		for path, files := range pkg.imports {
			if internal, ok := strings.CutPrefix(path, module); ok {
				for _, rule := range importRules {
					if !within(pkg.dir, rule.pkg) || within(internal, rule.pkg) {
						continue
					}
					denied := rule.only != nil && !slices.Contains(rule.only, internal)
					for _, d := range rule.deny {
						denied = denied || within(internal, d)
					}
					if denied {
						t.Errorf("%s (%s) imports %s: %s", pkg.dir, strings.Join(files, ", "), internal, rule.reason)
					}
				}
				continue
			}
			for sdk, owners := range sdkOwners {
				if (path == sdk || strings.HasPrefix(path, sdk+"/")) && !slices.ContainsFunc(owners, func(o string) bool { return within(pkg.dir, o) }) {
					t.Errorf("%s (%s) imports %s: SDK types stay in %v; translate at that boundary instead", pkg.dir, strings.Join(files, ", "), path, owners)
				}
			}
		}
	}
}

func TestNoInitAndNamedPackages(t *testing.T) {
	vague := []string{"core", "types", "services", "utils", "util", "helpers", "common", "misc"}
	for _, pkg := range loadPackages(t, repoRoot(t)) {
		if len(pkg.inits) > 0 {
			t.Errorf("%s: init() in %v; wire dependencies through constructors in internal/app", pkg.dir, pkg.inits)
		}
		if slices.Contains(vague, pkg.name) {
			t.Errorf("%s: package name %q names no responsibility", pkg.dir, pkg.name)
		}
		if pkg.name != "main" && !pkg.doc {
			t.Errorf("%s: missing a \"// Package %s ...\" comment stating what it owns", pkg.dir, pkg.name)
		}
	}
}

func TestGoFilesAreFormatted(t *testing.T) {
	root := repoRoot(t)
	walkRepo(t, root, func(rel, path string) error {
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		formatted, err := format.Source(src)
		if err != nil {
			return err
		}
		if string(formatted) != string(src) {
			t.Errorf("%s is not gofmt-formatted; run gofmt -w on it", rel)
		}
		return nil
	})
}
