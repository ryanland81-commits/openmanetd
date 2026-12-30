package battery_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/openmanet/openmanetd/internal/battery"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rig drives a monitor with a fake clock.
type rig struct {
	t     *testing.T
	bus   *fakeBus
	power *fakePower
	mon   *battery.Monitor
	now   time.Time
	wait  time.Duration
}

func newRig(t *testing.T, addr uint16, regs map[byte]byte, settings fakeSettings) *rig {
	t.Helper()

	r := &rig{
		t:     t,
		bus:   &fakeBus{regs: map[uint16]map[byte]byte{}},
		power: &fakePower{},
		now:   time.Now(),
	}
	if regs != nil {
		r.bus.regs[addr] = regs
	}

	r.mon = &battery.Monitor{
		Log:      zerolog.Nop(),
		Bus:      r.bus,
		BusName:  "/dev/i2c-1",
		Settings: settings,
		PowerOff: r.power.off,
	}

	return r
}

func (r *rig) poll() {
	r.t.Helper()

	r.now = r.now.Add(r.wait)
	r.wait = r.mon.Poll(r.t.Context(), r.now)
}

// run polls until the monitor stops or d has passed.
func (r *rig) run(d time.Duration) {
	r.t.Helper()

	for end := r.now.Add(d); r.now.Before(end); {
		r.poll()

		if r.wait <= 0 {
			return
		}
	}
}

func defaults() fakeSettings {
	return fakeSettings{percent: 10, delay: 30 * time.Second, button: true}
}

func TestMonitor_lowPiSugarHaltsAfterWarning(t *testing.T) {
	r := newRig(t, pisugarAddr, pisugarRegs(10, 3500), defaults())

	r.poll()
	r.poll()
	assert.Nil(t, r.mon.StatusAt(r.now).ShutdownIn, "two readings are not enough")

	r.poll()

	st := r.mon.StatusAt(r.now)
	require.NotNil(t, st.ShutdownIn)
	assert.Equal(t, 30*time.Second, *st.ShutdownIn)

	warned := r.now

	r.run(5 * time.Minute)

	assert.Equal(t, 1, r.power.count())
	assert.Equal(t, 30*time.Second, r.now.Sub(warned))
	assert.Equal(t, byte(90), r.bus.get(pisugarAddr, 0x09))
	assert.Zero(t, r.bus.get(pisugarAddr, 0x02)&(1<<5), "the board cuts the power")
	assert.Zero(t, r.wait, "the monitor is done")
}

func TestMonitor_neverHalts(t *testing.T) {
	plugged := pisugarRegs(5, 3500)
	plugged[0x02] |= 1 << 7

	off := defaults()
	off.percent = 0

	tests := []struct {
		name     string
		regs     map[byte]byte
		addr     uint16
		settings fakeSettings
	}{
		{name: "no hardware", settings: defaults()},
		{name: "level above threshold", addr: pisugarAddr, regs: pisugarRegs(11, 3500), settings: defaults()},
		{name: "external power", addr: pisugarAddr, regs: plugged, settings: defaults()},
		{name: "shutdown off", addr: pisugarAddr, regs: pisugarRegs(1, 3300), settings: off},
		{name: "zero percent at a healthy voltage", addr: pisugarAddr, regs: pisugarRegs(0, 4000), settings: defaults()},
		{name: "gauge while charging", addr: gaugeAddr, regs: gaugeRegs(5, 3.5, 60), settings: defaults()},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, tc.addr, tc.regs, tc.settings)
			r.run(time.Hour)
			assert.Zero(t, r.power.count())
		})
	}
}

func TestMonitor_noHardwareStopsLooking(t *testing.T) {
	r := newRig(t, 0, nil, defaults())
	r.run(time.Hour)

	assert.Zero(t, r.wait)

	st := r.mon.StatusAt(r.now)
	assert.False(t, st.Available)
	assert.Empty(t, st.Name)
	assert.NotEmpty(t, st.Err)
}

func TestMonitor_plugStopsCountdown(t *testing.T) {
	r := newRig(t, pisugarAddr, pisugarRegs(10, 3500), defaults())

	for range 3 {
		r.poll()
	}

	require.NotNil(t, r.mon.StatusAt(r.now).ShutdownIn)

	r.bus.set(pisugarAddr, 0x02, 0b1111_0100)
	r.poll()
	assert.Nil(t, r.mon.StatusAt(r.now).ShutdownIn)

	r.run(time.Hour)
	assert.Zero(t, r.power.count())
}

func TestMonitor_waveringLevelKeepsCountdown(t *testing.T) {
	r := newRig(t, pisugarAddr, pisugarRegs(10, 3500), defaults())

	for range 3 {
		r.poll()
	}

	r.bus.set(pisugarAddr, 0x2A, 11)
	r.run(time.Minute)
	assert.Equal(t, 1, r.power.count())
}

func TestMonitor_readFailureStopsCountdown(t *testing.T) {
	r := newRig(t, pisugarAddr, pisugarRegs(10, 3500), defaults())

	for range 3 {
		r.poll()
	}

	r.bus.setFail(true)
	r.poll()

	st := r.mon.StatusAt(r.now)
	assert.Nil(t, st.ShutdownIn)
	assert.True(t, st.Available, "one failure keeps the last reading")

	r.run(time.Hour)
	assert.False(t, r.mon.StatusAt(r.now).Available)
	assert.Zero(t, r.power.count())

	r.bus.setFail(false)
	r.poll()
	assert.True(t, r.mon.StatusAt(r.now).Available)
}

func TestMonitor_gaugeSettlesBeforeShutdown(t *testing.T) {
	// The rate is still zero after a boot, so nobody knows yet whether the
	// charger is plugged in.
	r := newRig(t, gaugeAddr, gaugeRegs(5, 3.5, 0), defaults())
	r.run(2 * time.Minute)
	assert.Nil(t, r.mon.StatusAt(r.now).ShutdownIn)

	r.run(3 * time.Minute)
	assert.Equal(t, 1, r.power.count())
	assert.Empty(t, r.bus.written(), "nothing is ever written to the gauge")
}

func TestMonitor_failedPowerOffKeepsPowerOnAndRetries(t *testing.T) {
	r := newRig(t, pisugarAddr, pisugarRegs(10, 3500), defaults())
	r.power.err = errors.New("poweroff: not found")
	r.run(2 * time.Minute)

	assert.Greater(t, r.power.count(), 1)
	assert.NotZero(t, r.bus.get(pisugarAddr, 0x02)&(1<<5), "the output must stay on")
}

func TestMonitor_softButton(t *testing.T) {
	r := newRig(t, pisugarAddr, pisugarRegs(80, 4000), defaults())
	r.poll()
	assert.Equal(t, byte(1<<4), r.bus.get(pisugarAddr, 0x03))

	r.bus.set(pisugarAddr, 0x03, 0b0001_1000)
	r.poll()
	assert.Equal(t, 1, r.power.count())
}

func TestMonitor_softButtonOff(t *testing.T) {
	settings := defaults()
	settings.button = false

	r := newRig(t, pisugarAddr, pisugarRegs(80, 4000), settings)
	r.run(time.Minute)
	assert.Empty(t, r.bus.written())
}

func TestMonitor_historyAndTimeLeft(t *testing.T) {
	r := newRig(t, pisugarAddr, pisugarRegs(80, 4000), defaults())
	r.run(5 * time.Minute)
	assert.Nil(t, r.mon.StatusAt(r.now).TimeLeft, "too early for a rate")

	// 20 % in 40 min leaves 100 min for the 50 % above the threshold.
	r.run(35 * time.Minute)
	r.bus.set(pisugarAddr, 0x2A, 60)
	r.poll()

	st := r.mon.StatusAt(r.now)
	require.NotNil(t, st.TimeLeft)
	assert.InDelta(t, 100, st.TimeLeft.Minutes(), 2)

	r.run(2 * time.Hour)
	st = r.mon.StatusAt(r.now)
	assert.Len(t, st.History, 61)
	assert.InDelta(t, 60, st.History[60].Time.Sub(st.History[0].Time).Minutes(), 0.5)
}

func TestMonitor_StartReleasesButton(t *testing.T) {
	r := newRig(t, pisugarAddr, pisugarRegs(80, 4000), defaults())

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	wait := r.mon.Start(ctx)

	require.Eventually(t, func() bool { return r.mon.Status().Available }, time.Second, time.Millisecond)

	cancel()
	wait()
	assert.Zero(t, r.bus.get(pisugarAddr, 0x03), "a long press cuts the power again")
}
