package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// ownClient is for tests in place of http.DefaultClient: each httptest.Server that closes also ends the idle connections of that
// one, and with it sometimes a request of another test that runs beside it.
var ownClient = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}

func TestInvalidConfigurationStopsStartup(t *testing.T) {
	err := run(t.Context(), nil, func(string) string { return "" }, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "PLOTGRES_DATABASE_URL is required") {
		t.Errorf("error = %v", err)
	}
}

func TestUnknownCommandShowsUsage(t *testing.T) {
	err := run(t.Context(), []string{"migrate"}, func(string) string { return "" }, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Errorf("error = %v", err)
	}
}

func TestVersionNeedsNoConfiguration(t *testing.T) {
	var output strings.Builder
	if err := run(t.Context(), []string{"version"}, func(string) string { return "" }, &output, io.Discard); err != nil {
		t.Fatal(err)
	}
	if output.String() != "development\n" {
		t.Errorf("output = %q", output.String())
	}
}

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/healthz" {
			t.Errorf("request = %s %s, want GET /healthz", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	address := strings.TrimPrefix(server.URL, "http://")
	check := func() error {
		return run(t.Context(), []string{"healthcheck"}, func(name string) string {
			return map[string]string{"PLOTGRES_LISTEN_ADDRESS": address}[name]
		}, io.Discard, io.Discard)
	}

	if err := check(); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	status = http.StatusInternalServerError
	if err := check(); err == nil {
		t.Error("no error from a failing server")
	}
	server.Close()
	if err := check(); err == nil {
		t.Error("no error without a server")
	}
}

func TestLocalAddress(t *testing.T) {
	tests := map[string]string{
		":8080":          "127.0.0.1:8080",
		"0.0.0.0:8080":   "127.0.0.1:8080",
		"[::]:8080":      "[::1]:8080",
		"10.0.0.5:8080":  "10.0.0.5:8080",
		"localhost:8080": "localhost:8080",
	}
	for listen, want := range tests {
		if got := localAddress(listen); got != want {
			t.Errorf("localAddress(%q) = %q, want %q", listen, got, want)
		}
	}
}

// Only a Node process can use it, so nobody else learns that it is there, and nothing starts without a pipe.
func TestInNodeNeedsAPipe(t *testing.T) {
	t.Parallel()
	if about, err := os.Stdin.Stat(); err != nil || about.Mode()&os.ModeCharDevice == 0 {
		t.Skip("the standard input of the tests is not /dev/null")
	}
	err := run(t.Context(), []string{inNode}, func(string) string { return "" }, io.Discard, io.Discard)
	if err == nil || err.Error() != usage {
		t.Errorf("the error is %v", err)
	}
	if strings.Contains(usage, inNode) {
		t.Error("it is in the usage")
	}
}
