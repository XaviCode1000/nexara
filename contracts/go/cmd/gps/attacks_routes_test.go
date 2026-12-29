package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestAttacksCaseTableMatchesSource makes a new route without a case in
// TestAttacks turn red: the case table must name exactly the routes the API
// source registers.
func TestAttacksCaseTableMatchesSource(t *testing.T) {
	root := contractsRoot(t)
	src, err := os.ReadFile(filepath.Join(root, "go", "api", "api.go"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`\{"((GET|POST|DELETE|PUT|PATCH) /api/[^"]+)"`)
	var registered []string
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		registered = append(registered, m[1])
	}
	if len(registered) == 0 {
		t.Fatal("no registered routes found in api.go")
	}
	for _, pattern := range registered {
		if _, ok := attacksRoutes[pattern]; !ok {
			t.Errorf("route %q registered in api.go has no case in attacksRoutes: add it to TestAttacks", pattern)
		}
	}
	if len(registered) != len(attacksRoutes) {
		t.Errorf("api.go registers %d routes, attacksRoutes has %d (%v)", len(registered), len(attacksRoutes), registered)
	}
	if strings.Count(string(src), "mux.HandleFunc(") != 1 {
		t.Errorf("api.go registers routes outside s.routes(); Handler and Routes must share one list")
	}
}
