package ics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, berlin) }

func parseFixture(t *testing.T, from, to time.Time) []agenda.Event {
	t.Helper()
	f, err := os.Open("testdata/family.ics")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	evs, err := Parse(f, berlin, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func titles(evs []agenda.Event) map[string][]time.Time {
	out := map[string][]time.Time{}
	for _, e := range evs {
		out[e.Title] = append(out[e.Title], e.Start)
	}
	return out
}

func TestSingleAndUTCEvents(t *testing.T) {
	evs := titles(parseFixture(t, day(2026, 12, 5), day(2026, 12, 6)))

	if got := evs["Mercato"]; len(got) != 1 || got[0].Hour() != 10 {
		t.Errorf("Mercato = %v", got)
	}
	// 14:00 UTC is 15:00 in Berlin in winter.
	if got := evs["Videochiamata"]; len(got) != 1 || got[0].In(berlin).Hour() != 15 {
		t.Errorf("Videochiamata = %v", got)
	}
	if _, ok := evs["Festa annullata"]; ok {
		t.Error("cancelled event must not appear")
	}
}

func TestEscapedTextIsDecoded(t *testing.T) {
	for _, e := range parseFixture(t, day(2026, 12, 5), day(2026, 12, 6)) {
		if e.Title == "Mercato" && e.Location != "Piazza, centro" {
			t.Errorf("location = %q", e.Location)
		}
	}
}

func TestRecurrenceWithExdateAndOverride(t *testing.T) {
	// Week of Monday 7 to Sunday 13 December 2026.
	evs := titles(parseFixture(t, day(2026, 12, 7), day(2026, 12, 14)))

	// Tuesday 8 is excluded (EXDATE), Thursday 10 is moved to 17:00.
	if got := evs["Calcio #sport"]; len(got) != 0 {
		t.Errorf("regular Calcio occurrences this week = %v, want none", got)
	}
	moved := evs["Calcio #sport (spostato)"]
	if len(moved) != 1 || moved[0].Hour() != 17 || moved[0].Day() != 10 {
		t.Errorf("moved occurrence = %v", moved)
	}
	// Yoga on Monday 7 is cancelled through an override.
	if got := evs["Yoga"]; len(got) != 0 {
		t.Errorf("Yoga = %v, want cancelled", got)
	}
}

func TestRecurrenceUntil(t *testing.T) {
	evs := titles(parseFixture(t, day(2026, 12, 14), day(2026, 12, 29)))
	got := evs["Yoga"]
	if len(got) != 2 || got[0].Day() != 14 || got[1].Day() != 21 {
		t.Errorf("Yoga until 21 Dec = %v", got)
	}
}

func TestAllDayEvents(t *testing.T) {
	evs := parseFixture(t, day(2026, 12, 21), day(2026, 12, 22))
	var holiday *agenda.Event
	for i := range evs {
		if evs[i].Title == "Vacanze di Natale" {
			holiday = &evs[i]
		}
	}
	if holiday == nil {
		t.Fatal("multi-day all-day event missing")
	}
	if !holiday.AllDay || !holiday.Start.Equal(day(2026, 12, 21)) || !holiday.End.Equal(day(2027, 1, 9)) {
		t.Errorf("holiday = %+v", holiday)
	}

	// Paper collection every two weeks on Tuesday, 29 Dec and 12 Jan excluded.
	paper := titles(parseFixture(t, day(2026, 12, 1), day(2027, 1, 31)))["Papier"]
	var got []string
	for _, d := range paper {
		got = append(got, d.Format("01-02"))
	}
	want := "12-01,12-15,01-26"
	if strings.Join(got, ",") != want {
		t.Errorf("Papier dates = %v, want %s", got, want)
	}
	for _, d := range paper {
		if d.Hour() != 0 || d.Location().String() != "Europe/Berlin" {
			t.Errorf("all-day occurrence not at local midnight: %v", d)
		}
	}
}

func TestRecurrenceKeepsLocalTimeAcrossDST(t *testing.T) {
	// DST ends on 25 October 2026; the run stays at 08:00 local time.
	got := titles(parseFixture(t, day(2026, 10, 1), day(2026, 11, 30)))["Corsa"]
	if len(got) != 3 {
		t.Fatalf("Corsa = %v, want 3 occurrences (COUNT=3)", got)
	}
	for _, d := range got {
		if d.Hour() != 8 {
			t.Errorf("occurrence %v is not at 08:00 local", d)
		}
	}
}

func TestEventsOverHTTP(t *testing.T) {
	body, err := os.ReadFile("testdata/family.ics")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/secret/basic.ics" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	src := New(srv.URL+"/secret/basic.ics", srv.Client(), berlin)
	evs, err := src.Events(context.Background(), day(2026, 12, 5), day(2026, 12, 6))
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) == 0 {
		t.Fatal("no events")
	}

	missing := New(srv.URL+"/secret/other.ics", srv.Client(), berlin)
	_, err = missing.Events(context.Background(), day(2026, 12, 5), day(2026, 12, 6))
	if err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("expected HTTP 404 error, got %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("error message leaks the private path: %v", err)
	}
}

func TestOccurrenceIDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range parseFixture(t, day(2026, 10, 1), day(2027, 2, 1)) {
		if seen[e.ID] {
			t.Errorf("duplicate id %s", e.ID)
		}
		seen[e.ID] = true
	}
}
