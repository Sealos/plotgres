package questions

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// maxColumns is how many columns PostgreSQL returns at most.
	maxColumns    = 1664
	maxColumnLink = 20 // filters
	maxRules      = 20
	maxRuleValue  = 200
	minWidth      = 48
	maxWidth      = 1200
)

// Column is how a table shows a column of the result. web/src/results/looks.ts does what these settings
// say, and web/src/results/tableCases.json has examples that the tests of both check.
type Column struct {
	Column string `json:"column"`
	// Label is what people read in place of the name. It can be empty.
	Label  string `json:"label"`
	Hidden bool   `json:"hidden"`
	// Width is in pixels, or nil if the values decide.
	Width        *int   `json:"width"`
	NumberStyle  string `json:"number_style"`
	Decimals     *int   `json:"decimals"`
	NumberPrefix string `json:"number_prefix"`
	NumberSuffix string `json:"number_suffix"`
	DateStyle    string `json:"date_style"`
	// Link is nil if the values lead nowhere.
	Link   *Link  `json:"link"`
	Colors []Rule `json:"colors"`
}

// HasNumberFormat reports whether somebody chose how the numbers of a column are written.
func (c *Column) HasNumberFormat() bool {
	return c.NumberStyle != numberStyles[0] || c.Decimals != nil || c.NumberPrefix != "" || c.NumberSuffix != ""
}

// LinkKind says where the values of a column lead.
type LinkKind string

// The values are the ones stored in the metadata database, where a column without a link has none.
const (
	LinkURL       LinkKind = "url"
	LinkDashboard LinkKind = "dashboard"
	noLink        LinkKind = "none"
)

// Link is where the values of a column lead. See Link.Address.
type Link struct {
	Kind LinkKind `json:"kind"`
	// URL has the names of columns in it, as in https://example.org/{{id}}. If it is empty, the value is the address.
	URL string `json:"url"`
	// DashboardID is nil once the dashboard was deleted.
	DashboardID *string `json:"dashboard_id"`
	// DashboardName is there if the link works. It does not if the dashboard is in the archive, or private while the
	// question is not. What a client sends here is ignored.
	DashboardName *string      `json:"dashboard_name"`
	Filters       []LinkFilter `json:"filters"`
}

// LinkFilter gives a filter of the dashboard a value of the row.
type LinkFilter struct {
	// FilterID is nil once the filter was deleted.
	FilterID *string `json:"filter_id"`
	Column   string  `json:"column"`
	// Name and Type are those of the filter, if the link works.
	Name string          `json:"name,omitempty"`
	Type parameters.Type `json:"type,omitempty"`
}

// Rule gives values a colour. See Column.ColorOf.
type Rule struct {
	Operator string `json:"operator"`
	Value    string `json:"value"`
	Color    string `json:"color"`
}

var (
	ruleOperators = []string{"equals", "not_equals", "less", "less_or_equal", "greater", "greater_or_equal", "contains", "is_empty"}
	ruleColors    = []string{"red", "orange", "green", "blue", "gray"}
)

// Shown is a column of a table: its place in the result, and its settings, or nil if it has none.
type Shown struct {
	Position int
	Settings *Column
}

// Arrange returns the columns of a result with these names as a table shows them. One that the settings do
// not know follows the one that is before it in the result. A name that several columns have is good for nothing
// but hiding them.
func (v Visualization) Arrange(names []string) []Shown {
	order := make([]Shown, 0, len(names))
	known := make([]bool, len(names))
	for i := range v.Columns {
		if at := uniqueIndex(names, v.Columns[i].Column); at >= 0 {
			order, known[at] = append(order, Shown{at, &v.Columns[i]}), true
		}
	}
	for at := range names {
		if known[at] {
			continue
		}
		before := slices.IndexFunc(order, func(s Shown) bool { return s.Position == at-1 })
		order = slices.Insert(order, before+1, Shown{Position: at})
	}
	hidden := map[string]bool{}
	for _, c := range v.Columns {
		hidden[c.Column] = c.Hidden
	}
	return slices.DeleteFunc(order, func(s Shown) bool { return hidden[names[s.Position]] })
}

// uniqueIndex returns -1 if there is no such name, or more than one.
func uniqueIndex(names []string, name string) int {
	at := slices.Index(names, name)
	if at >= 0 && slices.Contains(names[at+1:], name) {
		return -1
	}
	return at
}

// columnsForVisitors leaves out what somebody without an account cannot use or must not know: links into
// Plotgres, and hidden columns, unless a link needs their value. Of those, only that they are hidden stays.
func (v Visualization) columnsForVisitors() []Column {
	inLinks := map[string]bool{}
	for _, c := range v.Columns {
		if !c.Hidden && c.Link.isPublic() {
			for _, name := range c.Link.Columns() {
				inLinks[name] = true
			}
		}
	}
	columns := []Column{}
	for _, c := range v.Columns {
		switch {
		case !c.Hidden:
			if !c.Link.isPublic() {
				c.Link = nil
			}
			columns = append(columns, c)
		case inLinks[c.Column]:
			columns = append(columns, Column{Column: c.Column, Hidden: true, NumberStyle: numberStyles[0], DateStyle: dateStyles[0], Colors: []Rule{}})
		}
	}
	return columns
}

// SentToVisitors returns the positions of the columns of a table that somebody without an account gets,
// or nil for all of them as they are.
func (v Visualization) SentToVisitors(names []string) []int {
	if len(v.Columns) == 0 {
		return nil
	}
	sent := []int{}
	for _, s := range v.Arrange(names) {
		sent = append(sent, s.Position)
	}
	// Only for links that the page can draw. The query can have lost a column that one needs, or the one that has it.
	inLinks := map[string]bool{}
	for _, c := range v.columnsForVisitors() {
		needed := c.Link.Columns()
		isGone := func(name string) bool { return uniqueIndex(names, name) < 0 }
		if isGone(c.Column) || slices.ContainsFunc(needed, isGone) {
			continue
		}
		for _, name := range needed {
			inLinks[name] = true
		}
	}
	for _, c := range v.Columns {
		if c.Hidden && inLinks[c.Column] {
			sent = append(sent, uniqueIndex(names, c.Column))
		}
	}
	return sent
}

// CheckTable validates the settings of a table, and fills in those that are left out.
func (v *Visualization) CheckTable() error {
	if v.Columns == nil {
		v.Columns = []Column{}
	}
	if len(v.Columns) > maxColumns {
		return invalidVisualization(fmt.Sprintf("A table can have settings for at most %d columns.", maxColumns))
	}
	names := map[string]bool{}
	for i := range v.Columns {
		c := &v.Columns[i]
		if err := c.validate(); err != nil {
			return err
		}
		if names[c.Column] {
			return invalidVisualization("The settings of a table name a column twice.")
		}
		names[c.Column] = true
	}
	return nil
}

func (c *Column) validate() error {
	if err := server.CheckText("column", c.Column, 1, maxColumnName); err != nil {
		return err
	}
	if c.Width != nil && (*c.Width < minWidth || *c.Width > maxWidth) {
		return invalidVisualization(fmt.Sprintf("The width of a column must be from %d to %d.", minWidth, maxWidth))
	}
	if c.Colors == nil {
		c.Colors = []Rule{}
	}
	if len(c.Colors) > maxRules {
		return invalidVisualization(fmt.Sprintf("A column can have at most %d rules for its colours.", maxRules))
	}
	for i := range c.Colors {
		rule := &c.Colors[i]
		if !slices.Contains(ruleOperators, rule.Operator) || !slices.Contains(ruleColors, rule.Color) {
			return invalidVisualization("A colour of a column has an operator or a colour that does not exist.")
		}
		least := 1
		if rule.Operator == "is_empty" {
			least, rule.Value = 0, ""
		}
		if err := server.CheckLine("color_value", rule.Value, least, maxRuleValue); err != nil {
			return err
		}
	}
	return errors.Join(
		server.CheckLine("column_label", c.Label, 0, 200),
		checkFormat(&c.NumberStyle, &c.DateStyle, c.Decimals, c.NumberPrefix, c.NumberSuffix),
		c.Link.validate(),
	)
}

func (l *Link) validate() error {
	if l == nil {
		return nil
	}
	l.DashboardName = nil
	if l.Filters == nil {
		l.Filters = []LinkFilter{}
	}
	switch l.Kind {
	case LinkURL:
		if l.DashboardID != nil || len(l.Filters) > 0 {
			return invalidVisualization("A link to an address has no dashboard and no filters.")
		}
		return checkTemplate(l.URL)
	case LinkDashboard:
		if l.URL != "" {
			return invalidVisualization("A link to a dashboard has no address.")
		}
		if len(l.Filters) > maxColumnLink {
			return invalidVisualization(fmt.Sprintf("A link can set at most %d filters.", maxColumnLink))
		}
		for i := range l.Filters {
			f := &l.Filters[i]
			f.Name, f.Type = "", ""
			// Once a dashboard was deleted, so were its filters. Nothing else would check whose filter it is.
			if l.DashboardID == nil && f.FilterID != nil {
				return invalidVisualization("A link that sets a filter must name the dashboard of the filter.")
			}
			if err := server.CheckText("column", f.Column, 1, maxColumnName); err != nil {
				return err
			}
			if slices.ContainsFunc(l.Filters[:i], func(other LinkFilter) bool {
				return f.FilterID != nil && other.FilterID != nil && *other.FilterID == *f.FilterID
			}) {
				return invalidVisualization("A link sets a filter twice.")
			}
		}
		return nil
	case noLink:
	}
	return invalidVisualization("A link must lead to an address or to a dashboard.")
}

// usableDashboard is SQL for whether whoever may see a question q may also see a dashboard d.
var usableDashboard = "d.archived_at IS NULL AND (d.folder_id IS NOT NULL OR q.folder_id IS NULL AND " + library.OwnerOf("d") + " = " + library.OwnerOf("q") + ")"

// checkLinks makes sure that a link leads to a dashboard that its author and the readers of the question can
// open, and sets filters that are there. A dashboard to which the question had a link before stays, because it can
// come back from the archive. The question is there already, with its earlier settings.
func checkLinks(ctx context.Context, tx pgx.Tx, id string, columns []Column) error {
	for i := range columns {
		link := columns[i].Link
		if link == nil || link.DashboardID == nil {
			continue
		}
		dashboardID, err := access.ParseID(*link.DashboardID)
		if err != nil {
			return errNoDashboard
		}
		link.DashboardID = &dashboardID
		var kept, usable bool
		err = tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT FROM plotgres.visualization_columns c WHERE c.question_id = q.id AND c.link_dashboard_id = d.id), `+usableDashboard+`
			FROM plotgres.questions q, plotgres.dashboards d WHERE q.id = $1 AND d.id = $2 FOR KEY SHARE OF d`, id, dashboardID).Scan(&kept, &usable)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoDashboard
		}
		if err != nil {
			return fmt.Errorf("find the dashboard of a link: %w", err)
		}
		if !kept {
			if err := library.RequireDashboard(ctx, tx, server.CurrentUser(ctx), dashboardID); errors.Is(err, access.ErrNotFound) {
				return errNoDashboard
			} else if err != nil {
				return err
			}
			if !usable {
				return invalidVisualization("The dashboard of a link is private, and others can open this question. Move the dashboard to a folder of the team first.")
			}
		}
		if err := checkLinkFilters(ctx, tx, dashboardID, link.Filters, kept); err != nil {
			return err
		}
	}
	return nil
}

var errNoDashboard = invalidVisualization("The dashboard of a link does not exist, or you cannot see it.")

// checkLinkFilters lets a filter stay that became one for a period, because the link just does not work then. kept is
// whether the question had a link to the dashboard before.
func checkLinkFilters(ctx context.Context, tx pgx.Tx, dashboardID string, filters []LinkFilter, kept bool) error {
	rows, _ := tx.Query(ctx, "SELECT id::text, type FROM plotgres.dashboard_filters WHERE dashboard_id = $1 FOR KEY SHARE", dashboardID)
	types := map[string]parameters.Type{}
	var (
		id   string
		kind parameters.Type
	)
	if _, err := pgx.ForEachRow(rows, []any{&id, &kind}, func() error { types[id] = kind; return nil }); err != nil {
		return fmt.Errorf("find the filters of a link: %w", err)
	}
	for i := range filters {
		if filters[i].FilterID == nil {
			continue
		}
		id, err := access.ParseID(*filters[i].FilterID)
		if err != nil || types[id] == "" {
			return invalidVisualization("A filter that a link sets is not on its dashboard any more. Choose another one.")
		}
		if types[id] == parameters.Period && !kept {
			return invalidVisualization("A link cannot set a filter for a period, because a value of a row is none.")
		}
		filters[i].FilterID = &id
	}
	return nil
}

func queueColumns(batch *pgx.Batch, questionID string, columns []Column) {
	for i, c := range columns {
		link := Link{Kind: noLink}
		if c.Link != nil {
			link = *c.Link
		}
		batch.Queue(`INSERT INTO plotgres.visualization_columns (question_id, position, column_name, label, hidden, width, number_style, decimals,
				number_prefix, number_suffix, date_style, link_kind, link_url, link_dashboard_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`, questionID, i+1, c.Column, c.Label, c.Hidden, c.Width, c.NumberStyle, c.Decimals,
			c.NumberPrefix, c.NumberSuffix, c.DateStyle, link.Kind, link.URL, link.DashboardID)
		for n, f := range link.Filters {
			batch.Queue(`INSERT INTO plotgres.visualization_column_filters (question_id, column_position, position, filter_id, value_column)
				VALUES ($1, $2, $3, $4, $5)`, questionID, i+1, n+1, f.FilterID, f.Column)
		}
		for n, rule := range c.Colors {
			batch.Queue(`INSERT INTO plotgres.visualization_column_colors (question_id, column_position, position, operator, value, color)
				VALUES ($1, $2, $3, $4, $5, $6)`, questionID, i+1, n+1, rule.Operator, rule.Value, rule.Color)
		}
	}
}

// findColumns adds the settings of tables to questions. Their Columns are empty before.
func findColumns(ctx context.Context, db access.DB, ids []string, found map[string]Question) error {
	type key struct {
		question string
		position int
	}
	var (
		at     key
		c      Column
		link   Link
		all    = map[key]*Column{}
		inTurn []key
	)
	rows, _ := db.Query(ctx, `
		SELECT c.question_id::text, c.position, c.column_name, c.label, c.hidden, c.width, c.number_style, c.decimals, c.number_prefix, c.number_suffix, c.date_style,
			c.link_kind, c.link_url, c.link_dashboard_id::text, d.name
		FROM plotgres.visualization_columns c
		JOIN plotgres.questions q ON q.id = c.question_id
		LEFT JOIN plotgres.dashboards d ON d.id = c.link_dashboard_id AND `+usableDashboard+`
		WHERE c.question_id = ANY ($1) ORDER BY c.question_id, c.position`, ids)
	_, err := pgx.ForEachRow(rows, []any{&at.question, &at.position, &c.Column, &c.Label, &c.Hidden, &c.Width, &c.NumberStyle, &c.Decimals, &c.NumberPrefix, &c.NumberSuffix, &c.DateStyle,
		&link.Kind, &link.URL, &link.DashboardID, &link.DashboardName}, func() error {
		column := c
		column.Colors = []Rule{}
		if link.Kind != noLink {
			own := link
			own.Filters = []LinkFilter{}
			column.Link = &own
		}
		all[at] = &column
		inTurn = append(inTurn, at)
		return nil
	})
	if err != nil {
		return fmt.Errorf("find the columns of tables: %w", err)
	}
	if len(all) == 0 { // As with most questions.
		return nil
	}
	var (
		filter LinkFilter
		name   *string
		kind   *parameters.Type
		rule   Rule
	)
	rows, _ = db.Query(ctx, `
		SELECT l.question_id::text, l.column_position, l.filter_id::text, l.value_column, f.name, f.type
		FROM plotgres.visualization_column_filters l LEFT JOIN plotgres.dashboard_filters f ON f.id = l.filter_id
		WHERE l.question_id = ANY ($1) ORDER BY l.question_id, l.column_position, l.position`, ids)
	_, err = pgx.ForEachRow(rows, []any{&at.question, &at.position, &filter.FilterID, &filter.Column, &name, &kind}, func() error {
		if column := all[at]; column != nil && column.Link != nil {
			own := filter
			if column.Link.DashboardName != nil && name != nil && kind != nil { // Otherwise its names are nobody's business.
				own.Name, own.Type = *name, *kind
			}
			column.Link.Filters = append(column.Link.Filters, own)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("find the filters of links: %w", err)
	}
	rows, _ = db.Query(ctx, `
		SELECT question_id::text, column_position, operator, value, color
		FROM plotgres.visualization_column_colors WHERE question_id = ANY ($1) ORDER BY question_id, column_position, position`, ids)
	_, err = pgx.ForEachRow(rows, []any{&at.question, &at.position, &rule.Operator, &rule.Value, &rule.Color}, func() error {
		if column := all[at]; column != nil {
			column.Colors = append(column.Colors, rule)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("find the colours of tables: %w", err)
	}
	for _, at := range inTurn {
		if q, ok := found[at.question]; ok {
			q.Visualization.Columns = append(q.Visualization.Columns, *all[at])
			found[at.question] = q
		}
	}
	return nil
}

// withoutBrokenLinks is for people who cannot repair them.
func withoutBrokenLinks(columns []Column) []Column {
	columns = slices.Clone(columns)
	for i := range columns {
		if link := columns[i].Link; link != nil && link.Kind == LinkDashboard && !link.works() {
			columns[i].Link = nil
		}
	}
	return columns
}
