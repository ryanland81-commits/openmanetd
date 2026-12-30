package battery

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// From linux/i2c-dev.h and linux/i2c.h.
const (
	ioctlI2CRdwr = 0x0707
	i2cMsgRead   = 0x0001
)

// i2cMsg is struct i2c_msg.
type i2cMsg struct { //nolint:govet // fieldalignment: the kernel sets the layout
	addr  uint16
	flags uint16
	len   uint16
	buf   *byte
}

// i2cRdwrData is struct i2c_rdwr_ioctl_data.
type i2cRdwrData struct {
	msgs  *i2cMsg
	nmsgs uint32
}

// DevBus is a Linux I2C bus such as /dev/i2c-1. It opens the device on first
// use. It is not safe for concurrent use.
type DevBus struct {
	f *os.File

	Path string
}

// ReadReg implements Bus. The register number and the answer travel in one
// transfer, so no other program can get in between.
func (b *DevBus) ReadReg(addr uint16, reg byte, buf []byte) error {
	if len(buf) == 0 {
		return errors.New("empty read buffer")
	}

	out := []byte{reg}

	return b.transfer([]i2cMsg{
		{addr: addr, len: 1, buf: &out[0]},
		{addr: addr, flags: i2cMsgRead, len: uint16(len(buf)), buf: &buf[0]},
	})
}

// WriteReg implements Bus.
func (b *DevBus) WriteReg(addr uint16, reg, val byte) error {
	out := []byte{reg, val}

	return b.transfer([]i2cMsg{{addr: addr, len: uint16(len(out)), buf: &out[0]}})
}

// Close closes the device.
func (b *DevBus) Close() error {
	if b.f == nil {
		return nil
	}

	f := b.f
	b.f = nil

	if err := f.Close(); err != nil {
		return fmt.Errorf("close I2C bus: %w", err)
	}

	return nil
}

func (b *DevBus) transfer(msgs []i2cMsg) error {
	if b.f == nil {
		f, err := os.OpenFile(b.Path, os.O_RDWR, 0)
		if err != nil {
			return fmt.Errorf("open I2C bus: %w", err)
		}

		b.f = f
	}

	data := i2cRdwrData{msgs: &msgs[0], nmsgs: uint32(len(msgs))}

	_, _, errno := unix.Syscall(unix.SYS_IOCTL, b.f.Fd(), ioctlI2CRdwr, uintptr(unsafe.Pointer(&data)))

	runtime.KeepAlive(msgs)

	if errno != 0 {
		return fmt.Errorf("I2C transfer: %w", errno)
	}

	return nil
}
