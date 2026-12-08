package webapp

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/i18n"
	"github.com/Vizz85/home-dashboard/internal/web/auth"
)

// previewDays is how many days, from today, the template preview offers.
const previewDays = 7

type templatesData struct {
	Version        string
	User           auth.User
	Days           []dayTab
	DayTitle       string
	Lists          []previewList
	WeatherUnknown bool
	Templates      []templateRow
}

type dayTab struct {
	Value    string // YYYY-MM-DD
	Label    string
	Selected bool
}

type previewList struct {
	Name  string
	Icon  string
	When  string
	Items []itemView
}

type templateRow struct {
	Name    string
	Icon    string
	File    string
	Trigger string
}

// templates shows the list templates and what they produce on a chosen day.
func (h *Handler) templates(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	tr := h.Translator
	today := agenda.StartOfDay(h.Clock.Now().In(h.Location))
	day := today
	if v := r.URL.Query().Get("day"); v != "" {
		if d, err := time.ParseInLocation("2006-01-02", v, h.Location); err == nil {
			day = d
		}
	}

	d := templatesData{Version: h.Version, User: u, DayTitle: i18n.Capitalize(tr.LongDate(day))}
	for i := 0; i < previewDays; i++ {
		dd := today.AddDate(0, 0, i)
		label := i18n.Capitalize(tr.WeekdayShort(dd)) + " " + fmt.Sprint(dd.Day())
		switch i {
		case 0:
			label = tr.T("today")
		case 1:
			label = tr.T("tomorrow")
		}
		d.Days = append(d.Days, dayTab{Value: dd.Format("2006-01-02"), Label: label, Selected: dd.Equal(day)})
	}

	templates := h.Lists.Templates()
	byID := map[string]lists.Template{}
	for _, t := range templates {
		byID[t.ID] = t
		d.Templates = append(d.Templates, templateRow{
			Name: t.Name, Icon: lists.Icon(t.Icon), File: "lists/" + t.ID + ".toml", Trigger: h.describeTrigger(t),
		})
		if day.Sub(today) >= 4*24*time.Hour && hasWeather(t) {
			d.WeatherUnknown = true // the forecast covers four days
		}
	}
	for _, l := range h.Lists.Preview(day) {
		pl := previewList{Name: l.Name, Icon: lists.Icon(l.Icon), When: h.previewWhen(l, byID[l.TemplateID])}
		for _, it := range l.Items {
			pl.Items = append(pl.Items, itemView{Text: it.Text, Icon: lists.Icon(it.Icon)})
		}
		d.Lists = append(d.Lists, pl)
	}
	h.render(w, http.StatusOK, "templates", d)
}

func (h *Handler) previewWhen(l lists.List, t lists.Template) string {
	tr := h.Translator
	if l.TemplateID == "" { // a date list from the web app
		if u := l.Until.In(h.Location); !u.Equal(agenda.StartOfDay(u)) {
			return tr.T("until", i18n.Clock(u))
		}
		return tr.T("all_day")
	}
	if l.Event != nil {
		before := lists.DefaultShowBefore
		if v, err := time.ParseDuration(t.Trigger.ShowBefore); err == nil && v > 0 {
			before = v
		}
		start := l.Event.Start.In(h.Location)
		return tr.T("when_event", l.Event.Title, i18n.Clock(start), i18n.Clock(start.Add(-before)))
	}
	return tr.T("when_window", t.Trigger.From, t.Trigger.To)
}

// describeTrigger says in Italian when a template applies.
func (h *Handler) describeTrigger(t lists.Template) string {
	tr := h.Translator
	g := t.Trigger
	switch g.Type {
	case "schedule":
		s := tr.T("trigger_schedule", h.describeDays(g.Days), g.From, g.To)
		if len(g.PausedBy) > 0 {
			s += " · " + tr.T("trigger_paused", h.calendarLabels(g.PausedBy))
		}
		return s
	case "date":
		date := g.Date
		if d, err := time.Parse("2006-01-02", g.Date); err == nil {
			date = d.Format("02.01.2006")
		}
		return tr.T("trigger_date", date, g.From, g.To)
	case "event":
		before := g.ShowBefore
		if before == "" {
			before = lists.DefaultShowBefore.String()
		}
		before = strings.TrimSuffix(strings.TrimSuffix(before, "0s"), "0m") // "2h0m0s" → "2h"
		switch {
		case g.Keyword != "" && g.Calendar != "":
			return tr.T("trigger_event_both", g.Keyword, h.calendarLabels([]string{g.Calendar}), before)
		case g.Calendar != "":
			return tr.T("trigger_event_calendar", h.calendarLabels([]string{g.Calendar}), before)
		default:
			return tr.T("trigger_event", g.Keyword, before)
		}
	}
	return g.Type
}

// describeDays turns ["mon",...,"fri"] into "lun–ven".
func (h *Handler) describeDays(days []string) string {
	idx := make([]int, 0, len(days))
	for _, d := range days {
		for i, w := range lists.Weekdays {
			if w == d {
				idx = append(idx, i)
			}
		}
	}
	if len(idx) == 7 {
		return h.Translator.T("every_day")
	}
	short := func(i int) string { return h.Translator.WeekdaysShort[(i+1)%7] } // config weeks start on Monday
	consecutive := len(idx) > 2
	for i := 1; i < len(idx); i++ {
		if idx[i] != idx[i-1]+1 {
			consecutive = false
		}
	}
	if consecutive {
		return short(idx[0]) + "–" + short(idx[len(idx)-1])
	}
	names := make([]string, len(idx))
	for i, n := range idx {
		names[i] = short(n)
	}
	return strings.Join(names, ", ")
}

func (h *Handler) calendarLabels(ids []string) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id
		if c, ok := h.Agenda.Calendar(id); ok && c.Label != "" {
			out[i] = c.Label
		}
	}
	return strings.Join(out, ", ")
}

func hasWeather(t lists.Template) bool {
	var walk func(c *lists.Condition) bool
	walk = func(c *lists.Condition) bool {
		if c == nil {
			return false
		}
		if c.Type == "weather" {
			return true
		}
		for _, ch := range c.Of {
			if walk(ch) {
				return true
			}
		}
		return false
	}
	for _, it := range t.Items {
		if walk(it.When) {
			return true
		}
	}
	return false
}
