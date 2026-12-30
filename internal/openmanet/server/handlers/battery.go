package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	batteryv1 "github.com/openmanet/openmanetd/internal/api/openmanet/battery/v1"
	"github.com/openmanet/openmanetd/internal/battery"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// BatteryProvider abstracts the battery monitor for testability.
type BatteryProvider interface {
	Status() battery.Status
}

// BatteryService implements the batteryv1connect.BatteryServiceHandler interface.
type BatteryService struct {
	Log     zerolog.Logger
	Battery BatteryProvider // nil when the board has no battery support
}

// BatteryDetails is what the dashboard shows but the battery.v1 messages have
// no field for. A nil field is unknown.
type BatteryDetails struct {
	BoardTempC        *float64 `json:"boardTempC"`
	ExternalPower     *bool    `json:"externalPower"`
	TimeLeftSeconds   *int64   `json:"timeLeftSeconds"`
	ShutdownInSeconds *int64   `json:"shutdownInSeconds"`
	// ShutdownPercent is 0 when the node never powers off by itself.
	ShutdownPercent int `json:"shutdownPercent"`
	// Supported is false when this node cannot have a battery monitor.
	Supported bool `json:"supported"`
}

// GetBatteryStatus returns the latest battery reading and its history. No
// battery is not an error: the response then has available=false.
func (s *BatteryService) GetBatteryStatus(_ context.Context, _ *emptypb.Empty) (*batteryv1.GetBatteryStatusResponse, error) {
	resp := &batteryv1.GetBatteryStatusResponse{}
	if s.Battery == nil {
		return resp, nil
	}

	st := s.Battery.Status()
	resp.Error = st.Err

	if st.Name != "" {
		resp.Protocol = "i2c"
		resp.Bus = st.Bus
		resp.Address = fmt.Sprintf("0x%02x", st.Address)
		resp.Sensor = st.Name
	}

	if !st.Available {
		return resp, nil
	}

	resp.Available = true
	resp.VoltageV = st.Reading.VoltageV
	resp.Percentage = st.Reading.Percentage
	resp.State = batteryState(st.Reading.State)

	resp.History = make([]*batteryv1.BatterySample, 0, len(st.History))
	for _, sample := range st.History {
		resp.History = append(resp.History, &batteryv1.BatterySample{
			Timestamp:  timestamppb.New(sample.Time),
			VoltageV:   sample.VoltageV,
			Percentage: sample.Percentage,
		})
	}

	return resp, nil
}

// HandleDetails serves BatteryDetails as JSON. The API server's login check
// covers it like every other call.
func (s *BatteryService) HandleDetails(w http.ResponseWriter, _ *http.Request) {
	var out BatteryDetails

	if s.Battery != nil {
		st := s.Battery.Status()
		out.Supported = true
		out.ShutdownPercent = st.ShutdownPercent

		if st.Available {
			out.BoardTempC = st.Reading.BoardTempC
			out.ExternalPower = st.Reading.ExternalPower
			out.TimeLeftSeconds = wholeSeconds(st.TimeLeft)
			out.ShutdownInSeconds = wholeSeconds(st.ShutdownIn)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	if err := json.NewEncoder(w).Encode(out); err != nil {
		s.Log.Debug().Err(err).Msg("battery: client went away")
	}
}

func wholeSeconds(d *time.Duration) *int64 {
	if d == nil {
		return nil
	}

	sec := int64(*d / time.Second)

	return &sec
}

func batteryState(state battery.State) batteryv1.BatteryState {
	switch state {
	case battery.StateCharging:
		return batteryv1.BatteryState_BATTERY_STATE_CHARGING
	case battery.StateDischarging:
		return batteryv1.BatteryState_BATTERY_STATE_DISCHARGING
	case battery.StateFull:
		return batteryv1.BatteryState_BATTERY_STATE_FULL
	case battery.StateIdle:
		return batteryv1.BatteryState_BATTERY_STATE_IDLE
	default:
		return batteryv1.BatteryState_BATTERY_STATE_UNSPECIFIED
	}
}
