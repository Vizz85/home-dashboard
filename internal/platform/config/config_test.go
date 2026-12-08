package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, dir, name, content string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadSettingsAppliesDefaults(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "settings.toml", `
schema = 1
[location]
latitude = 52.52
longitude = 13.405
[calendars.mom]
label = "Mamma"
color = "green"
[calendars.holidays]
label = "Vacanze"
show = false
`, 0o644)

	s, p, err := LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Err(); err != nil {
		t.Fatalf("unexpected errors: %v", err)
	}
	if s.Refresh.Calendars.Duration != 10*time.Minute {
		t.Errorf("calendars refresh default = %v", s.Refresh.Calendars)
	}
	if s.Location.Timezone != "Europe/Berlin" {
		t.Errorf("timezone default = %q", s.Location.Timezone)
	}
	if s.Calendars["holidays"].Visible() {
		t.Error("holidays should be hidden")
	}
	if !s.Calendars["mom"].Visible() {
		t.Error("mom should be visible by default")
	}
	if got := s.CalendarIDs(); strings.Join(got, ",") != "holidays,mom" {
		t.Errorf("CalendarIDs = %v", got)
	}
}

func TestValidateReportsMistakes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "settings.toml", `
schema = 2
[location]
timezone = "Mars/Olympus"
[refresh]
calendars = "10s"
[calendars.dad]
color = "pink"
[unknown]
x = 1
`, 0o644)

	_, p, err := LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(p.Errors, "\n")
	for _, want := range []string{"schema is 2", "Mars/Olympus", "refresh.calendars", "calendars.dad: label", "unknown color \"pink\""} {
		if !strings.Contains(all, want) {
			t.Errorf("missing error containing %q in:\n%s", want, all)
		}
	}
	warnings := strings.Join(p.Warnings, "\n")
	if !strings.Contains(warnings, "latitude/longitude not set") || !strings.Contains(warnings, `unknown key "unknown.x"`) {
		t.Errorf("unexpected warnings:\n%s", warnings)
	}
}

func TestInvalidDuration(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "settings.toml", "schema = 1\n[refresh]\nweather = \"soon\"\n", 0o644)
	if _, _, err := LoadSettings(dir); err == nil || !strings.Contains(err.Error(), "invalid duration") {
		t.Fatalf("expected duration error, got %v", err)
	}
}

func TestLoadSecretsWarnsOnLoosePermissions(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "secrets.toml", "[calendars.mom]\nurl = \"https://example.com/basic.ics\"\n", 0o644)
	s, p, err := LoadSecrets(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Calendars["mom"].URL != "https://example.com/basic.ics" {
		t.Errorf("url = %q", s.Calendars["mom"].URL)
	}
	if len(p.Warnings) != 1 {
		t.Errorf("expected a permission warning, got %v", p.Warnings)
	}
	// 0640 root:home-dashboard is how install.sh leaves it on the Pi.
	for _, mode := range []os.FileMode{0o600, 0o640} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, p, _ := LoadSecrets(path); len(p.Warnings) != 0 {
			t.Errorf("no warning expected with %o, got %v", mode, p.Warnings)
		}
	}
}

func TestScreens(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "settings.toml", `
schema = 1
[location]
latitude = 48.1
longitude = 11.3
[calendars.mom]
label = "Mamma"
[screens.living-room]
[screens.hallway]
agenda_days = 1
text_size = 1.2
[screens.Bad_Name]
agenda_days = 9
text_size = 3
[screens.fragments]
`, 0o644)
	s, p, err := LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.ScreenIDs(), ","); got != "Bad_Name,fragments,hallway,living-room" {
		t.Errorf("ids = %s", got)
	}
	if s.Screens["hallway"].TextSize != 1.2 {
		t.Errorf("hallway = %+v", s.Screens["hallway"])
	}
	all := strings.Join(p.Errors, "\n")
	for _, want := range []string{
		"screens.Bad_Name: id must be",
		"screens.Bad_Name: agenda_days must be between 1 and 7",
		"screens.Bad_Name: text_size must be between 0.5 and 2",
		"screens.fragments: id must be",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "hallway") || strings.Contains(all, "living-room") {
		t.Errorf("valid screens reported: %s", all)
	}
}

func TestUsers(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "settings.toml", `
schema = 1
[location]
latitude = 48.1
longitude = 11.3
[calendars.mom]
label = "Mamma"
[users.mom]
name = "Mamma"
[users.dad]
name = "Papà"
[users.Nobody]
`, 0o644)
	s, p, err := LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.UserIDs(), ","); got != "Nobody,dad,mom" {
		t.Errorf("ids = %s", got)
	}
	all := strings.Join(p.Errors, "\n")
	if !strings.Contains(all, "users.Nobody: id must be") || !strings.Contains(all, "users.Nobody: name is required") {
		t.Errorf("errors = %s", all)
	}

	path := writeFile(t, dir, "secrets.toml", "[users.mom]\npin = \"1234\"\n[users.dad]\npin = \"12a4\"\n", 0o600)
	sec, p, err := LoadSecrets(path)
	if err != nil {
		t.Fatal(err)
	}
	if sec.Users["mom"].PIN != "1234" || sec.Users["dad"].PIN != "" {
		t.Errorf("pins = %+v", sec.Users)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "users.dad") {
		t.Errorf("warnings = %v", p.Warnings)
	}
}
