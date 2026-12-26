package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The demo on the website is this program, compiled for a browser. What only the demo
// needs must not be in any other build. Every other build has what is too large for the
// demo, see heavy.go.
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
		for name, onlyDemo := range map[string]bool{"demo": true, "saml": false, "importing": false} {
			want := platform.demo == onlyDemo
			if got := slices.Contains(strings.Fields(string(packages)), "github.com/Sealos/plotgres/internal/"+name); got != want {
				t.Errorf("%s/%s has the package %s: %t, want %t", platform.os, platform.architecture, name, got, want)
			}
		}
	}
}
