package agenda

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

type fakeSource struct {
	events []Event
	err    error
}

func (f *fakeSource) Events(context.Context, time.Time, time.Time) ([]Event, error) {
	return append([]Event(nil), f.events...), f.err
}

var berlin, _ = time.LoadLocation("Europe/Berlin")

func at(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, berlin) }

func TestRefreshMergesSortsAndPublishesOnChange(t *testing.T) {
	school := &fakeSource{events: []Event{{ID: "b", Title: "Calcio", Start: at(5, 16), End: at(5, 18)}}}
	family := &fakeSource{events: []Event{
		{ID: "a", Title: "Mercato", Start: at(5, 9), End: at(5, 10)},
		{ID: "h", Title: "Ferie", Start: at(5, 0), End: at(6, 0), AllDay: true},
	}}
	hidden := &fakeSource{events: []Event{{ID: "x", Title: "Vacanze", Start: at(5, 0), End: at(6, 0), AllDay: true}}}

	var published []bus.Topic
	s := NewService([]Calendar{
		{ID: "child", Visible: true, Source: school},
		{ID: "family", Visible: true, Source: family},
		{ID: "holidays", Visible: false, Source: hidden},
	}, clock.Fixed(at(5, 8)), berlin, 14, func(t bus.Topic) { published = append(published, t) })

	if err := s.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := s.Events(at(5, 0), at(6, 0))
	if len(got) != 3 {
		t.Fatalf("got %d visible events, want 3: %+v", len(got), got)
	}
	if got[0].Title != "Ferie" || got[1].Title != "Mercato" || got[2].Title != "Calcio" {
		t.Errorf("unexpected order: %s, %s, %s", got[0].Title, got[1].Title, got[2].Title)
	}
	if got[2].CalendarID != "child" {
		t.Errorf("calendar id not set: %q", got[2].CalendarID)
	}
	if n := len(s.AllEvents(at(5, 0), at(6, 0))); n != 4 {
		t.Errorf("AllEvents = %d, want 4", n)
	}
	if len(published) != 1 {
		t.Fatalf("published %v, want one agenda topic", published)
	}

	// Same data again: no new notification.
	if err := s.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(published) != 1 {
		t.Errorf("published again without changes: %v", published)
	}
}

func TestFailingSourceKeepsLastGoodEvents(t *testing.T) {
	src := &fakeSource{events: []Event{{ID: "a", Title: "Yoga", Start: at(5, 19), End: at(5, 20)}}}
	s := NewService([]Calendar{{ID: "mom", Visible: true, Source: src}}, clock.Fixed(at(5, 8)), berlin, 14, nil)
	if err := s.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	src.err = errors.New("timeout")
	src.events = nil
	if err := s.Refresh(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
	if got := s.Events(at(5, 0), at(6, 0)); len(got) != 1 || got[0].Title != "Yoga" {
		t.Errorf("last good events lost: %+v", got)
	}
	st := s.Status()[0]
	if st.LastError == "" || st.LastSuccess.IsZero() {
		t.Errorf("status = %+v", st)
	}
}

func TestOverlaps(t *testing.T) {
	e := Event{Start: at(5, 10), End: at(5, 11)}
	if !e.Overlaps(at(5, 0), at(6, 0)) || e.Overlaps(at(5, 11), at(5, 12)) || e.Overlaps(at(5, 9), at(5, 10)) {
		t.Error("overlap boundaries are wrong")
	}
}
