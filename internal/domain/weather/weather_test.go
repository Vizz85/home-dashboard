package weather

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

type fakeProvider struct {
	f   Forecast
	err error
}

func (p *fakeProvider) Forecast(context.Context) (Forecast, error) { return p.f, p.err }

func TestRefreshKeepsLastGoodForecast(t *testing.T) {
	p := &fakeProvider{f: Forecast{Current: Current{TemperatureC: 4.2, Code: 3}}}
	var topics []bus.Topic
	s := NewService(p, clock.Fixed(time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)), func(t bus.Topic) { topics = append(topics, t) })

	if err := s.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(topics) != 1 {
		t.Errorf("published %v, want once", topics)
	}

	p.err = errors.New("offline")
	if err := s.Refresh(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	f, ok := s.Latest()
	if !ok || f.Current.TemperatureC != 4.2 {
		t.Errorf("last good forecast lost: %+v", f)
	}
	if s.Status().LastError == "" {
		t.Error("error not recorded")
	}
}

func TestKindOf(t *testing.T) {
	cases := map[int]Kind{0: Clear, 2: Partly, 3: Cloudy, 45: Fog, 53: Drizzle, 63: Rain, 81: Rain, 73: Snow, 86: Snow, 95: Storm, 99: Storm}
	for code, want := range cases {
		if got := KindOf(code); got != want {
			t.Errorf("KindOf(%d) = %s, want %s", code, got, want)
		}
	}
}
