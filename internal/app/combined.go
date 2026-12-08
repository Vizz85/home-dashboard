package app

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/Vizz85/home-dashboard/internal/adapter/fully"
	"github.com/Vizz85/home-dashboard/internal/adapter/imaging"
	"github.com/Vizz85/home-dashboard/internal/domain/datelists"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/domain/photos"
	"github.com/Vizz85/home-dashboard/internal/domain/screenpower"
	"github.com/Vizz85/home-dashboard/internal/platform/config"
)

// combinedLists puts the lists from templates and the date lists created in
// the web app together, so that the display and the web app see one set.
type combinedLists struct {
	templates *lists.Service
	dates     *datelists.Service
}

func (c combinedLists) Active() []lists.List {
	return merge(c.templates.Active(), c.dates.Active())
}

func (c combinedLists) Upcoming() []lists.List {
	return merge(c.templates.Upcoming(), c.dates.Upcoming())
}

func (c combinedLists) Preview(day time.Time) []lists.List {
	return merge(c.templates.Preview(day), c.dates.Preview(day))
}

func (c combinedLists) Templates() []lists.Template { return c.templates.Templates() }

// merge orders by end time, like the engine does.
func merge(a, b []lists.List) []lists.List {
	out := append(append([]lists.List(nil), a...), b...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Until.Before(out[j].Until) })
	return out
}

// photoProcessor adapts the imaging package to the photos service.
type photoProcessor struct{ p *imaging.Processor }

func (a photoProcessor) Process(data []byte) (photos.Processed, error) {
	r, err := a.p.Process(data)
	if err != nil {
		return photos.Processed{}, err
	}
	return photos.Processed{Display: r.Display, Thumb: r.Thumb, Width: r.Width, Height: r.Height, Taken: r.Taken, Format: r.Original}, nil
}

// tablet adapts a Fully Kiosk client to the screen power controller.
type tablet struct{ c *fully.Client }

func (t tablet) ScreenOn(ctx context.Context) error  { return t.c.ScreenOn(ctx) }
func (t tablet) ScreenOff(ctx context.Context) error { return t.c.ScreenOff(ctx) }
func (t tablet) Info(ctx context.Context) (screenpower.Info, error) {
	in, err := t.c.DeviceInfo(ctx)
	return screenpower.Info{Battery: in.Battery, Plugged: in.Plugged, ScreenOn: in.ScreenOn}, err
}

// tablets builds the screens that have a tablet with a password.
func tablets(s config.Settings, secrets config.Secrets) []screenpower.Screen {
	var out []screenpower.Screen
	for _, id := range s.ScreenIDs() {
		sc := s.Screens[id]
		if sc.Tablet == "" {
			continue
		}
		pw := secrets.Screens[id].FullyPassword
		if pw == "" {
			slog.Warn("screen has a tablet but no fully_password in the secrets file; not controlled", "screen", id)
			continue
		}
		out = append(out, screenpower.Screen{ID: id, Device: tablet{fully.New(sc.Tablet, pw, nil)}, On: sc.ScreenOn, Off: sc.ScreenOff})
	}
	return out
}
