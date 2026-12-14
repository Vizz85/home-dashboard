// Package datelists keeps the checklists people create from the web app for
// a specific day ("Saturday: present for Luca"), as opposed to the templates
// of the configuration repository. They show on the display on their day,
// can be ticked like event lists, and are deleted a week after their day.
package datelists

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

// KeyPrefix marks list keys of date lists ("date@<id>").
const KeyPrefix = "date@"

// keepFor is how long a list is kept after its day.
const keepFor = 7 * 24 * time.Hour

// Limits keep the display readable and the file small.
const (
	MaxNameLen  = 60
	MaxItemLen  = 80
	MaxItems    = 20
	MaxLists    = 100
	defaultFrom = "00:00"
	defaultTo   = "24:00"
)

// Store persists the lists. Implementations: adapter/filestore.
type Store interface {
	Load(v any) error
	Save(v any) error
}

// List is one checklist for a day.
type List struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Date      string    `json:"date"` // YYYY-MM-DD
	From      string    `json:"from"` // HH:MM, shown from
	To        string    `json:"to"`   // HH:MM or 24:00, shown until
	Items     []string  `json:"items"`
	CreatedBy string    `json:"created_by"`
	Created   time.Time `json:"created"`
}

// Input is what a person fills in.
type Input struct {
	Name  string
	Date  string // YYYY-MM-DD
	From  string // optional, HH:MM
	To    string // optional, HH:MM
	Items string // one item per line
}

// ErrInvalid wraps every validation error; its text is shown to the user.
var ErrInvalid = errors.New("invalid list")

// Service holds the date lists.
type Service struct {
	store   Store
	clock   clock.Clock
	loc     *time.Location
	publish func(bus.Topic)

	mu    sync.Mutex
	lists []List
}

// NewService loads the stored lists and drops the expired ones.
func NewService(store Store, c clock.Clock, loc *time.Location, publish func(bus.Topic)) (*Service, error) {
	if publish == nil {
		publish = func(bus.Topic) {}
	}
	s := &Service{store: store, clock: c, loc: loc, publish: publish}
	if err := store.Load(&s.lists); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	return s, nil
}

// Create validates and stores a new list.
func (s *Service) Create(in Input, user string) (List, error) {
	l, err := s.parse(in)
	if err != nil {
		return List{}, err
	}
	l.CreatedBy, l.Created = user, s.clock.Now().UTC()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return List{}, err
	}
	l.ID = hex.EncodeToString(b)

	s.mu.Lock()
	s.pruneLocked()
	if len(s.lists) >= MaxLists {
		s.mu.Unlock()
		return List{}, fmt.Errorf("%w: too many lists", ErrInvalid)
	}
	s.lists = append(s.lists, l)
	err = s.store.Save(s.lists)
	if err != nil {
		s.lists = s.lists[:len(s.lists)-1]
	}
	s.mu.Unlock()
	if err != nil {
		return List{}, err
	}
	s.publish(bus.TopicLists)
	return l, nil
}

// Delete removes a list. Deleting a list that does not exist is not an error.
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	before := s.lists
	var kept []List
	for _, l := range s.lists {
		if l.ID != id {
			kept = append(kept, l)
		}
	}
	if len(kept) == len(before) {
		s.mu.Unlock()
		return nil
	}
	s.lists = kept
	err := s.store.Save(s.lists)
	if err != nil {
		s.lists = before
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.publish(bus.TopicLists)
	return nil
}

// Coming returns the lists of today and later, by date and start.
func (s *Service) Coming() []List {
	today := s.today()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []List
	for _, l := range s.lists {
		if l.Date >= today {
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].From < out[j].From
	})
	return out
}

// Active returns the lists shown on the display now.
func (s *Service) Active() []lists.List {
	now := s.clock.Now().In(s.loc)
	return s.on(now, func(from, to time.Time) bool { return !now.Before(from) && now.Before(to) })
}

// Upcoming returns today's lists that have not ended, for ticking.
func (s *Service) Upcoming() []lists.List {
	now := s.clock.Now().In(s.loc)
	return s.on(now, func(_, to time.Time) bool { return now.Before(to) })
}

// Preview returns every list of day.
func (s *Service) Preview(day time.Time) []lists.List {
	return s.on(day.In(s.loc), func(_, _ time.Time) bool { return true })
}

// on converts the lists dated on t's day that pass keep.
func (s *Service) on(t time.Time, keep func(from, to time.Time) bool) []lists.List {
	day := agenda.StartOfDay(t)
	date := day.Format("2006-01-02")
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []lists.List
	for _, l := range s.lists {
		if l.Date != date {
			continue
		}
		from, to := at(day, l.From), at(day, l.To)
		if !keep(from, to) {
			continue
		}
		ll := lists.List{Key: KeyPrefix + l.ID, Name: l.Name, Icon: "calendar", Until: to}
		for _, it := range l.Items {
			ll.Items = append(ll.Items, lists.ListItem{Text: it})
		}
		out = append(out, ll)
	}
	return out
}

func (s *Service) today() string {
	return s.clock.Now().In(s.loc).Format("2006-01-02")
}

// pruneLocked drops lists whose day is more than keepFor ago. The file is
// rewritten at the next change.
func (s *Service) pruneLocked() {
	limit := agenda.StartOfDay(s.clock.Now().In(s.loc)).Add(-keepFor).Format("2006-01-02")
	kept := s.lists[:0]
	for _, l := range s.lists {
		if l.Date >= limit {
			kept = append(kept, l)
		}
	}
	s.lists = kept
}

func (s *Service) parse(in Input) (List, error) {
	bad := func(format string, a ...any) (List, error) {
		return List{}, fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
	}
	l := List{Name: strings.TrimSpace(in.Name), Date: strings.TrimSpace(in.Date), From: strings.TrimSpace(in.From), To: strings.TrimSpace(in.To)}
	if l.Name == "" || len([]rune(l.Name)) > MaxNameLen {
		return bad("name must be 1 to %d characters", MaxNameLen)
	}
	d, err := time.ParseInLocation("2006-01-02", l.Date, s.loc)
	if err != nil {
		return bad("date %q is not valid", l.Date)
	}
	if d.Before(agenda.StartOfDay(s.clock.Now().In(s.loc))) {
		return bad("date is in the past")
	}
	if l.From == "" {
		l.From = defaultFrom
	}
	if l.To == "" {
		l.To = defaultTo
	}
	if !validClock(l.From) || l.From == "24:00" || !validClock(l.To) || l.To <= l.From {
		return bad("times must be HH:MM with the start before the end")
	}
	for _, line := range strings.Split(in.Items, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len([]rune(line)) > MaxItemLen {
			return bad("items must be at most %d characters", MaxItemLen)
		}
		if !contains(l.Items, line) { // items are keyed by text for ticks
			l.Items = append(l.Items, line)
		}
	}
	if len(l.Items) == 0 || len(l.Items) > MaxItems {
		return bad("a list needs 1 to %d items", MaxItems)
	}
	return l, nil
}

func validClock(s string) bool {
	if s == "24:00" {
		return true
	}
	_, err := time.Parse("15:04", s)
	return err == nil && len(s) == 5
}

// at returns the time hh:mm on day; "24:00" is the next midnight.
func at(day time.Time, hhmm string) time.Time {
	if hhmm == "24:00" {
		return day.AddDate(0, 0, 1)
	}
	t, _ := time.Parse("15:04", hhmm)
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location())
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
