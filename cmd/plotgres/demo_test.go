package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The demo on the website is this program, compiled for a browser. What only the demo
// needs must not be in any other build.
func TestOnlyTheBrowserBuildHasTheDemo(t *testing.T) {
	t.Parallel()
	for _, platform := range []struct {
		os, architecture string
		demo             bool
	}{{"linux", "amd64", false}, {"linux", "arm64", false}, {"darwin", "arm64", false}, {"js", "wasm", true}} {
		list := exec.CommandContext(t.Context(), "go", "list", "-deps", ".")
		list.Env = append(os.Environ(), "GOOS="+platform.os, "GOARCH="+platform.architecture, "CGO_ENABLED=0")
		// The error would hide what go says.
		list.Stderr = os.Stderr
		packages, err := list.Output()
		if err != nil {
			t.Fatalf("list the packages for %s: %v", platform.os, err)
		}
		if got := slices.Contains(strings.Fields(string(packages)), "github.com/Sealos/plotgres/internal/demo"); got != platform.demo {
			t.Errorf("%s/%s has the demo: %t, want %t", platform.os, platform.architecture, got, platform.demo)
		}
	}
}
