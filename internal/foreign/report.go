package foreign

import (
	"fmt"
	"strings"

	"github.com/Sealos/plotgres/internal/query"
)

// State says how a Finding is.
type State string

// States.
const (
	OK      State = "ok"
	Warning State = "warning"
	Failed  State = "failed"
)

// Finding is one thing that a check looked at.
type Finding struct {
	State   State  `json:"state"`
	Message string `json:"message"`
	// Advice is what to do, for the administrator of a database.
	Advice string `json:"advice,omitempty"`
	// Detail is what PostgreSQL said. It can have an address and the name of a user.
	Detail string `json:"detail,omitempty"`
}

// Report is the result of a check.
type Report struct {
	// Works is whether at least one table can be read and nothing failed.
	Works    bool      `json:"works"`
	Findings []Finding `json:"findings"`
}

func (r *Report) add(state State, message, advice string) {
	r.Findings = append(r.Findings, Finding{State: state, Message: message, Advice: advice})
}

// missing reports what has to be there before a table can be read. It returns false if
// reading one is of no use.
func (r *Report) missing(f facts, name string, found []Server) bool {
	const again = "Run part 2 of the SQL in the database of this connection. If you did, look at its output: an error takes everything back."
	switch {
	case !f.installed && !f.available:
		r.add(Failed, "The database server does not have the extension postgres_fdw.",
			"Install the additional modules of PostgreSQL there, often a package named postgresql-contrib, or allow the extension in the settings of your provider.")
		return false
	case !f.installed:
		r.add(Failed, "The extension postgres_fdw is not installed in this database.", again)
		return false
	case len(found) == 0:
		r.add(Failed, fmt.Sprintf("This database has no foreign server %s.", name), again)
		return false
	}
	server := found[0]
	r.add(OK, fmt.Sprintf("The foreign server %s is there.", name), "")
	if server.mapped || server.mappedForAll {
		r.add(OK, fmt.Sprintf("It has a user mapping for %s.", f.role), "")
	} else {
		r.add(Failed, fmt.Sprintf("It has no user mapping for %s, the user of this connection.", f.role),
			"Run CREATE USER MAPPING for this user, as in part 2 of the SQL.")
	}
	switch {
	case server.Tables == 0:
		r.add(Failed, "It has no foreign tables.", "Run IMPORT FOREIGN SCHEMA, as in part 2 of the SQL.")
	case server.Readable == 0 && server.lacksSchema:
		r.add(Failed, fmt.Sprintf("%s may not use the schema of the foreign tables.", f.role), "Run both GRANT statements at the end of part 2 of the SQL.")
	case server.Readable == 0:
		r.add(Failed, fmt.Sprintf("%s may not read the foreign tables.", f.role), "Run GRANT SELECT, as at the end of part 2 of the SQL.")
	}
	return (server.mapped || server.mappedForAll) && server.Readable > 0
}

var advice = map[query.ForeignFailure]string{
	query.ForeignUnreachable: "Check the host and the port of the foreign server. They are used by the database server of this connection, " +
		"for which localhost is its own machine. A firewall between the two servers has to allow it.",
	query.ForeignAuthentication: "Compare the user and the password in the user mapping with those of the other server, and check that its pg_hba.conf allows them from this server.",
	query.ForeignTLS: "Check sslmode and sslrootcert of the foreign server. The file is on the database server of this connection, and the user that runs PostgreSQL there has to be able to read it. " +
		"With verify-full, the certificate has to be for the host as it is written there.",
	query.ForeignNoDatabase: "Check dbname of the foreign server, and run GRANT CONNECT on the other server, as in part 1 of the SQL.",
	query.ForeignTooMany:    "Raise CONNECTION LIMIT of the user on the other server, or lower the number of queries at once of this connection.",
	query.ForeignLost:       "Try again. If it stays, look at the log of the other server.",
	query.ForeignNoMapping:  "Run CREATE USER MAPPING for the user of this connection, as in part 2 of the SQL.",
	query.ForeignNoPassword: "Put a password into the user mapping, and let pg_hba.conf of the other server ask for it with scram-sha-256. Do not turn off password_required.",
	query.ForeignChanged: "Run DROP FOREIGN TABLE for this table, import it again with IMPORT FOREIGN SCHEMA ... LIMIT TO, and grant SELECT on it again. " +
		"Do it as the owner of the table, with SET ROLE, because importing needs a user mapping.",
	query.ForeignForbidden: "Run GRANT SELECT on the other server for the user in the user mapping, as in part 1 of the SQL.",
	query.ForeignTimedOut:  "It is probably a view that takes long. Its queries may never end in time.",
	query.ForeignCanceled:  "Try again.",
	query.ForeignFailed:    "Look at what the other server said.",
}

// maxShown is how many tables with a problem are named.
const maxShown = 10

func (r *Report) tables(server Server, tried []table) {
	readable, failed, stopped := 0, 0, false
	for _, t := range tried {
		if t.err == nil {
			readable++
			continue
		}
		failed++
		if failed > maxShown {
			continue
		}
		finding := Finding{State: Failed, Message: "One row could not be read.", Detail: strings.TrimSpace(t.err.Message + "\n" + t.err.Detail)}
		if t.isSlow() {
			finding.Message, finding.Advice = "Reading one row took too long.",
				"Either this is a view that takes long, or the other server does not answer. Then check the host, the port and the firewall between the two servers."
		} else if t.failure != "" {
			finding.Message, finding.Advice = t.failure.Message(), advice[t.failure]
		}
		if t.failure == "" || aboutOneTable(t.failure) {
			finding.Message = fmt.Sprintf("%s.%s: %s", t.schema, t.name, finding.Message)
		} else {
			stopped = true
		}
		r.Findings = append(r.Findings, finding)
	}
	if failed > maxShown {
		r.add(Failed, fmt.Sprintf("%d more tables could not be read.", failed-maxShown), "")
	}
	if readable > 0 {
		r.add(OK, fmt.Sprintf("One row was read from %s.", count(readable, "table")), "")
	}
	if left := server.Readable - len(tried); left > 0 && !stopped {
		r.add(Warning, fmt.Sprintf("%s were not tried, because that would take too long.", count(left, "more table")), "")
	}
	r.Works = readable > 0 && failed == 0
}

// settings warns about what is less safe or slower than what the SQL of Plotgres has.
func (r *Report) settings(server Server, f facts) {
	const canRead = "so everyone who writes SQL on this connection can read the password for the other database."
	switch {
	case f.superuser:
		r.add(Warning, fmt.Sprintf("%s is a superuser, %s", f.role, canRead),
			"No REVOKE changes that. Use another user for this connection, and give it a user mapping and SELECT on the foreign tables.")
	case server.ownsIt:
		r.add(Warning, fmt.Sprintf("%s has the rights of the owner of the foreign server, %s", f.role, canRead),
			"Run ALTER SERVER ... OWNER TO for an administrator. REVOKE does not change what an owner can see.")
	case server.showsPassword:
		r.add(Warning, fmt.Sprintf("%s has USAGE on the foreign server, %s", f.role, canRead),
			"Run REVOKE USAGE ON FOREIGN SERVER for this user, for PUBLIC and for the roles that it belongs to. Reading the foreign tables does not need it.")
	}
	switch {
	case server.unmapped != "":
		r.add(Warning, fmt.Sprintf("%s owns foreign tables and has no user mapping, so ANALYZE of them fails.", server.unmapped),
			"Give the tables an owner that has one, as in part 2 of the SQL. Without ANALYZE, the schema browser shows no numbers of rows. "+
				"Views and materialized views need a mapping for their own owner.")
	case server.uncounted != "":
		advice := "An administrator can run this in the database of this connection, and again when the numbers have changed much: ANALYZE " + server.uncounted + ";"
		if server.moreUncounted > 0 {
			advice += fmt.Sprintf(" Then check again, for the other %s.", count(server.moreUncounted, "table"))
		}
		if f.version < 160000 {
			advice += " This version of PostgreSQL then reads each of these tables as a whole."
		}
		r.add(Warning, "PostgreSQL does not know how many rows the tables have, so the schema browser shows no numbers.", advice)
	}
	if server.mappedForAll {
		r.add(Warning, "The user mapping is for PUBLIC, so every user of this database can use it.", "Replace it with one for the user of this connection.")
	}
	if server.writes {
		r.add(Warning, fmt.Sprintf("%s may change the foreign tables.", f.role), "Grant only SELECT, and use a user on the other server that can only read.")
	}
	if !server.verified {
		r.add(Warning, "The certificate of the other server is not verified, so someone in the network could pretend to be it.", "Set sslmode to verify-full, with sslrootcert.")
	}
	switch {
	case server.limitsConnecting:
	case f.version < 160000:
		r.add(Warning, "The foreign server has no connect_timeout. If the other server does not answer, a query waits for minutes, and not even cancelling ends that.",
			"Set connect_timeout, for example to 10.")
	default:
		r.add(Warning, "The foreign server has no tcp_user_timeout. If the other machine or the network to it is gone, a query waits until its own time limit.",
			"Set tcp_user_timeout, for example to 15000. Since PostgreSQL 16, connect_timeout has no effect here. If the machine is there and only its PostgreSQL does not answer, "+
				"no such setting helps, and the time limit of the connection is what ends the query.")
	}
	if server.keepsConnections {
		r.add(Warning, "The foreign server keeps its connections, so the other server has some that nobody uses.", "Set keep_connections to off.")
	}
	if !server.estimates {
		r.add(Warning, "PostgreSQL does not ask the other server how many rows a query finds, so joins can be slow.", "Set use_remote_estimate to true, or run ANALYZE on the foreign tables regularly.")
	}
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
