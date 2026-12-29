package publicapi

import (
	"bytes"
	"flag"
	"log/slog"
	"os"
	"testing"

	"github.com/Sealos/plotgres/internal/address"
)

var update = flag.Bool("update", false, "write openapi.json")

// The document in the repository is what people read, and shows in a review what changes for programs.
// To write it again: go test ./internal/publicapi -update
func TestOpenAPI(t *testing.T) {
	t.Parallel()
	made := New(slog.New(slog.DiscardHandler), address.Public{}, nil, nil, nil, nil, nil, nil, nil, nil).description()
	if *update {
		if err := os.WriteFile("openapi.json", made, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, made) {
		t.Error("openapi.json is not what the code says. Run: go test ./internal/publicapi -update")
	}
}
