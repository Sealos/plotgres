package library

import (
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/server"
)

func TestMeasure(t *testing.T) {
	db, err := pgxpool.New(t.Context(), os.Getenv("PLOTGRES_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Service{db: db, logger: slog.Default()}
	var id string
	if err := db.QueryRow(t.Context(), "SELECT id::text FROM plotgres.users WHERE email = 'p7@example.com'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"revenue", "revenue 77", "paid", "s", "zzzz", "month customers warehouse", "person daily"} {
		var took []time.Duration
		size := 0
		for range 7 {
			r := httptest.NewRequest("GET", "/api/library/search?q="+url.QueryEscape(q), nil)
			r = r.WithContext(server.WithOwner(r.Context(), server.User{ID: id, Role: server.RoleEditor}))
			w := httptest.NewRecorder()
			start := time.Now()
			s.find(w, r)
			took = append(took, time.Since(start))
			if w.Code != 200 {
				t.Fatal(w.Body)
			}
			size = w.Body.Len()
		}
		slices.Sort(took)
		t.Logf("%-28s median %v, slowest %v, %d bytes", q, took[3].Round(time.Millisecond), took[6].Round(time.Millisecond), size)
	}
}
