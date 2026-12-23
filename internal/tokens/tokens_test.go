package tokens

import (
	"testing"
	"time"
)

func TestForm(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, prefix := range []string{personalPrefix, servicePrefix} {
		for range 100 {
			token := newToken(prefix)
			if !form.MatchString(token) || seen[token] {
				t.Fatalf("token = %q", token)
			}
			seen[token] = true
		}
	}
	good := newToken(personalPrefix)
	for _, bad := range []string{"", good[:len(good)-1], good + "A", " " + good, good + "\n", "plotgres_adm_" + good[len(personalPrefix):]} {
		if form.MatchString(bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	now := time.Unix(0, 0)
	l := newLimits()
	l.now = func() time.Time { return now }

	var leaves []func()
	for range maxParallel {
		leave, _ := l.enter("a", false)
		if leave == nil {
			t.Fatal("refused within the limit")
		}
		leaves = append(leaves, leave)
	}
	if leave, wait := l.enter("a", false); leave != nil || wait <= 0 {
		t.Error("more at once than allowed")
	}
	if leave, _ := l.enter("b", false); leave == nil {
		t.Error("one token holds up another")
	}
	// What it runs can still be listed and cancelled, and that has the same limit of its own.
	var inspecting []func()
	for range maxParallel {
		leave, _ := l.enter("a", true)
		if leave == nil {
			t.Fatal("a busy token cannot look at what it runs")
		}
		inspecting = append(inspecting, leave)
	}
	if leave, _ := l.enter("a", true); leave != nil {
		t.Error("more at once than allowed, to look at the others")
	}
	for _, leave := range inspecting {
		leave()
	}
	for _, leave := range leaves {
		leave()
	}
	for range burst - maxParallel {
		leave, _ := l.enter("a", false)
		if leave == nil {
			t.Fatal("refused within the burst")
		}
		leave()
	}
	leave, wait := l.enter("a", false)
	if leave != nil || wait <= 0 || wait > 1/rate {
		t.Errorf("after the burst: wait %v", wait)
	}
	if leave, _ := l.enter("a", true); leave == nil {
		t.Error("after the burst, a token cannot stop what it runs")
	} else {
		leave()
	}
	now = now.Add(time.Second)
	for range int(rate) {
		if leave, _ := l.enter("a", false); leave == nil {
			t.Fatal("refused after a second")
		} else {
			leave()
		}
	}
	if leave, _ := l.enter("a", false); leave != nil {
		t.Error("more than the rate")
	}
	now = now.Add(time.Hour)
	l.enter("c", false)
	if _, kept := l.byToken["a"]; kept {
		t.Error("a token that is idle is not forgotten")
	}
}
