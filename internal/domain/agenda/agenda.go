// Package agenda merges the family calendars into one list of events and
// keeps the last good copy of each calendar when a source fails.
package agenda

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

// Event is one occurrence of a calendar event. Recurring events are
// expanded by the source, so each occurrence is a separate Event.
type Event struct {
	ID         string // stable per occurrence
	CalendarID string
	Title      string
	Location   string
	Start      time.Time
	End        time.Time // exclusive
	AllDay     bool
}

// Overlaps reports whether the event intersects [from, to).
func (e Event) Overlaps(from, to time.Time) bool {
	return e.Start.Before(to) && e.End.After(from)
}

// EventSource provides the events of one calendar in a time window.
// Implementations: adapter/ics.
type EventSource interface {
	Events(ctx context.Context, from, to time.Time) ([]Event, error)
}

// Calendar is a configured calendar and its source.
type Calendar struct {
	ID      string
	Label   string
	Color   string
	Visible bool // false: used by rules (e.g. holidays) but not shown
	Source  EventSource
}

// SourceStatus describes the last refresh of one calendar, for the status
// page and for marking stale data on the display.
type SourceStatus struct {
	CalendarID  string
	LastAttempt time.Time
	LastSuccess time.Time
	LastError   string
	Events      int
}

// Service holds the latest events of every calendar.
type Service struct {
	calendars []Calendar
	clock     clock.Clock
	loc       *time.Location
	horizon   int // days fetched ahead of today
	publish   func(bus.Topic)

	mu     sync.RWMutex
	events map[string][]Event
	prints map[string]uint64
	status map[string]SourceStatus
}

// NewService creates the agenda. publish is called with bus.TopicAgenda
// whenever the events change.
func NewService(calendars []Calendar, c clock.Clock, loc *time.Location, horizonDays int, publish func(bus.Topic)) *Service {
	if publish == nil {
		publish = func(bus.Topic) {}
	}
	s := &Service{
		calendars: calendars,
		clock:     c,
		loc:       loc,
		horizon:   horizonDays,
		publish:   publish,
		events:    map[string][]Event{},
		prints:    map[string]uint64{},
		status:    map[string]SourceStatus{},
	}
	for _, cal := range calendars {
		s.status[cal.ID] = SourceStatus{CalendarID: cal.ID}
	}
	return s
}

// Refresh fetches every calendar. A failing calendar keeps its previous
// events; the error is recorded and returned.
func (s *Service) Refresh(ctx context.Context) error {
	now := s.clock.Now().In(s.loc)
	from := StartOfDay(now).AddDate(0, 0, -1)
	to := StartOfDay(now).AddDate(0, 0, s.horizon+1)

	var errs []error
	changed := false
	for _, cal := range s.calendars {
		if cal.Source == nil {
			continue
		}
		evs, err := cal.Source.Events(ctx, from, to)

		s.mu.Lock()
		st := s.status[cal.ID]
		st.LastAttempt = s.clock.Now()
		if err != nil {
			st.LastError = err.Error()
			errs = append(errs, fmt.Errorf("calendar %s: %w", cal.ID, err))
		} else {
			for i := range evs {
				evs[i].CalendarID = cal.ID
			}
			sortEvents(evs)
			st.LastSuccess = st.LastAttempt
			st.LastError = ""
			st.Events = len(evs)
			fp := fingerprint(evs)
			if fp != s.prints[cal.ID] {
				s.events[cal.ID] = evs
				s.prints[cal.ID] = fp
				changed = true
			}
		}
		s.status[cal.ID] = st
		s.mu.Unlock()
	}
	if changed {
		s.publish(bus.TopicAgenda)
	}
	return errors.Join(errs...)
}

// Events returns the events of visible calendars that overlap [from, to),
// sorted by start (all-day events first on equal start).
func (s *Service) Events(from, to time.Time) []Event {
	return s.collect(from, to, func(c Calendar) bool { return c.Visible })
}

// AllEvents is like Events but includes hidden calendars (used by rules).
func (s *Service) AllEvents(from, to time.Time) []Event {
	return s.collect(from, to, func(Calendar) bool { return true })
}

func (s *Service) collect(from, to time.Time, include func(Calendar) bool) []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Event
	for _, cal := range s.calendars {
		if !include(cal) {
			continue
		}
		for _, e := range s.events[cal.ID] {
			if e.Overlaps(from, to) {
				out = append(out, e)
			}
		}
	}
	sortEvents(out)
	return out
}

// Calendar returns the configuration of one calendar.
func (s *Service) Calendar(id string) (Calendar, bool) {
	for _, c := range s.calendars {
		if c.ID == id {
			return c, true
		}
	}
	return Calendar{}, false
}

// Status returns the refresh status of every calendar, in configuration order.
func (s *Service) Status() []SourceStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SourceStatus, 0, len(s.calendars))
	for _, c := range s.calendars {
		out = append(out, s.status[c.ID])
	}
	return out
}

// StartOfDay returns midnight of t's day in t's location.
func StartOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func sortEvents(evs []Event) {
	sort.SliceStable(evs, func(i, j int) bool {
		a, b := evs[i], evs[j]
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		if a.AllDay != b.AllDay {
			return a.AllDay
		}
		return a.Title < b.Title
	})
}

func fingerprint(evs []Event) uint64 {
	h := fnv.New64a()
	for _, e := range evs {
		fmt.Fprintf(h, "%s|%s|%s|%d|%d|%t\n", e.ID, e.Title, e.Location, e.Start.Unix(), e.End.Unix(), e.AllDay)
	}
	return h.Sum64()
}
