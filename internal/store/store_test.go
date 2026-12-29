package store

import (
	"testing"
	"time"
)

// The number of processors must not matter: a small server would get too few.
func TestNumberOfConnections(t *testing.T) {
	const url = "postgres://localhost/plotgres"
	for _, test := range []struct {
		url    string
		chosen []Options
		want   int32
	}{
		{url, nil, 20},
		{url, []Options{{Connections: 0}}, 20},
		{url, []Options{{Connections: 7}}, 7},
		{url + "?pool_max_conns=1", nil, 1},
		{url + "?pool_max_conns=1", []Options{{Connections: 0}}, 1},
	} {
		s, err := Open(t.Context(), test.url, "plotgres", test.chosen...) // It does not connect yet.
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Pool().Config().MaxConns; got != test.want {
			t.Errorf("%s with %v: %d connections instead of %d", test.url, test.chosen, got, test.want)
		}
		s.Close()
	}
}

// Connections that were opened for many people at once must not keep the memory of PostgreSQL for long.
func TestIdleConnectionsEnd(t *testing.T) {
	for url, want := range map[string]time.Duration{
		"postgres://localhost/plotgres":                            5 * time.Minute,
		"postgres://localhost/plotgres?pool_max_conn_idle_time=1h": time.Hour,
	} {
		s, err := Open(t.Context(), url, "plotgres") // It does not connect yet.
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Pool().Config().MaxConnIdleTime; got != want {
			t.Errorf("%s: %v instead of %v", url, got, want)
		}
		s.Close()
	}
}
