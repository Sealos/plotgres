package importing

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// settings are the options of a chart or a parameter, of which each version of a product has others. What is there with
// another type than expected counts as absent.
type settings map[string]json.RawMessage

func (s settings) into(key string, target any) bool {
	raw, ok := s[key]
	return ok && string(raw) != "null" && json.Unmarshal(raw, target) == nil
}

func (s settings) text(key string) string {
	var text string
	s.into(key, &text)
	return text
}

func (s settings) flag(key string) bool {
	var flag bool
	s.into(key, &flag)
	return flag
}

func (s settings) number(key string) *float64 {
	var number float64
	if !s.into(key, &number) {
		return nil
	}
	return &number
}

func (s settings) under(key string) settings {
	var under settings
	s.into(key, &under)
	return under
}

// texts reads a list, or one text.
func (s settings) texts(key string) []string {
	var one string
	if s.into(key, &one) {
		return []string{one}
	}
	var several []any
	s.into(key, &several)
	texts := []string{}
	for _, value := range several {
		if text, ok := value.(string); ok {
			texts = append(texts, text)
		}
	}
	return texts
}

// has is whether something is set, and not to an empty list or object.
func (s settings) has(key string) bool {
	switch raw := strings.TrimSpace(string(s[key])); raw {
	case "", "null", "[]", "{}", "false", `""`:
		return false
	}
	return true
}

// keysInOrder returns the names in an object as they were written, because their order can mean something.
func keysInOrder(raw json.RawMessage) []string {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if first, err := decoder.Token(); err != nil || first != json.Delim('{') {
		return nil
	}
	keys := []string{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return keys
		}
		if name, ok := key.(string); ok {
			keys = append(keys, name)
		}
		var skipped json.RawMessage
		if decoder.Decode(&skipped) != nil {
			return keys
		}
	}
	return keys
}

// valuesOf reads the values of a parameter, which can be one, several or none, and texts, numbers or true.
func valuesOf(raw json.RawMessage) []string {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return nil
	}
	list, ok := value.([]any)
	if !ok {
		list = []any{value}
	}
	texts := []string{}
	for _, one := range list {
		switch one := one.(type) {
		case string:
			if one != "" {
				texts = append(texts, one)
			}
		case json.Number:
			texts = append(texts, one.String())
		case bool:
			texts = append(texts, strconv.FormatBool(one))
		}
	}
	return texts
}
