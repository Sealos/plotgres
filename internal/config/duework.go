package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// DueWorkMode says who does what is due: schedules, alerts, reports, messages that wait, and the deletion of old records.
type DueWorkMode string

// Modes.
const (
	// DueInBackground does it by itself, for as long as the server runs.
	DueInBackground DueWorkMode = "background"
	// DueByRoute does it when somebody calls a route, for hosts that stop the server between requests.
	DueByRoute DueWorkMode = "route"
	// DueNever refuses schedules, alerts and reports.
	DueNever DueWorkMode = "off"
)

// DueWork is how what is due gets done.
type DueWork struct {
	Mode DueWorkMode
	// Secret is what a caller of the route has to send, and Time how long one call can take. Only for DueByRoute.
	Secret Secret
	Time   time.Duration
}

const (
	// shortestCronSecret is what hosts such as Vercel ask for too. A wrong one costs an attempt, but nobody is kept out
	// after some, so it has to be too long to guess.
	shortestCronSecret = 16
	leastCronSeconds   = 15
	mostCronSeconds    = 3600
	defaultCronSeconds = 50
)

func dueWork(getenv func(string) string) (DueWork, error) {
	const modeName, secondsName = "PLOTGRES_DUE_WORK", "PLOTGRES_CRON_SECONDS"
	d := DueWork{Mode: DueWorkMode(getenv(modeName))}
	if d.Mode == "" {
		d.Mode = DueInBackground
	}
	if d.Mode != DueInBackground && d.Mode != DueByRoute && d.Mode != DueNever {
		return DueWork{}, fmt.Errorf("%s must be background, route or off", modeName)
	}
	source, secret, err := valueOrFile(getenv, "PLOTGRES_CRON_SECRET")
	seconds, secondsErr := positiveNumber(getenv, secondsName, defaultCronSeconds, mostCronSeconds)
	secret = strings.TrimSpace(secret)
	switch {
	case secondsErr == nil && seconds < leastCronSeconds:
		secondsErr = fmt.Errorf("%s must be at least %d, because the work needs some seconds to end well", secondsName, leastCronSeconds)
	case err != nil:
	case d.Mode != DueByRoute && (source != "" || getenv(secondsName) != ""):
		err = fmt.Errorf("PLOTGRES_CRON_SECRET and %s need %s=route", secondsName, modeName)
	case d.Mode != DueByRoute:
	case source == "":
		err = fmt.Errorf("%s=route needs PLOTGRES_CRON_SECRET or PLOTGRES_CRON_SECRET_FILE; create one with: openssl rand -hex 32", modeName)
	case len(secret) < shortestCronSecret || strings.ContainsFunc(secret, func(r rune) bool { return r <= ' ' || r > '~' }):
		err = fmt.Errorf("%s must have at least %d letters, digits or signs, and no spaces; create one with: openssl rand -hex 32", source, shortestCronSecret)
	}
	if err := errors.Join(err, secondsErr); err != nil {
		return DueWork{}, err
	}
	if d.Mode == DueByRoute {
		d.Secret, d.Time = NewSecret([]byte(secret)), time.Duration(seconds)*time.Second
	}
	return d, nil
}
