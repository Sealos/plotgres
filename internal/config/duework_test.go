package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDueWork(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte("0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		values map[string]string
		mode   DueWorkMode
		time   time.Duration
		err    string
	}{
		"nothing":            {nil, DueInBackground, 0, ""},
		"off":                {map[string]string{"PLOTGRES_DUE_WORK": "off"}, DueNever, 0, ""},
		"a route":            {map[string]string{"PLOTGRES_DUE_WORK": "route", "PLOTGRES_CRON_SECRET": "0123456789abcdef"}, DueByRoute, 50 * time.Second, ""},
		"a file":             {map[string]string{"PLOTGRES_DUE_WORK": "route", "PLOTGRES_CRON_SECRET_FILE": file, "PLOTGRES_CRON_SECONDS": "290"}, DueByRoute, 290 * time.Second, ""},
		"another word":       {map[string]string{"PLOTGRES_DUE_WORK": "never"}, "", 0, "must be background, route or off"},
		"no secret":          {map[string]string{"PLOTGRES_DUE_WORK": "route"}, "", 0, "needs PLOTGRES_CRON_SECRET or"},
		"a short secret":     {map[string]string{"PLOTGRES_DUE_WORK": "route", "PLOTGRES_CRON_SECRET": "hunter2"}, "", 0, "at least 16"},
		"a secret in words":  {map[string]string{"PLOTGRES_DUE_WORK": "route", "PLOTGRES_CRON_SECRET": "hunter2 and some more"}, "", 0, "no spaces"},
		"a secret for what?": {map[string]string{"PLOTGRES_CRON_SECRET": "0123456789abcdef"}, "", 0, "need PLOTGRES_DUE_WORK=route"},
		"no time":            {map[string]string{"PLOTGRES_DUE_WORK": "route", "PLOTGRES_CRON_SECRET": "0123456789abcdef", "PLOTGRES_CRON_SECONDS": "5"}, "", 0, "at least 15"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := dueWork(func(name string) string { return test.values[name] })
			if test.err != "" {
				if err == nil || !strings.Contains(err.Error(), test.err) || strings.Contains(err.Error(), "hunter2") {
					t.Fatalf("the error is %v", err)
				}
				return
			}
			if err != nil || got.Mode != test.mode || got.Time != test.time {
				t.Fatalf("%+v, %v", got, err)
			}
			if test.mode == DueByRoute && string(got.Secret.Reveal()) != "0123456789abcdef" {
				t.Error("the secret is another one")
			}
		})
	}
}
