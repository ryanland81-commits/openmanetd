package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	batteryv1 "github.com/openmanet/openmanetd/internal/api/openmanet/battery/v1"
	"github.com/openmanet/openmanetd/internal/battery"
	"github.com/openmanet/openmanetd/internal/openmanet/server/handlers"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
)

type fakeBatteryProvider struct{ status battery.Status }

func (f fakeBatteryProvider) Status() battery.Status { return f.status }

func batteryDetails(t *testing.T, svc *handlers.BatteryService) string {
	t.Helper()

	rec := httptest.NewRecorder()
	svc.HandleDetails(rec, httptest.NewRequest(http.MethodGet, "/battery/details", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	return rec.Body.String()
}

func TestBattery_unsupportedBoard(t *testing.T) {
	svc := &handlers.BatteryService{Log: zerolog.Nop()}

	resp, err := svc.GetBatteryStatus(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)
	assert.False(t, resp.GetAvailable())

	assert.JSONEq(t, `{"supported":false,"shutdownPercent":0,"boardTempC":null,"externalPower":null,
		"timeLeftSeconds":null,"shutdownInSeconds":null}`, batteryDetails(t, svc))
}

func TestBattery_notFound(t *testing.T) {
	svc := &handlers.BatteryService{Log: zerolog.Nop(), Battery: fakeBatteryProvider{
		status: battery.Status{Err: "nothing there", ShutdownPercent: 10},
	}}

	resp, err := svc.GetBatteryStatus(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)
	assert.False(t, resp.GetAvailable())
	assert.Equal(t, "nothing there", resp.GetError())
	assert.Empty(t, resp.GetSensor())
	assert.Contains(t, batteryDetails(t, svc), `"supported":true`)
}

func TestBattery_reading(t *testing.T) {
	temp, external := 38.0, false
	left, countdown := 130*time.Minute, 29900*time.Millisecond

	svc := &handlers.BatteryService{Log: zerolog.Nop(), Battery: fakeBatteryProvider{status: battery.Status{
		Available: true,
		Name:      "PiSugar 3",
		Bus:       "/dev/i2c-1",
		Address:   0x57,
		Reading: battery.Reading{
			VoltageV: 3.89, Percentage: 68, State: battery.StateDischarging,
			BoardTempC: &temp, ExternalPower: &external,
		},
		History:         []battery.Sample{{Time: time.Unix(100, 0), VoltageV: 3.9, Percentage: 69}},
		TimeLeft:        &left,
		ShutdownIn:      &countdown,
		ShutdownPercent: 10,
	}}}

	resp, err := svc.GetBatteryStatus(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)
	assert.True(t, resp.GetAvailable())
	assert.Equal(t, "0x57", resp.GetAddress())
	assert.Equal(t, "PiSugar 3", resp.GetSensor())
	assert.InDelta(t, 68, resp.GetPercentage(), 0.001)
	assert.Equal(t, batteryv1.BatteryState_BATTERY_STATE_DISCHARGING, resp.GetState())
	require.Len(t, resp.GetHistory(), 1)
	assert.Equal(t, int64(100), resp.GetHistory()[0].GetTimestamp().GetSeconds())

	assert.JSONEq(t, `{"supported":true,"shutdownPercent":10,"boardTempC":38,"externalPower":false,
		"timeLeftSeconds":7800,"shutdownInSeconds":29}`, batteryDetails(t, svc))
}
