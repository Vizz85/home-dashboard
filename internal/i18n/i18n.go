// Package i18n holds the texts shown on screen. Only Italian exists today;
// another language is another TOML file with the same keys.
package i18n

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

//go:embed it.toml
var italian string

// Translator formats texts and dates for one language.
type Translator struct {
	Weekdays      []string          `toml:"weekdays"`
	WeekdaysShort []string          `toml:"weekdays_short"`
	Months        []string          `toml:"months"`
	UI            map[string]string `toml:"ui"`
	Weather       map[string]string `toml:"weather"`
}

// Italian returns the Italian translator. It panics if the embedded file is
// broken, which the tests catch.
func Italian() *Translator {
	var t Translator
	if _, err := toml.Decode(italian, &t); err != nil {
		panic(fmt.Sprintf("i18n: it.toml: %v", err))
	}
	if len(t.Weekdays) != 7 || len(t.WeekdaysShort) != 7 || len(t.Months) != 12 {
		panic("i18n: it.toml: wrong number of weekdays or months")
	}
	return &t
}

// T returns the text for key, formatted with args. Unknown keys return the
// key itself so a missing translation is visible but not fatal.
func (t *Translator) T(key string, args ...any) string {
	s, ok := t.UI[key]
	if !ok {
		return key
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Weekday returns the full weekday name, e.g. "sabato".
func (t *Translator) Weekday(d time.Time) string { return t.Weekdays[d.Weekday()] }

// WeekdayShort returns the short weekday name, e.g. "sab".
func (t *Translator) WeekdayShort(d time.Time) string { return t.WeekdaysShort[d.Weekday()] }

// LongDate formats e.g. "sabato 5 dicembre".
func (t *Translator) LongDate(d time.Time) string {
	return fmt.Sprintf("%s %d %s", t.Weekday(d), d.Day(), t.Months[d.Month()-1])
}

// Capitalize upper-cases the first letter ("sabato" → "Sabato").
func Capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// Clock formats a time as 24-hour "08:30".
func Clock(d time.Time) string { return d.Format("15:04") }

// WeatherText describes a WMO weather code, e.g. "Pioggia debole".
func (t *Translator) WeatherText(code int) string {
	if s, ok := t.Weather[strconv.Itoa(code)]; ok {
		return s
	}
	return ""
}
