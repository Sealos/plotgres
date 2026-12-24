package store

import "testing"

// The number of processors must not matter: a small server would get too few.
func TestNumberOfConnections(t *testing.T) {
	const url = "postgres://localhost/plotgres"
	for _, test := range []struct {
		url    string
		chosen []int32
		want   int32
	}{
		{url, nil, 20},
		{url, []int32{0}, 20},
		{url, []int32{7}, 7},
		{url + "?pool_max_conns=1", nil, 1},
		{url + "?pool_max_conns=1", []int32{0}, 1},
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
