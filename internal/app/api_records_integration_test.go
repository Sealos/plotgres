//go:build integration

package app

import (
	"net/http"
	"testing"
	"time"
)

// What is recorded for a request also after its client has gone has a time limit of its own. Otherwise somebody else's lock would
// keep the request, and Plotgres could not stop.
func TestRecordsDoNotWaitForEver(t *testing.T) {
	t.Parallel()
	slow := func(a *api, table string) {
		t.Helper()
		if _, err := a.metadata.Exec(t.Context(), `CREATE FUNCTION waits() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(300); RETURN NEW; END $$`); err != nil {
			t.Fatal(err)
		}
		if _, err := a.metadata.Exec(t.Context(), "CREATE TRIGGER waits BEFORE UPDATE ON plotgres."+table+" FOR EACH ROW EXECUTE FUNCTION waits()"); err != nil {
			t.Fatal(err)
		}
	}
	within := func(t *testing.T, request func()) {
		t.Helper()
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			request()
		}()
		select {
		case <-ended:
		case <-time.After(time.Minute):
			t.Error("the request still waits")
		}
	}
	t.Run("the size of an answer of a model", func(t *testing.T) {
		t.Parallel()
		a := newAPI(t)
		a.createItems()
		a.useModel()
		id := a.connection()
		a.admin.send("PUT", "/api/sql-help", aModel()).want(http.StatusOK)
		a.admin.send("PUT", "/api/connections/"+id, with(a.settings, "allow_sql_help", true, "password", nil)).want(http.StatusOK)
		slow(a, "sql_help_uses")
		within(t, func() {
			if last := a.admin.send("POST", "/api/connections/"+id+"/sql-help", askedForHelp).lastLine(); last["answer"] == nil {
				t.Errorf("the answer is %v", last)
			}
		})
	})
	t.Run("the use of an embed key", func(t *testing.T) {
		t.Parallel()
		p := newPortal(t)
		slow(p.api, "embed_keys")
		within(t, func() { p.ada().open().want(http.StatusOK) })
	})
}
