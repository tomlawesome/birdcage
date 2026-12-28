package auth_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// goSource is one parsed non-test Go file, with its path from the
// repository root.
type goSource struct {
	path string
	file *ast.File
}

func productSources(t *testing.T) []goSource {
	t.Helper()
	root := filepath.Join("..", "..")
	var out []goSource
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "node_modules" || n == "testdata" || (strings.HasPrefix(n, ".") && n != "..") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out = append(out, goSource{filepath.ToSlash(rel), f})
		return nil
	})
	if err != nil {
		t.Fatalf("read the source: %v", err)
	}
	return out
}

// importName is the name file uses for the package at importPath, or "".
func importName(file *ast.File, importPath string) string {
	for _, imp := range file.Imports {
		if p, err := strconv.Unquote(imp.Path.Value); err != nil || p != importPath {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name
		}
		return path.Base(importPath)
	}
	return ""
}

// uses reports whether node mentions pkg.name.
func uses(node ast.Node, pkg, name string) (found bool) {
	ast.Inspect(node, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == name {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == pkg {
				found = true
			}
		}
		return !found
	})
	return found
}

func mentions(node ast.Node, name string) (found bool) {
	ast.Inspect(node, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
		}
		return !found
	})
	return found
}

// T12, first half: only internal/auth builds a keyring, so no other package
// can open a sign-in store without the floor.
func TestOnlyInternalAuthBuildsAKeyring(t *testing.T) {
	const persistPath = "github.com/tomlawesome/gauntlet/persist"
	inAuth := false
	for _, src := range productSources(t) {
		pkg := importName(src.file, persistPath)
		if pkg == "" {
			continue
		}
		if pkg == "." {
			t.Errorf("%s dot-imports persist, which hides where a keyring is built", src.path)
		}
		for _, name := range []string{"NewKeyring", "Encrypt"} {
			if !uses(src.file, pkg, name) {
				continue
			}
			if path.Dir(src.path) != "internal/auth" {
				t.Errorf("%s uses persist.%s; only internal/auth may", src.path, name)
			} else {
				inAuth = true
			}
		}
	}
	if !inAuth {
		t.Error("found no keyring built in internal/auth: this check is not reading the source it should")
	}
}

// T12, second half: ResealOld is called from the `auth reseal` command and
// nowhere else. The call must be in cmd/birdcage, in a function reached only
// through runAuth, and not through `auth reset`.
func TestOnlyTheAuthResealCommandCallsResealOld(t *testing.T) {
	const authPath = "github.com/tomlawesome/birdcage/internal/auth"
	var callers []string
	cmdFuncs := map[string]*ast.FuncDecl{}
	for _, src := range productSources(t) {
		pkg := importName(src.file, authPath)
		for _, decl := range src.file.Decls {
			fn, isFunc := decl.(*ast.FuncDecl)
			if isFunc && path.Dir(src.path) == "cmd/birdcage" {
				cmdFuncs[fn.Name.Name] = fn
			}
			if path.Dir(src.path) == "internal/auth" {
				if isFunc && fn.Body != nil && mentions(fn.Body, "ResealOld") {
					t.Errorf("%s: %s calls ResealOld; the server must never re-seal old data", src.path, fn.Name.Name)
				}
				continue
			}
			if pkg == "" || !uses(decl, pkg, "ResealOld") {
				continue
			}
			if !isFunc || path.Dir(src.path) != "cmd/birdcage" {
				t.Errorf("%s uses auth.ResealOld outside the auth reseal command", src.path)
				continue
			}
			callers = append(callers, fn.Name.Name)
		}
	}
	if len(callers) != 1 {
		t.Fatalf("functions calling auth.ResealOld = %q, want exactly one, in the auth reseal command", callers)
	}

	seen := []string{}
	for queue := callers; len(queue) > 0; {
		name := queue[0]
		queue = queue[1:]
		if name == "runAuth" || slices.Contains(seen, name) {
			continue
		}
		seen = append(seen, name)
		if name == "main" || name == "runAuthResetCommand" {
			t.Errorf("%s reaches auth.ResealOld without going through `birdcage auth reseal`", name)
			continue
		}
		reached := false
		for other, fn := range cmdFuncs {
			if other != name && fn.Body != nil && mentions(fn.Body, name) {
				queue, reached = append(queue, other), true
			}
		}
		if !reached {
			t.Errorf("%s reaches auth.ResealOld but nothing in cmd/birdcage calls it, so it is not run by runAuth", name)
		}
	}
}
