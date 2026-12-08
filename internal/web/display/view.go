package display

import (
	"fmt"
	"math"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/domain/ticks"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
	"github.com/Vizz85/home-dashboard/internal/i18n"
)

// soonWindow is how far ahead an event gets a "tra 25 min" badge.
const soonWindow = 2 * time.Hour

// HeaderView is the clock and date block.
type HeaderView struct {
	Date string
	Time string
}

// WeatherView is the current weather and the next days.
type WeatherView struct {
	Available bool
	Temp      string
	Text      string
	Kind      weather.Kind
	Days      []WeatherDayView
	Note      string
}

// WeatherDayView is one day of the forecast row.
type WeatherDayView struct {
	Label string
	Kind  weather.Kind
	Text  string
	Min   string
	Max   string
	Rain  string
}

// AgendaView lists the events of the next days and the active lists.
// While lists are active they take the place of the days after today.
type AgendaView struct {
	Days     []AgendaDayView
	Lists    []ListView
	Warnings []string
	Mode     string // dashboard | photos, read by the page script
}

// PhotoBarView is the thin bar shown over the photos.
type PhotoBarView struct {
	Time    string
	Temp    string
	Kind    weather.Kind
	Next    string // "Domani 08:00 · Nuoto"
	HasNext bool
}

// ListView is an active checklist or routine.
type ListView struct {
	Name     string
	Icon     string // emoji
	Subtitle string
	Progress string // "2 di 5", only for lists that can be ticked
	Complete bool   // every item ticked
	Items    []ListItemView
}

// ListItemView is one line of a list.
type ListItemView struct {
	Text   string
	Icon   string // emoji, may be empty
	Ticked bool
}

// AgendaDayView is one day block.
type AgendaDayView struct {
	Title  string
	Date   string
	Events []EventView
	Empty  string
}

// EventView is one line of the agenda.
type EventView struct {
	Time     string
	Title    string
	Location string
	Calendar string
	Color    string
	State    string // past | now | soon | ""
	Badge    string
}

// views builds the screen content from the domain. It is a pure function of
// its inputs so it can be tested on any date.
type views struct {
	tr   *i18n.Translator
	loc  *time.Location
	now  time.Time
	days int
}

func (v views) header() HeaderView {
	return HeaderView{Date: i18n.Capitalize(v.tr.LongDate(v.now)), Time: i18n.Clock(v.now)}
}

func (v views) weather(f weather.Forecast, ok bool, st weather.Status) WeatherView {
	if !ok {
		return WeatherView{Note: v.tr.T("weather_unavailable")}
	}
	w := WeatherView{
		Available: true,
		Temp:      degrees(f.Current.TemperatureC),
		Text:      v.tr.WeatherText(f.Current.Code),
		Kind:      weather.KindOf(f.Current.Code),
	}
	today := agenda.StartOfDay(v.now)
	for _, d := range f.Days {
		if d.Date.Before(today) {
			continue
		}
		label := i18n.Capitalize(v.tr.WeekdayShort(d.Date))
		if d.Date.Equal(today) {
			label = v.tr.T("today")
		}
		dv := WeatherDayView{Label: label, Kind: weather.KindOf(d.Code), Text: v.tr.WeatherText(d.Code), Min: degrees(d.MinC), Max: degrees(d.MaxC)}
		if d.RainProbability >= 30 {
			dv.Rain = v.tr.T("rain", d.RainProbability)
		}
		w.Days = append(w.Days, dv)
		if len(w.Days) == 4 {
			break
		}
	}
	if st.LastError != "" && !st.LastSuccess.IsZero() {
		w.Note = v.tr.T("weather_stale", i18n.Clock(st.LastSuccess.In(v.loc)))
	}
	return w
}

func (v views) agenda(a AgendaReader) AgendaView {
	var out AgendaView
	today := agenda.StartOfDay(v.now)
	for i := 0; i < v.days; i++ {
		start := today.AddDate(0, 0, i)
		end := start.AddDate(0, 0, 1)
		day := AgendaDayView{Date: i18n.Capitalize(v.tr.LongDate(start))}
		switch i {
		case 0:
			day.Title = v.tr.T("today")
		case 1:
			day.Title = v.tr.T("tomorrow")
		default:
			day.Title, day.Date = day.Date, ""
		}
		for _, e := range a.Events(start, end) {
			day.Events = append(day.Events, v.event(e, a, start, end, i == 0))
		}
		if len(day.Events) == 0 {
			day.Empty = v.tr.T("no_events")
		}
		out.Days = append(out.Days, day)
	}
	for _, st := range a.Status() {
		if st.LastError == "" {
			continue
		}
		label := st.CalendarID
		if c, ok := a.Calendar(st.CalendarID); ok && c.Label != "" {
			label = c.Label
		}
		if st.LastSuccess.IsZero() {
			out.Warnings = append(out.Warnings, v.tr.T("calendar_never", label))
		} else {
			out.Warnings = append(out.Warnings, v.tr.T("calendar_stale", label, i18n.Clock(st.LastSuccess.In(v.loc))))
		}
	}
	return out
}

func (v views) event(e agenda.Event, a AgendaReader, dayStart, dayEnd time.Time, isToday bool) EventView {
	ev := EventView{Title: e.Title, Location: e.Location, Time: v.timeLabel(e, dayStart, dayEnd)}
	if c, ok := a.Calendar(e.CalendarID); ok {
		ev.Calendar, ev.Color = c.Label, c.Color
	}
	if ev.Color == "" {
		ev.Color = "gray"
	}
	if !isToday || e.AllDay {
		return ev
	}
	switch {
	case !e.End.After(v.now):
		ev.State = "past"
	case !e.Start.After(v.now):
		ev.State, ev.Badge = "now", v.tr.T("now")
	case e.Start.Sub(v.now) <= soonWindow:
		ev.State = "soon"
		mins := int(math.Ceil(e.Start.Sub(v.now).Minutes()))
		if mins < 60 {
			ev.Badge = v.tr.T("in_minutes", mins)
		} else {
			ev.Badge = v.tr.T("in_hours", mins/60)
		}
	}
	return ev
}

func (v views) timeLabel(e agenda.Event, dayStart, dayEnd time.Time) string {
	start, end := e.Start.In(v.loc), e.End.In(v.loc)
	switch {
	case e.AllDay || (!start.After(dayStart) && !end.Before(dayEnd)):
		return v.tr.T("all_day")
	case start.Before(dayStart):
		return v.tr.T("until", i18n.Clock(end))
	case end.After(dayEnd):
		return v.tr.T("from", i18n.Clock(start))
	case start.Equal(end):
		return i18n.Clock(start)
	case end.Equal(dayEnd):
		return fmt.Sprintf("%s–24:00", i18n.Clock(start))
	default:
		return fmt.Sprintf("%s–%s", i18n.Clock(start), i18n.Clock(end))
	}
}

// photoBar shows the time, the temperature and the next event of today or
// tomorrow.
func (v views) photoBar(a AgendaReader, f weather.Forecast, ok bool) PhotoBarView {
	b := PhotoBarView{Time: i18n.Clock(v.now)}
	if ok {
		b.Temp, b.Kind = degrees(f.Current.TemperatureC), weather.KindOf(f.Current.Code)
	}
	today := agenda.StartOfDay(v.now)
	for _, e := range a.Events(v.now, today.AddDate(0, 0, 2)) {
		if e.AllDay || !e.Start.After(v.now) {
			continue
		}
		start := e.Start.In(v.loc)
		day := v.tr.T("today")
		if !start.Before(today.AddDate(0, 0, 1)) {
			day = v.tr.T("tomorrow")
		}
		b.Next, b.HasNext = fmt.Sprintf("%s %s · %s", day, i18n.Clock(start), e.Title), true
		break
	}
	return b
}

func degrees(c float64) string {
	r := math.Round(c)
	if r == 0 {
		r = 0 // avoid "-0°"
	}
	return fmt.Sprintf("%.0f°", r)
}

// lists builds the active lists; ticked returns the ticks of a list key
// (nil when the list cannot be ticked).
func (v views) lists(active []lists.List, ticked func(key string) map[string]ticks.Tick) []ListView {
	var out []ListView
	for _, l := range active {
		var done map[string]ticks.Tick
		if ticked != nil {
			done = ticked(l.Key)
		}
		lv := ListView{Name: l.Name, Icon: lists.Icon(l.Icon)}
		if l.Event != nil {
			lv.Subtitle = v.tr.T("list_event", l.Event.Title, i18n.Clock(l.Event.Start.In(v.loc)))
		} else if u := l.Until.In(v.loc); u.Equal(agenda.StartOfDay(u)) {
			lv.Subtitle = v.tr.T("all_day") // a list of a day, until midnight
		} else {
			lv.Subtitle = v.tr.T("until", i18n.Clock(u))
		}
		n := 0
		for _, it := range l.Items {
			_, ok := done[it.Text]
			if ok {
				n++
			}
			lv.Items = append(lv.Items, ListItemView{Text: it.Text, Icon: lists.Icon(it.Icon), Ticked: ok})
		}
		if l.Key != "" {
			lv.Progress = v.tr.T("list_progress", n, len(l.Items))
			lv.Complete = n == len(l.Items)
		}
		out = append(out, lv)
	}
	return out
}
