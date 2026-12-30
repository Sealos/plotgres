package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The demo on the website is this program, compiled for a browser, and the npm package has it compiled for Node. What
// only one of them needs must not be in any other build. Every build but the demo has what is too large for that, see
// internal/app/heavy.go.
func TestOnlyBuildsForJavaScriptHaveTheirHosts(t *testing.T) {
	t.Parallel()
	for _, platform := range []struct {
		os, architecture, tags string
		javaScript             []string // Of the packages below, the ones that a build for JavaScript has.
	}{
		// The tag alone changes nothing.
		{"linux", "amd64", "nodehost", nil}, {"linux", "arm64", "", nil}, {"darwin", "arm64", "", nil},
		// The npm packages have these too, and start them with inNode.
		{"darwin", "amd64", "", nil}, {"windows", "amd64", "", nil}, {"windows", "arm64", "", nil},
		{"js", "wasm", "", []string{"jshost", "demo"}}, {"js", "wasm", "nodehost", []string{"jshost", "nodehost", "saml", "importing"}},
	} {
		list := exec.CommandContext(t.Context(), "go", "list", "-tags", platform.tags, "-deps", ".")
		list.Env = append(os.Environ(), "GOOS="+platform.os, "GOARCH="+platform.architecture, "CGO_ENABLED=0")
		// The error would hide what go says.
		list.Stderr = os.Stderr
		packages, err := list.Output()
		if err != nil {
			t.Fatalf("list the packages for %s: %v", platform.os, err)
		}
		wanted := platform.javaScript
		if platform.os != "js" {
			wanted = []string{"nodepipe", "saml", "importing"}
		}
		for _, name := range []string{"jshost", "demo", "nodehost", "nodepipe", "saml", "importing"} {
			want := slices.Contains(wanted, name)
			if got := slices.Contains(strings.Fields(string(packages)), "github.com/Sealos/plotgres/internal/"+name); got != want {
				t.Errorf("%s/%s with the tags %q has the package %s: %t, want %t", platform.os, platform.architecture, platform.tags, name, got, want)
			}
		}
	}
}
