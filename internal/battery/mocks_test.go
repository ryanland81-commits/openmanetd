package battery_test

import (
	"context"
	"errors"
	"sync"
	"time"
)

var errBus = errors.New("no answer")

const (
	pisugarAddr = 0x57
	gaugeAddr   = 0x36
)

type write struct {
	addr     uint16
	reg, val byte
}

// fakeBus holds the registers of the devices on it. A device that is not in
// regs does not answer.
type fakeBus struct {
	mu     sync.Mutex
	regs   map[uint16]map[byte]byte
	writes []write
	fail   bool
}

func (b *fakeBus) ReadReg(addr uint16, reg byte, buf []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	dev, ok := b.regs[addr]
	if !ok || b.fail {
		return errBus
	}

	// The MAX17048 numbers its 16-bit registers two apart, so consecutive
	// bytes work for both devices.
	for i := range buf {
		buf[i] = dev[reg+byte(i)]
	}

	return nil
}

func (b *fakeBus) WriteReg(addr uint16, reg, val byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	dev, ok := b.regs[addr]
	if !ok || b.fail {
		return errBus
	}

	b.writes = append(b.writes, write{addr: addr, reg: reg, val: val})
	dev[reg] = val

	return nil
}

func (b *fakeBus) set(addr uint16, reg, val byte) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.regs[addr][reg] = val
}

func (b *fakeBus) setFail(fail bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.fail = fail
}

func (b *fakeBus) get(addr uint16, reg byte) byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.regs[addr][reg]
}

func (b *fakeBus) written() []write {
	b.mu.Lock()
	defer b.mu.Unlock()

	return append([]write(nil), b.writes...)
}

// pisugarRegs is a PiSugar 3 on battery with its output on.
func pisugarRegs(percent byte, millivolts uint16) map[byte]byte {
	return map[byte]byte{
		0x00: 0x03,
		0x01: 0x0F,
		0x02: 0b0111_0100,
		0x03: 0x00,
		0x04: 78, // 38 °C
		0x22: byte(millivolts >> 8),
		0x23: byte(millivolts),
		0x2A: percent,
	}
}

// gaugeRegs is a MAX17048. rate is in steps of 0.208 % per hour.
func gaugeRegs(percent byte, volts float64, rate int16) map[byte]byte {
	vcell := uint16(volts / 78.125e-6)

	return map[byte]byte{
		0x02: byte(vcell >> 8),
		0x03: byte(vcell),
		0x04: percent,
		0x05: 0x80, // plus half a percent
		0x08: 0x00,
		0x09: 0x12,
		0x16: byte(uint16(rate) >> 8),
		0x17: byte(uint16(rate)),
	}
}

type fakeSettings struct {
	percent int
	delay   time.Duration
	button  bool
}

func (s fakeSettings) GetBatteryShutdownPercent() int         { return s.percent }
func (s fakeSettings) GetBatteryShutdownDelay() time.Duration { return s.delay }
func (s fakeSettings) GetBatterySoftButton() bool             { return s.button }

type fakePower struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (p *fakePower) off(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.calls++

	return p.err
}

func (p *fakePower) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.calls
}
