package access

import (
	"testing"

	"github.com/Sealos/plotgres/internal/server"
)

func TestEffectiveLevel(t *testing.T) {
	const noGrant Level = ""
	tests := []struct {
		byDefault, grant      Level
		administrator, editor Level
		viewer                Level
	}{
		{None, noGrant, SQL, None, None},
		{View, noGrant, SQL, View, View},
		{Explore, noGrant, SQL, Explore, View},
		{SQL, noGrant, SQL, SQL, View},
		{None, View, SQL, View, View},
		{None, SQL, SQL, SQL, View},
		{View, Explore, SQL, Explore, View},
		// A grant can also take access away.
		{SQL, None, SQL, None, None},
		{SQL, View, SQL, View, View},
	}
	for _, test := range tests {
		var grant *Level
		if test.grant != noGrant {
			grant = &test.grant
		}
		for role, want := range map[server.Role]Level{
			server.RoleAdministrator: test.administrator, server.RoleEditor: test.editor, server.RoleViewer: test.viewer, "": None,
		} {
			if got := Effective(role, test.byDefault, grant); got != want {
				t.Errorf("Effective(%q, default %s, grant %q) = %s, want %s", role, test.byDefault, test.grant, got, want)
			}
		}
	}
}

func TestCheck(t *testing.T) {
	for level, want := range map[Level]error{None: ErrNotFound, "unknown": ErrNotFound, View: ErrForbidden, Explore: nil, SQL: nil} {
		if got := level.Check(Explore); got != want { //nolint:errorlint // The exact values.
			t.Errorf("%s.Check(explore) = %v, want %v", level, got, want)
		}
	}
	if SQL.Allows("unknown") {
		t.Error("an unknown level is allowed")
	}
}
