package questions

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
		in, err := readContent(document)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if err := in.validate(); err != nil {
			t.Errorf("%s cannot be restored: %v", path, err)
		}
		again, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		versionstest.WantKept(t, path, document, again)
	}
}

func TestSettingsThatAVersionDoesNotKnow(t *testing.T) {
	t.Parallel()
	in, err := readContent([]byte(`{"name": "A", "kind": "sql", "sql": "SELECT 1", "parameters": [], "visualization": {"type": "bar"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if v := in.Visualization; v.Combine != "none" || v.NumberStyle != "auto" || v.DateStyle != "auto" {
		t.Errorf("the settings that are missing are %+v", v)
	}
}
