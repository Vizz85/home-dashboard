package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestJournalPriorities(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(journalWriter{&out}, nil))
	log.Info("started")
	log.Warn("calendar skipped", "calendar", "mom")
	log.Error("boom")
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	for i, want := range []string{"<6>time=", "<4>time=", "<3>time="} {
		if !strings.HasPrefix(lines[i], want) {
			t.Errorf("line %d = %q", i, lines[i])
		}
	}
}
