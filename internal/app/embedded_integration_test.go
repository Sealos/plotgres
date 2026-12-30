//go:build integration

package app

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/testdb"
)

func embed(t *testing.T, failed func(error)) (*Embedded, *lockedBuffer) {
	t.Helper()
	logs := &lockedBuffer{}
	e, err := Embed(config.Config{
		DatabaseURL: config.NewSecret([]byte(testdb.New(t))), DatabaseSchema: testdb.Schema(), EncryptionKey: config.NewSecret(make([]byte, 32)),
		PublicAddress: address.MustParse("http://localhost/analytics"), Getenv: config.Getenv, ExportRows: 1, ExportMegabytes: 1, HistoryDays: 1, HistoryRows: 1,
		AuditDays: 1, ResultMegabytes: 1, ResultTotalMegabytes: 1, ResultDays: 1, VersionDays: 1, VersionCount: 1,
	}, Host{Logger: slog.New(slog.NewJSONHandler(logs, nil)), Failed: failed})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := e.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	return e, logs
}

// A panic outside of a request would end the application.
func TestAPanicEndsOnlyPlotgres(t *testing.T) {
	t.Parallel()
	failed := make(chan error, 1)
	e, logs := embed(t, func(err error) { failed <- err })
	other, _ := embed(t, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.guard.Wrap(func() { panic("a mistake") })()
	}()
	<-done
	if err := <-failed; !strings.Contains(err.Error(), "a mistake") || !errors.Is(e.Ready(t.Context()), err) {
		t.Errorf("the application is told of %v", err)
	}
	if !strings.Contains(logs.String(), "embedded_integration_test.go") {
		t.Errorf("the log does not say where it was: %s", logs)
	}
	for instance, want := range map[*Embedded]int{e: http.StatusServiceUnavailable, other: http.StatusOK} {
		w := httptest.NewRecorder()
		instance.ServeHTTP(w, httptest.NewRequest("GET", "/analytics/readyz", nil))
		if w.Code != want {
			t.Errorf("/readyz = %d, want %d", w.Code, want)
		}
	}
}

// Some frameworks catch every panic, also the one that tells net/http to cut an answer off. Then a part of a file must not look
// like all of it.
func TestAnAnswerThatWasCutOffDoesNotLookWhole(t *testing.T) {
	t.Parallel()
	e, _ := embed(t, nil)
	e.handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "a part")
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})
	web := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { _ = recover() }()
		e.ServeHTTP(w, r)
	}))
	web.EnableHTTP2 = true
	web.StartTLS()
	defer web.Close()
	for _, version := range []int{1, 2} {
		transport := web.Client().Transport.(*http.Transport).Clone()
		transport.Protocols = new(http.Protocols)
		transport.Protocols.SetHTTP1(version == 1)
		transport.Protocols.SetHTTP2(version == 2)
		response, err := (&http.Client{Transport: transport}).Get(web.URL + "/analytics/file")
		if err != nil {
			continue // Nothing arrived, which is as good.
		}
		content, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err == nil || response.ProtoMajor != version {
			t.Errorf("with %s, %q looks whole", response.Proto, content)
		}
	}
}

// HTTP/2 ends a request at the write timeout of the server, also if nothing was written yet.
func TestTheStartCanTakeLongerThanTheHostWaits(t *testing.T) {
	t.Parallel()
	e, _ := embed(t, nil)
	e.opened = make(chan struct{})
	time.AfterFunc(300*time.Millisecond, func() { close(e.opened) })
	web := httptest.NewUnstartedServer(e)
	web.Config.WriteTimeout = 100 * time.Millisecond
	web.EnableHTTP2 = true
	web.StartTLS()
	defer web.Close()
	response, err := web.Client().Get(web.URL + "/analytics/api/account")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || response.ProtoMajor != 2 {
		t.Errorf("%s with %s", response.Status, response.Proto)
	}
}
