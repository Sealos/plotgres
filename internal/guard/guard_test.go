package guard

import (
	"context"
	"strings"
	"testing"
)

func TestAPanicIsCaughtOnlyWithAGuard(t *testing.T) {
	t.Parallel()
	mistake := func() { panic("a mistake") }
	var got any
	var where string
	g := New(func(reason any, stack []byte) { got, where = reason, string(stack) })
	Of(context.WithoutCancel(With(t.Context(), g))).Wrap(mistake)()
	if got != "a mistake" || !strings.Contains(where, "guard_test.go") {
		t.Errorf("caught %v at %s", got, where)
	}

	defer func() {
		if recover() == nil {
			t.Error("the panic is gone, and nobody learned of it")
		}
	}()
	Of(t.Context()).Wrap(mistake)()
}
