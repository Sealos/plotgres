package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Limits of LoadColumnValues. What is above one of them has no list at all.
const (
	maxCommonValues = 50
	maxCommonLength = 60 // characters
	// rowsPerValue is how many rows a value has on average. With fewer, the values are rather
	// names than kinds.
	rowsPerValue = 3
	// completeShare of the rows have one of the values in the statistics.
	completeShare = 0.99

	columnValuesTime = time.Second
	maxValueRows     = 100_000
	// maxValueCost is about that of reading 80 MB from the start to the end.
	maxValueCost = 10_000
)

// The places that values can come from.
const (
	FromStatistics = "statistics"
	FromRows       = "rows"
)

// ColumnValues are the values of a column that has only a few, the most frequent first. There are
// none if it has many, or if that cannot be found out quickly.
type ColumnValues struct {
	Values []string `json:"values"`
	// Source is FromStatistics or FromRows, and empty without values.
	Source string `json:"source,omitempty"`
	// failed is whether there are none because it did not work, which can be different soon.
	failed bool
}

// columnStatisticsSQL reads what PostgreSQL knows of a column already. The view pg_stats has nothing about
// columns that the role cannot read, and nothing about tables where row-level security applies to
// it. The statistics of a table with partitions or child tables are those that count their rows too.
//
// is_key is whether a key has the column. The numbers in one stand for something else.
const columnStatisticsSQL = `
SELECT a.atttypid, c.reltuples::float8,
	EXISTS (SELECT FROM pg_constraint k WHERE k.conrelid = c.oid AND k.contype IN ('p', 'u', 'f') AND a.attnum = ANY (k.conkey)) AS is_key,
	s.n_distinct::float8, s.null_frac::float8,
	CASE WHEN cardinality(s.most_common_freqs) <= $4::int THEN s.most_common_freqs::float8[] END,
	CASE WHEN cardinality(s.most_common_freqs) <= $4::int THEN s.most_common_vals::text::text[] END
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid
LEFT JOIN pg_stats s ON s.schemaname = n.nspname AND s.tablename = c.relname AND s.attname = a.attname
	AND s.inherited = (c.relkind = 'p' OR EXISTS (SELECT FROM pg_inherits i WHERE i.inhparent = c.oid))
WHERE n.nspname = $1 AND c.relname = $2 AND a.attname = $3 AND a.attnum > 0 AND NOT a.attisdropped
	AND has_column_privilege(c.oid, a.attnum, 'SELECT')
	AND ` + usableSchemas + ` AND ` + readableRelations

type columnStatistics struct {
	typeOID            uint32
	rows               float64 // -1 if it is not known
	isKey              bool
	distinct, nullPart *float64
	frequencies        []float64
	values             []string
}

// few is what the statistics say about whether a column has only a few values.
type few int

const (
	unknown few = iota
	yes
	no
)

func (s columnStatistics) hasFew() few {
	if s.distinct == nil || *s.distinct == 0 {
		return unknown
	}
	distinct := *s.distinct
	if distinct < 0 { // A part of the rows, which PostgreSQL writes for more than a tenth of them.
		if -distinct*rowsPerValue > 1 {
			return no
		}
		if s.rows < 0 {
			return unknown
		}
		distinct *= -s.rows
	}
	if math.Round(distinct) > maxCommonValues {
		return no
	}
	covered := *s.nullPart
	for _, frequency := range s.frequencies {
		covered += frequency
	}
	if len(s.values) > 0 && covered >= completeShare {
		return yes
	}
	return unknown
}

// columnValuesSQL counts the values of a column. The column and the table are put in place of %s.
// It keeps the search_path, on which the functions in a view can depend, so every name and operator is qualified.
// Each row has the number of all rows, to know if there are more than were read.
var columnValuesSQL = fmt.Sprintf(`
WITH sample AS MATERIALIZED (
	SELECT pg_catalog.left(%%[1]s::pg_catalog.text, %d) COLLATE pg_catalog."C" AS value FROM %%[2]s LIMIT %d
)
SELECT value, pg_catalog.count(*), (SELECT pg_catalog.count(*) FROM sample)
FROM sample
WHERE value IS NOT NULL
GROUP BY value
LIMIT %d`, maxCommonLength+1, maxValueRows+1, maxCommonValues+1)

// LoadColumnValues returns the values of a column that has only a few different ones, such as a
// status or a country. It takes them from the statistics of PostgreSQL if they are there, and otherwise
// reads the rows, unless the planner expects many or a lot of work. Unlike Load it shows data, so call it
// only for someone who may read the column with SQL.
//
// No values are no error: also if it takes more than about a second, or if the role cannot read the column.
// It can run functions of other database users, as LoadJSONKeys, which describes prepare too.
func LoadColumnValues(ctx context.Context, conn *pgconn.PgConn, prepare func(context.Context, *pgconn.PgConn) error, schema, table, column string) (*ColumnValues, error) {
	deadline := time.Now().Add(columnValuesTime)
	// PostgreSQL stops a statement first, which keeps the connection usable.
	limited, cancel := context.WithDeadline(ctx, deadline.Add(2*time.Second))
	defer cancel()
	found, err := loadColumnValues(limited, conn, prepare, deadline, schema, table, column)
	if ctx.Err() == nil && (errors.Is(err, ErrNotFound) || errors.Is(err, context.DeadlineExceeded) || isAnswer(sqlState(err))) {
		return &ColumnValues{Values: []string{}, failed: !errors.Is(err, ErrNotFound)}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the values of a column: %w", err)
	}
	return found, nil
}

// isAnswer is whether a statement failed, and not the session or the server.
func isAnswer(state string) bool {
	return state != "" && !strings.HasPrefix(state, "08") && (!strings.HasPrefix(state, "57") || state == queryCanceled)
}

func loadColumnValues(ctx context.Context, conn *pgconn.PgConn, prepare func(context.Context, *pgconn.PgConn) error, deadline time.Time, schema, table, column string) (*ColumnValues, error) {
	nothing := &ColumnValues{Values: []string{}}
	var (
		known   columnStatistics
		isFit   bool
		numeric bool
	)
	err := readOnly(ctx, conn, catalogSettings+"; "+timeLimit(time.Until(deadline)), func() error {
		err := readOne(ctx, conn, columnStatisticsSQL, []any{&known.typeOID, &known.rows, &known.isKey, &known.distinct, &known.nullPart, &known.frequencies, &known.values},
			schema, table, column, fmt.Sprint(maxCommonValues))
		if err != nil {
			return err
		}
		types, err := loadTypes(ctx, conn, []uint32{known.typeOID}, 0, &space{})
		if err != nil {
			return err
		}
		category, name := types.resolve(known.typeOID).Category, types.innermost(known.typeOID)
		numeric = category == CategoryNumber
		// Nobody writes the numbers of the other types exactly.
		isFit = category == CategoryText || numeric && !known.isKey && slices.Contains([]string{"smallint", "integer", "bigint", "numeric"}, name)
		if name == "character" { // Its spaces at the end mean nothing.
			for i := range known.values {
				known.values[i] = strings.TrimRight(known.values[i], " ")
			}
		}
		return nil
	})
	if err != nil || !isFit {
		return nothing, err
	}
	switch known.hasFew() {
	case yes:
		return commonValues(known.values, numeric, FromStatistics), nil
	case no:
		return nothing, nil
	case unknown: // The rows can tell.
	}

	var values []string
	// The search_path stays, because functions in a view can depend on it.
	err = readOnly(ctx, conn, timeLimit(time.Until(deadline)), func() (err error) {
		if prepare != nil {
			if err := prepare(ctx, conn); err != nil {
				return err
			}
			// It can have set a longer limit.
			if err := conn.Exec(ctx, timeLimit(time.Until(deadline))).Close(); err != nil {
				return err
			}
		}
		name, from := pgx.Identifier{column}.Sanitize(), pgx.Identifier{schema, table}.Sanitize()
		isSmall, err := isQuickToRead(ctx, conn, "SELECT "+name+" FROM "+from)
		if err != nil || !isSmall {
			return err
		}
		if err := conn.Exec(ctx, timeLimit(time.Until(deadline))).Close(); err != nil {
			return err
		}
		values, err = countedValues(ctx, conn, fmt.Sprintf(columnValuesSQL, name, from))
		return err
	})
	if err != nil {
		return nothing, err
	}
	return commonValues(values, numeric, FromRows), nil
}

// plan is a part of what EXPLAIN says.
type plan struct {
	Type     string  `json:"Node Type"`
	Schema   string  `json:"Schema"`
	Relation string  `json:"Relation Name"`
	Rows     float64 `json:"Plan Rows"`
	Cost     float64 `json:"Total Cost"`
	Plans    []plan  `json:"Plans"`
}

// foreign adds the foreign tables of a plan, also those below a view or a partitioned table. One without
// a name is a join in the other database.
func (p plan) foreign(schemas, tables []string) ([]string, []string) {
	if p.Type == "Foreign Scan" {
		schemas, tables = append(schemas, p.Schema), append(tables, p.Relation)
	}
	for _, part := range p.Plans {
		schemas, tables = part.foreign(schemas, tables)
	}
	return schemas, tables
}

// analyzedSQL is whether PostgreSQL knows how large each of these tables is. One without a name can be any
// foreign table, so it asks for all of them.
const analyzedSQL = `
SELECT NOT EXISTS (
	SELECT FROM ROWS FROM (pg_catalog.unnest($1::pg_catalog.text[]), pg_catalog.unnest($2::pg_catalog.text[])) f(schema, name)
	WHERE CASE WHEN f.name OPERATOR(pg_catalog.=) '' THEN EXISTS (
		SELECT FROM pg_catalog.pg_class c
		WHERE c.relkind OPERATOR(pg_catalog.=) 'f'::pg_catalog."char" AND c.reltuples OPERATOR(pg_catalog.<) 0::pg_catalog.float4
	) ELSE NOT EXISTS (
		SELECT FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
		WHERE n.nspname OPERATOR(pg_catalog.=) f.schema::pg_catalog.name AND c.relname OPERATOR(pg_catalog.=) f.name::pg_catalog.name
			AND c.reltuples OPERATOR(pg_catalog.>=) 0::pg_catalog.float4
	) END
)`

// isQuickToRead asks the planner. Its guess can be wrong, so there are other limits too. About a foreign table
// that was never analyzed it has no idea, and reading that one is work for another server.
func isQuickToRead(ctx context.Context, conn *pgconn.PgConn, sql string) (bool, error) {
	var text string
	if err := readOne(ctx, conn, "EXPLAIN (VERBOSE, FORMAT JSON) "+sql, []any{&text}); err != nil {
		return false, err
	}
	var plans []struct{ Plan plan }
	if err := json.Unmarshal([]byte(text), &plans); err != nil || len(plans) != 1 {
		return false, fmt.Errorf("read the plan: %w", errors.Join(err, errNoPlan))
	}
	top := plans[0].Plan
	if top.Rows > maxValueRows || top.Cost > maxValueCost {
		return false, nil
	}
	schemas, tables := top.foreign(nil, nil)
	if len(tables) == 0 {
		return true, nil
	}
	var known bool
	err := readOne(ctx, conn, analyzedSQL, []any{&known}, schemas, tables)
	return known, err
}

var errNoPlan = errors.New("the plan has another form")

// countedValues returns the values of all rows, the most frequent first, or none if they are too many.
func countedValues(ctx context.Context, conn *pgconn.PgConn, sql string) ([]string, error) {
	type counted struct {
		Value string
		Count int64
		Rows  int64
	}
	rows, err := query(ctx, conn, sql)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[counted])
	if err != nil {
		return nil, err
	}
	present := int64(0)
	for _, each := range found {
		present += each.Count
	}
	if len(found) > maxCommonValues || len(found) > 0 && found[0].Rows > maxValueRows || present < rowsPerValue*int64(len(found)) {
		return nil, nil
	}
	slices.SortFunc(found, func(a, b counted) int {
		if a.Count != b.Count {
			return int(b.Count - a.Count)
		}
		return strings.Compare(a.Value, b.Value)
	})
	values := make([]string, len(found))
	for i, each := range found {
		values[i] = each.Value
	}
	return values, nil
}

var commonNumber = regexp.MustCompile(`^-?[0-9]{1,40}(?:\.[0-9]{1,40})?$`)

// commonValues returns the values if all of them are short and can be seen. One that is not tells that the
// column has another kind of values.
func commonValues(values []string, numeric bool, source string) *ColumnValues {
	short := make([]string, 0, len(values))
	for _, value := range values {
		if utf8.RuneCountInString(value) > maxCommonLength || strings.ContainsFunc(value, unicode.IsControl) || numeric && !commonNumber.MatchString(value) {
			return &ColumnValues{Values: []string{}}
		}
		if numeric && strings.Contains(value, ".") {
			value = strings.TrimRight(strings.TrimRight(value, "0"), ".")
		}
		if strings.TrimSpace(value) != "" && !slices.Contains(short, value) {
			short = append(short, value)
		}
	}
	if len(short) == 0 {
		source = ""
	}
	return &ColumnValues{Values: short, Source: source}
}
