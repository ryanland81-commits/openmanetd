package battery

import "time"

const (
	// lowReadings is how many low readings in a row start the countdown. One
	// odd reading must never power a node off.
	lowReadings = 3
	// recoverMargin keeps a level that wavers around the threshold from
	// stopping and restarting the countdown.
	recoverMargin = 2.0
	// implausibleLowVolts is a cell voltage at which a low percentage cannot
	// be right.
	implausibleLowVolts = 3.9
	// settleTime is how long a gauge that only estimates charging gets before
	// its readings count. Its charge rate starts at zero, so without this a
	// node that boots on the charger with a low battery would halt again.
	settleTime = 3 * time.Minute
)

// guard decides when a low battery powers the node off. The zero value is
// ready to use.
type guard struct {
	started  time.Time
	deadline time.Time // zero while no countdown runs
	streak   int
}

// observe takes one valid reading. It returns true once the node must halt.
func (g *guard) observe(now time.Time, r Reading, threshold int, delay time.Duration) bool {
	if g.started.IsZero() {
		g.started = now
	}

	if !g.low(now, r, float64(threshold)) {
		g.reset()

		return false
	}

	if !g.deadline.IsZero() {
		return !now.Before(g.deadline)
	}

	g.streak++
	if g.streak >= lowReadings {
		g.deadline = now.Add(delay)
	}

	return false
}

func (g *guard) low(now time.Time, r Reading, threshold float64) bool {
	if threshold <= 0 || r.State == StateCharging || r.State == StateFull {
		return false
	}

	if r.VoltageV >= implausibleLowVolts {
		return false
	}

	if r.ExternalPower != nil {
		if *r.ExternalPower {
			return false
		}
	} else if now.Sub(g.started) < settleTime {
		return false
	}

	if !g.deadline.IsZero() {
		threshold += recoverMargin
	}

	return r.Percentage <= threshold
}

// reset stops a countdown, for instance because the battery cannot be read.
func (g *guard) reset() {
	g.streak = 0
	g.deadline = time.Time{}
}

// remaining returns the time left of the countdown, or false if none runs.
func (g *guard) remaining(now time.Time) (time.Duration, bool) {
	if g.deadline.IsZero() {
		return 0, false
	}

	return max(g.deadline.Sub(now), 0), true
}
