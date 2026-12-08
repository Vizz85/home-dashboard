// Package screenpower switches wall tablets on and off from the server:
// on in the morning, off at night, and on whenever a new list appears in
// between (so a routine is seen even if the tablet's own motion detection
// let the screen go dark).
package screenpower

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

// Device is one tablet. Implementations: adapter/fully.
type Device interface {
	ScreenOn(ctx context.Context) error
	ScreenOff(ctx context.Context) error
	Info(ctx context.Context) (Info, error)
}

// Info is what the tablet reports about itself; unknown values are nil.
type Info struct {
	Battery  *int
	Plugged  *bool
	ScreenOn *bool
}

// Screen is a tablet with its waking hours ("HH:MM").
type Screen struct {
	ID     string
	Device Device
	On     string
	Off    string
}

// ListsReader returns the lists shown now.
type ListsReader interface {
	Active() []lists.List
}

// State is what the status page shows.
type State struct {
	ScreenID    string
	Awake       bool // within waking hours
	LastCommand string
	LastAt      time.Time
	LastError   string
	Info        Info
	InfoAt      time.Time
	InfoError   string
}

// Controller decides and sends the commands. Call Tick every minute.
type Controller struct {
	screens []Screen
	lists   ListsReader
	clock   clock.Clock
	loc     *time.Location

	mu    sync.Mutex
	awake map[string]*bool // last decision per screen, nil before the first
	seen  map[string]bool  // list keys shown at the last tick
	state map[string]State
}

// New returns a controller.
func New(screens []Screen, l ListsReader, c clock.Clock, loc *time.Location) *Controller {
	return &Controller{
		screens: screens, lists: l, clock: c, loc: loc,
		awake: map[string]*bool{}, seen: map[string]bool{}, state: map[string]State{},
	}
}

// Tick sends screenOn/screenOff when waking hours start or end (and once at
// startup), and screenOn when a list appears during waking hours. Commands
// are only sent on changes, so a person can still switch the tablet off by
// hand until the next change.
func (c *Controller) Tick(ctx context.Context) error {
	now := c.clock.Now().In(c.loc)
	var newList bool
	current := map[string]bool{}
	if c.lists != nil {
		for _, l := range c.lists.Active() {
			id := l.Key
			if id == "" {
				id = l.TemplateID + "@" + l.Until.Format(time.RFC3339)
			}
			current[id] = true
			if !c.seen[id] {
				newList = true
			}
		}
	}

	var errs []error
	for _, s := range c.screens {
		awake := within(now, s.On, s.Off)
		c.mu.Lock()
		prev := c.awake[s.ID]
		c.mu.Unlock()

		cmd := ""
		switch {
		case prev == nil || *prev != awake:
			cmd = "screenOff"
			if awake {
				cmd = "screenOn"
			}
		case awake && newList:
			cmd = "screenOn"
		}
		if cmd == "" {
			continue
		}
		var err error
		if cmd == "screenOn" {
			err = s.Device.ScreenOn(ctx)
		} else {
			err = s.Device.ScreenOff(ctx)
		}
		c.mu.Lock()
		st := c.state[s.ID]
		st.ScreenID, st.Awake, st.LastCommand, st.LastAt, st.LastError = s.ID, awake, cmd, now, ""
		if err != nil {
			st.LastError = err.Error()
			errs = append(errs, fmt.Errorf("screen %s: %w", s.ID, err))
			// Leave the decision unset so the command is retried next tick.
		} else {
			a := awake
			c.awake[s.ID] = &a
		}
		c.state[s.ID] = st
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.seen = current
	c.mu.Unlock()
	return errors.Join(errs...)
}

// RefreshInfo asks every tablet for battery and screen state.
func (c *Controller) RefreshInfo(ctx context.Context) error {
	var errs []error
	for _, s := range c.screens {
		in, err := s.Device.Info(ctx)
		c.mu.Lock()
		st, ok := c.state[s.ID]
		if !ok {
			st = State{ScreenID: s.ID}
		}
		if err != nil {
			st.InfoError = err.Error()
			errs = append(errs, fmt.Errorf("screen %s: %w", s.ID, err))
		} else {
			st.Info, st.InfoAt, st.InfoError = in, c.clock.Now(), ""
		}
		c.state[s.ID] = st
		c.mu.Unlock()
	}
	return errors.Join(errs...)
}

// States returns the last command of every screen.
func (c *Controller) States() []State {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]State, 0, len(c.screens))
	for _, s := range c.screens {
		st, ok := c.state[s.ID]
		if !ok {
			st = State{ScreenID: s.ID}
		}
		out = append(out, st)
	}
	return out
}

// within reports whether now is in the waking hours [on, off). off before on
// means the hours span midnight.
func within(now time.Time, on, off string) bool {
	day := agenda.StartOfDay(now)
	a, ok1 := at(day, on)
	b, ok2 := at(day, off)
	if !ok1 || !ok2 {
		return true // misconfigured: rather keep the screen on
	}
	if b.After(a) {
		return !now.Before(a) && now.Before(b)
	}
	return !now.Before(a) || now.Before(b)
}

func at(day time.Time, hhmm string) (time.Time, bool) {
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location()), true
}
