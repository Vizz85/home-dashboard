package lists

import (
	"context"
	"fmt"
	"hash/fnv"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

// EventReader is what the service needs from the agenda: events of every
// calendar, including those not shown on screen (holidays, waste).
type EventReader interface {
	AllEvents(from, to time.Time) []agenda.Event
}

// ForecastReader is what the service needs from the weather.
type ForecastReader interface {
	Latest() (weather.Forecast, bool)
}

// Service keeps the templates of the configuration directory and computes
// the lists that are active now.
type Service struct {
	dir       string
	calendars map[string]bool
	events    EventReader
	forecast  ForecastReader
	clock     clock.Clock
	loc       *time.Location
	publish   func(bus.Topic)

	mu        sync.RWMutex
	templates []Template
	print     uint64
}

// NewService creates the service. dir is the lists/ directory; calendars are
// the ids defined in settings.toml, used to validate templates.
func NewService(dir string, calendars []string, events EventReader, forecast ForecastReader,
	c clock.Clock, loc *time.Location, publish func(bus.Topic)) *Service {
	if publish == nil {
		publish = func(bus.Topic) {}
	}
	known := map[string]bool{}
	for _, id := range calendars {
		known[id] = true
	}
	return &Service{dir: dir, calendars: known, events: events, forecast: forecast, clock: c, loc: loc, publish: publish}
}

// Reload reads the templates again. Invalid templates are skipped and logged,
// so one broken file does not hide every other list. Subscribers are told
// when the set of templates changed.
func (s *Service) Reload(_ context.Context) error {
	loaded, failed := LoadDir(s.dir)
	for name, err := range failed {
		slog.Warn("list template skipped", "file", name, "err", err)
	}
	var valid []Template
	for _, t := range loaded {
		p := t.Validate(s.calendars)
		if len(p.Errors) > 0 {
			slog.Warn("list template skipped", "file", t.ID+".toml", "errors", p.Errors)
			continue
		}
		valid = append(valid, t)
	}

	fp := fingerprint(s.dir)
	s.mu.Lock()
	changed := fp != s.print
	s.templates, s.print = valid, fp
	s.mu.Unlock()
	if changed {
		slog.Info("list templates loaded", "count", len(valid), "skipped", len(loaded)-len(valid)+len(failed))
		s.publish(bus.TopicLists)
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d list templates could not be read", len(failed))
	}
	return nil
}

// Active returns the lists that apply now.
func (s *Service) Active() []List {
	f, templates := s.facts()
	return Active(templates, f)
}

// Upcoming returns the event lists for the rest of today, including those
// not on the display yet.
func (s *Service) Upcoming() []List {
	f, templates := s.facts()
	return EventLists(templates, f, agenda.StartOfDay(f.Now).AddDate(0, 0, 1))
}

// Preview returns the lists that day would show (see the package function).
func (s *Service) Preview(day time.Time) []List {
	f, templates := s.factsAt(agenda.StartOfDay(day.In(s.loc)).Add(12 * time.Hour))
	return Preview(templates, f)
}

func (s *Service) facts() (Facts, []Template) {
	return s.factsAt(s.clock.Now())
}

func (s *Service) factsAt(t time.Time) (Facts, []Template) {
	now := t.In(s.loc)
	today := agenda.StartOfDay(now)
	f := Facts{Now: now, Events: s.events.AllEvents(today, today.AddDate(0, 0, 2))}
	if fc, ok := s.forecast.Latest(); ok {
		for i := range fc.Days {
			if agenda.StartOfDay(fc.Days[i].Date.In(s.loc)).Equal(today) {
				f.Today = &fc.Days[i]
				break
			}
		}
	}
	s.mu.RLock()
	templates := s.templates
	s.mu.RUnlock()
	return f, templates
}

// Templates returns the loaded templates (for the web app's read-only view).
func (s *Service) Templates() []Template {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Template(nil), s.templates...)
}

// fingerprint hashes names, sizes and modification times of the template
// files, which is enough to notice edits and git pulls.
func fingerprint(dir string) uint64 {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.toml"))
	sort.Strings(paths)
	h := fnv.New64a()
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			_, _ = fmt.Fprintf(h, "%s|%d|%d\n", p, st.Size(), st.ModTime().UnixNano())
		}
	}
	return h.Sum64()
}
