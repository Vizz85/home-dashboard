// Package app wires adapters, domain modules and the web layer together.
// It is the only package that knows about all the others.
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Vizz85/home-dashboard/internal/adapter/filestore"
	"github.com/Vizz85/home-dashboard/internal/adapter/ics"
	"github.com/Vizz85/home-dashboard/internal/adapter/imaging"
	"github.com/Vizz85/home-dashboard/internal/adapter/openmeteo"
	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/datelists"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/domain/photos"
	"github.com/Vizz85/home-dashboard/internal/domain/screenpower"
	"github.com/Vizz85/home-dashboard/internal/domain/ticks"
	"github.com/Vizz85/home-dashboard/internal/domain/weather"
	"github.com/Vizz85/home-dashboard/internal/i18n"
	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
	"github.com/Vizz85/home-dashboard/internal/platform/config"
	"github.com/Vizz85/home-dashboard/internal/platform/logbuf"
	"github.com/Vizz85/home-dashboard/internal/platform/scheduler"
	"github.com/Vizz85/home-dashboard/internal/platform/sysinfo"
	"github.com/Vizz85/home-dashboard/internal/web/auth"
	"github.com/Vizz85/home-dashboard/internal/web/display"
	"github.com/Vizz85/home-dashboard/internal/web/sse"
	"github.com/Vizz85/home-dashboard/internal/web/webapp"
)

// Options are the command-line settings of `home-dashboard serve`.
type Options struct {
	ConfigDir   string
	SecretsFile string
	DataDir     string
	Addr        string
	Version     string
	Logs        *logbuf.Buffer // recent warnings for the status page; nil = none kept
}

// agendaHorizonDays is how far ahead calendars are expanded. It covers the
// display and leaves room for checklists that look at tomorrow.
const agendaHorizonDays = 7

// Run starts the server and blocks until ctx is cancelled.
func Run(ctx context.Context, opts Options) error {
	settings, problems, err := config.LoadSettings(opts.ConfigDir)
	if err != nil {
		return err
	}
	logWarnings("settings", problems)
	if err := problems.Err(); err != nil {
		return fmt.Errorf("invalid settings: %w", err)
	}

	secrets, err := loadSecrets(opts.SecretsFile)
	if err != nil {
		return err
	}

	// Bind before starting background work, so a busy port fails fast and
	// "listening" is only logged once the port is ours.
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", opts.Addr)
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("address %s is already in use; is another home-dashboard still running?", opts.Addr)
	}
	if err != nil {
		return err
	}

	loc := settings.TimeLocation()
	clk := clock.System{}
	events := bus.New()
	publish := events.Publish

	agendaSvc := agenda.NewService(calendars(settings, secrets, loc), clk, loc, agendaHorizonDays, publish)
	weatherSvc := weather.NewService(
		openmeteo.New(settings.Location.Latitude, settings.Location.Longitude, loc, nil),
		clk, publish)

	listsSvc := lists.NewService(filepath.Join(opts.ConfigDir, "lists"), settings.CalendarIDs(),
		agendaSvc, weatherSvc, clk, loc, publish)

	ticksSvc, err := ticks.NewService(filestore.File{Path: filepath.Join(opts.DataDir, "ticks.json")}, clk, loc, publish)
	if err != nil {
		return fmt.Errorf("load ticks: %w", err)
	}
	datesSvc, err := datelists.NewService(filestore.File{Path: filepath.Join(opts.DataDir, "date-lists.json")}, clk, loc, publish)
	if err != nil {
		return fmt.Errorf("load date lists: %w", err)
	}
	allLists := combinedLists{templates: listsSvc, dates: datesSvc}
	// Display copies fit the wall tablet (2560×1600) and anything smaller.
	proc := photoProcessor{imaging.New(imaging.Size{W: 2560, H: 1600}, imaging.Size{W: 480, H: 480}, loc)}
	photoSvc, err := photos.NewService(filepath.Join(opts.DataDir, "photos"), proc,
		filestore.File{Path: filepath.Join(opts.DataDir, "photos.json")}, clk, loc, publish)
	if err != nil {
		return fmt.Errorf("load photos: %w", err)
	}
	authn, err := auth.New(users(settings, secrets), filestore.File{Path: filepath.Join(opts.DataDir, "sessions.json")}, clk)
	if err != nil {
		return fmt.Errorf("load sessions: %w", err)
	}
	logs := opts.Logs
	if logs == nil {
		logs = logbuf.New(1)
	}

	go scheduler.Every(ctx, "calendars", settings.Refresh.Calendars.Duration, agendaSvc.Refresh)
	// Picks up template changes (edits, git pulls) without a restart.
	go scheduler.Every(ctx, "list templates", settings.Refresh.Config.Duration, listsSvc.Reload)
	go scheduler.Every(ctx, "weather", settings.Refresh.Weather.Duration, weatherSvc.Refresh)
	power := screenpower.New(tablets(settings, secrets), allLists, clk, loc)
	if len(power.States()) > 0 {
		go scheduler.Every(ctx, "screen power", time.Minute, power.Tick)
		go scheduler.Every(ctx, "tablet info", 5*time.Minute, power.RefreshInfo)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "ok %s\n", opts.Version)
	})
	mux.Handle("GET /events", &sse.Handler{Bus: events, Version: opts.Version})
	(&display.Handler{
		Agenda:         agendaSvc,
		Weather:        weatherSvc,
		Lists:          allLists,
		Ticks:          ticksSvc,
		Photos:         photoSvc,
		UpcomingWindow: settings.Display.UpcomingWindow.Duration,
		PhotoInterval:  settings.Display.PhotoInterval.Duration,
		Clock:          clk,
		Translator:     i18n.Italian(),
		Location:       loc,
		AgendaDays:     settings.Display.AgendaDays,
		Screens:        screens(settings),
		Version:        opts.Version,
	}).Register(mux)
	(&webapp.Handler{
		Auth:       authn,
		Lists:      allLists,
		Ticks:      ticksSvc,
		Dates:      datesSvc,
		Photos:     photoSvc,
		Screens:    power.States,
		Agenda:     agendaSvc,
		Weather:    weatherSvc,
		Logs:       logs,
		System:     func() sysinfo.Info { return sysinfo.Read(sysinfo.DefaultPaths, opts.DataDir) },
		Backup:     backupStatus(filepath.Join(opts.DataDir, "backup-status.json")),
		Clock:      clk,
		Translator: i18n.Italian(),
		Location:   loc,
		Version:    opts.Version,
		Started:    clk.Now(),
	}).Register(mux)

	return serveHTTP(ctx, ln, mux)
}

// loadSecrets reads the secrets file. A missing file is not fatal: the
// display still shows weather and the clock, and logs say what is missing.
func loadSecrets(path string) (config.Secrets, error) {
	secrets, problems, err := config.LoadSecrets(path)
	if errors.Is(err, fs.ErrNotExist) {
		slog.Warn("secrets file not found; calendars are disabled", "path", path)
		return config.Secrets{}, nil
	}
	if err != nil {
		return secrets, err
	}
	logWarnings("secrets", problems)
	return secrets, nil
}

// calendars builds the agenda sources in the order of the settings.
// Calendars without an address in the secrets file are skipped with a warning.
func calendars(s config.Settings, secrets config.Secrets, loc *time.Location) []agenda.Calendar {
	for id := range secrets.Calendars {
		if _, ok := s.Calendars[id]; !ok {
			slog.Warn("secrets file has a calendar that is not in settings.toml; ignored", "calendar", id)
		}
	}
	var out []agenda.Calendar
	for _, id := range s.CalendarIDs() {
		c := s.Calendars[id]
		sec, ok := secrets.Calendars[id]
		if !ok || sec.URL == "" {
			slog.Warn("calendar has no url in the secrets file; skipped", "calendar", id)
			continue
		}
		out = append(out, agenda.Calendar{
			ID:      id,
			Label:   c.Label,
			Color:   c.Color,
			Visible: c.Visible(),
			Source:  ics.New(sec.URL, nil, loc),
		})
	}
	return out
}

// users joins the web app users of settings.toml with their PINs from the
// secrets file. Users without a PIN are listed but cannot sign in.
func users(s config.Settings, secrets config.Secrets) []auth.User {
	for id := range secrets.Users {
		if _, ok := s.Users[id]; !ok {
			slog.Warn("secrets file has a user that is not in settings.toml; ignored", "user", id)
		}
	}
	var out []auth.User
	for _, id := range s.UserIDs() {
		pin := secrets.Users[id].PIN
		if pin == "" {
			slog.Warn("user has no pin in the secrets file and cannot sign in", "user", id)
		}
		out = append(out, auth.User{ID: id, Name: s.Users[id].Name, PIN: pin})
	}
	if len(out) == 0 {
		slog.Warn("no users in settings.toml: nobody can sign in to the web app")
	}
	return out
}

// backupStatus reads the file deploy/backup.sh writes after each run.
func backupStatus(path string) func() (webapp.BackupStatus, bool) {
	f := filestore.File{Path: path}
	return func() (webapp.BackupStatus, bool) {
		var b webapp.BackupStatus
		if err := f.Load(&b); err != nil {
			return webapp.BackupStatus{Error: err.Error(), LastAttempt: "?"}, true
		}
		return b, b.LastAttempt != ""
	}
}

// screens converts the screen profiles of settings.toml for the display.
func screens(s config.Settings) map[string]display.Screen {
	out := map[string]display.Screen{}
	for id, sc := range s.Screens {
		out[id] = display.Screen{AgendaDays: sc.AgendaDays, TextSize: sc.TextSize}
	}
	return out
}

func logWarnings(source string, p config.Problems) {
	for _, w := range p.Warnings {
		slog.Warn(source, "problem", w)
	}
}

func serveHTTP(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		// Requests inherit ctx, so open /events streams end on shutdown
		// instead of holding it up.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	slog.Info("listening", "addr", ln.Addr().String())
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
