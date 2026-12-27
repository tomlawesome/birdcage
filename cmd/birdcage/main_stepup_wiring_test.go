package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"testing"

	"github.com/tomlawesome/gauntlet/gauntlettest"
)

// TestMain makes every password hash this test binary creates cheap (gauntlet
// ADR-0020). The tests that run the built binary use their own process.
func TestMain(m *testing.M) {
	gauntlettest.UseCheapPasswordHashes(m)
	code := m.Run()
	removeUsageBinary()
	os.Exit(code)
}

// Issue #49 slice 2b follow-up: the server as main.go builds it must have a
// step-up on DELETE /api/admin/alerts/protected (the route answers 503 with
// none). main() builds the admin handler inline, behind the whole start-up
// (database, listeners, sign-in service), so no test can call that
// construction without a refactor. Until the builder gives it a seam (see
// the report: a small function, for example
// `newAdminHandler(database, runner, authService) http.Handler`, that main()
// calls and a test can call with a real auth.Service), this test reads
// main.go's syntax tree and fails if the admin handler is built without the
// sign-in service's StepUp, or through the step-up-less api.NewAdminHandler.
// It passes today: it guards the wiring that exists against a regression.
func TestMainWiresTheStepUpIntoTheAdminHandler(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}
	var withStepUp, bare int
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch sel.Sel.Name {
		case "NewAdminHandler":
			bare++
		case "NewAdminHandlerWithStepUp", "NewAdminHandlerWithKeep", "NewAdminHandlerWithPhoneAlerts":
			if len(call.Args) >= 4 {
				if arg, ok := call.Args[3].(*ast.SelectorExpr); ok && arg.Sel.Name == "StepUp" {
					withStepUp++
				}
			}
		}
		return true
	})
	if bare != 0 {
		t.Errorf("main.go builds the admin handler through NewAdminHandler (no step-up) %d time(s)", bare)
	}
	if withStepUp != 1 {
		t.Errorf("main.go builds the admin handler with the sign-in service's StepUp %d time(s), want exactly 1", withStepUp)
	}
}
