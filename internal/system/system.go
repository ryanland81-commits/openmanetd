package system

import (
	"context"
	"os/exec"
)

// Reboot initiates a system reboot by executing the "reboot" command.
func Reboot() error {
	cmd := exec.CommandContext(context.Background(), "reboot")

	return cmd.Run()
}

// PowerOff halts the system by executing the "poweroff" command. The command
// only starts the shutdown, so it returns while services still stop.
func PowerOff(ctx context.Context) error {
	return exec.CommandContext(ctx, "poweroff").Run()
}
