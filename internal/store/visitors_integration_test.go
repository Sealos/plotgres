//go:build integration

package store

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/testdb"
)

// However many visitors there are, people who are signed in find a connection at once.
func TestVisitorsUseAPartOfThePool(t *testing.T) {
	for size, share := range map[string]int{"1": 1, "2": 1, "5": 2} {
		s := open(t, testdb.WithParameters(t, testdb.New(t), url.Values{"pool_max_conns": {size}}))
		visitor := ForVisitor(t.Context())
		acquire := func(ctx context.Context) *pgxpool.Conn {
			t.Helper()
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			conn, err := s.pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return conn
		}
		var held []*pgxpool.Conn
		for range share {
			held = append(held, acquire(visitor))
		}
		// Another visitor waits, and leaves nothing behind when they give up.
		short, cancel := context.WithTimeout(visitor, 50*time.Millisecond)
		if conn, err := s.pool.Acquire(short); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s connections: one more visitor gets %v, %v", size, conn, err)
		}
		cancel()
		if size != "1" {
			acquire(t.Context()).Release()
			acquire(ForEverybody(visitor)).Release()
		}
		for _, conn := range held {
			conn.Release()
		}
		// Every way to use the pool gives the places back.
		for range 3 * share {
			if err := s.pool.QueryRow(visitor, "SELECT 1").Scan(new(int)); err != nil {
				t.Fatal(err)
			}
			if _, err := s.pool.Exec(visitor, "SELECT 1/0"); err == nil {
				t.Fatal("no error")
			}
		}
		for range share {
			defer acquire(visitor).Release()
		}
	}
}
