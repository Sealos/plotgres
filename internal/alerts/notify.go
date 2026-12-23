package alerts

import "time"

// Repeat is how often recipients are told the same again.
type Repeat string

// The values are the ones stored in the metadata database.
const (
	Once       Repeat = "once"
	EveryCheck Repeat = "every_check"
	AfterPause Repeat = "after_pause"
)

// telling is what decides whether a check sends messages.
type telling struct {
	repeat Repeat
	pause  time.Duration
	// told is what the last messages said, and toldFor the regular time of their check. told is
	// empty if there were none.
	told    State
	toldFor time.Time
	muted   bool
}

// due reports whether recipients are told of what a check at a regular time found. It compares
// with what they know, not with the check before. So what changes while an alert is muted is
// told afterwards, if it is still so, and a change is told once even if a run is repeated.
//
// Regular times are compared, because the checks themselves start a little earlier or later
// each time: an hourly check with a pause of an hour would otherwise skip every other one.
func (t telling) due(found State, at time.Time) bool {
	switch {
	case t.muted:
		return false
	case found == Normal:
		return t.told == Triggered || t.told == Failed
	case found != t.told:
		return true
	case t.repeat == EveryCheck:
		return true
	case t.repeat == AfterPause:
		pause := t.pause
		if pause >= 24*time.Hour {
			pause -= time.Hour // A day has 23 hours when the clocks go forward.
		}
		return at.Sub(t.toldFor) >= pause
	}
	return false
}
