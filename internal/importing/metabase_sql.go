package importing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
)

// mbConverter makes the SQL of Plotgres from that of one question of Metabase.
type mbConverter struct {
	reader   *mbReader
	question *mbQuestion
	names    *names
	// inside has the questions whose SQL is being put into this one.
	inside []int
	// settings are those that the question itself has for its tags, by the name of the tag.
	settings map[string]mbParameter
	// tags counts those that were replaced, also in snippets and other questions.
	tags int
}

// maxTags and maxBytesOfSQL are more than Plotgres accepts in one question. Snippets in snippets can grow without an end.
const maxTags, maxBytesOfSQL = 2000, 4 * questions.MaxSQLLength

var errTooLong = because("Its SQL is too long, with everything that is put into it.", "")

// text is SQL that is being written. In an optional part, it is apart until that is complete.
type text struct {
	whole    strings.Builder
	optional *strings.Builder
	// decides is whether the optional part has a parameter, without which it would always be there.
	decides bool
}

func (t *text) to() *strings.Builder {
	if t.optional != nil {
		return t.optional
	}
	return &t.whole
}

// all is what was written until now, also the optional part that is not complete.
func (t *text) all() string {
	if t.optional != nil {
		return t.whole.String() + t.optional.String()
	}
	return t.whole.String()
}

func (t *text) add(sql string) { _, _ = t.to().WriteString(sql) } // A strings.Builder never fails.

func (c *mbConverter) sql(ctx context.Context, query mbQuery, own []mbParameter) (string, error) {
	c.settings = map[string]mbParameter{}
	for _, p := range own {
		for name, t := range query.tags {
			if t.ID == p.ID || name == p.Slug {
				c.settings[name] = p
			}
		}
	}
	out := &text{}
	if err := c.write(ctx, out, query.text, query.tags); err != nil {
		return "", err
	}
	if out.optional != nil {
		return "", because("Its SQL has [[ without ]].", "")
	}
	return c.finish(out.whole.String()), nil
}

// finish writes lists in the way of Plotgres. A parameter that is still compared as one value gets only one.
func (c *mbConverter) finish(sql string) string {
	return useArrays(sql, c.question.Parameters)
}

func (c *mbConverter) write(ctx context.Context, out *text, sql string, tags map[string]mbTag) error {
	if len(sql) > maxBytesOfSQL {
		return errTooLong
	}
	pieces, err := split(sql, true)
	if err != nil {
		return because("Plotgres cannot convert its SQL, because "+err.Error()+".", "Copy the SQL by hand.")
	}
	for _, p := range pieces {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if p.kind == tag || p.kind == quoted {
			c.tags += max(1, len(p.parts))
		}
		if c.tags > maxTags || out.to().Len() > maxBytesOfSQL {
			return errTooLong
		}
		switch p.kind {
		case code:
			out.add(p.text)
		case open:
			if out.optional != nil {
				return because("Its SQL has an optional part [[ … ]] inside another one.", "Copy the SQL by hand and use two parts.")
			}
			out.optional, out.decides = &strings.Builder{}, false
		case closing:
			if out.optional == nil {
				out.add(p.text) // The end of an array.
				continue
			}
			part, decides := out.optional.String(), out.decides
			if out.optional = nil; decides {
				part = "[[" + part + "]]"
			}
			out.add(part)
		case tag:
			if err := c.tag(ctx, out, p.text, tags); err != nil {
				return err
			}
		case quoted:
			expression, err := p.join(func(name string) (string, error) {
				t, ok := tags[name]
				if !ok || !slices.Contains([]string{"text", "number", "date", "boolean"}, t.Type) {
					return "", because("Its SQL has a tag inside quotes that is not a value.", "Copy the SQL by hand.")
				}
				return c.variable(t, out), nil
			})
			if err != nil {
				return err
			}
			appendValue(out.to(), expression)
		}
	}
	return nil
}

func (c *mbConverter) tag(ctx context.Context, out *text, name string, tags map[string]mbTag) error {
	t, ok := tags[name]
	switch {
	case ok:
	case strings.HasPrefix(name, "#"):
		t = mbTag{Name: name, Type: "card"}
	case strings.HasPrefix(name, "snippet:"):
		t = mbTag{Name: name, Type: "snippet", SnippetName: strings.TrimSpace(strings.TrimPrefix(name, "snippet:"))}
	default:
		t = mbTag{Name: name, Type: "text"}
	}
	switch t.Type {
	case "text", "number", "date", "boolean":
		if isAfterOrder(out.all()) {
			return because("Its SQL cannot be converted: "+errOrder.Error()+".", "Copy the SQL by hand, and use CASE.")
		}
		out.add(c.variable(t, out))
		return nil
	case "snippet":
		content, ok := c.reader.snippets[t.SnippetName]
		if !ok {
			return because(fmt.Sprintf("It uses the snippet %q, which Metabase does not have any more.", cut(t.SnippetName, 60)), "")
		}
		if len(c.inside) > maxNesting {
			return because("Its snippets are nested too deeply.", "")
		}
		c.question.approximate("Snippets are now a part of its SQL. A change of one does not reach the others any more.", "")
		c.inside = append(c.inside, 0)
		err := c.write(ctx, out, content, tags)
		c.inside = c.inside[:len(c.inside)-1]
		return err
	case "card":
		return c.other(ctx, out, t)
	case "dimension":
		return c.condition(ctx, out, t)
	case "temporal-unit":
		return c.unit(ctx, out, t)
	}
	return because(fmt.Sprintf("Its SQL has a tag of the kind %q, which Plotgres does not know.", cut(t.Type, 40)), "Copy the SQL by hand.")
}

// maxNesting is how many snippets and questions can be inside of each other.
const maxNesting = 10

var cardNumber = regexp.MustCompile(`^#(\d+)`)

// other puts the SQL of another question in the place of its number.
func (c *mbConverter) other(ctx context.Context, out *text, t mbTag) error {
	id := t.CardID
	if match := cardNumber.FindStringSubmatch(t.Name); id == 0 && match != nil {
		id, _ = strconv.Atoi(match[1]) // It has only digits. One that is too long is found nowhere.
	}
	card := c.reader.cards[id]
	switch {
	case card == nil:
		return because(fmt.Sprintf("It is built on question %d, which is gone or in the trash of Metabase.", id), "")
	case card.DatabaseID != c.question.card.DatabaseID:
		return because("It is built on a question of another database.", "")
	case slices.Contains(c.inside, id) || id == c.question.card.ID || len(c.inside) > maxNesting:
		return because("It is built on a question that is built on it.", "")
	}
	query, err := parseMBQuery(card.Query)
	if err != nil {
		return because("It is built on a question that Plotgres cannot read.", "")
	}
	var inner string
	if query.isSQL() {
		if slices.ContainsFunc(slices.Collect(maps.Values(query.tags)), func(t mbTag) bool { return t.Type != "card" && t.Type != "snippet" }) {
			return because(fmt.Sprintf("It is built on %q, which has parameters of its own.", cut(oneLine(card.Name), 80)), "Put the SQL of both together by hand.")
		}
		c.inside = append(c.inside, id)
		part := &text{}
		err = c.write(ctx, part, query.text, query.tags)
		c.inside = c.inside[:len(c.inside)-1]
		inner = part.whole.String()
	} else {
		inner, err = c.reader.compile(ctx, query.raw)
	}
	if err != nil {
		return err
	}
	// The line break ends a comment in the last line.
	out.add("(" + strings.TrimRight(strings.TrimSpace(inner), "; \n\t") + "\n)")
	c.question.approximate(fmt.Sprintf("It is built on the question %q. The SQL of that is now a part of its own, so a change there does not reach it any more.", cut(oneLine(card.Name), 80)), "")
	return nil
}

// declare adds a parameter, or returns the one that a tag has already.
func (c *mbConverter) declare(p parameters.Parameter, raw json.RawMessage) {
	if _, ok := c.question.parameter(p.Name); ok {
		return
	}
	setDefault(&c.question.item, &p, valuesOf(raw))
	c.question.Parameters = append(c.question.Parameters, p)
}

// setDefault takes over a value from the other product, or says that it has no equal.
func setDefault(i *item, p *parameters.Parameter, values []string) {
	if len(values) == 0 {
		return
	}
	for at, value := range values {
		converted, ok := convertValue(p.Type, value)
		if !ok || p.CheckValue(parameters.One(converted)) != nil {
			i.approximate(fmt.Sprintf("The value %q, with which %s began, has no equal in Plotgres.", cut(value, 60), labelOf(*p)), "Choose another default if it needs one.")
			return
		}
		values[at] = converted
	}
	if p.Multiple {
		p.DefaultValues = values
		return
	}
	if len(values) > 1 {
		i.approximate(fmt.Sprintf("%s began with several values, and can have only one here.", labelOf(*p)), "")
	}
	p.DefaultValue = &values[0]
}

func labelOf(p parameters.Parameter) string {
	if p.Label != "" {
		return p.Label
	}
	return p.Name
}

var variableTypes = map[string]parameters.Type{"text": parameters.Text, "number": parameters.Number, "date": parameters.Date, "boolean": parameters.Boolean}

func (c *mbConverter) variable(t mbTag, out *text) string {
	name := c.names.of(t.Name)
	out.decides = true
	kind := variableTypes[t.Type]
	c.declare(parameters.Parameter{Name: name, Label: cut(oneLine(t.DisplayName), 200), Type: kind, Required: t.Required}, t.Default)
	p, _ := c.question.parameter(name)
	at := slices.IndexFunc(c.question.Parameters, func(p parameters.Parameter) bool { return p.Name == name })
	if out.optional == nil && !p.Required { // Metabase does not run it without a value either.
		c.question.Parameters[at].Required = true
	}
	if p.Choices == nil {
		c.question.Parameters[at].Choices = c.choices(c.settings[t.Name], c.question.Parameters[at], nil)
	}
	c.question.inputs["tag:"+t.Name] = name
	return placeholder(name)
}

// choices are the list of values that a parameter has in Metabase. field is the column of a field filter.
func (c *mbConverter) choices(s mbParameter, p parameters.Parameter, field *mbField) *parameters.Choices {
	list := c.reader.listOf(&c.question.item, s, p)
	if list != nil || field == nil || s.QueryType == "none" || field.HasValues != "list" && s.QueryType != "list" {
		return list
	}
	if p.Type == parameters.Period || p.Type == parameters.Boolean || field.Table.Schema == "" {
		return nil
	}
	return &parameters.Choices{From: parameters.FromColumn, Schema: field.Table.Schema, Table: field.Table.Name, ValueColumn: field.Name}
}

// listOf reads a list that somebody chose: written by hand, or from a question.
func (r *mbReader) listOf(i *item, s mbParameter, p parameters.Parameter) *parameters.Choices {
	if s.QueryType == "none" || p.Type == parameters.Period || p.Type == parameters.Boolean {
		return nil
	}
	switch s.SourceType {
	case "static-list":
		var values []json.RawMessage
		s.SourceConfig.into("values", &values)
		list := &parameters.Choices{From: parameters.FromValues}
		for _, raw := range values {
			pair := valuesOf(raw)
			if len(pair) == 0 {
				continue
			}
			list.Values = append(list.Values, parameters.Choice{Value: pair[0], Label: cut(oneLine(pair[len(pair)-1]), 200)})
		}
		return checkedList(i, p, list)
	case "card":
		var id int
		if !s.SourceConfig.into("card_id", &id) {
			return nil
		}
		ref, _ := parseFieldRef(s.SourceConfig["value_field"])
		label, _ := parseFieldRef(s.SourceConfig["label_field"])
		value, known := r.columnOf(id, ref)
		if !known {
			i.approximate(fmt.Sprintf("The list of values of %s takes the first column of its question, which can be another one than in Metabase.", labelOf(p)), "Look at the list, and choose the column.")
		}
		text, _ := r.columnOf(id, label)
		return &parameters.Choices{From: parameters.FromQuestion, QuestionID: strconv.Itoa(id), ValueColumn: value, LabelColumn: text}
	}
	return nil
}

// columnOf returns the name of a column in the result of a question.
func (r *mbReader) columnOf(cardID int, ref fieldRef) (string, bool) {
	if ref.name != "" {
		return ref.name, true
	}
	if card := r.cards[cardID]; card != nil && ref.id != 0 {
		for _, column := range card.Columns {
			if column.ID == ref.id {
				return column.Name, true
			}
		}
	}
	return "", false
}

// checkedList returns the list if Plotgres accepts it.
func checkedList(i *item, p parameters.Parameter, list *parameters.Choices) *parameters.Choices {
	seen := map[string]bool{}
	list.Values = slices.DeleteFunc(list.Values, func(c parameters.Choice) bool {
		repeated := seen[c.Value]
		seen[c.Value] = true
		return repeated
	})
	p.Choices = list
	if err := parameters.CheckChoices([]parameters.Parameter{p}); err != nil {
		i.approximate(fmt.Sprintf("The list of values of %s does not fit into Plotgres.", labelOf(p)), "Add a list by hand.")
		return nil
	}
	return list
}

// condition writes a field filter: what Metabase puts there depends on the value, and Plotgres has it in the SQL.
func (c *mbConverter) condition(ctx context.Context, out *text, t mbTag) error {
	id, ok := t.field()
	if !ok {
		return because(fmt.Sprintf("The field filter %q has no column.", cut(t.Name, 60)), "")
	}
	field, err := c.reader.field(ctx, id)
	if err != nil {
		return err
	}
	c.question.compares[t.Name] = operatorOf(t.Widget)
	column := field.sql()
	if t.Alias != "" {
		column = t.Alias
	}
	condition, err := c.filter(t.Name, "tag:"+t.Name, t.DisplayName, t.Widget, column, field, t.Default, t.Required)
	if err != nil {
		return err
	}
	if out.optional != nil {
		out.decides = true
		out.add(condition.inside)
		return nil
	}
	out.add(condition.alone)
	return nil
}

// condition is SQL for a filter on a column. alone also stands where nothing decides whether it is there, and inside
// belongs into an optional part.
type condition struct{ alone, inside string }

// optionalCondition is true while the parameter has no value.
func optionalCondition(sql string) condition {
	return condition{alone: "(TRUE [[AND " + sql + "]])", inside: "(" + sql + ")"}
}

// filter declares the parameter of a filter of Metabase, and returns its condition. key is where it is in the inputs.
func (c *mbConverter) filter(original, key, label, widget, column string, field mbField, raw json.RawMessage, required bool) (condition, error) {
	p := parameters.Parameter{Label: cut(oneLine(label), 200), Type: parameters.Text, Required: required}
	use := func() string {
		p.Name = c.names.of(original)
		if _, ok := c.question.parameter(p.Name); !ok {
			setDefault(&c.question.item, &p, valuesOf(raw))
			p.Choices = c.choices(c.settings[original], p, &field)
			c.question.Parameters = append(c.question.Parameters, p)
		}
		c.question.inputs[key] = p.Name
		return p.Name
	}
	one := func(format string) (condition, error) {
		return optionalCondition(strings.NewReplacer("COLUMN", column, "VALUE", placeholder(use())).Replace(format)), nil
	}
	kind := field.kind()
	isTime := strings.HasPrefix(kind, "type/Date") || strings.HasPrefix(kind, "type/Instant")
	switch {
	case kind == "type/Boolean":
		p.Type = parameters.Boolean
	case kind == "type/UUID":
		p.Type = parameters.UUID
	case slices.Contains([]string{"type/Integer", "type/BigInteger", "type/SmallInteger"}, kind):
		p.Type = parameters.Integer
	case slices.Contains([]string{"type/Decimal", "type/Float", "type/Number"}, kind):
		p.Type = parameters.Number
	}
	switch widget {
	case "date/single":
		p.Type = parameters.Date
		return one("CAST(COLUMN AS date) = VALUE")
	case "date/range", "date/all-options", "date/month-year", "date/quarter-year", "date/relative":
		p.Type = parameters.Period
		name := use()
		return optionalCondition(column + " >= {{" + name + ".start}} AND " + column + " < {{" + name + ".end}}"), nil
	case "string/!=", "number/!=":
		p.Multiple = true
		return one("(COLUMN <> ALL(VALUE) OR COLUMN IS NULL)")
	case "string/contains", "string/does-not-contain", "string/starts-with", "string/ends-with":
		p.Type = parameters.Text
		formats := map[string]string{
			"string/contains":         "strpos(lower(COLUMN::text), lower(VALUE)) > 0",
			"string/does-not-contain": "(strpos(lower(COLUMN::text), lower(VALUE)) = 0 OR COLUMN IS NULL)",
			"string/starts-with":      "strpos(lower(COLUMN::text), lower(VALUE)) = 1",
			"string/ends-with":        "right(lower(COLUMN::text), length(VALUE)) = lower(VALUE)",
		}
		return one(formats[widget])
	case "number/>=":
		return one("COLUMN >= VALUE")
	case "number/<=":
		return one("COLUMN <= VALUE")
	case "number/between":
		return c.between(original, label, column, p.Type, valuesOf(raw)), nil
	case "", "none", "category", "id", "string/=", "number/=", "boolean/=", "location/city", "location/state", "location/zip_code", "location/country":
		if isTime {
			return condition{}, because(fmt.Sprintf("The filter %q compares a date in a way that Plotgres does not know.", cut(original, 60)), "Copy the SQL by hand and use a period.")
		}
		if p.Type == parameters.Boolean {
			return one("COLUMN = VALUE")
		}
		p.Multiple = true
		return one("COLUMN = ANY(VALUE)")
	}
	return condition{}, because(fmt.Sprintf("The filter %q is of the kind %q, which Plotgres does not know.", cut(original, 60), cut(widget, 40)), "Copy the SQL by hand.")
}

// operatorOf returns how a kind of filter compares. Kinds with the same one give the same rows for the same value.
func operatorOf(widget string) string {
	group, operator, _ := strings.Cut(widget, "/")
	switch group {
	case "date": // A period can also be one day.
		if operator == "single" {
			return "day"
		}
		return "period"
	case "string", "number", "boolean":
		return operator
	}
	return "=" // Such as id, category and location/city.
}

// between needs two parameters, because Plotgres has no range of numbers.
func (c *mbConverter) between(original, label, column string, kind parameters.Type, values []string) condition {
	var used [2]string
	for i, word := range []string{"from", "to"} {
		p := parameters.Parameter{Name: c.names.of(original + "_" + word), Label: cut(oneLine(label)+" "+word, 200), Type: kind}
		if len(values) == 2 {
			setDefault(&c.question.item, &p, values[i:i+1:i+1])
		}
		if _, ok := c.question.parameter(p.Name); !ok {
			c.question.Parameters = append(c.question.Parameters, p)
		}
		used[i] = placeholder(p.Name)
	}
	c.question.approximate(fmt.Sprintf("The range %s is now two parameters, from and to.", cut(label, 60)), "Filters of dashboards do not act on them. Add two filters by hand.")
	return condition{
		alone:  "(TRUE [[AND " + column + " >= " + used[0] + "]] [[AND " + column + " <= " + used[1] + "]])",
		inside: "(" + column + " BETWEEN " + used[0] + " AND " + used[1] + ")",
	}
}

// unit writes the column of a grouping by time.
func (c *mbConverter) unit(ctx context.Context, out *text, t mbTag) error {
	id, ok := t.field()
	if !ok {
		return because(fmt.Sprintf("The grouping %q has no column.", cut(t.Name, 60)), "")
	}
	field, err := c.reader.field(ctx, id)
	if err != nil {
		return err
	}
	column := field.sql()
	if t.Alias != "" {
		column = t.Alias
	}
	name := c.names.of(t.Name)
	p := parameters.Parameter{Name: name, Label: cut(oneLine(t.DisplayName), 200), Type: parameters.Text, Required: true, Choices: &parameters.Choices{From: parameters.FromValues, Only: true}}
	units := []string{"minute", "hour", "day", "week", "month", "quarter", "year"}
	for _, unit := range units {
		p.Choices.Values = append(p.Choices.Values, parameters.Choice{Value: unit, Label: unit})
	}
	first := valuesOf(t.Default)
	if len(first) != 1 || !slices.Contains(units, first[0]) {
		first = []string{"month"}
	}
	encoded, err := json.Marshal(first[0])
	if err != nil {
		return err
	}
	c.declare(p, encoded)
	c.question.inputs["tag:"+t.Name] = name
	c.question.approximate("Weeks begin on Monday in the grouping by time. In Metabase, a setting decides that.", "")
	out.decides = true
	out.add("date_trunc(" + placeholder(name) + ", " + column + ")")
	return nil
}

// compile returns the SQL that Metabase makes of a question.
func (r *mbReader) compile(ctx context.Context, query any) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, compileTimeout)
	defer cancel()
	var compiled mbCompiled
	err := r.ask.compile(ctx, "/api/dataset/native", query, &compiled)
	if errors.Is(err, errMissing) || errors.As(err, new(*refusal)) {
		return "", because("Metabase could not make SQL of this question.", "Open it in Metabase to see why.")
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(compiled.Query) == "" || len(compiled.Params) > 0 {
		return "", because("Metabase could not make complete SQL of this question.", "Use “View the SQL” in Metabase, and copy it.")
	}
	return compiled.Query, nil
}

// isNull finds the condition of mbQuery.withNull. The column can have the names of its table and schema.
var isNull = regexp.MustCompile(`((?:"(?:[^"]|"")+"\.)*"(?:[^"]|"")+") IS NULL`)

// newColumn returns the column that is compared with NULL in after, and nowhere in before.
func newColumn(before, after string) (string, bool) {
	known := map[string]bool{}
	for _, match := range isNull.FindAllStringSubmatch(before, -1) {
		known[match[1]] = true
	}
	column, places := "", 0
	for _, match := range isNull.FindAllStringSubmatch(after, -1) {
		if !known[match[1]] {
			column = match[1]
			places++
		}
	}
	return column, places == 1
}

// built takes the SQL that Metabase makes of a question of its builder, and adds what filters of dashboards act on.
func (c *mbConverter) built(ctx context.Context, query mbQuery, wanted []fieldTarget) (string, error) {
	sql, err := c.reader.compile(ctx, query.raw)
	if err != nil {
		return "", err
	}
	if pieces, err := split(sql, true); err != nil || len(pieces) != 1 {
		// Text in it looks like a parameter of Plotgres.
		if err != nil || slices.ContainsFunc(pieces, func(p piece) bool { return p.kind != code }) {
			return "", because("The SQL that Metabase makes of this question has braces or brackets that mean a parameter in Plotgres.", "Copy the SQL by hand.")
		}
	}
	c.question.approximate("It was built without SQL in Metabase. Plotgres has the SQL that Metabase made from it, so you change it as SQL here, not in the query builder.", "")
	refs, columns := []fieldRef{}, map[string]string{}
	for _, target := range wanted {
		if _, done := columns[target.ref.key()]; done {
			continue
		}
		columns[target.ref.key()] = ""
		with, err := query.withNull(target.ref)
		if err != nil {
			continue
		}
		after, err := c.reader.compile(ctx, with)
		if known := new(reason); errors.As(err, &known) {
			continue
		}
		if err != nil {
			return "", err
		}
		if column, ok := newColumn(sql, after); ok {
			columns[target.ref.key()] = column
			refs = append(refs, target.ref)
		}
	}
	if len(refs) == 0 {
		return sql, nil
	}
	with, err := query.withNull(refs...)
	if err != nil {
		return "", err
	}
	all, err := c.reader.compile(ctx, with)
	if known := new(reason); errors.As(err, &known) {
		return sql, nil
	}
	if err != nil {
		return "", err
	}
	next := all
	for _, ref := range refs {
		column := columns[ref.key()]
		if strings.Count(all, column+" IS NULL") != 1 {
			return sql, nil // It is not clear which one is which. Without inputs, the dashboards say so.
		}
		conditions := []string{}
		for _, target := range wanted {
			if target.ref.key() != ref.key() {
				continue
			}
			field := mbField{BaseType: ref.kind()}
			if ref.id != 0 {
				if field, err = c.reader.field(ctx, ref.id); err != nil {
					return "", err
				}
			}
			// Two dashboards can have filters with the same name for different columns.
			for _, end := range []string{"", "_from", "_to"} {
				c.names.as(target.key()+end, target.slug+end)
			}
			condition, err := c.filter(target.key(), target.key(), target.label, target.widget, column, field, nil, false)
			if known := new(reason); errors.As(err, &known) {
				continue
			}
			if err != nil {
				return "", err
			}
			conditions = append(conditions, condition.alone)
		}
		if len(conditions) == 0 {
			conditions = []string{"TRUE"}
		}
		next = strings.Replace(next, column+" IS NULL", strings.Join(conditions, " AND "), 1)
	}
	return c.finish(next), nil
}

// kind is the type of a column that has only a name.
func (ref fieldRef) kind() string {
	var kind string
	if json.Unmarshal(ref.options["base-type"], &kind) != nil {
		return ""
	}
	return kind
}
