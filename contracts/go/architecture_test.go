package contracts

import (
	"os/exec"
	"strings"
	"testing"
)

// If someone imports PostgreSQL, HTTP or a provider from the core, compilation turns red.
func TestCoreUsesOnlyStandardLibrary(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	if deps := strings.Fields(string(out)); len(deps) != 1 || deps[0] != "contracts" {
		t.Fatalf("foreign dependencies in the core: %v", deps)
	}
}
