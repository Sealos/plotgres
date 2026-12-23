package catalog

import (
	"testing"
	"time"
)

// What was not looked at can be any table, so it has to be asked again soon, whatever else is not known.
func TestADatabaseThatDoesNotAnswerIsTheDoubtThatCounts(t *testing.T) {
	t.Parallel()
	kept := Query{Kept: []KeptRelation{{OID: 1, Schema: "public", Name: "orders"}}}
	for name, before := range map[string]Reads{
		"a query that PostgreSQL refuses": {},
		"a function":                      {Doubt: DoubtFunction, Functions: []string{"peek"}},
		"too many tables":                 {Doubt: DoubtTooMany},
	} {
		l := look{until: time.Now().Add(-time.Second), parts: map[int]bool{}, at: map[uint32]int{}} // Too late to look for the stored tables.
		l.add(before)
		if err := l.query(t.Context(), kept); err != nil {
			t.Fatal(err)
		}
		if l.found.Doubt != DoubtUnavailable || len(l.found.Functions) != len(before.Functions) {
			t.Errorf("%s: the doubt is %q, with the functions %v", name, l.found.Doubt, l.found.Functions)
		}
		l.doubt(DoubtFunction)
		if l.found.Doubt != DoubtUnavailable {
			t.Errorf("%s: another doubt hides it", name)
		}
	}
}
