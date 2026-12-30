package battery

import (
	"errors"
	"fmt"
	"time"
)

// Registers of the PiSugar 3 series, from
// https://docs.pisugar.com/docs/product-wiki/battery/pisugar3/pisugar-3-i2c
const (
	pisugar3Addr = 0x57

	pisugarRegVersion      = 0x00
	pisugarRegMode         = 0x01
	pisugarRegCtrl1        = 0x02
	pisugarRegCtrl2        = 0x03
	pisugarRegTemp         = 0x04
	pisugarRegOffDelay     = 0x09
	pisugarRegWriteProtect = 0x0B
	pisugarRegVoltHigh     = 0x22
	pisugarRegVoltLow      = 0x23
	pisugarRegPercent      = 0x2A

	pisugarVersion3 = 0x03
	pisugarModeApp  = 0x0F

	pisugarCtrl1ExternalPower = 1 << 7
	pisugarCtrl1Charging      = 1 << 6
	pisugarCtrl1Output        = 1 << 5

	pisugarCtrl2SoftOff     = 1 << 4
	pisugarCtrl2SoftPressed = 1 << 3
	// The low five bits belong to the soft power-off. PiSugar's own software
	// clears all of them before it sets the enable bit.
	pisugarCtrl2SoftMask = 0x1F

	pisugarUnlock = 0x29
	pisugarLock   = 0x00

	pisugarTempOffset  = 40
	pisugarMaxOffDelay = 255 * time.Second
)

// PiSugar3 is a PiSugar 3 or 3 Plus. The two answer alike, so the code cannot
// tell which one it is.
type PiSugar3 struct {
	bus Bus
}

func detectPiSugar3(bus Bus) (*PiSugar3, error) {
	p := &PiSugar3{bus: bus}

	version, err := p.reg(pisugarRegVersion)
	if err != nil {
		return nil, err
	}

	mode, err := p.reg(pisugarRegMode)
	if err != nil {
		return nil, err
	}

	// EEPROMs share address 0x57, so an answer alone proves nothing. This
	// matters: the driver later writes to what it finds here.
	if version != pisugarVersion3 || mode != pisugarModeApp {
		return nil, fmt.Errorf("device at 0x%02x is not a PiSugar 3 (version 0x%02x, mode 0x%02x)",
			pisugar3Addr, version, mode)
	}

	if _, err = p.Read(); err != nil {
		return nil, err
	}

	return p, nil
}

// Name returns the product name.
func (p *PiSugar3) Name() string { return "PiSugar 3" }

// Address returns the I2C address.
func (p *PiSugar3) Address() uint16 { return pisugar3Addr }

// Read takes one measurement.
func (p *PiSugar3) Read() (Reading, error) {
	ctrl1, err := p.reg(pisugarRegCtrl1)
	if err != nil {
		return Reading{}, err
	}

	volts, err := p.voltage()
	if err != nil {
		return Reading{}, err
	}

	percent, err := p.reg(pisugarRegPercent)
	if err != nil {
		return Reading{}, err
	}

	if percent > 100 {
		return Reading{}, fmt.Errorf("%w: %d %%", errImplausible, percent)
	}

	temp, err := p.reg(pisugarRegTemp)
	if err != nil {
		return Reading{}, err
	}

	external := ctrl1&pisugarCtrl1ExternalPower != 0
	tempC := float64(temp) - pisugarTempOffset

	return Reading{
		VoltageV:      volts,
		Percentage:    float64(percent),
		BoardTempC:    &tempC,
		ExternalPower: &external,
		State:         pisugarState(external, ctrl1&pisugarCtrl1Charging != 0, percent),
	}, nil
}

func pisugarState(external, charging bool, percent byte) State {
	switch {
	case !external:
		return StateDischarging
	case percent >= 100:
		return StateFull
	case charging:
		return StateCharging
	default:
		return StateIdle
	}
}

// voltage reads the high byte again after the low one, because the board can
// update the value between two reads.
func (p *PiSugar3) voltage() (float64, error) {
	high, err := p.reg(pisugarRegVoltHigh)
	if err != nil {
		return 0, err
	}

	for range 3 {
		low, lowErr := p.reg(pisugarRegVoltLow)
		if lowErr != nil {
			return 0, lowErr
		}

		again, againErr := p.reg(pisugarRegVoltHigh)
		if againErr != nil {
			return 0, againErr
		}

		if again == high {
			volts := float64(uint16(high)<<8|uint16(low)) / 1000

			return volts, checkVoltage(volts)
		}

		high = again
	}

	return 0, fmt.Errorf("%w: voltage keeps changing", errImplausible)
}

// CutPowerAfter makes the board switch its output off after delay. The board
// counts on its own, so this works while the node is already halting. The
// board forgets the delay each time that it restarts.
func (p *PiSugar3) CutPowerAfter(delay time.Duration) error {
	seconds := byte(min(max(delay, 0), pisugarMaxOffDelay) / time.Second)

	// The delay must be in place before the output bit is cleared, or the
	// power goes at once.
	if err := p.write(pisugarRegOffDelay, seconds); err != nil {
		return err
	}

	stored, err := p.reg(pisugarRegOffDelay)
	if err != nil {
		return err
	}

	if stored != seconds {
		return fmt.Errorf("PiSugar 3 kept a power-off delay of %d s, not %d s", stored, seconds)
	}

	ctrl1, err := p.reg(pisugarRegCtrl1)
	if err != nil {
		return err
	}

	return p.write(pisugarRegCtrl1, ctrl1&^pisugarCtrl1Output)
}

// SetSoftButton chooses what a long press does: ask the node for a clean
// shutdown (on) or cut the power at once (off, the board's default).
func (p *PiSugar3) SetSoftButton(on bool) error {
	ctrl2, err := p.reg(pisugarRegCtrl2)
	if err != nil {
		return err
	}

	want := ctrl2 &^ pisugarCtrl2SoftMask
	if on {
		want |= pisugarCtrl2SoftOff
	} else if ctrl2&pisugarCtrl2SoftOff == 0 {
		return nil
	}

	if want == ctrl2 {
		return nil
	}

	return p.write(pisugarRegCtrl2, want)
}

// SoftButtonPressed reports whether a long press asked for a shutdown.
func (p *PiSugar3) SoftButtonPressed() (bool, error) {
	ctrl2, err := p.reg(pisugarRegCtrl2)
	if err != nil {
		return false, err
	}

	const both = pisugarCtrl2SoftOff | pisugarCtrl2SoftPressed

	return ctrl2&both == both, nil
}

func (p *PiSugar3) reg(reg byte) (byte, error) {
	var buf [1]byte
	if err := p.bus.ReadReg(pisugar3Addr, reg, buf[:]); err != nil {
		return 0, fmt.Errorf("read PiSugar 3 register 0x%02x: %w", reg, err)
	}

	return buf[0], nil
}

// write lifts the write protection for one register and always puts it back.
func (p *PiSugar3) write(reg, val byte) error {
	if err := p.bus.WriteReg(pisugar3Addr, pisugarRegWriteProtect, pisugarUnlock); err != nil {
		return fmt.Errorf("unlock PiSugar 3: %w", err)
	}

	writeErr := p.bus.WriteReg(pisugar3Addr, reg, val)
	lockErr := p.bus.WriteReg(pisugar3Addr, pisugarRegWriteProtect, pisugarLock)

	if err := errors.Join(writeErr, lockErr); err != nil {
		return fmt.Errorf("write PiSugar 3 register 0x%02x: %w", reg, err)
	}

	return nil
}
