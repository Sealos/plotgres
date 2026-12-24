//go:build integration

package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/testdb"
)

// The handlers validate first. These constraints are for what they miss.
func TestConstraintsKeepInvalidStatesOut(t *testing.T) {
	t.Parallel()
	pool := open(t, testdb.New(t)).Pool()
	setup := `
		INSERT INTO plotgres.users (id, email, name, role, password_hash)
			VALUES ('00000000-0000-0000-0000-000000000001', 'a@example.com', 'A', 'editor', '$argon2id$');
		INSERT INTO plotgres.connections (id, name, host, port, database, username, tls_mode, max_connections, statement_timeout_seconds,
				row_limit, byte_limit_megabytes, time_zone, default_access, expose_user_identity, allow_server_programs)
			VALUES ('00000000-0000-0000-0000-000000000002', 'C', 'db', 5432, 'd', 'u', 'disable', 1, 1, 1, 1, 'UTC', 'none', false, false);
		INSERT INTO plotgres.questions (id, connection_id, name, kind, sql, created_by)
			VALUES ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-000000000002', 'Q', 'sql', 'SELECT 1', '00000000-0000-0000-0000-000000000001');
		INSERT INTO plotgres.dashboards (id, name, created_by)
			VALUES ('00000000-0000-0000-0000-000000000004', 'D', '00000000-0000-0000-0000-000000000001');
		INSERT INTO plotgres.cards (dashboard_id, kind, question_id, x, y, width, height)
			VALUES ('00000000-0000-0000-0000-000000000004', 'question', '00000000-0000-0000-0000-000000000003', 6, 0, 6, 1);
		INSERT INTO plotgres.dashboard_filters (dashboard_id, name, position, label, type)
			VALUES ('00000000-0000-0000-0000-000000000004', 'f', 1, '', 'text');
		INSERT INTO plotgres.filter_mappings (card_id, parameter_name, dashboard_id, filter_id)
			SELECT c.id, 'p', c.dashboard_id, f.id FROM plotgres.cards c, plotgres.dashboard_filters f;
		INSERT INTO plotgres.dashboards (id, name, created_by)
			VALUES ('00000000-0000-0000-0000-000000000006', 'Other', '00000000-0000-0000-0000-000000000001');
		INSERT INTO plotgres.visualizations (question_id, type, stacked, show_legend, show_labels)
			VALUES ('00000000-0000-0000-0000-000000000003', 'table', false, false, false);
		INSERT INTO plotgres.executions (id, user_id, kind, sql)
			VALUES ('00000000-0000-0000-0000-000000000005', '00000000-0000-0000-0000-000000000001', 'sql', 'SELECT 1');
		INSERT INTO plotgres.schedules (id, kind, owner_id, frequency, time_of_day, weekdays, time_zone, next_run_at, due_at)
			VALUES ('00000000-0000-0000-0000-000000000007', 'test', '00000000-0000-0000-0000-000000000001', 'weekly', '08:00', '{1,7}', 'UTC', now(), now());
		INSERT INTO plotgres.schedule_runs (schedule_id, owner_id, scheduled_for)
			VALUES ('00000000-0000-0000-0000-000000000007', '00000000-0000-0000-0000-000000000001', now());
		INSERT INTO plotgres.alerts (schedule_id, question_id, name, condition, column_name, upper_bound, repeat, include_question, include_condition, include_value)
			VALUES ('00000000-0000-0000-0000-000000000007', '00000000-0000-0000-0000-000000000003', 'A', 'above', 'n', 1, 'once', true, true, true);
		INSERT INTO plotgres.alert_checks (id, alert_id, connection_id, scheduled_for, state, notified)
			VALUES ('00000000-0000-0000-0000-000000000008', '00000000-0000-0000-0000-000000000007', '00000000-0000-0000-0000-000000000002', now(), 'normal', false);
		INSERT INTO plotgres.reports (schedule_id, dashboard_id, name, include_files)
			VALUES ('00000000-0000-0000-0000-000000000007', '00000000-0000-0000-0000-000000000004', 'R', true);
		INSERT INTO plotgres.report_runs (id, report_id, owner_id, scheduled_for, parts)
			VALUES ('00000000-0000-0000-0000-000000000009', '00000000-0000-0000-0000-000000000007', '00000000-0000-0000-0000-000000000001', now(), 1);
		INSERT INTO plotgres.questions (id, connection_id, name, kind, created_by)
			VALUES ('00000000-0000-0000-0000-000000000006', '00000000-0000-0000-0000-000000000002', 'B', 'builder', '00000000-0000-0000-0000-000000000001');
		INSERT INTO plotgres.builder_sources (question_id, alias, schema_name, table_name)
			VALUES ('00000000-0000-0000-0000-000000000006', 't', 'public', 't');
		INSERT INTO plotgres.builder_columns (question_id, position, aggregate)
			VALUES ('00000000-0000-0000-0000-000000000006', 1, 'count');
		INSERT INTO plotgres.builder_filters (question_id, position, source_alias, column_name, operator)
			VALUES ('00000000-0000-0000-0000-000000000006', 1, 't', 'c', 'is_empty');
		INSERT INTO plotgres.builder_formulas (question_id, position, name)
			VALUES ('00000000-0000-0000-0000-000000000006', 1, 'f');
		INSERT INTO plotgres.builder_formula_operands (question_id, formula_position, position, number, json_lenient, empty_as_zero)
			VALUES ('00000000-0000-0000-0000-000000000006', 1, 1, '1.50', false, false);`
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Conn().PgConn().Exec(t.Context(), setup).ReadAll(); err != nil {
		t.Fatal(err)
	}
	for sql, want := range map[string]string{
		"UPDATE plotgres.connections SET password_ciphertext = 'x'":                                                      "23514",
		"UPDATE plotgres.connections SET ca_certificate = 'x'":                                                           "23514",
		"UPDATE plotgres.connections SET tls_mode = 'prefer'":                                                            "23514",
		"UPDATE plotgres.connections SET default_access = 'all'":                                                         "23514",
		"DELETE FROM plotgres.connections":                                                                               "23001 23503", // restrict_violation from PostgreSQL 18
		"UPDATE plotgres.questions SET sql = NULL":                                                                       "23514",
		"UPDATE plotgres.questions SET name = ' '":                                                                       "23514",
		"UPDATE plotgres.visualizations SET x_column = 'x'":                                                              "23514",
		"UPDATE plotgres.visualizations SET type = 'line'":                                                               "23514",
		"UPDATE plotgres.visualizations SET type = 'kpi', x_column = 'x'":                                                "23514",
		"UPDATE plotgres.visualizations SET type = 'pivot'":                                                              "23514",
		"UPDATE plotgres.visualizations SET type = 'map'":                                                                "23514",
		"UPDATE plotgres.visualizations SET type = 'map', x_column = 'x', latitude_column = 'y', longitude_column = 'z'": "23514",
		"UPDATE plotgres.visualizations SET type = 'map', latitude_column = 'y'":                                         "23514",
		"UPDATE plotgres.visualizations SET size_column = 'x'":                                                           "23514",
		"UPDATE plotgres.visualizations SET compare_column = 'x'":                                                        "23514",
		"UPDATE plotgres.visualizations SET y_min = 2, y_max = 1":                                                        "23514",
		"UPDATE plotgres.visualizations SET stacked = true":                                                              "23514",
		"UPDATE plotgres.cards SET width = 7":                                                                            "23514",
		"UPDATE plotgres.cards SET kind = 'text', body = 'x'":                                                            "23514",
		"UPDATE plotgres.cards SET body = 'x'":                                                                           "23514",
		"UPDATE plotgres.cards SET kind = 'text', question_id = NULL":                                                    "23514",
		"UPDATE plotgres.executions SET status = 'succeeded'":                                                            "23514",
		"UPDATE plotgres.executions SET row_count = 1":                                                                   "23514",
		"UPDATE plotgres.executions SET sqlstate = '42601'":                                                              "23514",
		"INSERT INTO plotgres.audit_events (action) VALUES ('')":                                                         "23514",
		"INSERT INTO plotgres.audit_events (action, actor_name) VALUES ('signed_in', 'A')":                               "23514",
		"INSERT INTO plotgres.audit_events (action, target_name) VALUES ('user_changed', 'A')":                           "23514",
		"INSERT INTO plotgres.audit_events (action, connection_id) VALUES ('user_changed', gen_random_uuid())":           "23514",
		"UPDATE plotgres.builder_sources SET table_name = ''":                                                            "23514",
		"UPDATE plotgres.builder_columns SET aggregate = NULL":                                                           "23514", // Of what?
		"UPDATE plotgres.builder_columns SET aggregate = 'sum'":                                                          "23514",
		"UPDATE plotgres.builder_columns SET time_bucket = 'day'":                                                        "23514",
		"UPDATE plotgres.builder_columns SET column_name = 'c'":                                                          "23514",
		"UPDATE plotgres.builder_columns SET json_type = 'text'":                                                         "23514",
		"UPDATE plotgres.builder_columns SET json_lenient = true":                                                        "23514",
		"UPDATE plotgres.builder_columns SET each_element = true":                                                        "23514",
		"UPDATE plotgres.builder_filters SET operator = 'like'":                                                          "23514",
		"UPDATE plotgres.builder_filters SET parameter_name = 'p'":                                                       "23503",
		"UPDATE plotgres.builder_filters SET json_path = '{}'":                                                           "23514",
		"UPDATE plotgres.builder_columns SET formula_name = 'g'":                                                         "23503",
		"UPDATE plotgres.builder_columns SET formula_name = 'f', source_alias = 't', column_name = 'c'":                  "23514",
		"UPDATE plotgres.builder_filters SET formula_name = 'f'":                                                         "23514",
		"UPDATE plotgres.builder_filters SET group_number = 0":                                                           "23514",
		"UPDATE plotgres.builder_formula_operands SET number = '1; SELECT'":                                              "23514",
		"UPDATE plotgres.builder_formula_operands SET number = NULL":                                                     "23514",
		"UPDATE plotgres.builder_formula_operands SET operator = 'plus'":                                                 "23514",
		"UPDATE plotgres.builder_formula_operands SET formula_name = 'f'":                                                "23514",
		"UPDATE plotgres.builder_formula_operands SET source_alias = 't'":                                                "23514",
		"UPDATE plotgres.dashboard_filters SET name = '1'":                                                               "23514",
		"UPDATE plotgres.dashboard_filters SET type = 'money'":                                                           "23514",
		"UPDATE plotgres.dashboard_filters SET default_value = ''":                                                       "23514",
		"UPDATE plotgres.filter_mappings SET filter_id = gen_random_uuid()":                                              "23503",
		"INSERT INTO plotgres.dashboard_filters (dashboard_id, name, position, label, type) SELECT dashboard_id, name, 2, '', 'text' FROM plotgres.dashboard_filters": "23505",
		"UPDATE plotgres.filter_mappings SET dashboard_id = '00000000-0000-0000-0000-000000000006'":                                                                   "23503",
		"UPDATE plotgres.schedules SET losses = -1":                         "23514",
		"UPDATE plotgres.schedules SET kind = 'Test'":                       "23514",
		"UPDATE plotgres.schedules SET frequency = 'daily'":                 "23514",
		"UPDATE plotgres.schedules SET interval_minutes = 5":                "23514",
		"UPDATE plotgres.schedules SET month_day = 1":                       "23514",
		"UPDATE plotgres.schedules SET time_zone = NULL":                    "23514",
		"UPDATE plotgres.schedules SET time_of_day = '24:00'":               "23514",
		"UPDATE plotgres.schedules SET weekdays = '{}'":                     "23514",
		"UPDATE plotgres.schedules SET weekdays = '{0}'":                    "23514",
		"UPDATE plotgres.schedules SET weekdays = '{1,NULL}'":               "23514",
		"UPDATE plotgres.schedule_runs SET status = 'succeeded'":            "23514",
		"UPDATE plotgres.schedule_runs SET ended_at = now()":                "23514",
		"UPDATE plotgres.alerts SET name = ' '":                             "23514",
		"UPDATE plotgres.alerts SET column_name = NULL":                     "23514",
		"UPDATE plotgres.alerts SET upper_bound = NULL":                     "23514",
		"UPDATE plotgres.alerts SET lower_bound = 0":                        "23514",
		"UPDATE plotgres.alerts SET condition = 'rows'":                     "23514",
		"UPDATE plotgres.alerts SET condition = 'outside', lower_bound = 2": "23514",
		"UPDATE plotgres.alerts SET repeat = 'after_pause'":                 "23514",
		"UPDATE plotgres.alerts SET pause_minutes = 5":                      "23514",
		"UPDATE plotgres.alerts SET state = 'normal'":                       "23514",
		"UPDATE plotgres.alert_checks SET state = 'failed'":                 "23514", // Why?
		"UPDATE plotgres.alert_checks SET state = 'cancelled'":              "23514",
		"UPDATE plotgres.alert_checks SET connection_id = NULL":             "23502",
		"UPDATE plotgres.alert_checks SET dropped = -1":                     "23514",
		"INSERT INTO plotgres.deliveries (channel, kind, user_id, recipient, expires_at) SELECT 'email', 'alert', created_by, 'a', now() FROM plotgres.dashboards":  "23514",
		"INSERT INTO plotgres.deliveries (channel, kind, user_id, recipient, expires_at) SELECT 'email', 'report', created_by, 'a', now() FROM plotgres.dashboards": "23514",
		"UPDATE plotgres.reports SET name = ' '":           "23514",
		"UPDATE plotgres.report_runs SET parts = 0":        "23514", // Why?
		"UPDATE plotgres.report_runs SET problem = 'Why.'": "23514",
		"UPDATE plotgres.report_runs SET dropped = -1":     "23514",
		"INSERT INTO plotgres.schedule_runs (schedule_id, owner_id, scheduled_for) SELECT schedule_id, owner_id, now() FROM plotgres.schedule_runs": "23505",
	} {
		_, err := pool.Exec(t.Context(), sql)
		code := ""
		if failed := new(pgconn.PgError); errors.As(err, &failed) {
			code = failed.Code
		}
		if code == "" || !strings.Contains(want, code) {
			t.Errorf("%s: %v, want %q", sql, err, want)
		}
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM plotgres.questions"); err != nil {
		t.Errorf("delete a question on a dashboard: %v", err)
	}
	if got := scalar[int](t, pool, "SELECT count(*) FROM plotgres.cards WHERE question_id IS NULL"); got != 1 {
		t.Error("the card of a deleted question is gone")
	}
}
