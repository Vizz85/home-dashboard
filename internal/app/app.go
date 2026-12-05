// Package app wires adapters, domain modules and the web layer together.
// It is the only package that knows about all the others.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/config"
)

// Options are the command-line settings of `home-dashboard serve`.
type Options struct {
	ConfigDir   string
	SecretsFile string
	Addr        string
	Version     string
}

// Run starts the server and blocks until ctx is cancelled.
func Run(ctx context.Context, opts Options) error {
	settings, problems, err := config.LoadSettings(opts.ConfigDir)
	if err != nil {
		return err
	}
	for _, w := range problems.Warnings {
		slog.Warn("settings", "problem", w)
	}
	if err := problems.Err(); err != nil {
		return fmt.Errorf("invalid settings: %w", err)
	}
	_ = settings

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "ok %s\n", opts.Version)
	})

	return serveHTTP(ctx, opts.Addr, mux)
}

func serveHTTP(ctx context.Context, addr string, h http.Handler) error {
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", addr)
		errCh <- srv.ListenAndServe()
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
