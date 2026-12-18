package main

import (
	"bytes"
	"io"
	"os"
)

// journalWriter prefixes each log line with its syslog priority ("<4>" for
// warnings), which systemd-journald reads when the service runs under
// systemd. Without it every line is stored as info, and
// `journalctl -p warning` finds nothing.
type journalWriter struct{ w io.Writer }

// underJournald reports whether stdout/stderr go to the journal.
func underJournald() bool { return os.Getenv("JOURNAL_STREAM") != "" }

var priorities = []struct {
	level  []byte
	prefix []byte
}{
	{[]byte(" level=ERROR"), []byte("<3>")},
	{[]byte(" level=WARN"), []byte("<4>")},
	{[]byte(" level=INFO"), []byte("<6>")},
	{[]byte(" level=DEBUG"), []byte("<7>")},
}

// Write expects one complete line per call, which is how slog writes.
func (j journalWriter) Write(p []byte) (int, error) {
	for _, pr := range priorities {
		if bytes.Contains(p, pr.level) {
			if _, err := j.w.Write(append(append([]byte(nil), pr.prefix...), p...)); err != nil {
				return 0, err
			}
			return len(p), nil
		}
	}
	return j.w.Write(p)
}
