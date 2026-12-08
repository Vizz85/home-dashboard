// Package logbuf keeps the most recent warnings and errors in memory, so the
// status page can show them without reading the system journal.
package logbuf

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Entry is one log record as shown on the status page.
type Entry struct {
	Time    time.Time
	Level   slog.Level
	Message string
	Attrs   string // "key=value key=value"
}

// Buffer is a fixed-size ring of entries.
type Buffer struct {
	mu      sync.Mutex
	entries []Entry
	next    int
	full    bool
}

// New returns a buffer that keeps the last size entries.
func New(size int) *Buffer {
	return &Buffer{entries: make([]Entry, size)}
}

func (b *Buffer) add(e Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries[b.next] = e
	b.next = (b.next + 1) % len(b.entries)
	if b.next == 0 {
		b.full = true
	}
}

// Recent returns the entries, newest first.
func (b *Buffer) Recent() []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.next
	if b.full {
		n = len(b.entries)
	}
	out := make([]Entry, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, b.entries[(b.next-i+len(b.entries))%len(b.entries)])
	}
	return out
}

// Handler wraps another slog handler and copies records at or above Min
// into the buffer.
type Handler struct {
	next  slog.Handler
	buf   *Buffer
	min   slog.Level
	attrs []slog.Attr
	group string
}

// NewHandler returns a handler that writes everything to next and keeps
// records at level keep or above in buf.
func NewHandler(next slog.Handler, buf *Buffer, keep slog.Level) *Handler {
	return &Handler{next: next, buf: buf, min: keep}
}

// Enabled implements slog.Handler: warnings are kept even when the wrapped
// handler would drop them.
func (h *Handler) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= h.min || h.next.Enabled(ctx, l)
}

// Handle implements slog.Handler.
func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= h.min {
		var parts []string
		add := func(a slog.Attr) bool {
			key := a.Key
			if h.group != "" {
				key = h.group + "." + key
			}
			parts = append(parts, fmt.Sprintf("%s=%v", key, a.Value.Resolve()))
			return true
		}
		for _, a := range h.attrs {
			add(a)
		}
		r.Attrs(add)
		h.buf.add(Entry{Time: r.Time, Level: r.Level, Message: r.Message, Attrs: strings.Join(parts, " ")})
	}
	if !h.next.Enabled(ctx, r.Level) {
		return nil
	}
	return h.next.Handle(ctx, r)
}

// WithAttrs implements slog.Handler.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.next = h.next.WithAttrs(attrs)
	c.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &c
}

// WithGroup implements slog.Handler.
func (h *Handler) WithGroup(name string) slog.Handler {
	c := *h
	c.next = h.next.WithGroup(name)
	if c.group != "" {
		c.group += "." + name
	} else {
		c.group = name
	}
	return &c
}
