// Package display serves the wall display page and its fragments.
package display

import (
	"bytes"
	"embed"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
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

// Handler renders the display.
type Handler struct {
	Agenda     AgendaReader
	Weather    WeatherReader
	Lists      ListsReader // optional
	Clock      clock.Clock
	Translator *i18n.Translator
	Location   *time.Location
	AgendaDays int
	Version    string

	tmpl *template.Template
}

// Register adds the display routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	h.tmpl = template.Must(template.ParseFS(templateFS, "templates/*.html"))
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("GET /display", h.page)
	mux.HandleFunc("GET /display/fragments/{name}", h.fragment)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/display", http.StatusFound)
	})
}

// PageData is the data of the full page.
type PageData struct {
	Version  string
	Timezone string // IANA name, used by the browser clock
	Header   HeaderView
	Weather  WeatherView
	Agenda   AgendaView
}

func (h *Handler) views() views {
	return views{tr: h.Translator, loc: h.Location, now: h.Clock.Now().In(h.Location), days: h.AgendaDays}
}

func (h *Handler) data() PageData {
	v := h.views()
	f, ok := h.Weather.Latest()
	a := v.agenda(h.Agenda)
	if h.Lists != nil {
		if active := h.Lists.Active(); len(active) > 0 {
			a.Lists = v.lists(active)
			a.Days = a.Days[:1] // lists take the place of tomorrow
		}
	}
	return PageData{
		Version:  h.Version,
		Timezone: h.Location.String(),
		Header:   v.header(),
		Weather:  v.weather(f, ok, h.Weather.Status()),
		Agenda:   a,
	}
}

func (h *Handler) page(w http.ResponseWriter, _ *http.Request) {
	h.render(w, "page", h.data())
}

func (h *Handler) fragment(w http.ResponseWriter, r *http.Request) {
	d := h.data()
	switch r.PathValue("name") {
	case "weather":
		h.render(w, "weather", d.Weather)
	case "agenda":
		h.render(w, "agenda", d.Agenda)
	case "header":
		h.render(w, "header", d.Header)
	default:
		http.NotFound(w, r)
	}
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
