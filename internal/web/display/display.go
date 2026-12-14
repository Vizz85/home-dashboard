// Package display serves the wall display page and its fragments.
package display

import (
	"bytes"
	"embed"
	"encoding/json"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/domain/photos"
	"github.com/Vizz85/home-dashboard/internal/domain/ticks"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
	"github.com/Vizz85/home-dashboard/internal/i18n"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// AgendaReader is what the display needs from the agenda.
type AgendaReader interface {
	Events(from, to time.Time) []agenda.Event
	Calendar(id string) (agenda.Calendar, bool)
	Status() []agenda.SourceStatus
}

// WeatherReader is what the display needs from the weather service.
type WeatherReader interface {
	Latest() (weather.Forecast, bool)
	Status() weather.Status
}

// ListsReader is what the display needs from the lists service.
type ListsReader interface {
	Active() []lists.List
}

// TickReader is what the display needs from the ticks service.
type TickReader interface {
	Ticked(list string) map[string]ticks.Tick
}

// PhotoReader is what the display needs for the slideshow.
type PhotoReader interface {
	Slideshow() []photos.Photo
	Path(id string, kind photos.Kind) (string, error)
}

// Handler renders the display.
type Handler struct {
	Agenda  AgendaReader
	Weather WeatherReader
	Lists   ListsReader // optional
	Ticks   TickReader  // optional
	Photos  PhotoReader // optional; without photos the display never switches to them
	// UpcomingWindow: with no event starting within it (and none in
	// progress, and no list shown) the display shows photos.
	UpcomingWindow time.Duration
	PhotoInterval  time.Duration // how long each photo stays
	Clock          clock.Clock
	Translator     *i18n.Translator
	Location       *time.Location
	AgendaDays     int
	Screens        map[string]Screen // optional profiles served at /display/<id>
	Version        string

	tmpl *template.Template

	errMu     sync.Mutex
	errWindow time.Time // start of the current minute for the error limit
	errCount  int
}

// maxClientErrors is how many browser errors per minute are logged; a page
// stuck in a loop must not flood the journal.
const maxClientErrors = 10

// Screen is the profile of one physical screen. Zero values mean defaults.
type Screen struct {
	AgendaDays int
	TextSize   float64 // multiplier for every size on the page, 1 = default
}

// Register adds the display routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	h.tmpl = template.Must(template.ParseFS(templateFS, "templates/*.html"))
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("GET /display", h.page)
	mux.HandleFunc("GET /display/fragments/{name}", h.fragment)
	mux.HandleFunc("GET /display/manifest.webmanifest", h.manifest) // ?screen=<id>
	mux.HandleFunc("GET /display/{screen}", h.page)
	mux.HandleFunc("GET /display/{screen}/fragments/{name}", h.fragment)
	mux.HandleFunc("POST /display/errors", h.clientError)
	mux.HandleFunc("GET /display/photos.json", h.photoList)
	mux.HandleFunc("GET /display/photos/{file}", h.photoFile)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/display", http.StatusFound)
	})
}

// PageData is the data of the full page.
type PageData struct {
	Version  string
	Timezone string  // IANA name, used by the browser clock
	Base     string  // URL of this screen's page; fragments are below it
	Manifest string  // URL of the web app manifest for this screen
	TextSize float64 // multiplier applied to the root font size
	Header   HeaderView
	Weather  WeatherView
	Agenda   AgendaView
	PhotoBar PhotoBarView
	Interval int // seconds per photo
}

// screen resolves the profile named in the URL. The plain /display uses the
// defaults; an unknown name is not found, so a typo in the kiosk URL shows
// up immediately instead of silently falling back.
func (h *Handler) screen(r *http.Request) (Screen, string, bool) {
	sc := Screen{}
	base := "/display"
	if id := r.PathValue("screen"); id != "" {
		var ok bool
		if sc, ok = h.Screens[id]; !ok {
			return sc, "", false
		}
		base += "/" + id
	}
	if sc.AgendaDays == 0 {
		sc.AgendaDays = h.AgendaDays
	}
	if sc.TextSize == 0 {
		sc.TextSize = 1
	}
	return sc, base, true
}

func (h *Handler) data(sc Screen, base string) PageData {
	v := views{tr: h.Translator, loc: h.Location, now: h.Clock.Now().In(h.Location), days: sc.AgendaDays}
	f, ok := h.Weather.Latest()
	a := v.agenda(h.Agenda)
	if h.Lists != nil {
		if active := h.Lists.Active(); len(active) > 0 {
			a.Lists = v.lists(active, h.ticked)
			a.Days = a.Days[:1] // lists take the place of tomorrow
		}
	}
	a.Mode = h.mode(v.now, a)
	interval := int(h.PhotoInterval / time.Second)
	if interval < 5 {
		interval = 45
	}
	return PageData{
		PhotoBar: v.photoBar(h.Agenda, f, ok),
		Interval: interval,
		Version:  h.Version,
		Timezone: h.Location.String(),
		Base:     base,
		Manifest: manifestURL(base),
		TextSize: sc.TextSize,
		Header:   v.header(),
		Weather:  v.weather(f, ok, h.Weather.Status()),
		Agenda:   a,
	}
}

// mode decides between the agenda and the slideshow: photos only when there
// are some, no list is shown and nothing happens within the window.
func (h *Handler) mode(now time.Time, a AgendaView) string {
	if h.Photos == nil || len(a.Lists) > 0 || h.UpcomingWindow <= 0 || len(h.Photos.Slideshow()) == 0 {
		return "dashboard"
	}
	until := now.Add(h.UpcomingWindow)
	for _, e := range h.Agenda.Events(now, until) {
		if !e.AllDay {
			return "dashboard" // in progress or starting soon
		}
	}
	return "photos"
}

type photoJSON struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (h *Handler) photoList(w http.ResponseWriter, _ *http.Request) {
	out := []photoJSON{}
	if h.Photos != nil {
		for _, p := range h.Photos.Slideshow() {
			out = append(out, photoJSON{URL: "/display/photos/" + p.ID + ".jpg", Width: p.Width, Height: p.Height})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

func (h *Handler) photoFile(w http.ResponseWriter, r *http.Request) {
	if h.Photos == nil {
		http.NotFound(w, r)
		return
	}
	id, ok := strings.CutSuffix(r.PathValue("file"), ".jpg")
	path, err := h.Photos.Path(id, photos.Display)
	if !ok || err != nil {
		http.NotFound(w, r)
		return
	}
	// A photo never changes under its id.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, path) //nolint:gosec // G703: Path only accepts ids of existing photos (16 hex digits)
}

func (h *Handler) ticked(key string) map[string]ticks.Tick {
	if h.Ticks == nil || key == "" {
		return nil
	}
	return h.Ticks.Ticked(key)
}

func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	sc, base, ok := h.screen(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	h.render(w, "page", h.data(sc, base))
}

func (h *Handler) fragment(w http.ResponseWriter, r *http.Request) {
	sc, base, ok := h.screen(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	d := h.data(sc, base)
	switch r.PathValue("name") {
	case "weather":
		h.render(w, "weather", d.Weather)
	case "agenda":
		h.render(w, "agenda", d.Agenda)
	case "header":
		h.render(w, "header", d.Header)
	case "photobar":
		h.render(w, "photobar", d.PhotoBar)
	default:
		http.NotFound(w, r)
	}
}

// manifest lets a browser add the display to the home screen as an app that
// opens full screen, without address bar (Chrome on Android: menu > Add to
// home screen). Each screen profile gets its own start address.
func (h *Handler) manifest(w http.ResponseWriter, r *http.Request) {
	start, name := "/display", "Casa"
	if id := r.URL.Query().Get("screen"); id != "" {
		if _, ok := h.Screens[id]; !ok {
			http.NotFound(w, r)
			return
		}
		start, name = "/display/"+id, "Casa · "+id
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"name": name, "short_name": name, "lang": "it",
		"start_url": start, "scope": start, "id": start,
		"display": "fullscreen", "orientation": "any",
		"background_color": "#0e1014", "theme_color": "#0e1014",
		"icons": []map[string]string{{"src": "/app/static/icon.svg", "sizes": "any", "type": "image/svg+xml"}},
	})
}

func manifestURL(base string) string {
	if id, ok := strings.CutPrefix(base, "/display/"); ok {
		return "/display/manifest.webmanifest?screen=" + url.QueryEscape(id)
	}
	return "/display/manifest.webmanifest"
}

// clientError logs a JavaScript error reported by a display page, so that
// problems on the tablet show up in the journal and on the status page.
func (h *Handler) clientError(w http.ResponseWriter, r *http.Request) {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	var e struct {
		Page    string `json:"page"`
		Message string `json:"message"`
		Source  string `json:"source"`
		Line    int    `json:"line"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&e); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	now := h.Clock.Now()
	h.errMu.Lock()
	if now.Sub(h.errWindow) >= time.Minute {
		h.errWindow, h.errCount = now, 0
	}
	h.errCount++
	allowed := h.errCount <= maxClientErrors
	h.errMu.Unlock()
	if allowed {
		slog.Warn("display page error", "page", clip(e.Page, 100), "message", clip(e.Message, 300),
			"source", clip(e.Source, 200), "line", e.Line, "client", r.RemoteAddr)
	}
	w.WriteHeader(http.StatusNoContent)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (h *Handler) render(w http.ResponseWriter, name string, data any) {
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("render", "template", name, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = buf.WriteTo(w)
}
