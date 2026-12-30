//go:build integration

package query

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// rights returns what Rights finds, without what PostgreSQL gives every role in every new database.
func (d *database) rights(m *Manager) RightsReport {
	d.t.Helper()
	report, err := m.Rights(d.t.Context(), d.conn)
	if err != nil {
		d.t.Fatal(err)
	}
	return report
}

func describeRight(r Right) string {
	text := string(r.Kind) + " " + strings.Join(r.Can, ",")
	if len(r.Objects) > 0 {
		text += " on " + strings.Join(r.Objects, ",")
	}
	return text + " from " + string(r.Source)
}

// closed takes away what PostgreSQL gives everybody. The other databases of the server are shared by all tests, and stay out.
func (d *database) closed() {
	d.t.Helper()
	d.exec("REVOKE TEMPORARY, CONNECT ON DATABASE "+quoteName(d.name)+" FROM PUBLIC", "GRANT CONNECT ON DATABASE "+quoteName(d.name)+" TO "+d.reader, "REVOKE CREATE ON SCHEMA public FROM PUBLIC",
		"GRANT USAGE ON SCHEMA public TO "+d.reader)
}

func (d *database) without(rights []Right) (found []string) {
	for _, r := range rights {
		if r.Kind == RightDatabase && r.Source == FromPublic && slices.Equal(r.Can, []string{"CONNECT"}) {
			continue
		}
		found = append(found, describeRight(r))
	}
	return found
}

// The SQL of each right really takes it away, and nothing is left. That is the only thing that matters about it.
func TestTheSQLTakesTheRightAway(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		setup []string // %r is the reader, %g a group and %h a group of that group
		want  []string
		// second is whether to run GroupSQL.
		second bool
	}{
		"nothing":                      {nil, nil, false},
		"insert":                       {[]string{"GRANT INSERT, SELECT, DELETE ON sales TO %r"}, []string{"table INSERT,DELETE on public.sales from itself"}, false},
		"one column":                   {[]string{"GRANT UPDATE (a), INSERT (b) ON sales TO %r"}, []string{"table INSERT,UPDATE on public.sales from itself"}, false},
		"several tables together":      {[]string{"GRANT INSERT ON sales, " + `"Odd ""name"""` + " TO %r"}, []string{`table INSERT on public."Odd ""name""",public.sales from itself`}, false},
		"through a group":              {[]string{"GRANT INSERT ON sales TO %g", "GRANT %g TO %r"}, []string{"table INSERT on public.sales from group"}, false},
		"through a group, for all":     {[]string{"GRANT INSERT ON sales TO %g", "GRANT %g TO %r"}, []string{"table INSERT on public.sales from group"}, true},
		"through a group of a group":   {[]string{"GRANT INSERT ON sales TO %h", "GRANT %h TO %g", "GRANT %g TO %r"}, []string{"table INSERT on public.sales from group"}, false},
		"by switching the role only":   {[]string{"ALTER ROLE %r NOINHERIT", "GRANT INSERT ON sales TO %g", "GRANT %g TO %r"}, []string{"table INSERT on public.sales from group"}, false},
		"through PUBLIC":               {[]string{"GRANT INSERT ON sales TO PUBLIC"}, []string{"table INSERT on public.sales from public"}, false},
		"schema of everybody":          {[]string{"GRANT CREATE ON SCHEMA public TO PUBLIC"}, []string{"schema CREATE on public from public"}, false},
		"temporary tables":             {[]string{"GRANT TEMPORARY ON DATABASE %d TO PUBLIC"}, []string{"database TEMPORARY on %d from public"}, false},
		"sequence":                     {[]string{"GRANT USAGE ON SEQUENCE numbers TO %r"}, []string{"sequence USAGE on public.numbers from itself"}, false},
		"function of its owner":        {[]string{"GRANT EXECUTE ON FUNCTION risky(integer) TO PUBLIC"}, []string{"function EXECUTE on public.risky(integer) from public"}, false},
		"owner of a table":             {[]string{"ALTER TABLE sales OWNER TO %r"}, []string{"owner TABLE on public.sales from itself"}, false},
		"owner through a group":        {[]string{"ALTER TABLE sales OWNER TO %g", "GRANT %g TO %r"}, []string{"owner TABLE on public.sales from group"}, false},
		"attributes":                   {[]string{"ALTER ROLE %r CREATEDB BYPASSRLS"}, []string{"attribute BYPASSRLS from itself", "attribute CREATEDB from itself"}, false},
		"attribute of a group":         {[]string{"ALTER ROLE %g BYPASSRLS", "GRANT %g TO %r"}, []string{"attribute BYPASSRLS from group"}, true},
		"superuser":                    {[]string{"ALTER ROLE %r SUPERUSER"}, []string{"attribute SUPERUSER from itself"}, false},
		"role of PostgreSQL":           {[]string{"GRANT pg_write_all_data TO %r"}, []string{"member pg_write_all_data from itself"}, false},
		"role of PostgreSQL, by group": {[]string{"GRANT pg_monitor TO %g", "GRANT %g TO %r"}, []string{"member pg_monitor from group"}, true},
		"files":                        {[]string{"GRANT EXECUTE ON FUNCTION pg_read_file(text) TO %r"}, []string{"file_function EXECUTE on pg_read_file(text) from itself"}, false},
		"given by somebody else":       {[]string{"GRANT INSERT ON sales TO %h WITH GRANT OPTION", "SET ROLE %h", "GRANT INSERT ON sales TO %r", "RESET ROLE"}, []string{"table INSERT on public.sales from itself"}, false},
		"may give it on":               {[]string{"GRANT INSERT ON sales TO %r WITH GRANT OPTION"}, []string{"table INSERT on public.sales from itself"}, false},
		"owner of a stored view":       {[]string{"ALTER TABLE stored OWNER TO %r"}, []string{"owner TABLE on public.stored from itself"}, false},
		"a group that only reads":      {[]string{"GRANT SELECT ON sales TO %g", "GRANT %g TO %r"}, nil, false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDatabase(t)
			d.closed()
			group, above, owner := d.role("group", ""), d.role("above", ""), d.role("owner", "")
			fill := strings.NewReplacer("%r", d.reader, "%g", group, "%h", above, "%d", d.name).Replace
			d.exec(`CREATE TABLE sales (a int, b int); CREATE TABLE "Odd ""name""" (a int); CREATE SEQUENCE numbers; CREATE MATERIALIZED VIEW stored AS SELECT 1 AS a;
				CREATE FUNCTION risky(integer) RETURNS integer LANGUAGE sql SECURITY DEFINER AS 'SELECT 1'; REVOKE EXECUTE ON FUNCTION risky FROM PUBLIC`)
			for _, sql := range test.setup {
				d.exec(fill(sql))
			}
			m := newManager(t, nil)
			report := d.rights(m)
			want := slices.Clone(test.want)
			for i := range want {
				want[i] = strings.ReplaceAll(want[i], "%d", d.name)
			}
			if got := d.without(report.Rights); report.Role != d.reader || !slices.Equal(got, want) {
				t.Fatalf("%s has %q, want %q", report.Role, got, want)
			}
			for _, r := range report.Rights {
				if r.Kind == RightDatabase && slices.Equal(r.Can, []string{"CONNECT"}) {
					continue
				}
				sql := strings.ReplaceAll(r.SQL, "new_owner", owner)
				if test.second {
					sql = r.GroupSQL
				}
				d.exec(sql)
			}
			if left := d.without(d.rights(m).Rights); len(left) > 0 {
				t.Errorf("after the SQL, it still has %q", left)
			}
		})
	}
}

// From version 16 on, a role can inherit from a group without being able to switch to it.
func TestRightsThatAreOnlyInherited(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	if d.version() < 160000 {
		t.Skip("memberships have no such option")
	}
	d.closed()
	group := d.role("group", "BYPASSRLS")
	d.exec("CREATE TABLE sales (a int)", "GRANT INSERT ON sales TO "+group, "GRANT "+group+" TO "+d.reader+" WITH INHERIT TRUE, SET FALSE",
		"GRANT pg_write_all_data TO "+d.reader+" WITH INHERIT TRUE, SET FALSE")
	m := newManager(t, nil)
	report := d.rights(m)
	if got, want := d.without(report.Rights), []string{"member pg_write_all_data from itself", "table INSERT on public.sales from group"}; !slices.Equal(got, want) {
		t.Fatalf("rights = %q, want %q", got, want)
	}
	for _, r := range report.Rights {
		if r.Kind != RightDatabase {
			d.exec(r.SQL)
		}
	}
	if left := d.without(d.rights(m).Rights); len(left) > 0 {
		t.Errorf("it still has %q", left)
	}
}

// The way to a role can need both: switching to one, and what that one inherits.
func TestRightsThatASwitchLeadsTo(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	if d.version() < 160000 {
		t.Skip("memberships have no such option")
	}
	d.closed()
	first, second := d.role("first", ""), d.role("second", "BYPASSRLS")
	d.exec("CREATE TABLE sales (a int)", "GRANT USAGE ON SCHEMA public TO "+first, "GRANT DELETE, SELECT ON sales TO "+second,
		"GRANT "+first+" TO "+d.reader+" WITH INHERIT FALSE, SET TRUE", "GRANT "+second+" TO "+first+" WITH INHERIT TRUE, SET FALSE")
	// PostgreSQL lets it.
	d.exec("SET SESSION AUTHORIZATION "+d.reader, "SET ROLE "+first, "DELETE FROM sales", "RESET ROLE", "RESET SESSION AUTHORIZATION")
	m := newManager(t, nil)
	report := d.rights(m)
	// Nobody inherits BYPASSRLS.
	if got, want := d.without(report.Rights), []string{"table DELETE on public.sales from group"}; !slices.Equal(got, want) || !slices.Equal(report.Excess, []Excess{ExcessData}) {
		t.Fatalf("rights = %q with %q, want %q", got, report.Excess, want)
	}
	for _, r := range report.Rights {
		if r.Kind == RightTable {
			d.exec(r.SQL)
		}
	}
	if left := d.without(d.rights(m).Rights); len(left) > 0 {
		t.Errorf("after the SQL, it still has %q", left)
	}
}

// The owner of a database is in pg_database_owner, which owns the schema public from version 15 on. Nobody can leave that role.
func TestRightsOfTheOwnerOfADatabase(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.closed()
	group := d.role("group", "")
	d.exec("GRANT " + group + " TO " + d.reader)
	database := "DATABASE " + quoteName(d.name) + " OWNER TO "
	t.Cleanup(func() { d.exec("ALTER " + database + "CURRENT_USER") })
	m := newManager(t, nil)
	for owner, source := range map[string]string{d.reader: "itself", group: "group"} {
		d.exec("ALTER " + database + owner)
		rights := d.rights(m).Rights
		if got, want := d.without(rights), []string{"owner DATABASE on " + d.name + " from " + source}; !slices.Equal(got, want) {
			t.Errorf("rights = %q, want %q", got, want)
		}
		for _, r := range rights {
			if r.SQL == "" {
				t.Errorf("%s has no SQL", describeRight(r))
			}
			if r.Kind == RightOwner {
				d.exec(strings.ReplaceAll(cmp.Or(r.GroupSQL, r.SQL), "new_owner", "CURRENT_USER"))
			}
		}
		d.exec("GRANT CONNECT ON DATABASE " + quoteName(d.name) + " TO " + d.reader) // The owner had it as the owner.
		if left := d.without(d.rights(m).Rights); len(left) > 0 {
			t.Errorf("it still has %q", left)
		}
	}
}

// Names are data of the database. Whoever may create a table there must not write the SQL that an administrator runs.
func TestNamesStayNamesInTheSQL(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.closed()
	name := `x"; DROP TABLE precious; --` + "\n" + `DROP TABLE precious; /*`
	begin := "group\n"
	if d.version() >= 190000 {
		begin = "group\t" // PostgreSQL refuses names of roles with several lines there. Those of tables can still have them.
	}
	group := begin + `"; DROP TABLE precious; -- ` + rand.Text()
	d.exec("CREATE TABLE precious (a int)", "CREATE TABLE "+quoteName(name)+" (a int)", "CREATE ROLE "+quoteName(group))
	t.Cleanup(func() {
		_, _ = d.admin.Exec(context.Background(), "DROP OWNED BY "+quoteName(group)+"; DROP ROLE "+quoteName(group))
	})
	d.exec("GRANT INSERT ON "+quoteName(name)+" TO PUBLIC, "+quoteName(group)+", "+d.reader, "GRANT "+quoteName(group)+" TO "+d.reader, "GRANT CREATE ON SCHEMA public TO "+quoteName(group))
	m := newManager(t, nil)
	for _, r := range d.rights(m).Rights {
		if r.Kind == RightDatabase {
			continue
		}
		for line := range strings.Lines(r.SQL + "\n" + r.GroupSQL) {
			if strings.HasPrefix(line, "--") && strings.Contains(line, begin) {
				t.Errorf("a comment has a name: %q", r.SQL)
			}
		}
		if r.GroupSQL != "" {
			d.exec(r.GroupSQL)
		}
		d.exec(r.SQL)
	}
	if left := d.without(d.rights(m).Rights); len(left) > 0 {
		t.Errorf("it still has %q", left)
	}
	d.exec("SELECT FROM precious")
}

// A connection that is refused has the most to say, and the reason comes along.
func TestRightsOfARefusedConnection(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("ALTER ROLE " + d.reader + " BYPASSRLS")
	d.conn.ExposeUserIdentity = true
	m := newManager(t, nil)
	if _, err := m.Check(t.Context(), d.conn); !errors.As(err, new(*RefusedError)) {
		t.Fatalf("the check found %v", err)
	}
	report := d.rights(m)
	refused := new(RefusedError)
	if !errors.As(report.Refusal, &refused) || refused.Reason != RefusedIdentity || len(report.Rights) == 0 || report.Rights[0].Can[0] != "BYPASSRLS" {
		t.Errorf("report = %+v", report)
	}
}

func TestManyRightsAreCut(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.closed()
	d.exec("CREATE TABLE sales (a int)", "GRANT DELETE ON sales TO "+d.reader, "GRANT CREATE ON SCHEMA public TO "+d.reader,
		fmt.Sprintf(`DO $$ BEGIN FOR i IN 1..%d LOOP EXECUTE format('CREATE SEQUENCE s%%s; GRANT USAGE ON SEQUENCE s%%s TO %s', i, i); END LOOP; END $$`, mostRights+5, d.reader))
	report := d.rights(newManager(t, nil))
	if !report.Cut {
		t.Error("nothing says that there are more")
	}
	if want := []Excess{ExcessData, ExcessObjects, ExcessOther}; !slices.Equal(report.Excess, want) {
		t.Errorf("the worst was cut off: %q, want %q", report.Excess, want)
	}

	// What everybody has fills the list, and counts for nothing itself.
	d.exec("REVOKE CREATE ON SCHEMA public FROM "+d.reader, "ALTER TABLE sales RENAME TO z_sales",
		fmt.Sprintf(`DO $$ BEGIN FOR i IN 1..%d LOOP EXECUTE format('DROP SEQUENCE s%%s; CREATE TABLE a%%s (a int); GRANT REFERENCES ON a%%s TO PUBLIC', i, i, i); END LOOP; END $$`, mostRights+5))
	report = d.rights(newManager(t, nil))
	if slices.ContainsFunc(report.Rights, func(r Right) bool { return slices.Contains(r.Can, "DELETE") }) {
		t.Fatal("the list has the right, so this tests nothing")
	}
	if want := []Excess{ExcessData}; !slices.Equal(report.Excess, want) {
		t.Errorf("what is not in the list is lost: %q, want %q", report.Excess, want)
	}
}

// What PostgreSQL itself gives to every role is no reason for a warning, in whatever version.
func TestExcessInRealDatabases(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	d.exec("CREATE TABLE sales (a int)", "GRANT SELECT ON sales TO "+d.reader, "CREATE FUNCTION risky() RETURNS integer LANGUAGE sql SECURITY DEFINER AS 'SELECT 1'")
	step := func(sql string, want ...Excess) {
		t.Helper()
		if sql != "" {
			d.exec(sql)
		}
		if report := d.rights(m); !slices.Equal(report.Excess, want) {
			t.Errorf("after %q: %q, want %q, from %+v", sql, report.Excess, want, report.Rights)
		}
	}
	step("")
	step("GRANT UPDATE (a) ON sales TO PUBLIC", ExcessData)
	step("REVOKE UPDATE (a) ON sales FROM PUBLIC")
	step("CREATE SCHEMA closed; CREATE TABLE closed.sales (a int); GRANT DELETE ON closed.sales TO PUBLIC, " + d.reader)
	step("GRANT USAGE ON SCHEMA closed TO "+d.reader, ExcessData)
	step("REVOKE USAGE ON SCHEMA closed FROM " + d.reader)
	step("GRANT CREATE ON SCHEMA public TO "+d.reader, ExcessObjects)
	step("GRANT pg_signal_backend TO "+d.reader, ExcessObjects, ExcessOther)
	makesRoles := []Excess{ExcessObjects, ExcessOther}
	if d.version() < 160000 {
		makesRoles = []Excess{ExcessServer}
	}
	step("ALTER ROLE "+d.reader+" CREATEROLE", makesRoles...)
	step("ALTER ROLE "+d.reader+" SUPERUSER", ExcessServer)
}

// Nobody waits for the regular check, so it leaves half of the connections to people.
func TestLookingAtRightsInTheBackgroundGoesLast(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.conn.MaxConnections = 2
	m := newManager(t, func(o *Options) { o.Wait, o.OwnWait = 50*time.Millisecond, 50*time.Millisecond })
	place, err := m.limits.acquire(t.Context(), m.patience(), claim{demands: m.backgroundDemands(d.conn), background: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Rights(InBackground(t.Context()), d.conn); !errors.As(err, new(*BusyError)) {
		t.Errorf("it did not wait for other background work: %v", err)
	}
	d.rights(m) // For a person, there is a place.
	place.release()
	if _, err := m.Rights(InBackground(t.Context()), d.conn); err != nil {
		t.Error(err)
	}
}
