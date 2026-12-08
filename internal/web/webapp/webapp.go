// Package webapp serves the phone web app: sign-in, today's event lists to
// tick, and the status page.
package webapp

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/domain/ticks"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
	"github.com/Vizz85/home-dashboard/internal/i18n"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
	"github.com/Vizz85/home-dashboard/internal/platform/logbuf"
	"github.com/Vizz85/home-dashboard/internal/platform/sysinfo"
	"github.com/Vizz85/home-dashboard/internal/web/auth"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// ListsReader is what the app needs from the lists service.
type ListsReader interface {
	Upcoming() []lists.List
	Templates() []lists.Template
}

// TickStore is what the app needs from the ticks service.
type TickStore interface {
	Toggle(list, item, user string) (bool, error)
	Ticked(list string) map[string]ticks.Tick
}

// AgendaStatus is what the status page needs from the agenda.
type AgendaStatus interface {
	Calendar(id string) (agenda.Calendar, bool)
	Status() []agenda.SourceStatus
}

// WeatherStatus is what the status page needs from the weather.
type WeatherStatus interface {
	Status() weather.Status
}

// LogReader returns recent warnings and errors.
type LogReader interface {
	Recent() []logbuf.Entry
}

// BackupStatus is what deploy/backup.sh writes after each run.
type BackupStatus struct {
	LastAttempt string `json:"last_attempt"` // RFC 3339, UTC
	LastSuccess string `json:"last_success"`
	Error       string `json:"error"`
	File        string `json:"file"`
	Bytes       int64  `json:"bytes"`
}

// Handler serves /app and /status.
type Handler struct {
	Auth       *auth.Auth
	Lists      ListsReader
	Ticks      TickStore
	Agenda     AgendaStatus
	Weather    WeatherStatus
	Logs       LogReader
	System     func() sysinfo.Info
	Backup     func() (BackupStatus, bool) // false: backup not set up
	Clock      clock.Clock
	Translator *i18n.Translator
	Location   *time.Location
	Version    string
	Started    time.Time

	tmpl *template.Template
}

// Register adds the routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	h.tmpl = template.Must(template.New("").Funcs(template.FuncMap{
		"t":       h.Translator.T,
		"navData": func(page, name string) navData { return navData{Page: page, Name: name} },
		"percent": func(done, total int) int {
			if total == 0 {
				return 0
			}
			return done * 100 / total
		},
	}).ParseFS(templateFS, "templates/*.html"))
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /app/static/", http.StripPrefix("/app/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("GET /app/manifest.webmanifest", h.manifest)
	mux.HandleFunc("GET /app/login", h.loginPage)
	mux.HandleFunc("POST /app/login", h.login)

	private := func(f http.HandlerFunc) http.Handler { return h.Auth.Require("/app/login", f) }
	mux.Handle("GET /app", private(h.home))
	mux.Handle("GET /app/fragments/lists", private(h.listsFragment))
	mux.Handle("POST /app/ticks", private(h.toggle))
	mux.Handle("POST /app/logout", private(h.logout))
	mux.Handle("GET /status", private(h.status))
}

type navData struct {
	Page string // lists | status
	Name string // signed-in user
}

// --- sign-in ---

type loginData struct {
	Version string
	Users   []auth.User
	Next    string
	Error   string
	User    string // preselected
}

func (h *Handler) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.Auth.Lookup(auth.Token(r)); ok {
		http.Redirect(w, r, auth.SafeNext(r.URL.Query().Get("next"), "/app"), http.StatusSeeOther) //nolint:gosec // G710: SafeNext only allows local paths
		return
	}
	h.render(w, http.StatusOK, "login", loginData{Version: h.Version, Users: h.signInUsers(), Next: r.URL.Query().Get("next")})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if !auth.SameOrigin(r) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	user, pin, next := r.PostFormValue("user"), r.PostFormValue("pin"), r.PostFormValue("next")
	token, err := h.Auth.Login(user, pin, auth.ClientIP(r))
	if err != nil {
		msg := h.Translator.T("login_wrong")
		status := http.StatusUnauthorized
		switch {
		case errors.Is(err, auth.ErrLocked):
			msg, status = h.Translator.T("login_locked"), http.StatusTooManyRequests
		case !errors.Is(err, auth.ErrInvalid):
			slog.Error("sign-in failed", "err", err)
			msg, status = h.Translator.T("error_generic"), http.StatusInternalServerError
		}
		slog.Warn("sign-in refused", "user", user, "client", auth.ClientIP(r), "reason", err)
		h.render(w, status, "login", loginData{Version: h.Version, Users: h.signInUsers(), Next: next, Error: msg, User: user})
		return
	}
	slog.Info("signed in", "user", user, "client", auth.ClientIP(r))
	auth.SetCookie(w, token)
	http.Redirect(w, r, auth.SafeNext(next, "/app"), http.StatusSeeOther) //nolint:gosec // G710: SafeNext only allows local paths
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if err := h.Auth.Logout(auth.Token(r)); err != nil {
		slog.Error("sign-out", "err", err)
	}
	auth.ClearCookie(w)
	http.Redirect(w, r, "/app/login", http.StatusSeeOther)
}

// signInUsers are the users that have a PIN.
func (h *Handler) signInUsers() []auth.User {
	var out []auth.User
	for _, u := range h.Auth.Users() {
		if u.PIN != "" {
			out = append(out, auth.User{ID: u.ID, Name: u.Name})
		}
	}
	return out
}

// --- lists ---

type homeData struct {
	Version string
	User    auth.User
	Lists   []listView
}

func (h *Handler) home(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	h.render(w, http.StatusOK, "home", homeData{Version: h.Version, User: u, Lists: h.listViews()})
}

func (h *Handler) listsFragment(w http.ResponseWriter, _ *http.Request) {
	h.render(w, http.StatusOK, "lists", h.listViews())
}

// toggle ticks or unticks one item. Plain form posts are redirected back to
// the page; the page's script asks for the updated lists instead.
func (h *Handler) toggle(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	key, item := r.PostFormValue("list"), r.PostFormValue("item")
	if !h.exists(key, item) {
		// The list may have just ended or the configuration changed.
		http.Error(w, h.Translator.T("list_gone"), http.StatusConflict)
		return
	}
	if _, err := h.Ticks.Toggle(key, item, u.ID); err != nil {
		slog.Error("tick not saved", "list", key, "item", item, "err", err)
		http.Error(w, h.Translator.T("error_generic"), http.StatusInternalServerError)
		return
	}
	if r.Header.Get("X-Fragment") == "lists" {
		h.listsFragment(w, r)
		return
	}
	http.Redirect(w, r, "/app", http.StatusSeeOther)
}

func (h *Handler) exists(key, item string) bool {
	for _, l := range h.Lists.Upcoming() {
		if l.Key != key {
			continue
		}
		for _, it := range l.Items {
			if it.Text == item {
				return true
			}
		}
	}
	return false
}

// --- shared ---

func (h *Handler) manifest(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	_, _ = w.Write([]byte(`{
  "name": "Home Dashboard",
  "short_name": "Casa",
  "lang": "it",
  "start_url": "/app",
  "scope": "/app",
  "display": "standalone",
  "background_color": "#0e1014",
  "theme_color": "#0e1014",
  "icons": [{"src": "/app/static/icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "any"}]
}
`))
}

func (h *Handler) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("render", "template", name, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
