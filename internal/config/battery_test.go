package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestBatteryConfig(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		percent int
		delay   time.Duration
		enable  bool
		button  bool
	}{
		{name: "defaults", yaml: "logLevel: info", percent: 10, delay: 30 * time.Second, enable: true, button: true},
		{
			name:    "set",
			yaml:    "battery: {enable: false, softButton: false, shutdownPercent: 15, shutdownDelaySeconds: 60}",
			percent: 15, delay: time.Minute,
		},
		{name: "off", yaml: "battery: {shutdownPercent: 0}", percent: 0, delay: 30 * time.Second, enable: true, button: true},
		{
			name:    "clamped",
			yaml:    "battery: {shutdownPercent: 99, shutdownDelaySeconds: 1}",
			percent: 50, delay: 10 * time.Second, enable: true, button: true,
		},
		{
			name:    "a typing error keeps the shutdown on",
			yaml:    "battery: {shutdownPercent: 1o, shutdownDelaySeconds: soon}",
			percent: 10, delay: 30 * time.Second, enable: true, button: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := setupTestConfigFromYAML(t, tc.yaml)

			assert.Equal(t, tc.enable, cfg.GetBatteryEnable())
			assert.Equal(t, tc.button, cfg.GetBatterySoftButton())
			assert.Equal(t, tc.percent, cfg.GetBatteryShutdownPercent())
			assert.Equal(t, tc.delay, cfg.GetBatteryShutdownDelay())
		})
	}
}
