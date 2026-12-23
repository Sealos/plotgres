package query

import (
	"os"
	"strings"
	"testing"
)

// Whoever has a role that is refused has to learn what to do instead.
func TestRefusedRolesLeadToTheGuide(t *testing.T) {
	for _, reason := range []RefusalReason{RefusedMetadata, RefusedServerFiles, RefusedServerPrograms, RefusedIdentity} {
		if text := (&RefusedError{reason, "owner"}).Error(); !strings.Contains(text, `"owner"`) || !strings.Contains(text, "create a role that can only read") ||
			!strings.Contains(text, roleGuide+" ") {
			t.Errorf("%s: %s", reason, text)
		}
	}
	guide, err := os.ReadFile("../../docs/security.md")
	if err != nil {
		t.Fatal(err)
	}
	_, anchor, _ := strings.Cut(roleGuide, "#")
	// An anchor is the heading in lower case, with hyphens for the spaces.
	if text := strings.ReplaceAll(strings.ToLower(string(guide)), " ", "-"); !strings.Contains(text, "\n##-"+anchor+"\n") {
		t.Errorf("the guide has no heading for #%s", anchor)
	}
}
