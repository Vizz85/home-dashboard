package datelists

import (
	"encoding/json"
	"errors"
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

type movingClock struct{ t time.Time }

func (c *movingClock) Now() time.Time { return c.t }

func dt(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, berlin) }

func TestCreateShowDelete(t *testing.T) {
	store := &memStore{}
	clk := &movingClock{t: dt(8, 10, 0)}
	published := 0
	s, err := NewService(store, clk, berlin, func(bus.Topic) { published++ })
	if err != nil {
		t.Fatal(err)
	}

	l, err := s.Create(Input{Name: "Compleanno di Luca", Date: "2026-12-12", From: "14:00", Items: "Regalo\n\n Biglietto \nRegalo"}, "mom")
	if err != nil {
		t.Fatal(err)
	}
	if l.To != "24:00" || len(l.Items) != 2 || l.Items[1] != "Biglietto" || l.CreatedBy != "mom" || published != 1 {
		t.Errorf("created = %+v (published %d)", l, published)
	}
	day, err := s.Create(Input{Name: "Spesa", Date: "2026-12-08", Items: "Latte"}, "dad")
	if err != nil {
		t.Fatal(err)
	}

	if got := s.Coming(); len(got) != 2 || got[0].ID != day.ID {
		t.Errorf("coming = %+v", got)
	}
	// Today, all day: active and tickable.
	if got := s.Active(); len(got) != 1 || got[0].Key != "date@"+day.ID || got[0].Items[0].Text != "Latte" {
		t.Errorf("active = %+v", got)
	}
	// On the 12th the birthday list appears at 14:00 only.
	clk.t = dt(12, 13, 59)
	if len(s.Active()) != 0 || len(s.Upcoming()) != 1 {
		t.Errorf("before 14:00: active %v, upcoming %v", s.Active(), s.Upcoming())
	}
	clk.t = dt(12, 14, 0)
	if len(s.Active()) != 1 {
		t.Error("not active at 14:00")
	}
	if got := s.Preview(dt(12, 0, 0)); len(got) != 1 || got[0].Name != "Compleanno di Luca" {
		t.Errorf("preview = %+v", got)
	}

	// Survives a restart; old lists are dropped a week after their day.
	s2, _ := NewService(store, clk, berlin, nil)
	if len(s2.Coming()) != 1 {
		t.Errorf("coming after restart = %+v", s2.Coming())
	}
	clk.t = dt(19, 9, 0)
	s3, _ := NewService(store, clk, berlin, nil)
	if len(s3.lists) != 1 || s3.lists[0].Name != "Compleanno di Luca" {
		t.Errorf("after a week: %+v", s3.lists)
	}

	if err := s3.Delete(l.ID); err != nil {
		t.Fatal(err)
	}
	if len(s3.lists) != 0 {
		t.Error("not deleted")
	}
	if err := s3.Delete("nope"); err != nil {
		t.Error(err)
	}
}

func TestValidation(t *testing.T) {
	clk := &movingClock{t: dt(8, 10, 0)}
	s, _ := NewService(&memStore{}, clk, berlin, nil)
	for name, in := range map[string]Input{
		"no name":   {Date: "2026-12-09", Items: "x"},
		"bad date":  {Name: "x", Date: "9.12.2026", Items: "x"},
		"past":      {Name: "x", Date: "2026-12-07", Items: "x"},
		"no items":  {Name: "x", Date: "2026-12-09", Items: "\n \n"},
		"bad time":  {Name: "x", Date: "2026-12-09", From: "7", Items: "x"},
		"end first": {Name: "x", Date: "2026-12-09", From: "18:00", To: "08:00", Items: "x"},
		"from 24":   {Name: "x", Date: "2026-12-09", From: "24:00", Items: "x"},
		"long item": {Name: "x", Date: "2026-12-09", Items: string(make([]rune, 81))},
	} {
		if _, err := s.Create(in, "mom"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := s.Create(Input{Name: "ok", Date: "2026-12-08", Items: "x"}, "mom"); err != nil {
		t.Errorf("today: %v", err)
	}
}
