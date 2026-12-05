package i18n

import (
	"testing"
	"time"
)

func TestItalian(t *testing.T) {
	tr := Italian()
	d := time.Date(2026, 12, 5, 8, 5, 0, 0, time.UTC)
	if got := tr.LongDate(d); got != "sabato 5 dicembre" {
		t.Errorf("LongDate = %q", got)
	}
	if got := Capitalize(tr.LongDate(d)); got != "Sabato 5 dicembre" {
		t.Errorf("Capitalize = %q", got)
	}
	if got := tr.WeekdayShort(d); got != "sab" {
		t.Errorf("WeekdayShort = %q", got)
	}
	if got := Clock(d); got != "08:05" {
		t.Errorf("Clock = %q", got)
	}
	if got := tr.T("in_minutes", 25); got != "tra 25 min" {
		t.Errorf("T = %q", got)
	}
	if got := tr.T("does_not_exist"); got != "does_not_exist" {
		t.Errorf("missing key = %q", got)
	}
	if got := tr.WeatherText(61); got != "Pioggia debole" {
		t.Errorf("WeatherText = %q", got)
	}
	if got := Capitalize("è"); got != "È" {
		t.Errorf("Capitalize of accented letter = %q", got)
	}
}

func TestEveryWMOCodeHasAText(t *testing.T) {
	tr := Italian()
	for _, code := range []int{0, 1, 2, 3, 45, 48, 51, 53, 55, 56, 57, 61, 63, 65, 66, 67, 71, 73, 75, 77, 80, 81, 82, 85, 86, 95, 96, 99} {
		if tr.WeatherText(code) == "" {
			t.Errorf("no text for WMO code %d", code)
		}
	}
}
