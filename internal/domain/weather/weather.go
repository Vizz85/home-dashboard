// Package weather keeps the latest forecast and classifies WMO weather codes.
package weather

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

// Current are the conditions right now.
type Current struct {
	Time         time.Time
	TemperatureC float64
	Code         int // WMO weather interpretation code
}

// Day is the forecast for one calendar day.
type Day struct {
	Date            time.Time
	Code            int
	MinC, MaxC      float64
	RainProbability int // percent, -1 when unknown
}

// Forecast is what a Provider returns.
type Forecast struct {
	Current Current
	Days    []Day
}

// Provider fetches a forecast. Implementations: adapter/openmeteo.
type Provider interface {
	Forecast(ctx context.Context) (Forecast, error)
}

// Status describes the last refresh.
type Status struct {
	LastAttempt time.Time
	LastSuccess time.Time
	LastError   string
}

// Service keeps the last good forecast.
type Service struct {
	provider Provider
	clock    clock.Clock
	publish  func(bus.Topic)

	mu       sync.RWMutex
	forecast Forecast
	has      bool
	status   Status
}

// NewService returns a weather service. publish is called with
// bus.TopicWeather when the forecast changes.
func NewService(p Provider, c clock.Clock, publish func(bus.Topic)) *Service {
	if publish == nil {
		publish = func(bus.Topic) {}
	}
	return &Service{provider: p, clock: c, publish: publish}
}

// Refresh fetches a new forecast; on failure the previous one is kept.
func (s *Service) Refresh(ctx context.Context) error {
	f, err := s.provider.Forecast(ctx)
	s.mu.Lock()
	s.status.LastAttempt = s.clock.Now()
	if err != nil {
		s.status.LastError = err.Error()
		s.mu.Unlock()
		return err
	}
	changed := !s.has || !reflect.DeepEqual(f, s.forecast)
	s.forecast, s.has = f, true
	s.status.LastSuccess = s.status.LastAttempt
	s.status.LastError = ""
	s.mu.Unlock()
	if changed {
		s.publish(bus.TopicWeather)
	}
	return nil
}

// Latest returns the last good forecast, if any.
func (s *Service) Latest() (Forecast, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.forecast, s.has
}

// Status returns the refresh status.
func (s *Service) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

// Kind groups WMO codes into the few pictures the display draws.
type Kind string

// Kinds of weather shown on screen.
const (
	Clear   Kind = "clear"
	Partly  Kind = "partly"
	Cloudy  Kind = "cloudy"
	Fog     Kind = "fog"
	Drizzle Kind = "drizzle"
	Rain    Kind = "rain"
	Snow    Kind = "snow"
	Storm   Kind = "storm"
)

// KindOf maps a WMO weather interpretation code to a Kind.
func KindOf(code int) Kind {
	switch {
	case code == 0:
		return Clear
	case code == 1 || code == 2:
		return Partly
	case code == 3:
		return Cloudy
	case code == 45 || code == 48:
		return Fog
	case code >= 51 && code <= 57:
		return Drizzle
	case (code >= 61 && code <= 67) || (code >= 80 && code <= 82):
		return Rain
	case (code >= 71 && code <= 77) || code == 85 || code == 86:
		return Snow
	case code >= 95:
		return Storm
	default:
		return Cloudy
	}
}
