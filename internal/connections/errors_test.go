package connections

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/Sealos/plotgres/internal/query"
)

func TestFailureNamesTheTimeZone(t *testing.T) {
	got := Failure(fmt.Errorf("check: %w", query.ErrTimeZone))
	if got == nil || got.Status != http.StatusUnprocessableEntity || got.Code != "data_server_time_zone" ||
		got.Message != "The data server does not know this time zone; choose one from its pg_timezone_names view." {
		t.Errorf("failure = %+v", got)
	}
}
