package runs

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestSearchWords(t *testing.T) {
	t.Parallel()
	many := make([]string, 30)
	for i := range many {
		many[i] = fmt.Sprintf("w%d", i)
	}
	for _, test := range []struct {
		text string
		want []string
	}{
		{" \n", nil},
		{"Orders  total\torders ORDERS Größe größe", []string{"Orders", "total", "Größe"}},
		{strings.Repeat("a ", 50) + "b", []string{"a", "b"}},
		{strings.Join(many, " "), many[:maxSearchWords]},
	} {
		if got := searchWords(test.text); !slices.Equal(got, test.want) {
			t.Errorf("%q has the words %q, want %q", test.text, got, test.want)
		}
	}
}
