// Package ics reads calendars from iCalendar (.ics) feeds, such as the
// private "secret address in iCal format" of a Google calendar, and expands
// recurring events into single occurrences.
package ics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
)

// maxFeedSize protects the Pi from unexpectedly large responses.
const maxFeedSize = 20 << 20

// Source is an agenda.EventSource backed by an ICS feed.
type Source struct {
	location string // https://, webcal:// or a local file path (development)
	client   *http.Client
	loc      *time.Location
}

// New returns a source for the given address. Local file paths are accepted
// for development and tests.
func New(location string, client *http.Client, loc *time.Location) *Source {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &Source{location: location, client: client, loc: loc}
}

// Events implements agenda.EventSource.
func (s *Source) Events(ctx context.Context, from, to time.Time) ([]agenda.Event, error) {
	r, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return Parse(io.LimitReader(r, maxFeedSize), s.loc, from, to)
}

func (s *Source) open(ctx context.Context) (io.ReadCloser, error) {
	loc := s.location
	if strings.HasPrefix(loc, "webcal://") {
		loc = "https://" + strings.TrimPrefix(loc, "webcal://")
	}
	if !strings.HasPrefix(loc, "https://") && !strings.HasPrefix(loc, "http://") {
		return os.Open(strings.TrimPrefix(loc, "file://"))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, loc, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "home-dashboard")
	resp, err := s.client.Do(req)
	if err != nil {
		// The URL is a secret: report the host only.
		return nil, fmt.Errorf("fetch calendar from %s: %w", hostOf(loc), errors.Unwrap(err))
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("fetch calendar from %s: HTTP %d", hostOf(loc), resp.StatusCode)
	}
	return resp.Body, nil
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexByte(u, '/'); i >= 0 {
		u = u[:i]
	}
	return u
}

// Parse decodes an ICS feed and returns the event occurrences that overlap
// [from, to). Times without a zone are interpreted in loc.
func Parse(r io.Reader, loc *time.Location, from, to time.Time) ([]agenda.Event, error) {
	cal, err := ical.NewDecoder(r).Decode()
	if err != nil {
		return nil, fmt.Errorf("parse calendar: %w", err)
	}

	// Modified occurrences of recurring events are separate VEVENTs with the
	// same UID and a RECURRENCE-ID pointing at the original occurrence.
	type key struct {
		uid  string
		unix int64
	}
	overridden := map[key]bool{}
	var masters, overrides []ical.Event
	for _, ev := range cal.Events() {
		if p := ev.Props.Get(ical.PropRecurrenceID); p != nil {
			rid, err := p.DateTime(loc)
			if err != nil {
				continue
			}
			overridden[key{uid(ev), rid.Unix()}] = true
			overrides = append(overrides, ev)
			continue
		}
		masters = append(masters, ev)
	}

	var out []agenda.Event
	for _, ev := range masters {
		if cancelled(ev) {
			continue
		}
		base, err := baseEvent(ev, loc)
		if err != nil {
			continue // skip malformed events instead of failing the whole feed
		}
		if ev.Props.Get(ical.PropRecurrenceRule) == nil {
			if base.Overlaps(from, to) {
				out = append(out, withID(base))
			}
			continue
		}
		set, err := recurrenceSet(ev, base.Start, loc)
		if err != nil {
			continue
		}
		dur := base.End.Sub(base.Start)
		for _, start := range set.Between(from.Add(-dur), to, true) {
			if overridden[key{uid(ev), start.Unix()}] {
				continue
			}
			occ := base
			occ.Start, occ.End = start, start.Add(dur)
			if base.AllDay {
				// Keep all-day occurrences aligned to local midnights across DST.
				occ.End = start.AddDate(0, 0, days(base.Start, base.End))
			}
			if occ.Overlaps(from, to) {
				out = append(out, withID(occ))
			}
		}
	}
	for _, ev := range overrides {
		if cancelled(ev) {
			continue
		}
		occ, err := baseEvent(ev, loc)
		if err == nil && occ.Overlaps(from, to) {
			out = append(out, withID(occ))
		}
	}
	return out, nil
}

func baseEvent(ev ical.Event, loc *time.Location) (agenda.Event, error) {
	startProp := ev.Props.Get(ical.PropDateTimeStart)
	if startProp == nil {
		return agenda.Event{}, errors.New("event without DTSTART")
	}
	start, err := ev.DateTimeStart(loc)
	if err != nil {
		return agenda.Event{}, err
	}
	end, err := ev.DateTimeEnd(loc)
	if err != nil {
		return agenda.Event{}, err
	}
	allDay := isDate(startProp)
	if allDay {
		start = midnight(start, loc)
		if end.After(start) {
			end = midnight(end, loc)
		} else {
			end = start.AddDate(0, 0, 1)
		}
	}
	if !end.After(start) {
		end = start
	}
	title, _ := ev.Props.Text(ical.PropSummary)
	place, _ := ev.Props.Text(ical.PropLocation)
	return agenda.Event{
		ID:       uid(ev),
		Title:    strings.TrimSpace(title),
		Location: strings.TrimSpace(place),
		Start:    start.In(loc),
		End:      end.In(loc),
		AllDay:   allDay,
	}, nil
}

func recurrenceSet(ev ical.Event, start time.Time, loc *time.Location) (*rrule.Set, error) {
	opt, err := ev.Props.RecurrenceRule()
	if err != nil || opt == nil {
		return nil, fmt.Errorf("invalid RRULE: %w", err)
	}
	rule, err := rrule.NewRRule(*opt)
	if err != nil {
		return nil, err
	}
	set := &rrule.Set{}
	set.RRule(rule)
	set.DTStart(start)
	for _, p := range ev.Props[ical.PropExceptionDates] {
		for _, t := range multiDateTime(p, loc) {
			set.ExDate(t)
		}
	}
	for _, p := range ev.Props[ical.PropRecurrenceDates] {
		for _, t := range multiDateTime(p, loc) {
			set.RDate(t)
		}
	}
	return set, nil
}

// multiDateTime parses a property that may hold several comma-separated
// values (EXDATE:20261201,20261208).
func multiDateTime(p ical.Prop, loc *time.Location) []time.Time {
	var out []time.Time
	for _, v := range strings.Split(p.Value, ",") {
		single := p
		single.Value = strings.TrimSpace(v)
		t, err := single.DateTime(loc)
		if err != nil {
			continue
		}
		if isDate(&single) {
			t = midnight(t, loc)
		}
		out = append(out, t)
	}
	return out
}

func isDate(p *ical.Prop) bool {
	return p.ValueType() == ical.ValueDate || (p.Params.Get(ical.ParamValue) == "" && len(p.Value) == len("20060102"))
}

func midnight(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// days returns the length of an all-day event in calendar days.
func days(start, end time.Time) int {
	n := 0
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		n++
	}
	if n == 0 {
		n = 1
	}
	return n
}

func cancelled(ev ical.Event) bool {
	s, err := ev.Status()
	return err == nil && s == ical.EventCancelled
}

func uid(ev ical.Event) string {
	u, _ := ev.Props.Text(ical.PropUID)
	return u
}

func withID(e agenda.Event) agenda.Event {
	e.ID = e.ID + "@" + e.Start.UTC().Format("20060102T150405Z")
	return e
}
