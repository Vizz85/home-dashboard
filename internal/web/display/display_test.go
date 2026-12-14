package display

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/domain/photos"
	"github.com/Vizz85/home-dashboard/internal/domain/ticks"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
	"github.com/Vizz85/home-dashboard/internal/i18n"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, berlin)
}

type fakeAgenda struct {
	events []agenda.Event
	status []agenda.SourceStatus
}

func (f fakeAgenda) Events(from, to time.Time) []agenda.Event {
	var out []agenda.Event
	for _, e := range f.events {
		if e.Overlaps(from, to) {
			out = append(out, e)
		}
	}
	return out
}

func (f fakeAgenda) Calendar(id string) (agenda.Calendar, bool) {
	cals := map[string]agenda.Calendar{
		"child": {ID: "child", Label: "Figlia", Color: "orange"},
		"mom":   {ID: "mom", Label: "Mamma", Color: "green"},
	}
	c, ok := cals[id]
	return c, ok
}

func (f fakeAgenda) Status() []agenda.SourceStatus { return f.status }

type fakeWeather struct {
	f  weather.Forecast
	ok bool
}

func (w fakeWeather) Latest() (weather.Forecast, bool) { return w.f, w.ok }
func (w fakeWeather) Status() weather.Status           { return weather.Status{} }

// Saturday 5 December 2026, 15:35.
var now = at(5, 15, 35)

var sample = fakeAgenda{events: []agenda.Event{
	{CalendarID: "mom", Title: "Mercato", Start: at(5, 9, 0), End: at(5, 10, 0)},
	{CalendarID: "child", Title: "Compleanno di Luca", Start: at(5, 15, 0), End: at(5, 17, 0)},
	{CalendarID: "child", Title: "Calcio #sport", Start: at(5, 16, 0), End: at(5, 17, 30)},
	{CalendarID: "mom", Title: "Vacanze", Start: at(4, 0, 0), End: at(8, 0, 0), AllDay: true},
	{CalendarID: "mom", Title: "Cena fuori", Start: at(5, 20, 0), End: at(6, 1, 0)},
}}

func TestAgendaView(t *testing.T) {
	v := views{tr: i18n.Italian(), loc: berlin, now: now, days: 2}
	a := v.agenda(sample)
	if len(a.Days) != 2 || a.Days[0].Title != "Oggi" || a.Days[1].Title != "Domani" {
		t.Fatalf("days = %+v", a.Days)
	}
	today := map[string]EventView{}
	for _, e := range a.Days[0].Events {
		today[e.Title] = e
	}
	check := func(title, wantTime, wantState, wantBadge string) {
		t.Helper()
		e, ok := today[title]
		if !ok {
			t.Fatalf("%s missing today", title)
		}
		if e.Time != wantTime || e.State != wantState || e.Badge != wantBadge {
			t.Errorf("%s = time %q state %q badge %q; want %q %q %q", title, e.Time, e.State, e.Badge, wantTime, wantState, wantBadge)
		}
	}
	check("Mercato", "09:00–10:00", "past", "")
	check("Compleanno di Luca", "15:00–17:00", "now", "In corso")
	check("Calcio #sport", "16:00–17:30", "soon", "tra 25 min")
	check("Vacanze", "Tutto il giorno", "", "")
	check("Cena fuori", "dalle 20:00", "", "")
	if got := v.timeLabel(agenda.Event{Start: at(5, 20, 0), End: at(6, 0, 0)}, at(5, 0, 0), at(6, 0, 0)); got != "20:00–24:00" {
		t.Errorf("midnight end = %q", got)
	}

	if today["Calcio #sport"].Color != "orange" || today["Calcio #sport"].Calendar != "Figlia" {
		t.Errorf("calendar label/color not applied: %+v", today["Calcio #sport"])
	}
	var tomorrow []string
	for _, e := range a.Days[1].Events {
		tomorrow = append(tomorrow, e.Title+" "+e.Time)
	}
	if strings.Join(tomorrow, ", ") != "Vacanze Tutto il giorno, Cena fuori fino alle 01:00" {
		t.Errorf("tomorrow = %v", tomorrow)
	}
}

func TestAgendaWarnings(t *testing.T) {
	v := views{tr: i18n.Italian(), loc: berlin, now: now, days: 1}
	a := v.agenda(fakeAgenda{status: []agenda.SourceStatus{
		{CalendarID: "mom", LastError: "timeout", LastSuccess: at(5, 14, 50)},
		{CalendarID: "child", LastError: "HTTP 404"},
	}})
	got := strings.Join(a.Warnings, " | ")
	if got != "Mamma: non aggiornato dalle 14:50 | Figlia: non ancora caricato" {
		t.Errorf("warnings = %q", got)
	}
	if a.Days[0].Empty != "Nessun impegno" {
		t.Errorf("empty day text = %q", a.Days[0].Empty)
	}
}

func TestWeatherView(t *testing.T) {
	v := views{tr: i18n.Italian(), loc: berlin, now: now, days: 2}
	f := weather.Forecast{
		Current: weather.Current{TemperatureC: -0.3, Code: 71},
		Days: []weather.Day{
			{Date: at(4, 0, 0), Code: 3},
			{Date: at(5, 0, 0), Code: 71, MinC: -3.4, MaxC: 1.6, RainProbability: 70},
			{Date: at(6, 0, 0), Code: 0, MinC: -5, MaxC: 2, RainProbability: 10},
		},
	}
	w := v.weather(f, true, weather.Status{})
	if w.Temp != "0°" || w.Text != "Neve debole" || w.Kind != weather.Snow {
		t.Errorf("current = %+v", w)
	}
	if len(w.Days) != 2 || w.Days[0].Label != "Oggi" || w.Days[1].Label != "Dom" {
		t.Fatalf("days = %+v", w.Days)
	}
	if w.Days[0].Rain != "pioggia 70%" || w.Days[1].Rain != "" || w.Days[0].Min != "-3°" {
		t.Errorf("days = %+v", w.Days)
	}

	if none := v.weather(weather.Forecast{}, false, weather.Status{}); none.Available || none.Note != "Meteo non disponibile" {
		t.Errorf("unavailable weather = %+v", none)
	}
}

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	h := &Handler{
		Agenda:     sample,
		Weather:    fakeWeather{f: weather.Forecast{Current: weather.Current{TemperatureC: 4, Code: 2}}, ok: true},
		Clock:      clock.Fixed(now),
		Translator: i18n.Italian(),
		Location:   berlin,
		AgendaDays: 2,
		Version:    "test",
	}
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestPageAndFragments(t *testing.T) {
	srv := newServer(t)

	code, body := get(t, srv.URL+"/display")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	for _, want := range []string{"Sabato 5 dicembre", "15:35", "Calcio #sport", "Poco nuvoloso", `data-version="test"`, `data-timezone="Europe/Berlin"`, "/static/display.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}

	if code, body := get(t, srv.URL+"/display/fragments/agenda"); code != http.StatusOK || !strings.Contains(body, "Mercato") || strings.Contains(body, "<html") {
		t.Errorf("agenda fragment: %d %q", code, body)
	}
	if code, _ := get(t, srv.URL+"/display/fragments/nope"); code != http.StatusNotFound {
		t.Errorf("unknown fragment status = %d", code)
	}
	if code, body := get(t, srv.URL+"/static/display.css"); code != http.StatusOK || !strings.Contains(body, ".clock") {
		t.Errorf("static css: %d", code)
	}
}

func TestTitlesAreEscaped(t *testing.T) {
	h := &Handler{
		Agenda:     fakeAgenda{events: []agenda.Event{{CalendarID: "mom", Title: "<script>alert(1)</script>", Start: at(5, 18, 0), End: at(5, 19, 0)}}},
		Weather:    fakeWeather{},
		Clock:      clock.Fixed(now),
		Translator: i18n.Italian(),
		Location:   berlin,
		AgendaDays: 1,
	}
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	_, body := get(t, srv.URL+"/display/fragments/agenda")
	if strings.Contains(body, "<script>alert") {
		t.Fatal("event title was not escaped")
	}
}

type fakeLists []lists.List

func (f fakeLists) Active() []lists.List { return f }

func TestListsReplaceTomorrow(t *testing.T) {
	swim := agenda.Event{CalendarID: "child", Title: "Nuoto #piscina", Start: at(5, 16, 30), End: at(5, 17, 30)}
	h := &Handler{
		Agenda:  sample,
		Weather: fakeWeather{},
		Lists: fakeLists{
			{Name: "Piscina", Icon: "wave", Event: &swim, Until: swim.Start, Items: []lists.ListItem{{Text: "Costume"}, {Text: "Cuffia", Icon: "hat"}}},
			{Name: "Prima di uscire", Until: at(5, 16, 0), Items: []lists.ListItem{{Text: "Chiavi"}}},
		},
		Clock: clock.Fixed(now), Translator: i18n.Italian(), Location: berlin, AgendaDays: 2,
	}
	a := h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display").Agenda
	if len(a.Days) != 1 || a.Days[0].Title != "Oggi" {
		t.Fatalf("days = %+v", a.Days)
	}
	if len(a.Lists) != 2 {
		t.Fatalf("lists = %+v", a.Lists)
	}
	l := a.Lists[0]
	if l.Icon != "🏊" || l.Subtitle != "Nuoto #piscina alle 16:30" || l.Items[1].Icon != "🧢" || l.Items[0].Icon != "" {
		t.Errorf("swim list = %+v", l)
	}
	if a.Lists[1].Subtitle != "fino alle 16:00" {
		t.Errorf("until subtitle = %q", a.Lists[1].Subtitle)
	}

	h.Lists = fakeLists{}
	if a := h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display").Agenda; len(a.Days) != 2 || a.Lists != nil {
		t.Errorf("without lists: %d days, %d lists", len(a.Days), len(a.Lists))
	}
}

func TestScreenProfiles(t *testing.T) {
	h := &Handler{
		Agenda: sample, Weather: fakeWeather{}, Clock: clock.Fixed(now),
		Translator: i18n.Italian(), Location: berlin, AgendaDays: 2, Version: "test",
		Screens: map[string]Screen{"ingresso": {AgendaDays: 1, TextSize: 1.2}, "salotto": {}},
	}
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	_, body := get(t, srv.URL+"/display/ingresso")
	for _, want := range []string{`data-base="/display/ingresso"`, `--text-size: 1.2`} {
		if !strings.Contains(body, want) {
			t.Errorf("ingresso page misses %s", want)
		}
	}
	if strings.Contains(body, "Domani") {
		t.Error("ingresso shows tomorrow despite agenda_days = 1")
	}
	if _, body := get(t, srv.URL+"/display/ingresso/fragments/agenda"); strings.Contains(body, "Domani") || !strings.Contains(body, "Oggi") {
		t.Error("ingresso fragment does not use the profile")
	}

	// A profile without values and the plain URL use the defaults.
	for _, path := range []string{"/display/salotto", "/display"} {
		code, body := get(t, srv.URL+path)
		if code != http.StatusOK || !strings.Contains(body, "Domani") || !strings.Contains(body, `--text-size: 1"`) {
			t.Errorf("%s: %d, defaults not applied", path, code)
		}
	}
	for _, path := range []string{"/display/cucina", "/display/cucina/fragments/agenda"} {
		if code, _ := get(t, srv.URL+path); code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, code)
		}
	}
}

type fakeTicks map[string]map[string]ticks.Tick

func (f fakeTicks) Ticked(key string) map[string]ticks.Tick { return f[key] }

func TestTicksOnTheDisplay(t *testing.T) {
	swim := agenda.Event{ID: "e1", CalendarID: "child", Title: "Nuoto #piscina", Start: at(5, 16, 30), End: at(5, 17, 30)}
	h := &Handler{
		Agenda:  sample,
		Weather: fakeWeather{},
		Lists: fakeLists{
			{Key: "swimming@e1", Name: "Piscina", Event: &swim, Until: swim.Start, Items: []lists.ListItem{{Text: "Costume"}, {Text: "Cuffia"}}},
			{Name: "Prima di uscire", Until: at(5, 16, 0), Items: []lists.ListItem{{Text: "Chiavi"}}},
		},
		Ticks: fakeTicks{"swimming@e1": {"Cuffia": {By: "mom"}}},
		Clock: clock.Fixed(now), Translator: i18n.Italian(), Location: berlin, AgendaDays: 2,
	}
	a := h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display").Agenda
	swimList, routine := a.Lists[0], a.Lists[1]
	if swimList.Progress != "1 di 2" || swimList.Complete || swimList.Items[0].Ticked || !swimList.Items[1].Ticked {
		t.Errorf("swim list = %+v", swimList)
	}
	if routine.Progress != "" || routine.Items[0].Ticked {
		t.Errorf("routines cannot be ticked: %+v", routine)
	}

	h.Ticks = fakeTicks{"swimming@e1": {"Cuffia": {}, "Costume": {}}}
	if l := h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display").Agenda.Lists[0]; !l.Complete || l.Progress != "2 di 2" {
		t.Errorf("complete list = %+v", l)
	}

	rec := httptest.NewRecorder()
	h.Register(http.NewServeMux())
	h.render(rec, "agenda", h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display").Agenda)
	if b := rec.Body.String(); !strings.Contains(b, `class="list complete"`) || !strings.Contains(b, `class="ticked"`) {
		t.Errorf("html:\n%s", b)
	}
}

func TestClientErrorsAreLoggedAndLimited(t *testing.T) {
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(old)

	h := &Handler{Agenda: sample, Weather: fakeWeather{}, Clock: clock.Fixed(now), Translator: i18n.Italian(), Location: berlin, AgendaDays: 2}
	mux := http.NewServeMux()
	h.Register(mux)
	post := func(body, site string) int {
		req := httptest.NewRequest("POST", "/display/errors", strings.NewReader(body))
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := post(`{"page":"/display/hallway","message":"TypeError: x is null","source":"display.js","line":42}`, "same-origin"); code != http.StatusNoContent {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(logged.String(), `message="TypeError: x is null"`) || !strings.Contains(logged.String(), "line=42") {
		t.Errorf("log = %s", logged.String())
	}
	if code := post(`{}`, "cross-site"); code != http.StatusForbidden {
		t.Errorf("cross-site = %d", code)
	}
	if code := post(`not json`, ""); code != http.StatusBadRequest {
		t.Errorf("bad json = %d", code)
	}
	for i := 0; i < 20; i++ {
		post(`{"message":"loop"}`, "")
	}
	if n := strings.Count(logged.String(), "display page error"); n != maxClientErrors {
		t.Errorf("logged %d errors, want %d", n, maxClientErrors)
	}
}

type fakePhotos struct{ dir string }

func (f fakePhotos) Slideshow() []photos.Photo {
	return []photos.Photo{{ID: "0123456789abcdef", Width: 2560, Height: 1600}}
}

func (f fakePhotos) Path(id string, _ photos.Kind) (string, error) {
	if id != "0123456789abcdef" {
		return "", photos.ErrNotFound
	}
	return f.dir + "/p.jpg", nil
}

func TestPhotoMode(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/p.jpg", []byte("JPEG"), 0o600); err != nil {
		t.Fatal(err)
	}
	quiet := fakeAgenda{events: []agenda.Event{
		{CalendarID: "mom", Title: "Cena fuori", Start: at(5, 20, 0), End: at(5, 23, 0)},
		{CalendarID: "mom", Title: "Vacanze", Start: at(4, 0, 0), End: at(8, 0, 0), AllDay: true},
	}}
	h := &Handler{
		Agenda: quiet, Weather: fakeWeather{}, Photos: fakePhotos{dir}, UpcomingWindow: 3 * time.Hour,
		Clock: clock.Fixed(now), Translator: i18n.Italian(), Location: berlin, AgendaDays: 2,
	}
	d := h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display")
	if d.Agenda.Mode != "photos" {
		t.Errorf("15:35 with dinner at 20:00: mode = %s", d.Agenda.Mode)
	}
	if d.PhotoBar.Next != "Oggi 20:00 · Cena fuori" {
		t.Errorf("next = %q", d.PhotoBar.Next)
	}
	// An event within three hours brings the agenda back.
	h.Clock = clock.Fixed(at(5, 17, 30))
	if m := h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display").Agenda.Mode; m != "dashboard" {
		t.Errorf("17:30 = %s", m)
	}
	// So does a list, and so does having no photos.
	h.Clock = clock.Fixed(now)
	h.Lists = fakeLists{{Name: "x", Until: at(5, 16, 0), Items: []lists.ListItem{{Text: "y"}}}}
	if m := h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display").Agenda.Mode; m != "dashboard" {
		t.Errorf("with a list = %s", m)
	}
	h.Lists, h.Photos = nil, nil
	if m := h.data(Screen{AgendaDays: 2, TextSize: 1}, "/display").Agenda.Mode; m != "dashboard" {
		t.Errorf("without photos = %s", m)
	}

	h.Photos = fakePhotos{dir}
	mux := http.NewServeMux()
	h.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/display/photos.json", nil))
	if !strings.Contains(rec.Body.String(), `"/display/photos/0123456789abcdef.jpg"`) {
		t.Errorf("photos.json = %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/display/photos/0123456789abcdef.jpg", nil))
	if rec.Code != 200 || rec.Body.String() != "JPEG" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("photo = %d %q", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"/display/photos/nope.jpg", "/display/photos/0123456789abcdef.png"} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", bad, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d", bad, rec.Code)
		}
	}
}

func TestManifest(t *testing.T) {
	h := &Handler{Agenda: sample, Weather: fakeWeather{}, Clock: clock.Fixed(now), Translator: i18n.Italian(), Location: berlin,
		AgendaDays: 2, Screens: map[string]Screen{"hallway": {AgendaDays: 1, TextSize: 1}}}
	mux := http.NewServeMux()
	h.Register(mux)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	rec := get("/display/manifest.webmanifest?screen=hallway")
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m["start_url"] != "/display/hallway" || m["display"] != "fullscreen" {
		t.Errorf("manifest = %s", rec.Body.String())
	}
	if rec := get("/display/manifest.webmanifest"); !strings.Contains(rec.Body.String(), `"start_url":"/display"`) {
		t.Errorf("default manifest = %s", rec.Body.String())
	}
	if rec := get("/display/manifest.webmanifest?screen=kitchen"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown screen = %d", rec.Code)
	}
	if b := get("/display/hallway").Body.String(); !strings.Contains(b, `href="/display/manifest.webmanifest?screen=hallway"`) {
		t.Error("page does not link its manifest")
	}
}
