package dashboards

import (
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/parameters"
)

func TestKeepIdentity(t *testing.T) {
	t.Parallel()
	on := func(text string) acts {
		found := acts{}
		for _, one := range strings.Fields(text) {
			question, parameter, _ := strings.Cut(one, ".")
			found[[2]string{question, parameter}] = true
		}
		return found
	}
	type given struct{ name, acts, kind string }
	for name, c := range map[string]struct {
		before, next []given
		known        map[string]string
		want         string // the identifiers of the next ones, which are the earlier names, or - for a new one
	}{
		"the same names":          {[]given{{"a", "q.x", ""}, {"b", "q.y", ""}}, []given{{"b", "q.y", ""}, {"a", "q.x", ""}}, nil, "b a"},
		"another name":            {[]given{{"a", "q.x r.x", ""}, {"b", "q.y", ""}}, []given{{"c", "q.x r.x", ""}, {"b", "q.y", ""}}, nil, "a b"},
		"another name and a card": {[]given{{"a", "q.x", ""}}, []given{{"c", "q.x r.x", ""}}, nil, "a"},
		"exchanged names":         {[]given{{"a", "q.x", ""}, {"b", "q.y", ""}}, []given{{"b", "q.x", ""}, {"a", "q.y", ""}}, nil, "a b"},
		"two could be it":         {[]given{{"a", "q.x r.x", ""}}, []given{{"c", "q.x", ""}, {"d", "r.x", ""}}, nil, "- -"},
		"it could be two":         {[]given{{"a", "q.x", ""}, {"b", "r.x", ""}}, []given{{"c", "q.x r.x", ""}}, nil, "-"},
		"another type":            {[]given{{"a", "q.x", ""}}, []given{{"c", "q.x", "number"}}, nil, "-"},
		"acts on something else":  {[]given{{"a", "q.x", ""}}, []given{{"c", "r.x", ""}}, nil, "-"},
		"the name, elsewhere":     {[]given{{"a", "q.x", ""}}, []given{{"a", "r.x", ""}}, nil, "a"},
		"known":                   {[]given{{"a", "q.x", ""}}, []given{{"c", "r.y", ""}, {"a", "q.x", ""}}, map[string]string{"c": "a"}, "a -"},
		"known, and gone here":    {[]given{{"a", "q.x", ""}}, []given{{"c", "r.y", ""}}, map[string]string{"c": "z"}, "-"},
		"known twice":             {[]given{{"a", "q.x", ""}}, []given{{"c", "", ""}, {"d", "", ""}}, map[string]string{"c": "a", "d": "a"}, "a -"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var before, next []filter
			actBefore, actNow := map[string]acts{}, map[string]acts{}
			typeOf := func(g given) parameters.Type {
				if g.kind != "" {
					return parameters.Type(g.kind)
				}
				return parameters.Text
			}
			for _, g := range c.before {
				before, actBefore[g.name] = append(before, filter{ID: g.name, Name: g.name, Type: typeOf(g)}), on(g.acts)
			}
			for _, g := range c.next {
				next, actNow[g.name] = append(next, filter{Name: g.name, Type: typeOf(g)}), on(g.acts)
			}
			keepIdentity(next, before, c.known, actNow, actBefore)
			got := make([]string, len(next))
			for i, f := range next {
				if got[i] = f.ID; f.ID == "" {
					got[i] = "-"
				}
			}
			if strings.Join(got, " ") != c.want {
				t.Errorf("they are %q", got)
			}
		})
	}
}
