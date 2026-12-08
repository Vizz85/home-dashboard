package lists

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

// at returns a time in December 2026: the 7th is a Monday.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, berlin)
}

func allDay(cal, title string, day int) agenda.Event {
	return agenda.Event{CalendarID: cal, Title: title, Start: at(day, 0, 0), End: at(day+1, 0, 0), AllDay: true}
}

func timed(cal, title string, day, hour, minute int) agenda.Event {
	start := at(day, hour, minute)
	return agenda.Event{CalendarID: cal, Title: title, Start: start, End: start.Add(time.Hour)}
}

func examples(t *testing.T) []Template {
	t.Helper()
	ts, failed := LoadDir("../../../examples/config/lists")
	if len(failed) > 0 {
		t.Fatalf("examples do not load: %v", failed)
	}
	return ts
}

// active runs the engine and returns "template: item, item" per list.
func active(ts []Template, f Facts) []string {
	var out []string
	for _, l := range Active(ts, f) {
		var items []string
		for _, it := range l.Items {
			items = append(items, it.Text)
		}
		out = append(out, l.TemplateID+": "+strings.Join(items, ", "))
	}
	return out
}

func find(lists []string, id string) string {
	for _, l := range lists {
		if strings.HasPrefix(l, id+":") {
			return l
		}
	}
	return ""
}

func TestBeforeSchoolDependsOnTheDay(t *testing.T) {
	ts := examples(t)
	wet := &weather.Day{MinC: 3, MaxC: 8, RainProbability: 80}

	// Monday 07:10, nothing special.
	got := find(active(ts, Facts{Now: at(7, 7, 10)}), "before-school")
	if got != "before-school: Lavati la faccia e i denti, Vestiti, Fai colazione, Prendi lo zaino e la merenda" {
		t.Errorf("monday = %q", got)
	}

	// Wednesday with sport and rain: flute, sports bag and rain jacket.
	got = find(active(ts, Facts{
		Now:    at(9, 7, 10),
		Events: []agenda.Event{timed("child", "Ginnastica #Sport", 9, 10, 0)},
		Today:  wet,
	}), "before-school")
	for _, want := range []string{"Prendi la borsa di sport", "Prendi il flauto", "Metti la giacca impermeabile"} {
		if !strings.Contains(got, want) {
			t.Errorf("wednesday misses %q: %s", want, got)
		}
	}

	// Outside the window, on Saturday and in the holidays: no routine.
	for name, f := range map[string]Facts{
		"too early": {Now: at(7, 6, 59)},
		"too late":  {Now: at(7, 7, 45)},
		"saturday":  {Now: at(12, 7, 10)},
		"holidays":  {Now: at(7, 7, 10), Events: []agenda.Event{allDay("holidays", "Weihnachtsferien", 7)}},
	} {
		if got := find(active(ts, f), "before-school"); got != "" {
			t.Errorf("%s: unexpected %s", name, got)
		}
	}
}

func TestBedtimeLooksAtTomorrow(t *testing.T) {
	ts := examples(t)

	// Sunday evening before a school day with sport.
	got := find(active(ts, Facts{
		Now:    at(6, 19, 45),
		Events: []agenda.Event{timed("child", "Calcio #sport", 7, 16, 0)},
	}), "bedtime")
	for _, want := range []string{"Prepara lo zaino per domani", "Prepara la borsa di sport"} {
		if !strings.Contains(got, want) {
			t.Errorf("sunday misses %q: %s", want, got)
		}
	}

	// Friday evening: no school tomorrow.
	got = find(active(ts, Facts{Now: at(11, 19, 45)}), "bedtime")
	if got == "" || strings.Contains(got, "zaino") {
		t.Errorf("friday = %q", got)
	}

	// Sunday evening, but Monday is a holiday.
	got = find(active(ts, Facts{Now: at(6, 19, 45), Events: []agenda.Event{allDay("holidays", "Ferien", 7)}}), "bedtime")
	if strings.Contains(got, "zaino") {
		t.Errorf("holiday tomorrow = %q", got)
	}
}

func TestEventChecklistAppearsBeforeEachEvent(t *testing.T) {
	ts := examples(t)
	swim := timed("child", "Nuoto #piscina", 8, 16, 30)
	cold := &weather.Day{MinC: -2, MaxC: 3, RainProbability: 10}

	if got := find(active(ts, Facts{Now: at(8, 13, 29), Events: []agenda.Event{swim}}), "swimming"); got != "" {
		t.Errorf("before show_before: %s", got)
	}
	lists := Active(ts, Facts{Now: at(8, 13, 30), Events: []agenda.Event{swim}, Today: cold})
	var l *List
	for i := range lists {
		if lists[i].TemplateID == "swimming" {
			l = &lists[i]
		}
	}
	if l == nil || l.Event == nil || l.Event.Title != "Nuoto #piscina" || !l.Until.Equal(swim.Start) {
		t.Fatalf("swimming list = %+v", l)
	}
	if last := l.Items[len(l.Items)-1].Text; last != "Berretto caldo per l'uscita" {
		t.Errorf("cold weather item missing, last = %q", last)
	}
	if got := find(active(ts, Facts{Now: at(8, 16, 30), Events: []agenda.Event{swim}}), "swimming"); got != "" {
		t.Errorf("after start: %s", got)
	}

	// All-day events and other calendars do not trigger.
	if got := find(active(ts, Facts{Now: at(8, 12, 0), Events: []agenda.Event{allDay("child", "#piscina", 8)}}), "swimming"); got != "" {
		t.Errorf("all-day event triggered: %s", got)
	}
}

func TestWasteReminderTheEveningBefore(t *testing.T) {
	ts := examples(t)
	f := Facts{Now: at(7, 20, 0), Events: []agenda.Event{
		allDay("waste", "Papiertonne", 8),
		allDay("mom", "Restmüll-Kalender drucken", 8), // right word, wrong calendar
	}}
	got := find(active(ts, f), "bedtime")
	if !strings.Contains(got, "Porta fuori il bidone della carta") || strings.Contains(got, "residuo") {
		t.Errorf("bedtime = %q", got)
	}
}

func TestDateTriggerAndOrdering(t *testing.T) {
	ts := examples(t)
	got := active(ts, Facts{Now: at(23, 7, 35)}) // Wednesday, departure day
	if len(got) != 3 {
		t.Fatalf("lists = %v", got)
	}
	// before-school ends 07:45, leaving-home 08:15, christmas-trip 10:00.
	for i, id := range []string{"before-school", "leaving-home", "christmas-trip"} {
		if !strings.HasPrefix(got[i], id+":") {
			t.Errorf("position %d = %s, want %s", i, got[i], id)
		}
	}
}

func TestWeatherWithoutForecastHidesItem(t *testing.T) {
	c := &Condition{Type: "weather", Params: map[string]any{"rain_probability_above": int64(50)}}
	if c.holds(Facts{Now: at(7, 7, 0)}) {
		t.Error("no forecast must hide the item")
	}
	if c.holds(Facts{Now: at(7, 7, 0), Today: &weather.Day{RainProbability: -1}}) {
		t.Error("unknown probability must hide the item")
	}
	if !c.holds(Facts{Now: at(7, 7, 0), Today: &weather.Day{RainProbability: 51}}) {
		t.Error("51% must show the item")
	}
}

func TestEventListsAheadOfTime(t *testing.T) {
	ts := examples(t)
	swim := timed("child", "Nuoto #piscina", 8, 16, 30)
	swim.ID = "nuoto-1"
	late := timed("child", "Nuoto #piscina", 8, 19, 0)
	late.ID = "nuoto-2"
	tomorrow := timed("child", "Nuoto #piscina", 9, 8, 0)
	tomorrow.ID = "nuoto-3"
	f := Facts{Now: at(8, 9, 0), Events: []agenda.Event{swim, late, tomorrow}}

	// At 09:00 neither is on the display yet (show_before is 3h)...
	if got := find(active(ts, f), "swimming"); got != "" {
		t.Fatalf("display shows %q", got)
	}
	// ...but the web app already offers both of today, in order, with keys.
	got := EventLists(ts, f, at(9, 0, 0))
	if len(got) != 2 || got[0].Key != "swimming@nuoto-1" || got[1].Key != "swimming@nuoto-2" {
		t.Fatalf("event lists = %+v", got)
	}
	if len(got[0].Items) == 0 || got[0].Event.ID != "nuoto-1" {
		t.Errorf("first list = %+v", got[0])
	}

	// Started events are gone.
	if got := EventLists(ts, Facts{Now: at(8, 16, 30), Events: f.Events}, at(9, 0, 0)); len(got) != 1 || got[0].Key != "swimming@nuoto-2" {
		t.Errorf("after the first start: %+v", got)
	}

	// The display uses the same key, so ticks show up there.
	on := Active(ts, Facts{Now: at(8, 14, 0), Events: f.Events})
	for _, l := range on {
		if l.TemplateID == "swimming" && l.Key != "swimming@nuoto-1" {
			t.Errorf("display key = %q", l.Key)
		}
	}
}

func TestPreview(t *testing.T) {
	ts := examples(t)
	swim := timed("child", "Nuoto #piscina", 9, 16, 30)
	swim.ID = "s1"
	// Wednesday 9 December: school routine, swimming, bedtime.
	got := Preview(ts, Facts{Now: at(9, 12, 0), Events: []agenda.Event{swim}})
	var ids []string
	for _, l := range got {
		ids = append(ids, l.TemplateID)
	}
	joined := strings.Join(ids, ",")
	for _, want := range []string{"before-school", "swimming", "bedtime"} {
		if !strings.Contains(joined, want) {
			t.Errorf("preview of wednesday misses %s: %s", want, joined)
		}
	}
	if strings.Contains(joined, "christmas-trip") {
		t.Errorf("date list on the wrong day: %s", joined)
	}
	// The date list shows on its day.
	if got := Preview(ts, Facts{Now: at(23, 12, 0)}); !strings.Contains(fmt.Sprint(got), "christmas-trip") {
		t.Errorf("23 December: %+v", got)
	}
	// School holidays pause the routine.
	got = Preview(ts, Facts{Now: at(9, 12, 0), Events: []agenda.Event{allDay("holidays", "Weihnachtsferien", 9)}})
	for _, l := range got {
		if l.TemplateID == "before-school" {
			t.Error("routine shown during holidays")
		}
	}
}
