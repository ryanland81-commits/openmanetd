//go:build !linux

package battery

import "errors"

// DevBus needs the Linux I2C driver. Elsewhere it only returns errors, so no
// battery is ever found.
type DevBus struct {
	Path string
}

var errNoI2C = errors.New("I2C is only supported on Linux") //nolint:gochecknoglobals // sentinel error

// ReadReg implements Bus.
func (b *DevBus) ReadReg(uint16, byte, []byte) error { return errNoI2C }

// WriteReg implements Bus.
func (b *DevBus) WriteReg(uint16, byte, byte) error { return errNoI2C }

// Close does nothing.
func (b *DevBus) Close() error { return nil }
