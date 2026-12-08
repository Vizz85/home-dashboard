package logbuf

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestKeepsRecentWarnings(t *testing.T) {
	var out bytes.Buffer
	buf := New(3)
	log := slog.New(NewHandler(slog.NewTextHandler(&out, nil), buf, slog.LevelWarn))

	log.Info("started")
	for _, m := range []string{"one", "two", "three", "four"} {
		log.Warn(m, "calendar", "mom")
	}
	log.With("module", "weather").Error("five", "err", "timeout")

	got := buf.Recent()
	if len(got) != 3 || got[0].Message != "five" || got[2].Message != "three" {
		t.Fatalf("recent = %+v", got)
	}
	if got[0].Attrs != "module=weather err=timeout" || got[0].Level != slog.LevelError {
		t.Errorf("attrs = %q", got[0].Attrs)
	}
	if !strings.Contains(out.String(), "msg=started") {
		t.Error("records not passed on")
	}
}

func TestEmpty(t *testing.T) {
	if got := New(5).Recent(); len(got) != 0 {
		t.Errorf("recent = %v", got)
	}
}
