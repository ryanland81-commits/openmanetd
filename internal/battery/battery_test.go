package battery_test

import (
	"testing"
	"time"

	"github.com/openmanet/openmanetd/internal/battery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetect_pisugar3(t *testing.T) {
	bus := &fakeBus{regs: map[uint16]map[byte]byte{pisugarAddr: pisugarRegs(68, 3890)}}

	gauge, err := battery.Detect(bus)
	require.NoError(t, err)
	assert.Equal(t, "PiSugar 3", gauge.Name())
	assert.Empty(t, bus.written(), "detection must only read")

	r, err := gauge.Read()
	require.NoError(t, err)
	assert.InDelta(t, 3.89, r.VoltageV, 0.0001)
	assert.InDelta(t, 68, r.Percentage, 0.0001)
	assert.Equal(t, battery.StateDischarging, r.State)
	require.NotNil(t, r.BoardTempC)
	assert.InDelta(t, 38, *r.BoardTempC, 0.0001)
	require.NotNil(t, r.ExternalPower)
	assert.False(t, *r.ExternalPower)
}

func TestDetect_max17048(t *testing.T) {
	bus := &fakeBus{regs: map[uint16]map[byte]byte{gaugeAddr: gaugeRegs(68, 3.89, -120)}}

	gauge, err := battery.Detect(bus)
	require.NoError(t, err)
	assert.Equal(t, "MAX17048", gauge.Name())

	r, err := gauge.Read()
	require.NoError(t, err)
	assert.InDelta(t, 3.89, r.VoltageV, 0.0002)
	assert.InDelta(t, 68.5, r.Percentage, 0.0001)
	assert.Equal(t, battery.StateDischarging, r.State)
	assert.Nil(t, r.BoardTempC)
	assert.Nil(t, r.ExternalPower)
}

func TestDetect_prefersPiSugar(t *testing.T) {
	bus := &fakeBus{regs: map[uint16]map[byte]byte{
		pisugarAddr: pisugarRegs(68, 3890),
		gaugeAddr:   gaugeRegs(20, 3.6, 0),
	}}

	gauge, err := battery.Detect(bus)
	require.NoError(t, err)
	assert.Equal(t, "PiSugar 3", gauge.Name())
}

func TestDetect_notFound(t *testing.T) {
	eeprom := map[byte]byte{0x00: 0xFF, 0x01: 0xFF}
	badVolts := pisugarRegs(68, 0)

	tests := map[string]map[uint16]map[byte]byte{
		"empty bus":              {},
		"EEPROM at 0x57":         {pisugarAddr: eeprom},
		"other chip at 0x36":     {gaugeAddr: {0x08: 0xAB, 0x09: 0xCD}},
		"PiSugar without a cell": {pisugarAddr: badVolts},
		"gauge without a cell":   {gaugeAddr: gaugeRegs(0, 0, 0)},
	}

	for name, regs := range tests {
		t.Run(name, func(t *testing.T) {
			bus := &fakeBus{regs: regs}

			_, err := battery.Detect(bus)
			require.ErrorIs(t, err, battery.ErrNotFound)
			assert.Empty(t, bus.written())
		})
	}
}

func TestPiSugar3_states(t *testing.T) {
	tests := []struct {
		name    string
		ctrl1   byte
		percent byte
		want    battery.State
	}{
		{name: "on battery", ctrl1: 0b0111_0000, percent: 50, want: battery.StateDischarging},
		{name: "full but unplugged", ctrl1: 0b0111_0000, percent: 100, want: battery.StateDischarging},
		{name: "charging", ctrl1: 0b1111_0000, percent: 50, want: battery.StateCharging},
		{name: "full", ctrl1: 0b1111_0000, percent: 100, want: battery.StateFull},
		{name: "charging switched off", ctrl1: 0b1011_0000, percent: 50, want: battery.StateIdle},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			regs := pisugarRegs(tc.percent, 3900)
			regs[0x02] = tc.ctrl1

			gauge, err := battery.Detect(&fakeBus{regs: map[uint16]map[byte]byte{pisugarAddr: regs}})
			require.NoError(t, err)

			r, err := gauge.Read()
			require.NoError(t, err)
			assert.Equal(t, tc.want, r.State)
		})
	}
}

func TestMAX17048_states(t *testing.T) {
	tests := []struct {
		name    string
		rate    int16
		percent byte
		want    battery.State
	}{
		{name: "charging", rate: 50, percent: 50, want: battery.StateCharging},
		{name: "discharging", rate: -50, percent: 50, want: battery.StateDischarging},
		{name: "steady", rate: 2, percent: 50, want: battery.StateIdle},
		{name: "full", rate: 0, percent: 99, want: battery.StateFull},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bus := &fakeBus{regs: map[uint16]map[byte]byte{gaugeAddr: gaugeRegs(tc.percent, 3.9, tc.rate)}}

			gauge, err := battery.Detect(bus)
			require.NoError(t, err)

			r, err := gauge.Read()
			require.NoError(t, err)
			assert.Equal(t, tc.want, r.State)
		})
	}
}

func TestPiSugar3_CutPowerAfter(t *testing.T) {
	bus := &fakeBus{regs: map[uint16]map[byte]byte{pisugarAddr: pisugarRegs(9, 3500)}}

	gauge, err := battery.Detect(bus)
	require.NoError(t, err)

	pisugar, ok := gauge.(*battery.PiSugar3)
	require.True(t, ok)
	require.NoError(t, pisugar.CutPowerAfter(90*time.Second))

	// The delay goes in before the output bit is cleared, all other bits
	// stay, and the write protection is back on after each write.
	assert.Equal(t, []write{
		{addr: pisugarAddr, reg: 0x0B, val: 0x29},
		{addr: pisugarAddr, reg: 0x09, val: 90},
		{addr: pisugarAddr, reg: 0x0B, val: 0x00},
		{addr: pisugarAddr, reg: 0x0B, val: 0x29},
		{addr: pisugarAddr, reg: 0x02, val: 0b0101_0100},
		{addr: pisugarAddr, reg: 0x0B, val: 0x00},
	}, bus.written())
}

func TestPiSugar3_SetSoftButton(t *testing.T) {
	regs := pisugarRegs(50, 3800)
	regs[0x03] = 0b0100_1000 // auto hibernate on, an old request pending

	bus := &fakeBus{regs: map[uint16]map[byte]byte{pisugarAddr: regs}}

	gauge, err := battery.Detect(bus)
	require.NoError(t, err)

	pisugar, ok := gauge.(*battery.PiSugar3)
	require.True(t, ok)

	require.NoError(t, pisugar.SetSoftButton(false))
	assert.Empty(t, bus.written(), "already off")

	require.NoError(t, pisugar.SetSoftButton(true))
	assert.Equal(t, byte(0b0101_0000), bus.get(pisugarAddr, 0x03))

	pressed, err := pisugar.SoftButtonPressed()
	require.NoError(t, err)
	assert.False(t, pressed)

	require.NoError(t, pisugar.SetSoftButton(false))
	assert.Equal(t, byte(0b0100_0000), bus.get(pisugarAddr, 0x03))
}
