package lists

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var calendars = map[string]bool{"holidays": true, "waste": true}

func load(t *testing.T, content string) Template {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tpl, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

func TestValidRoutineWithCompositeCondition(t *testing.T) {
	tpl := load(t, `
schema = 1
name   = "Prima di dormire"
person = "child"

[trigger]
type = "schedule"
days = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"]
from = "19:30"
to   = "20:30"

[[items]]
text = "Lavati i denti"

[[items]]
text = "Prepara lo zaino per domani"

  [items.when]
  type = "all"

  [[items.when.of]]
  type = "weekdays-tomorrow"
  days = ["mon", "tue", "wed", "thu", "fri"]

  [[items.when.of]]
  type = "not"
  of   = { type = "calendar-tomorrow", calendar = "holidays" }

[[items]]
text = "Prepara la borsa di sport"
when = { type = "event-tomorrow", keyword = "#sport" }
`)
	if tpl.ID != "sample" {
		t.Errorf("ID = %q", tpl.ID)
	}
	p := tpl.Validate(calendars)
	if len(p.Errors) > 0 || len(p.Warnings) > 0 {
		t.Fatalf("expected no problems, got %+v", p)
	}
	all := tpl.Items[1].When
	if all.Type != "all" || len(all.Of) != 2 || all.Of[1].Type != "not" || all.Of[1].Of[0].Calendar != "holidays" {
		t.Fatalf("condition tree not parsed as expected: %+v", all)
	}
}

func TestValidateFindsMistakes(t *testing.T) {
	tpl := load(t, `
schema = 1

[trigger]
type      = "schedule"
days      = ["mon", "giov"]
from      = "08:00"
to        = "07:00"
paused_by = "school"

[[items]]
text = ""
when = { type = "event-today" }

[[items]]
text = "Ombrello"
when = { type = "weather", rain_probability_above = 50 }

[[items]]
text = "Sciarpa"
icon = "scarf-xl"
when = { type = "weather", wind_above = 50 }

[[items]]
text = "Boh"
when = { type = "moon-phase" }
`)
	p := tpl.Validate(calendars)
	all := strings.Join(p.Errors, "\n")
	for _, want := range []string{
		"name is required",
		`"giov" is not a valid day`,
		"from (08:00) must be before to (07:00)",
		`calendar "school" is not defined`,
		"items[0]: text is required",
		"items[0].when: keyword is required",
		`unknown condition type "moon-phase"`,
		`unknown weather parameter "wind_above"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing error %q in:\n%s", want, all)
		}
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], `icon "scarf-xl" is unknown`) {
		t.Errorf("expected one icon warning, got %v", p.Warnings)
	}
}

func TestPausedByAcceptsStringOrList(t *testing.T) {
	for _, v := range []string{`"holidays"`, `["holidays", "waste"]`} {
		tpl := load(t, `
schema = 1
name = "x"
[trigger]
type = "schedule"
days = ["mon"]
from = "07:00"
to = "08:00"
paused_by = `+v+`
[[items]]
text = "y"
`)
		if len(tpl.Trigger.PausedBy) == 0 || tpl.Trigger.PausedBy[0] != "holidays" {
			t.Errorf("%s: paused_by = %v", v, tpl.Trigger.PausedBy)
		}
		if p := tpl.Validate(calendars); len(p.Errors) > 0 {
			t.Errorf("%s: %v", v, p.Errors)
		}
	}
}

func TestLoadDirReportsBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.toml"), []byte("schema = 1\nname = \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.toml"), []byte("name = \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tpls, failed := LoadDir(dir)
	if len(tpls) != 1 || tpls[0].ID != "ok" {
		t.Errorf("templates = %+v", tpls)
	}
	if _, ok := failed["broken.toml"]; !ok {
		t.Errorf("broken.toml should fail to parse, failed = %v", failed)
	}
}
