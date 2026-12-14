package app

import (
	"sort"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/datelists"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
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
