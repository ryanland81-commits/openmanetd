package battery

import (
	"encoding/binary"
	"fmt"
)

// Registers of the MAX17048 fuel gauge. All are 16 bits, high byte first.
const (
	max17048Addr = 0x36

	maxRegVCell   = 0x02
	maxRegSOC     = 0x04
	maxRegVersion = 0x08
	maxRegCRate   = 0x16

	// The low four bits of the version are the silicon revision.
	maxVersionMask = 0xFFF0
	maxVersion     = 0x0010

	maxVoltsPerBit   = 78.125e-6
	maxPercentPerBit = 1.0 / 256
	maxCRatePerBit   = 0.208 // percent per hour

	// A Pi 4B drains a PiSugar S Plus at well over ten percent an hour, so a
	// slower change than this counts as none.
	maxSteadyRate  = 1.0
	maxFullPercent = 98
)

// MAX17048 is a fuel gauge wired straight to the battery cell. It measures
// only the cell, so it estimates whether the battery charges and does not know
// whether the charger is plugged in.
type MAX17048 struct {
	bus Bus
}

func detectMAX17048(bus Bus) (*MAX17048, error) {
	m := &MAX17048{bus: bus}

	version, err := m.reg(maxRegVersion)
	if err != nil {
		return nil, err
	}

	if version&maxVersionMask != maxVersion {
		return nil, fmt.Errorf("device at 0x%02x is not a MAX17048 (version 0x%04x)", max17048Addr, version)
	}

	if _, err = m.Read(); err != nil {
		return nil, err
	}

	return m, nil
}

// Name returns the chip name.
func (m *MAX17048) Name() string { return "MAX17048" }

// Address returns the I2C address.
func (m *MAX17048) Address() uint16 { return max17048Addr }

// Read takes one measurement.
func (m *MAX17048) Read() (Reading, error) {
	vcell, err := m.reg(maxRegVCell)
	if err != nil {
		return Reading{}, err
	}

	volts := float64(vcell) * maxVoltsPerBit
	if err = checkVoltage(volts); err != nil {
		return Reading{}, err
	}

	soc, err := m.reg(maxRegSOC)
	if err != nil {
		return Reading{}, err
	}

	crate, err := m.reg(maxRegCRate)
	if err != nil {
		return Reading{}, err
	}

	// The gauge's model may run a little past 100 on a full cell.
	percent := min(float64(soc)*maxPercentPerBit, 100)

	return Reading{
		VoltageV:   volts,
		Percentage: percent,
		State:      maxState(float64(int16(crate))*maxCRatePerBit, percent),
	}, nil
}

func maxState(percentPerHour, percent float64) State {
	switch {
	case percentPerHour >= maxSteadyRate:
		return StateCharging
	case percentPerHour <= -maxSteadyRate:
		return StateDischarging
	case percent >= maxFullPercent:
		return StateFull
	default:
		return StateIdle
	}
}

func (m *MAX17048) reg(reg byte) (uint16, error) {
	var buf [2]byte
	if err := m.bus.ReadReg(max17048Addr, reg, buf[:]); err != nil {
		return 0, fmt.Errorf("read MAX17048 register 0x%02x: %w", reg, err)
	}

	return binary.BigEndian.Uint16(buf[:]), nil
}
