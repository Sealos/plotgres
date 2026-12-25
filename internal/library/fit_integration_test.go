//go:build integration

package library

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/testdb"
)

// The web app is tested with the same cases.
func TestFitOf(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("../../web/src/app/fitCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Search, Name string
		Fit          int
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases: %v", len(cases), err)
	}
	conn, err := pgx.Connect(t.Context(), testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	for _, test := range cases {
		// As in selectWith.
		words, got := strings.Fields(test.Search), 0
		err := conn.QueryRow(t.Context(), "SELECT "+fitOf("$1::text", "$2::text", "$3::text[]"), test.Name, strings.Join(words, " "), words).Scan(&got)
		if err != nil || got != test.Fit {
			t.Errorf("%q for %q: %d, %v, want %d", test.Name, test.Search, got, err, test.Fit)
		}
	}
}
