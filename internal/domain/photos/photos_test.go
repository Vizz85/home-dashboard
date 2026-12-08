package photos

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

type memStore struct{ data []byte }

func (m *memStore) Load(v any) error {
	if m.data == nil {
		return nil
	}
	return json.Unmarshal(m.data, v)
}

func (m *memStore) Save(v any) error {
	b, err := json.Marshal(v)
	m.data = b
	return err
}

type fakeProc struct{ fail bool }

func (f fakeProc) Process(data []byte) (Processed, error) {
	if f.fail {
		return Processed{}, errors.New("not an image")
	}
	return Processed{Display: []byte("D" + string(data)), Thumb: []byte("T"), Width: 2560, Height: 1600, Format: "jpeg"}, nil
}

type movingClock struct{ t time.Time }

func (c *movingClock) Now() time.Time { return c.t }

func TestAddListHideDelete(t *testing.T) {
	dir := t.TempDir()
	store := &memStore{}
	clk := &movingClock{t: time.Date(2026, 12, 8, 10, 0, 0, 0, berlin)}
	var topics []bus.Topic
	s, err := NewService(dir, fakeProc{}, store, clk, berlin, func(tp bus.Topic) { topics = append(topics, tp) })
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for i := 0; i < 5; i++ {
		clk.t = clk.t.Add(time.Minute)
		p, err := s.Add([]byte{byte('a' + i)}, "mom")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	if len(topics) != 5 || topics[0] != TopicPhotos {
		t.Errorf("topics = %v", topics)
	}
	if all := s.All(); len(all) != 5 || all[0].ID != ids[4] {
		t.Errorf("all = %+v", all)
	}
	path, err := s.Path(ids[0], Display)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "Da" {
		t.Errorf("display file = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "original", ids[0]+".jpg")); err != nil {
		t.Errorf("original missing: %v", err)
	}

	// Today's order is stable and differs from tomorrow's (for 5 photos it
	// almost surely does; the ids are random, so only check stability).
	first, second := s.Slideshow(), s.Slideshow()
	for i := range first {
		if first[i].ID != second[i].ID {
			t.Fatal("order changes within the day")
		}
	}

	if err := s.SetHidden(ids[1], true); err != nil {
		t.Fatal(err)
	}
	if s.Count() != 4 || len(s.Slideshow()) != 4 {
		t.Errorf("hidden photo still in the slideshow")
	}

	// The index survives a restart.
	s2, _ := NewService(dir, fakeProc{}, store, clk, berlin, nil)
	if len(s2.All()) != 5 || s2.Count() != 4 {
		t.Errorf("after restart: %d photos, %d visible", len(s2.All()), s2.Count())
	}

	if err := s2.Delete(ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("display file not removed")
	}
	if _, err := s2.Path(ids[0], Display); !errors.Is(err, ErrNotFound) {
		t.Error("deleted photo still served")
	}
	if err := s2.Delete(ids[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete = %v", err)
	}
}

func TestPathRejectsTricks(t *testing.T) {
	s, _ := NewService(t.TempDir(), fakeProc{}, &memStore{}, &movingClock{}, berlin, nil)
	for _, id := range []string{"../secrets", "0123456789abcdef/../x", ""} {
		if _, err := s.Path(id, Display); err == nil {
			t.Errorf("path %q accepted", id)
		}
	}
	if _, err := s.Path("0123456789abcdef", "original"); err == nil {
		t.Error("originals must not be served")
	}
}

func TestProcessingErrorStoresNothing(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewService(dir, fakeProc{fail: true}, &memStore{}, &movingClock{}, berlin, nil)
	if _, err := s.Add([]byte("x"), "mom"); err == nil {
		t.Fatal("expected an error")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "display"))
	if len(s.All()) != 0 || len(entries) != 0 {
		t.Error("something was stored")
	}
}
