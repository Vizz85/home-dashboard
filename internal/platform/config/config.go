// Package config loads settings from the configuration repository
// (home-dashboard-config) and secrets from a separate file on the device.
//
// Keys and values are English; only labels shown on screen are Italian.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// SchemaVersion is the settings format this build understands.
const SchemaVersion = 1

// Duration is a time.Duration written as "10m", "3h", "45s" in TOML.
type Duration struct{ time.Duration }

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return fmt.Errorf("invalid duration %q (use e.g. 30s, 10m, 3h)", string(b))
	}
	d.Duration = v
	return nil
}

// MarshalText implements encoding.TextMarshaler.
func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// Settings mirrors settings.toml in the configuration repository.
type Settings struct {
	Schema    int                 `toml:"schema"`
	Location  Location            `toml:"location"`
	Refresh   Refresh             `toml:"refresh"`
	Display   Display             `toml:"display"`
	Screens   map[string]Screen   `toml:"screens"`
	Calendars map[string]Calendar `toml:"calendars"`
	Users     map[string]User     `toml:"users"`
}

// User is a person who can sign in to the web app. The PIN lives in the
// secrets file under the same key.
type User struct {
	Name string `toml:"name"` // shown in the web app, e.g. "Mamma"
}

// Screen is an optional profile for one physical screen, served at
// /display/<id>. Zero values fall back to [display].
type Screen struct {
	AgendaDays int     `toml:"agenda_days"`
	TextSize   float64 `toml:"text_size"` // multiplier, 1 = default
	// Optional: a tablet running Fully Kiosk with Remote Administration.
	// The server switches its screen on at screen_on and off at screen_off;
	// the password is in the secrets file under [screens.<id>].
	Tablet    string `toml:"tablet"` // host or IP, port 2323 by default
	ScreenOn  string `toml:"screen_on"`
	ScreenOff string `toml:"screen_off"`
}

// Location is used for the weather forecast and the local time zone.
type Location struct {
	Latitude  float64 `toml:"latitude"`
	Longitude float64 `toml:"longitude"`
	Timezone  string  `toml:"timezone"`
}

// Refresh holds polling intervals.
type Refresh struct {
	Calendars Duration `toml:"calendars"`
	Weather   Duration `toml:"weather"`
	Config    Duration `toml:"config"`
}

// Display holds screen behaviour.
type Display struct {
	PhotoInterval  Duration `toml:"photo_interval"`
	UpcomingWindow Duration `toml:"upcoming_window"`
	AgendaDays     int      `toml:"agenda_days"`
}

// Calendar describes one family calendar. Its URL lives in the secrets file
// under the same key.
type Calendar struct {
	Label string `toml:"label"`
	Color string `toml:"color"`
	Show  *bool  `toml:"show"`
}

// Visible reports whether the calendar appears in the agenda (default true).
func (c Calendar) Visible() bool { return c.Show == nil || *c.Show }

// Colors are the calendar colors the display knows how to draw.
var Colors = []string{"blue", "green", "orange", "purple", "red", "teal", "yellow", "gray"}

// Problems collects validation results. Errors block startup and fail CI;
// warnings are printed but accepted.
type Problems struct {
	Errors   []string
	Warnings []string
}

// Err returns a single error describing all errors, or nil.
func (p Problems) Err() error {
	if len(p.Errors) == 0 {
		return nil
	}
	return errors.New(strings.Join(p.Errors, "; "))
}

func (p *Problems) errorf(format string, a ...any) {
	p.Errors = append(p.Errors, fmt.Sprintf(format, a...))
}
func (p *Problems) warningf(format string, a ...any) {
	p.Warnings = append(p.Warnings, fmt.Sprintf(format, a...))
}

// Merge appends other problems, prefixing them with a file name.
func (p *Problems) Merge(prefix string, other Problems) {
	for _, e := range other.Errors {
		p.Errors = append(p.Errors, prefix+": "+e)
	}
	for _, w := range other.Warnings {
		p.Warnings = append(p.Warnings, prefix+": "+w)
	}
}

// LoadSettings reads and validates settings.toml from the config directory.
func LoadSettings(dir string) (Settings, Problems, error) {
	path := filepath.Join(dir, "settings.toml")
	var s Settings
	md, err := toml.DecodeFile(path, &s)
	if err != nil {
		return s, Problems{}, fmt.Errorf("read %s: %w", path, err)
	}
	s.applyDefaults()
	p := s.Validate()
	for _, key := range md.Undecoded() {
		p.warningf("unknown key %q (ignored)", key.String())
	}
	return s, p, nil
}

func (s *Settings) applyDefaults() {
	if s.Location.Timezone == "" {
		s.Location.Timezone = "Europe/Berlin"
	}
	if s.Refresh.Calendars.Duration == 0 {
		s.Refresh.Calendars.Duration = 10 * time.Minute
	}
	if s.Refresh.Weather.Duration == 0 {
		s.Refresh.Weather.Duration = 30 * time.Minute
	}
	if s.Refresh.Config.Duration == 0 {
		s.Refresh.Config.Duration = 5 * time.Minute
	}
	if s.Display.PhotoInterval.Duration == 0 {
		s.Display.PhotoInterval.Duration = 45 * time.Second
	}
	if s.Display.UpcomingWindow.Duration == 0 {
		s.Display.UpcomingWindow.Duration = 3 * time.Hour
	}
	if s.Display.AgendaDays == 0 {
		s.Display.AgendaDays = 2
	}
}

// Validate checks the settings for mistakes.
func (s Settings) Validate() Problems {
	var p Problems
	if s.Schema != SchemaVersion {
		p.errorf("schema is %d, this version understands %d", s.Schema, SchemaVersion)
	}
	if _, err := time.LoadLocation(s.Location.Timezone); err != nil {
		p.errorf("location.timezone %q is not a known time zone", s.Location.Timezone)
	}
	if s.Location.Latitude == 0 && s.Location.Longitude == 0 {
		p.warningf("location.latitude/longitude not set: the weather forecast will be wrong")
	}
	if s.Location.Latitude < -90 || s.Location.Latitude > 90 {
		p.errorf("location.latitude %v out of range", s.Location.Latitude)
	}
	if s.Location.Longitude < -180 || s.Location.Longitude > 180 {
		p.errorf("location.longitude %v out of range", s.Location.Longitude)
	}
	if s.Refresh.Calendars.Duration < time.Minute {
		p.errorf("refresh.calendars must be at least 1m")
	}
	if s.Refresh.Weather.Duration < 10*time.Minute {
		p.errorf("refresh.weather must be at least 10m")
	}
	if s.Display.AgendaDays < 1 || s.Display.AgendaDays > 7 {
		p.errorf("display.agenda_days must be between 1 and 7")
	}
	for _, id := range s.ScreenIDs() {
		sc := s.Screens[id]
		if !screenIDRE.MatchString(id) || id == "fragments" {
			p.errorf("screens.%s: id must be lowercase letters, digits and dashes (and not \"fragments\")", id)
		}
		if sc.AgendaDays != 0 && (sc.AgendaDays < 1 || sc.AgendaDays > 7) {
			p.errorf("screens.%s: agenda_days must be between 1 and 7", id)
		}
		if sc.TextSize != 0 && (sc.TextSize < 0.5 || sc.TextSize > 2) {
			p.errorf("screens.%s: text_size must be between 0.5 and 2", id)
		}
		if sc.Tablet != "" {
			for k, v := range map[string]string{"screen_on": sc.ScreenOn, "screen_off": sc.ScreenOff} {
				if _, err := time.Parse("15:04", v); err != nil || len(v) != 5 {
					p.errorf("screens.%s: %s must be HH:MM when tablet is set", id, k)
				}
			}
		} else if sc.ScreenOn != "" || sc.ScreenOff != "" {
			p.warningf("screens.%s: screen_on/screen_off are ignored without tablet", id)
		}
	}
	if len(s.Calendars) == 0 {
		p.warningf("no calendars configured")
	}
	for _, id := range s.CalendarIDs() {
		c := s.Calendars[id]
		if c.Label == "" {
			p.errorf("calendars.%s: label is required", id)
		}
		if c.Color != "" && !contains(Colors, c.Color) {
			p.errorf("calendars.%s: unknown color %q (use one of %s)", id, c.Color, strings.Join(Colors, ", "))
		}
	}
	for _, id := range s.UserIDs() {
		if !screenIDRE.MatchString(id) {
			p.errorf("users.%s: id must be lowercase letters, digits and dashes", id)
		}
		if s.Users[id].Name == "" {
			p.errorf("users.%s: name is required", id)
		}
	}
	return p
}

var screenIDRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ScreenIDs returns the screen keys in a stable order.
func (s Settings) ScreenIDs() []string {
	ids := make([]string, 0, len(s.Screens))
	for id := range s.Screens {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// UserIDs returns the user keys in a stable order.
func (s Settings) UserIDs() []string {
	ids := make([]string, 0, len(s.Users))
	for id := range s.Users {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// CalendarIDs returns the calendar keys in a stable order.
func (s Settings) CalendarIDs() []string {
	ids := make([]string, 0, len(s.Calendars))
	for id := range s.Calendars {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// TimeLocation returns the configured time zone (validated beforehand).
func (s Settings) TimeLocation() *time.Location {
	loc, err := time.LoadLocation(s.Location.Timezone)
	if err != nil {
		return time.Local
	}
	return loc
}

// Secrets mirrors /etc/home-dashboard/secrets.toml. It never lives in a
// repository.
type Secrets struct {
	Calendars map[string]CalendarSecret `toml:"calendars"`
	Users     map[string]UserSecret     `toml:"users"`
	Screens   map[string]ScreenSecret   `toml:"screens"`
}

// ScreenSecret holds the Fully Kiosk Remote Administration password.
type ScreenSecret struct {
	FullyPassword string `toml:"fully_password"`
}

// UserSecret holds the PIN of one web app user.
type UserSecret struct {
	PIN string `toml:"pin"`
}

var pinRE = regexp.MustCompile(`^[0-9]{4,8}$`)

// CalendarSecret holds the private ICS address of one calendar.
type CalendarSecret struct {
	URL string `toml:"url"`
}

// LoadSecrets reads the secrets file. It warns when every user on the system
// can read it; group access is fine (on the Pi the file is root:home-dashboard 0640).
func LoadSecrets(path string) (Secrets, Problems, error) {
	var s Secrets
	var p Problems
	info, err := os.Stat(path)
	if err != nil {
		return s, p, fmt.Errorf("secrets file: %w", err)
	}
	if info.Mode().Perm()&0o007 != 0 {
		p.warningf("%s is readable by every user; use chmod 640 or 600", path)
	}
	if _, err := toml.DecodeFile(path, &s); err != nil {
		return s, p, fmt.Errorf("read %s: %w", path, err)
	}
	ids := make([]string, 0, len(s.Users))
	for id := range s.Users {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !pinRE.MatchString(s.Users[id].PIN) {
			p.warningf("users.%s: pin must be 4 to 8 digits; this user cannot sign in", id)
			s.Users[id] = UserSecret{} // never accept a malformed PIN
		}
	}
	return s, p, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
