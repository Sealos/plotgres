package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/server"
)

// How much of something gets to the model. More would fill its memory, and nobody would read it.
const (
	// maxAnswer is for the text of every answer, in bytes. Tools do not have to look after it: see answer.encode.
	maxAnswer = 60_000
	// maxNotes is what the notes about what is missing can take of that.
	maxNotes = 4000
	// minPiece is the least that is worth the beginning of an item that never fits.
	minPiece = maxAnswer / 4
	// slack is for the names of parts for which nothing is left.
	slack = 500
)

// answer is what a tool found: its parts, the ones that matter most first. What does not fit is left out, and the
// answer says so.
type answer struct {
	parts []part
	// notes say what else the model has to know about what is there.
	notes []string
}

func (a *answer) note(format string, args ...any) {
	a.notes = append(a.notes, fmt.Sprintf(format, args...))
}

// part is one field of an answer.
type part struct {
	name string
	// value is short, and always there. The other two can be cut.
	value any
	text  *string
	items []any
	isAll bool // a list, also if it has no items
	// most is how many items there are in one answer at most, or 0.
	most int
	// more is whether there are more items than these, nobody knows how many.
	more bool
	// count is the name of a field for how many items are in the answer. It can be empty.
	count string
	// rest says how to get what is missing, if it is not the next piece of this part.
	rest string
}

// short is a part of a few hundred bytes at most.
func short(name string, value any) part { return part{name: name, value: value} }

// long is a text that can be cut.
func long(name, text string) part { return part{name: name, text: &text} }

// maxStructured is how long something with fields can be in an answer. That is more than what people build by hand.
const maxStructured = 8000

// structured is a part with fields. One that is very long becomes a text with its JSON, which can be cut.
func structured(name string, value any) part {
	if text := encode(value); len(text) > maxStructured {
		return long(name, text)
	}
	return short(name, value)
}

// list is a part that can be cut after each item.
func list[T any](name string, items []T) part {
	p := part{name: name, items: make([]any, len(items)), isAll: true}
	for i, item := range items {
		p.items[i] = item
	}
	return p
}

// piece is which piece of an answer a request asks for. Without a part, it is the beginning of all of them.
type piece struct {
	Part string
	// Skip is how many characters or items of it were in the answers before.
	Skip int
}

// encode returns the text of an answer, which never has more than maxAnswer bytes. Every answer of a tool and every
// error is made here, so that all of them are marked as data.
func (a answer) encode(tool string, asked piece) (string, error) {
	if asked.Part != "" {
		var chosen []part
		found := false
		for _, p := range a.parts {
			if p.name == asked.Part {
				if length := p.length(); asked.Skip > length {
					return "", server.Invalid("invalid_skip", fmt.Sprintf("The part %s ends at %d.", p.name, length))
				}
				found = true
			} else if p.text != nil || p.isAll {
				continue
			}
			chosen = append(chosen, p)
		}
		if !found {
			return "", server.Invalid("invalid_part", "This answer has no part with that name.")
		}
		a.parts = chosen
	}
	notice := field("notice", asData)
	space := maxAnswer - len(notice) - maxNotes - slack - len("{}")
	fields, notes, alone := []string{}, []string{}, space
	for _, p := range a.parts {
		if p.text == nil && !p.isAll {
			alone -= len(field(p.name, p.value)) + 1
		}
	}
	left := alone // for what can be cut
	for _, p := range a.parts {
		if p.text == nil && !p.isAll {
			fields = append(fields, field(p.name, p.value))
			continue
		}
		from := 0
		if p.name == asked.Part {
			from = asked.Skip
		}
		encoded, note := p.fit(tool, from, left, alone)
		left -= len(encoded) + 1
		fields = append(fields, encoded)
		if note != "" {
			notes = append(notes, note)
		}
	}
	if notes = append(notes, a.notes...); len(notes) > 0 { // How to go on comes first, because the others can be long.
		text := beginning(strings.Join(notes, " "), maxNotes-len(field("cut", ""))-1)
		fields = append([]string{field("cut", text)}, fields...)
	}
	return "{" + strings.Join(append([]string{notice}, fields...), ",") + "}", nil
}

// encodeError is encode for what went wrong. The message can quote values of the database.
func encodeError(message string) string {
	notice := field("notice", asData)
	return "{" + notice + "," + field("error", beginning(message, maxAnswer-len(notice)-100)) + "}"
}

func (p part) length() int {
	if p.text != nil {
		return utf8.RuneCountInString(*p.text)
	}
	return len(p.items)
}

// fit encodes as much of a part as there is space for, and says what is missing.
func (p part) fit(tool string, from, space, alone int) (encoded, note string) {
	rest := func(next int) string {
		if p.rest != "" {
			return p.rest
		}
		return fmt.Sprintf(`For the rest, call %s again with the same arguments, "part": %q and "skip": %d.`, tool, p.name, next)
	}
	if p.text != nil {
		runes := []rune(*p.text)
		whole := string(runes[from:])
		text := whole
		if size(whole)+len(field(p.name, "")) > space {
			text = beginning(whole, space-len(field(p.name, "")))
		}
		next := from + utf8.RuneCountInString(strings.TrimSuffix(text, ellipsis))
		if text == whole {
			next = len(runes)
		}
		if from > 0 || next < len(runes) {
			note = fmt.Sprintf("Of %q, only the characters %d to %d of %d are here.", p.name, from+1, next, len(runes))
		}
		if next < len(runes) {
			note += " " + rest(next)
		}
		return field(p.name, text), note
	}

	b, count := &strings.Builder{}, 0
	b.WriteString(field(p.name, []any{})) // Without the bracket at its end, see below.
	head := b.String()
	space -= len(head)
	if p.count != "" {
		space -= len(field(p.count, len(p.items))) + 1
	}
	var kept []string
	tooLong := 0
	for _, item := range p.items[from:] {
		if p.most > 0 && count == p.most {
			break
		}
		text := encode(item)
		if len(text) > alone-len(head)-100 && space >= minPiece { // It would not fit on the next page either.
			text, tooLong = encode(beginning(text, minPiece-100)), tooLong+1
		}
		if len(text)+1 > space {
			break
		}
		space -= len(text) + 1
		kept = append(kept, text)
		count++
	}
	encoded = head[:len(head)-1] + strings.Join(kept, ",") + "]"
	if p.count != "" {
		encoded += "," + field(p.count, count)
	}
	next := from + count
	switch {
	case p.more:
		note = fmt.Sprintf("Only the first %d %s are here, and there are more. Do not take them for all of the result. %s", count, p.name, rest(next))
	case next < len(p.items) || from > 0:
		note = fmt.Sprintf("Of %q, only %d to %d of %d are here.", p.name, from+1, next, len(p.items))
		if count == 0 {
			note = fmt.Sprintf("Of %q, none of the %d from %d on is here.", p.name, len(p.items)-from, from+1)
		}
		if next < len(p.items) {
			note += " " + rest(next)
		}
	}
	if tooLong > 0 {
		note = strings.TrimSpace(note + fmt.Sprintf(" %d of %q are too long, so only their beginning is here, as a text that ends with %s.", tooLong, p.name, ellipsis))
		if p.rest != "" && !strings.Contains(note, p.rest) {
			note += " " + p.rest
		}
	}
	return encoded, note
}

const ellipsis = "…"

// beginning returns as much of a text as takes at most this many bytes in JSON, with an ellipsis if something is
// missing.
func beginning(text string, most int) string {
	if size(text) <= most {
		return text
	}
	runes := []rune(text)
	// How many characters are too many already. An escaped one takes up to 6 bytes.
	n := sort.Search(len(runes), func(n int) bool { return size(string(runes[:n+1]))+len(ellipsis) > most })
	return string(runes[:n]) + ellipsis
}

// size is how many bytes a text takes in JSON, with its quotes.
func size(text string) int { return len(encode(text)) }

func field(name string, value any) string { return encode(name) + ":" + encode(value) }

// encode is JSON on one line. No browser reads it, so < stays as it is, which is shorter.
func encode(value any) string {
	b := &bytes.Buffer{}
	encoder := json.NewEncoder(b)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		panic(fmt.Sprintf("mcp: encode %T: %v", value, err)) // Only for types without a form in JSON.
	}
	return strings.TrimSpace(b.String())
}
