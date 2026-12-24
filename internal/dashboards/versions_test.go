package dashboards

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sealos/plotgres/internal/versions/versionstest"
)

// The documents are as an earlier Plotgres wrote them. They are in the databases of people, so they never change.
func TestDocumentsOfEarlierVersions(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("testdata/versions/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("%d documents: %v", len(paths), err)
	}
	for _, path := range paths {
		document, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		c, err := readContent(document)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if err := validateFilters(c.Filters); err != nil {
			t.Errorf("%s cannot be restored: %v", path, err)
		}
		again, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		versionstest.WantKept(t, path, document, again)
	}
}
