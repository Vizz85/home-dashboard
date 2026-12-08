package webapp

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/datelists"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/domain/photos"
	"github.com/Vizz85/home-dashboard/internal/domain/screenpower"
	"github.com/Vizz85/home-dashboard/internal/domain/ticks"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
	"github.com/Vizz85/home-dashboard/internal/i18n"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
	"github.com/Vizz85/home-dashboard/internal/platform/logbuf"
	"github.com/Vizz85/home-dashboard/internal/platform/sysinfo"
	"github.com/Vizz85/home-dashboard/internal/web/auth"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")
var now = time.Date(2026, 12, 8, 13, 5, 0, 0, berlin)

type memStore struct{ data []byte }

func (m *memStore) Load(v any) error {
	if m.data == nil {
		return nil
	}
	return json.Unmarshal(m.data, v)
}

func (m *memStore) Save(v any) error {
	b, err := json.Marshal(v)
	m.data = b
	return err
}

type fakeLists struct{}

func (fakeLists) Upcoming() []lists.List {
	ev := agenda.Event{ID: "e1", Title: "Nuoto #piscina", Start: time.Date(2026, 12, 8, 16, 30, 0, 0, berlin)}
	return []lists.List{{
		Key: "swimming@e1", TemplateID: "swimming", Name: "Piscina", Icon: "wave", Event: &ev, Until: ev.Start,
		Items: []lists.ListItem{{Text: "Costume"}, {Text: "Cuffia & occhialini"}},
	}}
}

func (fakeLists) Templates() []lists.Template {
	ts, failed := lists.LoadDir("../../../examples/config/lists")
	if len(failed) > 0 {
		panic(failed)
	}
	return ts
}

func (f fakeLists) Preview(day time.Time) []lists.List {
	ts := f.Templates()
	swim := agenda.Event{ID: "p1", CalendarID: "child", Title: "Nuoto #piscina", Start: day.Add(16*time.Hour + 30*time.Minute)}
	return lists.Preview(ts, lists.Facts{Now: day.Add(12 * time.Hour), Events: []agenda.Event{swim}})
}

type fakeAgenda struct{}

func (fakeAgenda) Calendar(id string) (agenda.Calendar, bool) {
	return agenda.Calendar{ID: id, Label: "Mamma"}, id == "mom"
}

func (fakeAgenda) Status() []agenda.SourceStatus {
	return []agenda.SourceStatus{
		{CalendarID: "mom", LastSuccess: now.Add(-5 * time.Minute), Events: 12},
		{CalendarID: "waste", LastError: "404 Not Found"},
	}
}

type fakeWeather struct{}

func (fakeWeather) Status() weather.Status {
	return weather.Status{LastSuccess: now.Add(-20 * time.Minute)}
}

func setup(t *testing.T) (http.Handler, *ticks.Service, *logbuf.Buffer) {
	t.Helper()
	clk := clock.Fixed(now)
	tk, err := ticks.NewService(&memStore{}, clk, berlin, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := auth.New([]auth.User{{ID: "dad", Name: "Papà", PIN: "2468"}, {ID: "mom", Name: "Mamma", PIN: "1357"}}, &memStore{}, clk)
	if err != nil {
		t.Fatal(err)
	}
	logs := logbuf.New(10)
	temp := 52.0
	bits := uint64(0x50000)
	dates, err := datelists.NewService(&memStore{}, clk, berlin, nil)
	if err != nil {
		t.Fatal(err)
	}
	ph, err := photos.NewService(t.TempDir(), stubProc{}, &memStore{}, clk, berlin, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{
		Auth: a, Lists: fakeLists{}, Ticks: tk, Dates: dates, Photos: ph, Agenda: fakeAgenda{}, Weather: fakeWeather{}, Logs: logs,
		System: func() sysinfo.Info {
			return sysinfo.Info{TemperatureC: &temp, Throttled: &bits, MemTotalMB: 905, MemAvailMB: 610}
		},
		Backup: func() (BackupStatus, bool) {
			return BackupStatus{LastAttempt: "2026-12-08T02:31:00Z", LastSuccess: "2026-12-08T02:31:00Z", File: "x.tar.gz", Bytes: 3 << 20}, true
		},
		Clock: clk, Translator: i18n.Italian(), Location: berlin, Version: "v-test", Started: now.Add(-26 * time.Hour),
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return mux, tk, logs
}

func do(h http.Handler, method, target string, form url.Values, cookie string, header map[string]string) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func signIn(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := do(h, "POST", "/app/login", url.Values{"user": {"mom"}, "pin": {"1357"}, "next": {"/status"}}, "", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/status" {
		t.Fatalf("sign-in = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName && c.HttpOnly {
			return c.Value
		}
	}
	t.Fatal("no session cookie")
	return ""
}

func TestSignIn(t *testing.T) {
	h, _, _ := setup(t)

	rec := do(h, "GET", "/app", nil, "", nil)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/app/login?next=") {
		t.Fatalf("anonymous /app = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = do(h, "GET", "/app/login", nil, "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Mamma") || !strings.Contains(rec.Body.String(), "Papà") {
		t.Fatalf("login page: %d\n%s", rec.Code, rec.Body.String())
	}

	rec = do(h, "POST", "/app/login", url.Values{"user": {"mom"}, "pin": {"0000"}}, "", nil)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "PIN sbagliato") {
		t.Fatalf("wrong pin = %d", rec.Code)
	}

	// An off-site "next" is ignored.
	rec = do(h, "POST", "/app/login", url.Values{"user": {"mom"}, "pin": {"1357"}, "next": {"//evil.example"}}, "", nil)
	if rec.Header().Get("Location") != "/app" {
		t.Errorf("next = %q", rec.Header().Get("Location"))
	}

	token := signIn(t, h)
	rec = do(h, "POST", "/app/logout", nil, token, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("logout = %d", rec.Code)
	}
	if rec := do(h, "GET", "/app", nil, token, nil); rec.Code != http.StatusSeeOther {
		t.Error("session still valid after logout")
	}
}

func TestTicking(t *testing.T) {
	h, tk, _ := setup(t)
	token := signIn(t, h)

	rec := do(h, "GET", "/app", nil, token, nil)
	body := rec.Body.String()
	for _, want := range []string{"Ciao Mamma", "Piscina", "Nuoto #piscina alle 16:30", "0 di 2", "Cuffia &amp; occhialini"} {
		if !strings.Contains(body, want) {
			t.Errorf("home misses %q", want)
		}
	}

	rec = do(h, "POST", "/app/ticks", url.Values{"list": {"swimming@e1"}, "item": {"Cuffia & occhialini"}}, token,
		map[string]string{"X-Fragment": "lists", "Sec-Fetch-Site": "same-origin"})
	if rec.Code != 200 {
		t.Fatalf("tick = %d %s", rec.Code, rec.Body.String())
	}
	if b := rec.Body.String(); !strings.Contains(b, "1 di 2") || !strings.Contains(b, "spuntato da Mamma, 13:05") || strings.Contains(b, "<html") {
		t.Errorf("fragment:\n%s", b)
	}
	if got := tk.Ticked("swimming@e1")["Cuffia & occhialini"]; got.By != "mom" {
		t.Errorf("stored tick = %+v", got)
	}

	// Without the fragment header (no JavaScript) the page is reloaded.
	rec = do(h, "POST", "/app/ticks", url.Values{"list": {"swimming@e1"}, "item": {"Costume"}}, token, nil)
	if rec.Code != http.StatusSeeOther {
		t.Errorf("plain post = %d", rec.Code)
	}
	if b := do(h, "GET", "/app/fragments/lists", nil, token, nil).Body.String(); !strings.Contains(b, "complete") {
		t.Errorf("list not complete:\n%s", b)
	}

	// Items that are not in today's lists are refused.
	rec = do(h, "POST", "/app/ticks", url.Values{"list": {"swimming@e1"}, "item": {"Pinne"}}, token, nil)
	if rec.Code != http.StatusConflict {
		t.Errorf("unknown item = %d", rec.Code)
	}

	// Not signed in: refused, not redirected.
	rec = do(h, "POST", "/app/ticks", url.Values{"list": {"swimming@e1"}, "item": {"Costume"}}, "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous tick = %d", rec.Code)
	}
}

func TestStatus(t *testing.T) {
	h, _, logs := setup(t)
	token := signIn(t, h)
	slog.New(logbuf.NewHandler(slog.DiscardHandler, logs, slog.LevelWarn)).Warn("calendar refresh failed", "calendar", "waste")

	rec := do(h, "GET", "/status", nil, token, nil)
	body := rec.Body.String()
	for _, want := range []string{
		"v-test", "1 g 2 h", "52 °C", "tensione bassa dall&#39;avvio", "610 MB liberi su 905",
		"Calendario Mamma", "aggiornato alle 13:00 · 12 eventi",
		"mai caricato: 404 Not Found",
		"Meteo", "aggiornato alle 12:45",
		"5 caricati",
		"Backup", "aggiornato alle 03:31 · 3,0 MB",
		"calendar refresh failed", "calendar=waste",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("status misses %q", want)
		}
	}
}

func TestManifest(t *testing.T) {
	h, _, _ := setup(t)
	rec := do(h, "GET", "/app/manifest.webmanifest", nil, "", nil)
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m["start_url"] != "/app" {
		t.Fatalf("manifest = %v %v", m, err)
	}
	if rec := do(h, "GET", "/app/static/app.js", nil, "", nil); rec.Code != 200 {
		t.Errorf("static = %d", rec.Code)
	}
}

func TestRedact(t *testing.T) {
	in := `fetch: Get "https://calendar.google.com/calendar/ical/x/private-abc/basic.ics?x=1": timeout`
	if got := redact(in); got != `fetch: Get "https://calendar.google.com/…": timeout` {
		t.Errorf("redact = %q", got)
	}
}

func TestBackupRow(t *testing.T) {
	h := &Handler{Translator: i18n.Italian(), Location: berlin}
	if r := h.backupRow(now); r.Value != h.Translator.T("status_backup_off") || r.Bad {
		t.Errorf("off = %+v", r)
	}
	h.Backup = func() (BackupStatus, bool) {
		return BackupStatus{LastAttempt: "2026-12-08T02:30:00Z", LastSuccess: "2026-12-06T02:30:00Z", Error: "network share not reachable"}, true
	}
	if r := h.backupRow(now); !r.Bad || !strings.Contains(r.Value, "dom 6 dic 03:30") || !strings.Contains(r.Value, "not reachable") {
		t.Errorf("failed = %+v", r)
	}
	h.Backup = func() (BackupStatus, bool) {
		return BackupStatus{LastAttempt: "2026-12-06T02:30:00Z", LastSuccess: "2026-12-06T02:30:00Z", File: "x"}, true
	}
	if r := h.backupRow(now); !r.Bad {
		t.Errorf("two nights without a backup not flagged: %+v", r)
	}
}

func TestTemplatePreview(t *testing.T) {
	h, _, _ := setup(t)
	token := signIn(t, h)
	// Wednesday 9 December.
	rec := do(h, "GET", "/app/templates?day=2026-12-09", nil, token, nil)
	body := rec.Body.String()
	for _, want := range []string{
		"Mercoledì 9 dicembre", "Prima di scuola", "07:00–07:45", "Lavati la faccia e i denti",
		"Nuoto #piscina alle 16:30 · compare dalle 13:30",
		"lun–ven, 07:00–07:45 · sospesa con: holidays", "eventi con «#piscina», 3h prima",
		"il 23.12.2026, 06:00–10:00", "lists/swimming.toml",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("preview misses %q", want)
		}
	}
	// A bad date falls back to today.
	if rec := do(h, "GET", "/app/templates?day=nonsense", nil, token, nil); !strings.Contains(rec.Body.String(), "Martedì 8 dicembre") {
		t.Error("bad day not ignored")
	}
}

func TestDateLists(t *testing.T) {
	h, _, _ := setup(t)
	token := signIn(t, h)
	same := map[string]string{"Sec-Fetch-Site": "same-origin"}

	rec := do(h, "POST", "/app/date-lists", url.Values{"name": {"Spesa"}, "date": {"2026-12-08"}, "items": {"Latte\nPane"}}, token, same)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	body := do(h, "GET", "/app", nil, token, nil).Body.String()
	for _, want := range []string{"Liste con data", "Spesa", "Martedì 8 dicembre", "Latte, Pane", "creata da Mamma"} {
		if !strings.Contains(body, want) {
			t.Errorf("home misses %q", want)
		}
	}

	// Invalid input keeps what was typed and explains.
	rec = do(h, "POST", "/app/date-lists", url.Values{"name": {"Gita"}, "date": {"2026-12-01"}, "items": {"Panino"}}, token, same)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Controlla i campi") || !strings.Contains(rec.Body.String(), "Panino") {
		t.Errorf("invalid = %d", rec.Code)
	}

	id := strings.Split(strings.Split(body, `/app/date-lists/`)[1], `/delete`)[0]
	rec = do(h, "POST", "/app/date-lists/"+id+"/delete", nil, token, same)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("delete = %d", rec.Code)
	}
	if strings.Contains(do(h, "GET", "/app", nil, token, nil).Body.String(), "Latte, Pane") {
		t.Error("still listed after delete")
	}
}

type stubProc struct{}

func (stubProc) Process(data []byte) (photos.Processed, error) {
	if !bytes.HasPrefix(data, []byte("JPEG")) {
		return photos.Processed{}, errors.New("not an image")
	}
	return photos.Processed{Display: data, Thumb: []byte("thumb"), Width: 10, Height: 10, Format: "jpeg"}, nil
}

func upload(t *testing.T, h http.Handler, token string, fragment bool, files map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for name, content := range files {
		fw, err := mw.CreateFormFile("photos", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(content))
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/app/photos", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if fragment {
		req.Header.Set("X-Fragment", "photos")
	}
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPhotos(t *testing.T) {
	h, _, _ := setup(t)
	token := signIn(t, h)

	rec := upload(t, h, token, false, map[string]string{"a.jpg": "JPEG a", "b.jpg": "JPEG b"})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/app/photos?ok=2" {
		t.Fatalf("upload = %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if rec := upload(t, h, token, true, map[string]string{"c.jpg": "JPEG c"}); rec.Code != http.StatusNoContent {
		t.Errorf("script upload = %d", rec.Code)
	}
	rec = upload(t, h, token, false, map[string]string{"notes.txt": "hello"})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "notes.txt") {
		t.Errorf("bad file = %d", rec.Code)
	}

	body := do(h, "GET", "/app/photos?ok=2", nil, token, nil).Body.String()
	if !strings.Contains(body, h2t("photos_uploaded", "2")) || !strings.Contains(body, "3 foto, 3 nel carosello") || !strings.Contains(body, "Martedì 8 dicembre 2026 · Mamma") {
		t.Errorf("photos page:\n%s", body)
	}
	id := strings.Split(strings.Split(body, `/app/photos/`)[1], `/`)[0]

	rec = do(h, "GET", "/app/photos/"+id+"/thumb.jpg", nil, token, nil)
	if rec.Code != 200 || rec.Body.String() != "thumb" {
		t.Errorf("thumb = %d %q", rec.Code, rec.Body.String())
	}
	if rec := do(h, "GET", "/app/photos/"+id+"/thumb.jpg", nil, "", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("thumb without sign-in = %d", rec.Code)
	}

	same := map[string]string{"Sec-Fetch-Site": "same-origin"}
	if rec := do(h, "POST", "/app/photos/"+id+"/hide", nil, token, same); rec.Code != http.StatusSeeOther {
		t.Errorf("hide = %d", rec.Code)
	}
	if !strings.Contains(do(h, "GET", "/app/photos", nil, token, nil).Body.String(), "3 foto, 2 nel carosello") {
		t.Error("hidden photo still counted")
	}
	if rec := do(h, "POST", "/app/photos/"+id+"/delete", nil, token, same); rec.Code != http.StatusSeeOther {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec := do(h, "POST", "/app/photos/"+id+"/delete", nil, token, same); rec.Code != http.StatusNotFound {
		t.Errorf("second delete = %d", rec.Code)
	}
	if rec := do(h, "POST", "/app/photos/"+id+"/explode", nil, token, same); rec.Code != http.StatusNotFound {
		t.Errorf("unknown action = %d", rec.Code)
	}
}

// h2t returns an Italian text, so tests do not spell Italian words that
// the spell checker takes for English typos.
func h2t(key string, args ...any) string { return i18n.Italian().T(key, args...) }

func TestTabletRow(t *testing.T) {
	h := &Handler{Translator: i18n.Italian(), Location: berlin}
	b, on, plugged := 92, true, true
	r := h.tabletRow(screenpower.State{
		ScreenID: "hallway", LastCommand: "screenOn", LastAt: now.Add(-time.Hour),
		Info: screenpower.Info{Battery: &b, ScreenOn: &on, Plugged: &plugged}, InfoAt: now,
	}, now)
	if r.Label != "Tablet hallway" || r.Value != "schermo acceso · batteria 92% · acceso dal server alle 12:05" || !r.Bad {
		t.Errorf("row = %+v", r)
	}
	r = h.tabletRow(screenpower.State{ScreenID: "hallway", LastError: `fully 192.168.178.60:2323: dial tcp: connection refused`}, now)
	if !r.Bad || !strings.Contains(r.Value, "connection refused") {
		t.Errorf("error row = %+v", r)
	}
}
