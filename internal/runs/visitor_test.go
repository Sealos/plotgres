package runs

import (
	"fmt"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

func TestVisitorsLearnOnlyWhatIsListed(t *testing.T) {
	for code, want := range map[string]*server.APIError{
		"link_not_found": access.ErrLinkGone, "not_found": access.ErrLinkGone, "forbidden": access.ErrLinkGone, "sign_in_required": access.ErrLinkGone,
		"version_conflict": errChanged, "too_many_queries": ErrBusy, "shutting_down": ErrBusy, "query_timed_out": errCardSlow,
		"sql_error": errCardFailed, "refused_reads_metadata": errCardFailed, "data_server_authentication": errCardFailed, "password_unreadable": errCardFailed,
		"parameter_required": errCardFailed, "invalid_definition": errCardFailed, "internal_error": errCardFailed, "": errCardFailed, "a new one": errCardFailed,
	} {
		if got := toVisitor(code); got != want {
			t.Errorf("%q becomes %v", code, got)
		}
	}
}

func TestRecentAnswersHaveALimit(t *testing.T) {
	r := &recent{answers: map[string]*recentAnswer{}}
	add := func(key string) { r.add(key, &recentAnswer{result: result{bytes: maxSharedBytes}}) }
	for i := range 100 {
		add(fmt.Sprint(i))
		add(fmt.Sprint(i)) // The same again replaces the one before.
	}
	sum := 0
	for _, a := range r.answers {
		sum += a.size()
	}
	if r.bytes != sum || sum > recentBytes || len(r.answers) < 25 {
		t.Errorf("%d answers have %d bytes, counted as %d", len(r.answers), sum, r.bytes)
	}
	if r.find("99") == nil {
		t.Error("the newest answer is gone")
	}
}

// An answer that made room for others must not stay in memory until its time is over.
func TestForgottenAnswersAreFreed(t *testing.T) {
	r := &recent{answers: map[string]*recentAnswer{}}
	first := &recentAnswer{result: result{bytes: maxSharedBytes}}
	r.add("first", first)
	for i := 0; r.find("first") != nil; i++ { // Which one makes room is up to chance.
		r.add(fmt.Sprint(i), &recentAnswer{result: result{bytes: maxSharedBytes}})
	}
	if first.expiry.Stop() {
		t.Error("its timer still runs, and keeps it")
	}
}
