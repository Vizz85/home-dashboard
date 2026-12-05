package display

import (
	"fmt"
	"math"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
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

// AgendaView lists the events of the next days.
type AgendaView struct {
	Days     []AgendaDayView
	Warnings []string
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

func degrees(c float64) string {
	r := math.Round(c)
	if r == 0 {
		r = 0 // avoid "-0°"
	}
	return fmt.Sprintf("%.0f°", r)
}
