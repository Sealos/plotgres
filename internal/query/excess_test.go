package query

import (
	"slices"
	"testing"
)

func TestExcessOfRights(t *testing.T) {
	right := func(kind RightKind, source Source, can ...string) Right {
		return Right{Kind: kind, Source: source, Can: can}
	}
	file := func(source Source, name string) Right {
		return Right{Kind: RightFileFunction, Source: source, Can: []string{"EXECUTE"}, Objects: []string{name}}
	}
	for name, test := range map[string]struct {
		rights []Right
		want   []Excess
	}{
		"nothing":                       {nil, nil},
		"what PostgreSQL gives to all":  {[]Right{right(RightDatabase, FromPublic, "CONNECT", "TEMPORARY"), right(RightSchema, FromPublic, "CREATE"), right(RightFunction, FromPublic, "EXECUTE")}, nil},
		"everybody may change data":     {[]Right{right(RightTable, FromPublic, "DELETE")}, []Excess{ExcessData}},
		"everybody may write files":     {[]Right{file(FromPublic, "lo_export(oid,text)")}, []Excess{ExcessServer}},
		"everybody may add triggers":    {[]Right{right(RightTable, FromPublic, "TRIGGER")}, nil},
		"through a group":               {[]Right{right(RightTable, FromGroup, "INSERT")}, []Excess{ExcessData}},
		"everything on a table":         {[]Right{right(RightTable, FromItself, "INSERT", "TRIGGER", "MAINTAIN")}, []Excess{ExcessData, ExcessObjects, ExcessOther}},
		"owner of a table":              {[]Right{right(RightOwner, FromItself, "TABLE")}, []Excess{ExcessData}},
		"its own temporary tables":      {[]Right{right(RightDatabase, FromItself, "TEMPORARY")}, []Excess{ExcessObjects}},
		"connecting elsewhere":          {[]Right{right(RightDatabase, FromItself, "CONNECT")}, nil},
		"a function given to it":        {[]Right{right(RightFunction, FromItself, "EXECUTE")}, nil},
		"sequences":                     {[]Right{right(RightSequence, FromItself, "USAGE")}, []Excess{ExcessOther}},
		"roles that only read":          {[]Right{right(RightMember, FromItself, "pg_read_all_data"), right(RightMember, FromItself, "pg_monitor"), right(RightAttribute, FromItself, "BYPASSRLS")}, nil},
		"reading files":                 {[]Right{right(RightMember, FromItself, "pg_read_server_files"), file(FromItself, "pg_read_file(text)")}, []Excess{ExcessOther}},
		"writing everywhere":            {[]Right{right(RightMember, FromItself, "pg_write_all_data")}, []Excess{ExcessData}},
		"programs":                      {[]Right{right(RightMember, FromGroup, "pg_execute_server_program")}, []Excess{ExcessServer}},
		"a superuser, whatever it owns": {[]Right{right(RightAttribute, FromItself, "SUPERUSER"), right(RightAttribute, FromItself, "CREATEDB"), right(RightOwner, FromItself, "TABLE")}, []Excess{ExcessServer}},
		"making roles":                  {[]Right{right(RightAttribute, FromItself, "CREATEROLE")}, []Excess{ExcessObjects}},
	} {
		if got := excessOf(test.rights, false); !slices.Equal(got, test.want) {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
	if got := excessOf([]Right{right(RightAttribute, FromItself, "CREATEROLE")}, true); !slices.Equal(got, []Excess{ExcessServer}) {
		t.Errorf("CREATEROLE before version 16: %q", got)
	}
}
