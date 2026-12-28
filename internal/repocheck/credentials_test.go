package repocheck

import (
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var credentialEnvName = regexp.MustCompile(`_(API_KEY|TOKEN|SECRET|PASSWORD)$`)

// requiresIntegration reports whether a //go:build expression is false for
// every assignment of its other tags while the integration tag is off.
func requiresIntegration(expr constraint.Expr) bool {
	var tags []string
	expr.Eval(func(tag string) bool {
		if tag != "integration" {
			tags = append(tags, tag)
		}
		return false
	})
	for mask := 0; mask < 1<<len(tags); mask++ {
		satisfied := expr.Eval(func(tag string) bool {
			for i, name := range tags {
				if name == tag {
					return mask&(1<<i) != 0
				}
			}
			return false
		})
		if satisfied {
			return false
		}
	}
	return true
}

// credentialRead names the credential an os.Getenv or os.LookupEnv call
// reads: a literal ending in _API_KEY, _TOKEN, _SECRET or _PASSWORD, or a
// config.Env…APIKey constant. It returns "" for any other call.
func credentialRead(call *ast.CallExpr) string {
	fun, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) != 1 {
		return ""
	}
	if pkg, ok := fun.X.(*ast.Ident); !ok || pkg.Name != "os" || (fun.Sel.Name != "Getenv" && fun.Sel.Name != "LookupEnv") {
		return ""
	}
	switch arg := call.Args[0].(type) {
	case *ast.BasicLit:
		if name, err := strconv.Unquote(arg.Value); err == nil && credentialEnvName.MatchString(name) {
			return name
		}
	case *ast.SelectorExpr:
		if pkg, ok := arg.X.(*ast.Ident); ok && pkg.Name == "config" && strings.HasSuffix(arg.Sel.Name, "APIKey") {
			return "config." + arg.Sel.Name
		}
	}
	return ""
}

func TestDefaultTestsReadNoCredentials(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	walkRepo(t, root, func(rel, path string) error {
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		for _, group := range file.Comments {
			if group.Pos() >= file.Package {
				break
			}
			for _, comment := range group.List {
				if expr, err := constraint.Parse(comment.Text); err == nil && requiresIntegration(expr) {
					return nil
				}
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok {
				if name := credentialRead(call); name != "" {
					t.Errorf("%s:%d reads credential %s in a default test; use a fake, or move it to a //go:build integration file gated on an explicit opt-in variable", rel, fset.Position(call.Pos()).Line, name)
				}
			}
			return true
		})
		return nil
	})
}
