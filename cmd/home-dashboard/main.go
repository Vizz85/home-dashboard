// Command home-dashboard runs the family wall display and its web app.
//
// Usage:
//
//	home-dashboard serve    [--config-dir DIR] [--secrets FILE] [--data-dir DIR] [--addr :8080]
//	home-dashboard validate [DIR]
//	home-dashboard version
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	_ "time/tzdata" // embed time zone data so the binary works on minimal systems

	"github.com/Vizz85/home-dashboard/internal/app"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/platform/config"
	"github.com/Vizz85/home-dashboard/internal/platform/logbuf"
)

// Set at build time with -ldflags "-X main.version=... -X main.commit=...".
var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "serve":
		return serve(args[1:], stderr)
	case "validate":
		return validate(args[1:], stdout)
	case "version":
		fmt.Fprintf(stdout, "home-dashboard %s (%s)\n", version, commit)
		return 0
	case "-h", "--help", "help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `home-dashboard: family wall display

Commands:
  serve      run the display and web app server
  validate   check a configuration directory (settings.toml, lists/)
  version    print the version
`)
}

func serve(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	opts := app.Options{Version: version}
	fs.StringVar(&opts.ConfigDir, "config-dir", "/var/lib/home-dashboard/config", "directory with settings.toml and lists/")
	fs.StringVar(&opts.SecretsFile, "secrets", "/etc/home-dashboard/secrets.toml", "secrets file (calendar URLs, PINs)")
	fs.StringVar(&opts.DataDir, "data-dir", "/var/lib/home-dashboard", "directory for the service's own data (ticks, sessions)")
	fs.StringVar(&opts.Addr, "addr", ":8080", "HTTP listen address")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	// Recent warnings and errors are also kept for the status page.
	opts.Logs = logbuf.New(50)
	logOut := stderr
	if underJournald() {
		logOut = journalWriter{stderr}
	}
	slog.SetDefault(slog.New(logbuf.NewHandler(slog.NewTextHandler(logOut, nil), opts.Logs, slog.LevelWarn)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx, opts); err != nil {
		slog.Error("server stopped", "err", err)
		return 1
	}
	return 0
}

func validate(args []string, stdout io.Writer) int {
	dir := "."
	if len(args) > 0 {
		dir = args[0]
	}
	settings, problems, err := config.LoadSettings(dir)
	if err != nil {
		fmt.Fprintf(stdout, "ERROR settings.toml: %v\n", err)
		return 1
	}
	var all config.Problems
	all.Merge("settings.toml", problems)

	known := map[string]bool{}
	for _, id := range settings.CalendarIDs() {
		known[id] = true
	}
	templates, failed := lists.LoadDir(filepath.Join(dir, "lists"))
	for name, err := range failed {
		all.Errors = append(all.Errors, fmt.Sprintf("lists/%s: %v", name, err))
	}
	for _, t := range templates {
		p := t.Validate(known)
		all.Merge("lists/"+t.ID+".toml", config.Problems{Errors: p.Errors, Warnings: p.Warnings})
	}

	for _, w := range all.Warnings {
		fmt.Fprintf(stdout, "WARNING %s\n", w)
	}
	for _, e := range all.Errors {
		fmt.Fprintf(stdout, "ERROR %s\n", e)
	}
	fmt.Fprintf(stdout, "%d list templates, %d errors, %d warnings\n", len(templates), len(all.Errors), len(all.Warnings))
	if len(all.Errors) > 0 {
		return 1
	}
	return 0
}
