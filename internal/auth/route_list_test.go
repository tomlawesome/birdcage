package auth_test

import (
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/api"
)

// TestDashboardPathsCoverEveryRoute keeps the sign-in tests' hand-kept route
// list (dashboardPaths, dashboardPathsTestedElsewhere) in step with the
// dashboard API's own list, api.DashboardRoutePaths (#210).
func TestDashboardPathsCoverEveryRoute(t *testing.T) {
	routes := api.DashboardRoutePaths()
	if len(routes) < 16 {
		t.Fatalf("api.DashboardRoutePaths() has %d routes, want at least 16", len(routes))
	}
	concrete := func(route string) string { return strings.ReplaceAll(route, "{id}", "scanner-a") }

	inRoutes := map[string]bool{}
	listed := map[string]bool{}
	for _, p := range dashboardPaths {
		listed[strings.SplitN(p, "?", 2)[0]] = true
	}
	for _, route := range routes {
		inRoutes[route] = true
		inRoutes[concrete(route)] = true
		_, elsewhere := dashboardPathsTestedElsewhere[route]
		if !listed[concrete(route)] && !elsewhere {
			t.Errorf("dashboard route %s is in neither list: add it to dashboardPaths or to dashboardPathsTestedElsewhere with the test that covers it", route)
		}
	}
	for _, p := range dashboardPaths {
		if base := strings.SplitN(p, "?", 2)[0]; !inRoutes[base] {
			t.Errorf("dashboardPaths entry %s matches no dashboard route (removed or renamed?)", p)
		}
	}
	for route, reason := range dashboardPathsTestedElsewhere {
		if !inRoutes[route] {
			t.Errorf("dashboardPathsTestedElsewhere key %s is not a dashboard route", route)
		}
		if listed[concrete(route)] {
			t.Errorf("%s is in both dashboardPaths and dashboardPathsTestedElsewhere", route)
		}
		if reason == "" {
			t.Errorf("dashboardPathsTestedElsewhere[%s] has no reason", route)
		}
	}
}
