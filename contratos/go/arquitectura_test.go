package contratos

import (
	"os/exec"
	"strings"
	"testing"
)

// Si alguien importa PostgreSQL, HTTP o un proveedor desde el núcleo, la compilación se pone roja.
func TestElNucleoSoloUsaLaLibreriaEstandar(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	if deps := strings.Fields(string(out)); len(deps) != 1 || deps[0] != "contratos" {
		t.Fatalf("dependencias ajenas en el núcleo: %v", deps)
	}
}
