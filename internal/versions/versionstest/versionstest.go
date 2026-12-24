// Package versionstest checks how documents of an earlier Plotgres are read.
package versionstest

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

// WantKept fails the test if something of a document is not in what it became. There can be more in it.
func WantKept(t *testing.T, name string, before, after []byte) {
	t.Helper()
	var old, next any
	if err := json.Unmarshal(before, &old); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if err := json.Unmarshal(after, &next); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	for _, lost := range compare("", old, next) {
		t.Errorf("%s: %s", name, lost)
	}
}

func compare(place string, before, after any) (lost []string) {
	switch old := before.(type) {
	case map[string]any:
		next, _ := after.(map[string]any)
		for key, value := range old {
			lost = append(lost, compare(place+"."+key, value, next[key])...)
		}
	case []any:
		next, _ := after.([]any)
		if len(next) != len(old) {
			return []string{fmt.Sprintf("%s has %d parts, and had %d", place, len(next), len(old))}
		}
		for i, value := range old {
			lost = append(lost, compare(fmt.Sprintf("%s[%d]", place, i), value, next[i])...)
		}
	default:
		if !reflect.DeepEqual(before, after) {
			lost = append(lost, fmt.Sprintf("%s is %v, and was %v", place, after, before))
		}
	}
	return lost
}
