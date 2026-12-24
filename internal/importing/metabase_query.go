package importing

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
)

// mbQuery is the query of a card. Metabase has two forms of it: one with stages since version 57, and the one before.
type mbQuery struct {
	raw map[string]json.RawMessage
	// text and tags are of a query in SQL.
	text   string
	tags   map[string]mbTag
	stages int
}

type mbTag struct {
	Name        string          `json:"name"`
	DisplayName string          `json:"display-name"`
	Type        string          `json:"type"`
	Default     json.RawMessage `json:"default"`
	Required    bool            `json:"required"`
	Widget      string          `json:"widget-type"`
	FieldID     int             `json:"field-id"`
	Dimension   json.RawMessage `json:"dimension"`
	Alias       string          `json:"alias"`
	CardID      int             `json:"card-id"`
	SnippetName string          `json:"snippet-name"`
	ID          string          `json:"id"`
}

type mbStage struct {
	Native json.RawMessage `json:"native"`
	Tags   json.RawMessage `json:"template-tags"`
}

func (q mbQuery) isSQL() bool { return q.text != "" }

func parseMBQuery(raw json.RawMessage) (mbQuery, error) {
	var q mbQuery
	if err := json.Unmarshal(raw, &q.raw); err != nil {
		return q, err
	}
	if encoded, ok := q.raw["stages"]; ok {
		var stages []mbStage
		if err := json.Unmarshal(encoded, &stages); err != nil {
			return q, err
		}
		q.stages = len(stages)
		if len(stages) == 1 && len(stages[0].Native) > 0 {
			if err := json.Unmarshal(stages[0].Native, &q.text); err != nil {
				return q, err
			}
			var err error
			q.tags, err = parseTags(stages[0].Tags)
			return q, err
		}
		if len(stages) == 0 {
			return q, errors.New("no stages")
		}
		return q, nil
	}
	q.stages = 1
	if encoded, ok := q.raw["native"]; ok {
		var native struct {
			Query string          `json:"query"`
			Tags  json.RawMessage `json:"template-tags"`
		}
		if err := json.Unmarshal(encoded, &native); err != nil {
			return q, err
		}
		q.text = native.Query
		var err error
		q.tags, err = parseTags(native.Tags)
		return q, err
	}
	if _, ok := q.raw["query"]; !ok {
		return q, errors.New("no query")
	}
	return q, nil
}

// parseTags reads a list, or an object by the names.
func parseTags(raw json.RawMessage) (map[string]mbTag, error) {
	tags := map[string]mbTag{}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return tags, nil
	}
	if raw[0] == '{' {
		return tags, json.Unmarshal(raw, &tags)
	}
	var list []mbTag
	err := json.Unmarshal(raw, &list)
	for _, t := range list {
		tags[t.Name] = t
	}
	return tags, err
}

// field returns the identifier of the column of a field filter.
func (t mbTag) field() (int, bool) {
	if t.FieldID != 0 {
		return t.FieldID, true
	}
	ref, ok := parseFieldRef(t.Dimension)
	return ref.id, ok && ref.id != 0
}

// fieldRef names a column in a query of the builder.
type fieldRef struct {
	id      int
	name    string // if it has no identifier
	options map[string]json.RawMessage
}

// parseFieldRef reads ["field", id, options], ["field", options, id] and ["field-id", id].
func parseFieldRef(raw json.RawMessage) (ref fieldRef, ok bool) {
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil || len(parts) < 2 {
		return ref, false
	}
	var word string
	if json.Unmarshal(parts[0], &word) != nil || word != "field" && word != "field-id" {
		return ref, false
	}
	for _, part := range parts[1:] {
		if json.Unmarshal(part, &ref.id) == nil && string(part) != "null" {
			continue
		}
		if json.Unmarshal(part, &ref.name) == nil && string(part) != "null" {
			continue
		}
		if json.Unmarshal(part, &ref.options) != nil {
			return ref, false
		}
	}
	return ref, ref.id != 0 || ref.name != ""
}

// key is the same for the same column, reached in the same way.
func (ref fieldRef) key() string {
	return "field:" + strconv.Itoa(ref.id) + ":" + ref.name + ":" + string(ref.options["source-field"]) + ":" + string(ref.options["join-alias"])
}

// withNull returns the query with the condition that a column is null, for each of these. It is only there to see where a
// condition on that column comes into the SQL.
func (q mbQuery) withNull(refs ...fieldRef) (map[string]json.RawMessage, error) {
	next := map[string]json.RawMessage{}
	for key, value := range q.raw {
		next[key] = value
	}
	encode := func(value any) json.RawMessage {
		encoded, _ := json.Marshal(value) // Of texts, numbers and what was JSON before.
		return encoded
	}
	column := func(ref fieldRef) any {
		if ref.id != 0 {
			return ref.id
		}
		return ref.name
	}
	if raw, ok := q.raw["stages"]; ok {
		var stages []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &stages); err != nil || len(stages) != 1 {
			return nil, errors.New("not one stage")
		}
		var filters []json.RawMessage
		if before, ok := stages[0]["filters"]; ok {
			if err := json.Unmarshal(before, &filters); err != nil {
				return nil, err
			}
		}
		for i, ref := range refs {
			options := map[string]json.RawMessage{}
			for key, value := range ref.options {
				options[key] = value
			}
			// Each part has an identifier of its own. These are never stored, and are the same each time.
			options["lib/uuid"] = encode(fixedUUID(2 * i))
			filters = append(filters, encode([]any{"is-null", map[string]string{"lib/uuid": fixedUUID(2*i + 1)}, []any{"field", options, column(ref)}}))
		}
		stages[0]["filters"] = encode(filters)
		next["stages"] = encode(stages)
		return next, nil
	}
	var query map[string]json.RawMessage
	if err := json.Unmarshal(q.raw["query"], &query); err != nil {
		return nil, err
	}
	if _, nested := query["source-query"]; nested {
		return nil, errors.New("not one stage")
	}
	all := []any{"and"}
	if before, ok := query["filter"]; ok && string(before) != "null" {
		all = append(all, before)
	}
	for _, ref := range refs {
		var options any
		if len(ref.options) > 0 {
			options = ref.options
		}
		all = append(all, []any{"is-null", []any{"field", column(ref), options}})
	}
	if len(all) == 2 {
		query["filter"] = encode(all[1])
	} else {
		query["filter"] = encode(all)
	}
	next["query"] = encode(query)
	return next, nil
}

func fixedUUID(n int) string {
	digits := strconv.FormatInt(int64(1000+n), 16)
	return "00000000-0000-4000-8000-" + string(bytes.Repeat([]byte("0"), 12-len(digits))) + digits
}

// fieldTarget is a column of a question on which a filter of a dashboard acts.
type fieldTarget struct {
	ref fieldRef
	// widget is the kind of the filter.
	widget string
	slug   string
	label  string
}

// key names it in mbQuestion.inputs.
func (t fieldTarget) key() string { return t.ref.key() + ":" + t.widget }

// targetOf reads what a filter of a dashboard acts on: a tag in SQL, or a column.
func targetOf(raw json.RawMessage) (tagName string, ref fieldRef, ok bool) {
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil || len(parts) < 2 {
		return "", ref, false
	}
	var inner []json.RawMessage
	if json.Unmarshal(parts[1], &inner) == nil && len(inner) == 2 {
		var word, name string
		if json.Unmarshal(inner[0], &word) == nil && word == "template-tag" && json.Unmarshal(inner[1], &name) == nil {
			return name, ref, true
		}
	}
	ref, ok = parseFieldRef(parts[1])
	return "", ref, ok
}

// fieldsNeeded returns the columns on which filters act, by card. The order is the same each time.
func fieldsNeeded(dashboards []*mbDashboard) map[int][]fieldTarget {
	needed := map[int][]fieldTarget{}
	for _, d := range dashboards {
		for _, p := range d.Parameters {
			for _, c := range d.Cards {
				for _, m := range c.Mappings {
					if m.ParameterID != p.ID || c.CardID == nil || m.CardID != *c.CardID {
						continue
					}
					name, ref, ok := targetOf(m.Target)
					target := fieldTarget{ref, p.Type, p.Slug, p.Name}
					if ok && name == "" && !slices.ContainsFunc(needed[m.CardID], func(other fieldTarget) bool { return other.key() == target.key() }) {
						needed[m.CardID] = append(needed[m.CardID], target)
					}
				}
			}
		}
	}
	return needed
}
