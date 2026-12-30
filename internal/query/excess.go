package query

import (
	"slices"
	"strings"
)

// Excess is a sort of rights that a role which should only read does not need. ADR 68 says what belongs to which, and what
// counts at all.
type Excess string

// The sorts of excess rights.
const (
	// ExcessServer can take over the database server, and so includes all others. Without AllowServerPrograms, the connection
	// is refused.
	ExcessServer Excess = "controls_server"
	// ExcessData can change or delete rows.
	ExcessData Excess = "changes_data"
	// ExcessObjects can create something, such as tables, databases or roles.
	ExcessObjects Excess = "creates_objects"
	// ExcessOther is the rest, such as stopping the queries of others or reading files of the server.
	ExcessOther Excess = "other"
)

// ExcessKinds has every sort, the worst first.
var ExcessKinds = []Excess{ExcessServer, ExcessData, ExcessObjects, ExcessOther}

// excessOfAttribute leaves out BYPASSRLS, with which a role only reads more.
var excessOfAttribute = map[string]Excess{
	"SUPERUSER": ExcessServer, "CREATEROLE": ExcessObjects, "CREATEDB": ExcessObjects, "REPLICATION": ExcessOther,
}

// excessOfPrivilege is for tables, schemas and databases. CONNECT is not there: without it, nobody could read.
var excessOfPrivilege = map[string]Excess{
	"INSERT": ExcessData, "UPDATE": ExcessData, "DELETE": ExcessData, "TRUNCATE": ExcessData,
	// A trigger runs with the rights of whoever writes to the table.
	"CREATE": ExcessObjects, "TEMPORARY": ExcessObjects, "TRIGGER": ExcessObjects, "REFERENCES": ExcessObjects,
	"MAINTAIN": ExcessOther,
}

// excessOfMember is for the roles of PostgreSQL.
func excessOfMember(role string) (Excess, bool) {
	switch role {
	case "pg_execute_server_program", "pg_write_server_files":
		return ExcessServer, true
	case "pg_write_all_data":
		return ExcessData, true
	case "pg_read_all_data", "pg_monitor", "pg_read_all_stats": // They only read.
		return "", false
	}
	return ExcessOther, true
}

// excess returns the sorts that a right belongs to. createsAnyRole is whether CREATEROLE leads to every role, see access.go.
func (r Right) excess(createsAnyRole bool) (found []Excess) {
	add := func(sort Excess, counts bool) {
		if counts {
			found = append(found, sort)
		}
	}
	switch r.Kind {
	case RightAttribute:
		sort, counts := excessOfAttribute[r.Can[0]]
		if r.Can[0] == "CREATEROLE" && createsAnyRole {
			sort = ExcessServer
		}
		add(sort, counts)
	case RightMember:
		add(excessOfMember(r.Can[0]))
	case RightOwner:
		add(ExcessData, true) // It can delete what it owns, with everything in it.
	case RightDatabase, RightSchema, RightTable:
		for _, privilege := range r.Can {
			sort, counts := excessOfPrivilege[privilege]
			add(sort, counts)
		}
	case RightSequence:
		add(ExcessOther, true)
	case RightFileFunction:
		for _, function := range r.Objects {
			if strings.HasPrefix(function, "pg_read_") {
				add(ExcessOther, true)
			} else {
				add(ExcessServer, true)
			}
		}
	case RightFunction:
		// Somebody gave exactly this function, and nobody but a person can know whether it does more than read.
	}
	return found
}

// excessOf returns the sorts that these rights belong to, the worst first.
func excessOf(rights []Right, createsAnyRole bool) []Excess {
	has := map[Excess]bool{}
	for _, right := range rights {
		for _, sort := range right.excess(createsAnyRole) {
			// PostgreSQL itself gives everybody some rights, such as temporary tables. It never gives these two.
			if right.Source != FromPublic || sort == ExcessServer || sort == ExcessData {
				has[sort] = true
			}
		}
	}
	if has[ExcessServer] {
		return []Excess{ExcessServer}
	}
	return slices.DeleteFunc(slices.Clone(ExcessKinds), func(sort Excess) bool { return !has[sort] })
}
