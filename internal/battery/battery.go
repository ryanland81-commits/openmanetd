// Package battery reads the battery of a Raspberry Pi 4B node over I2C and
// powers the node off cleanly before the battery runs out.
//
// Two kinds of hardware are detected on their own, so one build covers both:
//
//   - PiSugar 3 and 3 Plus, which report their battery themselves.
//   - A MAX17048 fuel gauge wired to the battery of a board that has no data
//     connection, such as the PiSugar S Plus.
package battery

import (
	"errors"
	"fmt"
	"time"
)

// ErrNotFound means that no supported battery hardware answered.
var ErrNotFound = errors.New("no supported battery hardware found")

// errImplausible marks a reading that no single lithium cell can produce.
var errImplausible = errors.New("implausible battery reading")

// State says what the battery is doing.
type State int

const (
	StateUnknown State = iota
	StateCharging
	StateDischarging
	StateFull
	StateIdle
)

// Bus reads and writes the registers of devices on one I2C bus.
type Bus interface {
	// ReadReg fills buf from consecutive registers, starting at reg.
	ReadReg(addr uint16, reg byte, buf []byte) error
	WriteReg(addr uint16, reg, val byte) error
}

// Reading is one measurement.
type Reading struct {
	// BoardTempC is the temperature of the battery board's own chip, not of
	// the battery. Nil when the hardware does not report one.
	BoardTempC *float64
	// ExternalPower is nil when the hardware cannot tell.
	ExternalPower *bool
	VoltageV      float64
	Percentage    float64
	State         State
}

// Gauge is one kind of battery hardware.
type Gauge interface {
	Name() string
	Address() uint16
	Read() (Reading, error)
}

// powerCutter is a Gauge that can switch the node's power off by itself.
type powerCutter interface {
	// CutPowerAfter switches the output off once delay has passed.
	CutPowerAfter(delay time.Duration) error
}

// softButton is a Gauge whose power button can ask for a clean shutdown in
// place of cutting the power at once.
type softButton interface {
	SetSoftButton(on bool) error
	SoftButtonPressed() (bool, error)
}

// Detect returns the battery hardware on bus. The PiSugar 3 comes first
// because it reports more than a bare fuel gauge. Detection only reads.
func Detect(bus Bus) (Gauge, error) {
	pisugar, pisugarErr := detectPiSugar3(bus)
	if pisugarErr == nil {
		return pisugar, nil
	}

	max17048, maxErr := detectMAX17048(bus)
	if maxErr == nil {
		return max17048, nil
	}

	return nil, fmt.Errorf("%w: %w", ErrNotFound, errors.Join(pisugarErr, maxErr))
}

// Bounds of what one lithium cell can show while it runs a node.
const (
	minCellVolts = 2.5
	maxCellVolts = 4.5
)

func checkVoltage(v float64) error {
	if v < minCellVolts || v > maxCellVolts {
		return fmt.Errorf("%w: %.3f V", errImplausible, v)
	}

	return nil
}
