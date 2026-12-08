package ticks

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

// memStore keeps the JSON in memory, like the file store keeps it on disk.
type memStore struct {
	data []byte
	fail bool
}

func (m *memStore) Load(v any) error {
	if m.data == nil {
		return nil
	}
	return json.Unmarshal(m.data, v)
}

func (m *memStore) Save(v any) error {
	if m.fail {
		return errors.New("disk full")
	}
	b, err := json.Marshal(v)
	m.data = b
	return err
}

type movingClock struct{ t time.Time }

func (c *movingClock) Now() time.Time { return c.t }

func TestToggleAndDayChange(t *testing.T) {
	store := &memStore{}
	clk := &movingClock{t: time.Date(2026, 12, 8, 7, 0, 0, 0, berlin)}
	var published []bus.Topic
	s, err := NewService(store, clk, berlin, func(tp bus.Topic) { published = append(published, tp) })
	if err != nil {
		t.Fatal(err)
	}

	on, err := s.Toggle("swimming@1", "Costume", "mom")
	if err != nil || !on {
		t.Fatalf("toggle = %v, %v", on, err)
	}
	if tk := s.Ticked("swimming@1")["Costume"]; tk.By != "mom" {
		t.Errorf("tick = %+v", tk)
	}
	if len(published) != 1 || published[0] != bus.TopicLists {
		t.Errorf("published = %v", published)
	}

	// A restart keeps today's ticks.
	s2, err := NewService(store, clk, berlin, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Ticked("swimming@1")) != 1 {
		t.Error("ticks lost on restart")
	}

	// Toggling again unticks.
	if on, _ := s2.Toggle("swimming@1", "Costume", "dad"); on {
		t.Error("second toggle should untick")
	}
	if len(s2.Ticked("swimming@1")) != 0 {
		t.Error("still ticked")
	}

	// Ticks are gone after midnight, also after a restart.
	if _, err := s2.Toggle("swimming@1", "Cuffia", "dad"); err != nil {
		t.Fatal(err)
	}
	clk.t = time.Date(2026, 12, 9, 0, 0, 1, 0, berlin)
	if len(s2.Ticked("swimming@1")) != 0 {
		t.Error("ticks survived midnight")
	}
	s3, _ := NewService(store, clk, berlin, nil)
	if len(s3.Ticked("swimming@1")) != 0 {
		t.Error("ticks of yesterday loaded")
	}
}

func TestSaveError(t *testing.T) {
	store := &memStore{fail: true}
	clk := &movingClock{t: time.Date(2026, 12, 8, 7, 0, 0, 0, berlin)}
	published := 0
	s, _ := NewService(store, clk, berlin, func(bus.Topic) { published++ })
	if _, err := s.Toggle("l", "i", "mom"); err == nil {
		t.Fatal("expected the save error")
	}
	if published != 0 {
		t.Error("published despite the error")
	}
}

func TestSaveErrorKeepsMemoryUnchanged(t *testing.T) {
	store := &memStore{fail: true}
	clk := &movingClock{t: time.Date(2026, 12, 8, 7, 0, 0, 0, berlin)}
	s, _ := NewService(store, clk, berlin, nil)
	_, _ = s.Toggle("l", "i", "mom")
	if len(s.Ticked("l")) != 0 {
		t.Error("tick kept in memory although it was not saved")
	}
}
