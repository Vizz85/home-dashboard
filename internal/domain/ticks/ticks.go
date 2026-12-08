// Package ticks remembers which items of today's event lists have been
// ticked, and by whom. Ticks only live for the day: at midnight (in the
// household's time zone) they are gone.
package ticks

import (
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

// Store persists the state between restarts. Implementations: adapter/filestore.
type Store interface {
	Load(v any) error
	Save(v any) error
}

// Tick records who ticked an item and when.
type Tick struct {
	By string    `json:"by"` // user id
	At time.Time `json:"at"`
}

// state is what is stored: the day it belongs to and, per list key, the
// ticked items keyed by their text.
type state struct {
	Day   string                     `json:"day"` // YYYY-MM-DD
	Lists map[string]map[string]Tick `json:"lists"`
}

// Service holds today's ticks.
type Service struct {
	store   Store
	clock   clock.Clock
	loc     *time.Location
	publish func(bus.Topic)

	mu sync.Mutex
	st state
}

// NewService loads the stored ticks. Ticks of another day are dropped.
func NewService(store Store, c clock.Clock, loc *time.Location, publish func(bus.Topic)) (*Service, error) {
	if publish == nil {
		publish = func(bus.Topic) {}
	}
	s := &Service{store: store, clock: c, loc: loc, publish: publish}
	if err := store.Load(&s.st); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollLocked()
	return s, nil
}

// Toggle ticks the item if it was not ticked, and unticks it otherwise. It
// returns whether the item is ticked now. The caller checks that list and
// item exist.
func (s *Service) Toggle(list, item, user string) (bool, error) {
	s.mu.Lock()
	s.rollLocked()
	old, was := s.st.Lists[list][item]
	if was {
		s.set(list, item, nil)
	} else {
		s.set(list, item, &Tick{By: user, At: s.clock.Now().UTC()})
	}
	err := s.store.Save(s.st)
	if err != nil {
		// Keep memory and disk in agreement.
		if was {
			s.set(list, item, &old)
		} else {
			s.set(list, item, nil)
		}
	}
	s.mu.Unlock()
	if err != nil {
		return was, err
	}
	s.publish(bus.TopicLists)
	return !was, nil
}

// set adds (t != nil) or removes a tick. Called with s.mu held.
func (s *Service) set(list, item string, t *Tick) {
	items := s.st.Lists[list]
	if t == nil {
		delete(items, item)
		if len(items) == 0 {
			delete(s.st.Lists, list)
		}
		return
	}
	if items == nil {
		items = map[string]Tick{}
		s.st.Lists[list] = items
	}
	items[item] = *t
}

// Ticked returns today's ticks of one list, keyed by item text.
func (s *Service) Ticked(list string) map[string]Tick {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollLocked()
	out := make(map[string]Tick, len(s.st.Lists[list]))
	for k, v := range s.st.Lists[list] {
		out[k] = v
	}
	return out
}

// rollLocked starts a new, empty day when the date changed. The file is
// rewritten at the next tick; until then the old content is ignored.
func (s *Service) rollLocked() {
	today := s.clock.Now().In(s.loc).Format("2006-01-02")
	if s.st.Day != today || s.st.Lists == nil {
		s.st = state{Day: today, Lists: map[string]map[string]Tick{}}
	}
}
