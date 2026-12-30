package battery

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	pollInterval      = 10 * time.Second
	countdownInterval = 2 * time.Second
	// The hardware may answer late after a cold start, so detection gets a
	// few tries. Afterwards the monitor stops and costs nothing.
	detectTries = 6
	// failuresUntilUnavailable is how many failed reads in a row it takes
	// before the last reading is no longer shown.
	failuresUntilUnavailable = 3

	historyInterval = time.Minute
	historyLen      = 61 // one hour, both ends included

	// The time left is only given once the level fell far enough for long
	// enough to work out a rate.
	rateMinAge  = 10 * time.Minute
	rateMinDrop = 1.0

	// cutDelay is how long a board that can cut the power waits, so that the
	// node has halted and its SD card is idle by then.
	cutDelay = 90 * time.Second
)

// Settings are read on every use, so a change needs no restart.
type Settings interface {
	// GetBatteryShutdownPercent returns the level that powers the node off,
	// or 0 for never.
	GetBatteryShutdownPercent() int
	GetBatteryShutdownDelay() time.Duration
	GetBatterySoftButton() bool
}

// Sample is one entry of the history.
type Sample struct {
	Time       time.Time
	VoltageV   float64
	Percentage float64
}

// Status is a snapshot of what the monitor knows.
type Status struct {
	Err string
	// Name is empty until hardware is found.
	Name string
	Bus  string
	// ShutdownIn is nil while no countdown runs.
	ShutdownIn *time.Duration
	// TimeLeft is the time until the shutdown level, or until empty when the
	// shutdown is off. Nil while unknown.
	TimeLeft        *time.Duration
	History         []Sample
	Reading         Reading
	ShutdownPercent int
	Address         uint16
	Available       bool
}

// Monitor polls the battery and powers the node off when it runs low. Set the
// exported fields before Start; Poll and Start must not be used together.
type Monitor struct { //nolint:govet // fieldalignment: mu must sit directly above the fields it guards (.claude/rules/concurrency.md); the pointer-scan-optimal layout would separate them.
	Log      zerolog.Logger
	Bus      Bus
	Settings Settings
	// PowerOff halts the operating system.
	PowerOff func(context.Context) error
	BusName  string

	// Used by the polling goroutine only.
	gauge    Gauge
	guard    guard
	tries    int
	failures int
	halting  bool

	mu               sync.Mutex // protects the fields below
	status           Status
	deadline         time.Time
	dischargingSince time.Time
}

// Start polls in the background until ctx ends. The returned function waits
// until the monitor has put the hardware back and stopped, at most 2 s.
func (m *Monitor) Start(ctx context.Context) (wait func()) {
	done := make(chan struct{})

	go func() {
		defer close(done)

		m.run(ctx)
	}()

	return func() {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

func (m *Monitor) run(ctx context.Context) {
	if closer, ok := m.Bus.(io.Closer); ok {
		defer func() { _ = closer.Close() }() // nothing left to lose at exit
	}

	// Without the daemon nobody would answer a soft power-off, and the
	// button could no longer switch the node off.
	defer m.releaseButton()

	for {
		wait := m.Poll(ctx, time.Now())
		if wait <= 0 {
			break
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Poll does one round of work and returns the time until the next, or 0 when
// there is nothing left to do.
func (m *Monitor) Poll(ctx context.Context, now time.Time) time.Duration {
	if m.halting {
		return 0
	}

	if m.gauge == nil && !m.detect() {
		if m.tries >= detectTries {
			return 0
		}

		return pollInterval
	}

	if m.buttonPressed() {
		m.Log.Warn().Msg("battery: power button asked for a shutdown")

		return m.halt(ctx)
	}

	reading, err := m.gauge.Read()
	if err != nil {
		m.readFailed(err)

		return pollInterval
	}

	m.failures = 0
	threshold := m.Settings.GetBatteryShutdownPercent()

	_, wasCounting := m.guard.remaining(now)
	mustHalt := m.guard.observe(now, reading, threshold, m.Settings.GetBatteryShutdownDelay())
	left, counting := m.guard.remaining(now)

	m.publish(now, reading, m.guard.deadline)

	if counting != wasCounting {
		m.Log.Warn().Bool("shutdown", counting).Float64("percent", reading.Percentage).
			Float64("volts", reading.VoltageV).Msg("battery: low battery shutdown changed")
	}

	switch {
	case mustHalt:
		return m.halt(ctx)
	case counting:
		return max(min(left, countdownInterval), time.Millisecond)
	default:
		return pollInterval
	}
}

// Status returns the latest snapshot.
func (m *Monitor) Status() Status { return m.StatusAt(time.Now()) }

// StatusAt is Status for a given time.
func (m *Monitor) StatusAt(now time.Time) Status {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := m.status
	out.ShutdownPercent = m.Settings.GetBatteryShutdownPercent()

	// The clock of a node often jumps when GPS or NTP sets it. Counting back
	// from now by the monotonic age keeps the old samples right.
	out.History = make([]Sample, 0, len(m.status.History))
	for _, s := range m.status.History {
		s.Time = now.Add(-now.Sub(s.Time))
		out.History = append(out.History, s)
	}

	if !out.Available {
		return out
	}

	if !m.deadline.IsZero() {
		left := max(m.deadline.Sub(now), 0)
		out.ShutdownIn = &left
	}

	out.TimeLeft = m.timeLeft(now, float64(out.ShutdownPercent))

	return out
}

func (m *Monitor) detect() bool {
	m.tries++

	gauge, err := Detect(m.Bus)
	if err != nil {
		if m.tries >= detectTries {
			m.Log.Info().Err(err).Msg("battery: no battery hardware found, monitoring is off")
		}

		m.mu.Lock()
		defer m.mu.Unlock()

		m.status.Err = err.Error()

		return false
	}

	m.gauge = gauge
	m.Log.Info().Str("hardware", gauge.Name()).Str("bus", m.BusName).Msg("battery: hardware found")

	if button, ok := gauge.(softButton); ok {
		if err = button.SetSoftButton(m.Settings.GetBatterySoftButton()); err != nil {
			m.Log.Warn().Err(err).Msg("battery: failed to set up the power button")
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.status.Err = ""
	m.status.Name = gauge.Name()
	m.status.Address = gauge.Address()
	m.status.Bus = m.BusName

	return true
}

func (m *Monitor) buttonPressed() bool {
	button, ok := m.gauge.(softButton)
	if !ok || !m.Settings.GetBatterySoftButton() {
		return false
	}

	pressed, err := button.SoftButtonPressed()
	if err != nil {
		// The reading that follows fails too and reports it.
		return false
	}

	return pressed
}

// releaseButton gives the power button back to the hardware. While the node
// halts, the button setting no longer matters.
func (m *Monitor) releaseButton() {
	button, ok := m.gauge.(softButton)
	if !ok || m.halting {
		return
	}

	if err := button.SetSoftButton(false); err != nil {
		m.Log.Warn().Err(err).Msg("battery: failed to release the power button")
	}
}

// readFailed never leads to a shutdown: without a reading the monitor knows
// nothing about the battery, so it also stops a countdown.
func (m *Monitor) readFailed(err error) {
	m.failures++
	m.guard.reset()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.deadline = time.Time{}

	if m.failures == failuresUntilUnavailable {
		m.status.Available = false
		m.status.Err = err.Error()
		m.dischargingSince = time.Time{}

		m.Log.Warn().Err(err).Msg("battery: cannot read the battery")
	}
}

func (m *Monitor) publish(now time.Time, r Reading, deadline time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.status.Available = true
	m.status.Err = ""
	m.status.Reading = r
	m.deadline = deadline

	if r.State != StateDischarging {
		m.dischargingSince = time.Time{}
	} else if m.dischargingSince.IsZero() {
		m.dischargingSince = now
	}

	h := m.status.History
	if len(h) > 0 && now.Sub(h[len(h)-1].Time) < historyInterval {
		return
	}

	h = append(h, Sample{Time: now, VoltageV: r.VoltageV, Percentage: r.Percentage})
	if len(h) > historyLen {
		h = append(h[:0], h[len(h)-historyLen:]...)
	}

	m.status.History = h
}

// timeLeft works out how long the battery lasts from how far the level fell
// since it began to discharge, within the history. The caller holds mu.
func (m *Monitor) timeLeft(now time.Time, target float64) *time.Duration {
	if m.dischargingSince.IsZero() {
		return nil
	}

	for _, s := range m.status.History {
		if s.Time.Before(m.dischargingSince) {
			continue
		}

		age := now.Sub(s.Time)
		drop := s.Percentage - m.status.Reading.Percentage

		if age < rateMinAge || drop < rateMinDrop {
			return nil
		}

		above := max(m.status.Reading.Percentage-target, 0)
		left := time.Duration(above / drop * float64(age))

		return &left
	}

	return nil
}

// halt powers the node off. Only once the operating system has accepted that
// is the board told to cut the power, so a failed attempt never pulls the
// plug on a running node.
func (m *Monitor) halt(ctx context.Context) time.Duration {
	m.Log.Warn().Msg("battery: powering off")

	if err := m.PowerOff(ctx); err != nil {
		m.Log.Error().Err(fmt.Errorf("power off: %w", err)).Msg("battery: shutdown failed, will retry")

		return pollInterval
	}

	m.halting = true

	if cutter, ok := m.gauge.(powerCutter); ok {
		if err := cutter.CutPowerAfter(cutDelay); err != nil {
			m.Log.Error().Err(err).Msg("battery: the board will not cut its power")
		}
	}

	return 0
}
