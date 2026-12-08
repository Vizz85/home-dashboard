package lists

import (
	"sort"
	"strings"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
)

// DefaultShowBefore is used by event triggers without show_before.
const DefaultShowBefore = 2 * time.Hour

// Facts are what the engine looks at. Building them is the caller's job, so
// the engine stays a pure function that is easy to test.
type Facts struct {
	Now    time.Time      // in the household's time zone
	Events []agenda.Event // events of every calendar, shown or not, covering today and tomorrow
	Today  *weather.Day   // today's forecast, nil when unknown
}

// List is a list that is active now.
type List struct {
	// Key identifies one occurrence of an event list ("<template>@<event id>")
	// so that ticks can be stored for it. Empty for schedule and date lists,
	// which cannot be ticked.
	Key        string
	TemplateID string
	Name       string
	Person     string
	Icon       string
	Until      time.Time     // when the list disappears
	Event      *agenda.Event // the event that triggered it (event triggers only)
	Items      []ListItem
}

// ListItem is an item whose condition holds.
type ListItem struct {
	Text string
	Icon string
}

// Active returns the lists that apply at f.Now, ordered by when they end.
// A list whose items are all filtered out is not returned.
func Active(templates []Template, f Facts) []List {
	var out []List
	for _, t := range templates {
		out = t.appendWithItems(out, t.activations(f), f)
	}
	sortByUntil(out)
	return out
}

// EventLists returns the lists of event triggers for events that start
// after f.Now and before until, whether or not they are shown on the display
// yet. The web app uses it to tick items ahead of time.
func EventLists(templates []Template, f Facts, until time.Time) []List {
	var out []List
	for _, t := range templates {
		if t.Trigger.Type != "event" {
			continue
		}
		var found []List
		for i := range f.Events {
			e := f.Events[i]
			if e.AllDay || !matches(e, t.Trigger.Keyword, t.Trigger.Calendar) {
				continue
			}
			if e.Start.After(f.Now) && e.Start.Before(until) {
				found = append(found, t.eventList(e))
			}
		}
		out = t.appendWithItems(out, found, f)
	}
	sortByUntil(out)
	return out
}

// appendWithItems fills each list with the items whose condition holds and
// appends the lists that are not empty.
func (t Template) appendWithItems(out, found []List, f Facts) []List {
	for _, l := range found {
		for _, it := range t.Items {
			if it.When == nil || it.When.holds(f) {
				l.Items = append(l.Items, ListItem{Text: it.Text, Icon: it.Icon})
			}
		}
		if len(l.Items) > 0 {
			out = append(out, l)
		}
	}
	return out
}

func (t Template) eventList(e agenda.Event) List {
	return List{
		Key:        t.ID + "@" + e.ID,
		TemplateID: t.ID, Name: t.Name, Person: t.Person, Icon: t.Icon,
		Until: e.Start,
		Event: &e,
	}
}

func sortByUntil(l []List) {
	sort.SliceStable(l, func(i, j int) bool { return l[i].Until.Before(l[j].Until) })
}

// activations returns one List (without items) per reason the template is
// active now: at most one for schedule and date triggers, one per matching
// event for event triggers.
func (t Template) activations(f Facts) []List {
	base := List{TemplateID: t.ID, Name: t.Name, Person: t.Person, Icon: t.Icon}
	today := agenda.StartOfDay(f.Now)
	tr := t.Trigger

	switch tr.Type {
	case "schedule":
		if !containsDay(tr.Days, f.Now) || pausedToday(tr.PausedBy, f) {
			return nil
		}
		if until, ok := inWindow(f.Now, today, tr.From, tr.To); ok {
			base.Until = until
			return []List{base}
		}
	case "date":
		day, err := time.ParseInLocation("2006-01-02", tr.Date, f.Now.Location())
		if err != nil || !day.Equal(today) {
			return nil
		}
		if until, ok := inWindow(f.Now, today, tr.From, tr.To); ok {
			base.Until = until
			return []List{base}
		}
	case "event":
		before := DefaultShowBefore
		if d, err := time.ParseDuration(tr.ShowBefore); err == nil && d > 0 {
			before = d
		}
		var out []List
		for i := range f.Events {
			e := f.Events[i]
			// All-day events have no departure time to prepare for.
			if e.AllDay || !matches(e, tr.Keyword, tr.Calendar) {
				continue
			}
			if !f.Now.Before(e.Start.Add(-before)) && f.Now.Before(e.Start) {
				out = append(out, t.eventList(e))
			}
		}
		return out
	}
	return nil
}

func (c *Condition) holds(f Facts) bool {
	today := agenda.StartOfDay(f.Now)
	tomorrow := today.AddDate(0, 0, 1)
	switch c.Type {
	case "always":
		return true
	case "weekdays":
		return containsDay(c.Days, today)
	case "weekdays-tomorrow":
		return containsDay(c.Days, tomorrow)
	case "event-today":
		return anyEvent(f, today, c.Keyword, c.Calendar)
	case "event-tomorrow":
		return anyEvent(f, tomorrow, c.Keyword, c.Calendar)
	case "calendar-today":
		return anyEvent(f, today, "", c.Calendar)
	case "calendar-tomorrow":
		return anyEvent(f, tomorrow, "", c.Calendar)
	case "all":
		for _, child := range c.Of {
			if !child.holds(f) {
				return false
			}
		}
		return true
	case "any":
		for _, child := range c.Of {
			if child.holds(f) {
				return true
			}
		}
		return false
	case "not":
		return len(c.Of) == 1 && !c.Of[0].holds(f)
	case "weather":
		return c.weatherHolds(f.Today)
	}
	return false // unknown conditions hide the item; validate reports them
}

// weatherHolds is true when every parameter holds. Without a forecast the
// item is hidden: an umbrella reminder based on no data would be noise.
func (c *Condition) weatherHolds(d *weather.Day) bool {
	if d == nil {
		return false
	}
	for k, v := range c.Params {
		x, ok := number(v)
		if !ok {
			return false
		}
		switch k {
		case "temperature_below":
			if !(d.MinC < x) {
				return false
			}
		case "temperature_above":
			if !(d.MaxC > x) {
				return false
			}
		case "rain_probability_above":
			if d.RainProbability < 0 || !(float64(d.RainProbability) > x) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// inWindow reports whether now is in [from, to) on day, and returns the end.
func inWindow(now, day time.Time, from, to string) (time.Time, bool) {
	start, ok1 := clockOn(day, from)
	end, ok2 := clockOn(day, to)
	if !ok1 || !ok2 {
		return time.Time{}, false
	}
	return end, !now.Before(start) && now.Before(end)
}

func clockOn(day time.Time, hhmm string) (time.Time, bool) {
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location()), true
}

func containsDay(days []string, t time.Time) bool {
	// Weekdays starts with Monday; time.Weekday starts with Sunday.
	name := Weekdays[(int(t.Weekday())+6)%7]
	for _, d := range days {
		if d == name {
			return true
		}
	}
	return false
}

func pausedToday(calendars []string, f Facts) bool {
	today := agenda.StartOfDay(f.Now)
	for _, id := range calendars {
		if anyEvent(f, today, "", id) {
			return true
		}
	}
	return false
}

// anyEvent reports whether an event on day matches keyword and calendar.
// Empty keyword or calendar match anything.
func anyEvent(f Facts, day time.Time, keyword, calendar string) bool {
	end := day.AddDate(0, 0, 1)
	for _, e := range f.Events {
		if e.Overlaps(day, end) && matches(e, keyword, calendar) {
			return true
		}
	}
	return false
}

// matches compares keywords case-insensitively, so "#Piscina" in a calendar
// still triggers a template written with "#piscina".
func matches(e agenda.Event, keyword, calendar string) bool {
	if calendar != "" && e.CalendarID != calendar {
		return false
	}
	return keyword == "" || strings.Contains(strings.ToLower(e.Title), strings.ToLower(keyword))
}

// Preview returns the lists a day would show, each evaluated at the moment it
// appears (the start of its window, or show_before ahead of its event).
// f.Now is any time on that day; f.Events must cover that day and the next,
// f.Today the forecast for that day if known (weather items are hidden
// otherwise). Used by the web app to check templates before the day comes.
func Preview(templates []Template, f Facts) []List {
	day := agenda.StartOfDay(f.Now)
	var out []List
	for _, t := range templates {
		for _, at := range t.appearances(f.Events, day) {
			g := f
			g.Now = at
			out = append(out, Active([]Template{t}, g)...)
		}
	}
	sortByUntil(out)
	return out
}

// appearances returns the moments on day when the template's lists appear.
func (t Template) appearances(events []agenda.Event, day time.Time) []time.Time {
	tr := t.Trigger
	switch tr.Type {
	case "schedule", "date":
		if at, ok := clockOn(day, tr.From); ok {
			return []time.Time{at}
		}
	case "event":
		before := DefaultShowBefore
		if d, err := time.ParseDuration(tr.ShowBefore); err == nil && d > 0 {
			before = d
		}
		end := day.AddDate(0, 0, 1)
		var out []time.Time
		for _, e := range events {
			if e.AllDay || e.Start.Before(day) || !e.Start.Before(end) || !matches(e, tr.Keyword, tr.Calendar) {
				continue
			}
			at := e.Start.Add(-before)
			if at.Before(day) {
				at = day
			}
			out = append(out, at)
		}
		return out
	}
	return nil
}
