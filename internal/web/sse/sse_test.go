package sse

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
)

func TestStreamsHelloAndTopics(t *testing.T) {
	b := bus.New()
	srv := httptest.NewServer(&Handler{Bus: b, Version: "v1.2.3", Heartbeat: time.Hour})
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}

	lines := bufio.NewScanner(resp.Body)
	readUntil := func(prefix string) string {
		for lines.Scan() {
			if strings.HasPrefix(lines.Text(), prefix) {
				return lines.Text()
			}
		}
		t.Fatalf("stream ended before %q", prefix)
		return ""
	}

	if got := readUntil("data:"); !strings.Contains(got, `"version":"v1.2.3"`) {
		t.Fatalf("hello data = %q", got)
	}
	b.Publish(bus.TopicAgenda)
	if got := readUntil("event:"); got != "event: agenda" {
		t.Fatalf("topic line = %q", got)
	}
}
