// Package lists models list templates: routines and checklists that are
// generated from a trigger and contain items with optional conditions.
//
// template.go covers parsing and validation, used by `home-dashboard
// validate` in the configuration repository's CI; engine.go decides which
// lists are active at a given moment.
package lists

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// SchemaVersion is the template format this build understands.
const SchemaVersion = 1

// Weekdays in the order used by the configuration files.
var Weekdays = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

// Template is one file in lists/ of the configuration repository.
type Template struct {
	ID      string // file name without extension
	Schema  int    `toml:"schema"`
	Name    string `toml:"name"`
	Person  string `toml:"person"`
	Icon    string `toml:"icon"`
	Trigger Trigger
	Items   []Item
}

// Trigger decides when a list appears.
type Trigger struct {
	Type       string   `toml:"type"` // schedule | event | date
	Days       []string `toml:"days"`
	From       string   `toml:"from"`
	To         string   `toml:"to"`
	PausedBy   Names    `toml:"paused_by"`
	Keyword    string   `toml:"keyword"`
	ShowBefore string   `toml:"show_before"`
	Calendar   string   `toml:"calendar"`
	Date       string   `toml:"date"`
}

// Names is a list of ids that may be written as a single string
// (paused_by = "holidays") or as a list (paused_by = ["holidays", "public"]).
type Names []string

// UnmarshalTOML implements toml.Unmarshaler.
func (n *Names) UnmarshalTOML(v any) error {
	switch x := v.(type) {
	case string:
		*n = Names{x}
		return nil
	case []any:
		out := make(Names, 0, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return fmt.Errorf("expected a string or a list of strings")
			}
			out = append(out, s)
		}
		*n = out
		return nil
	}
	return fmt.Errorf("expected a string or a list of strings")
}

// Item is one line of a list.
type Item struct {
	Text string
	Icon string
	When *Condition // nil means always
}

// Condition is a node of the condition tree attached to an item.
type Condition struct {
	Type     string
	Days     []string
	Keyword  string
	Calendar string
	Params   map[string]any // remaining parameters (e.g. for weather)
	Of       []*Condition   // children of all / any / not
}

// rawTemplate is the TOML shape before conditions are interpreted.
type rawTemplate struct {
	Schema  int     `toml:"schema"`
	Name    string  `toml:"name"`
	Person  string  `toml:"person"`
	Icon    string  `toml:"icon"`
	Trigger Trigger `toml:"trigger"`
	Items   []struct {
		Text string         `toml:"text"`
		Icon string         `toml:"icon"`
		When map[string]any `toml:"when"`
	} `toml:"items"`
}

// LoadDir reads every *.toml file in dir. Files that cannot be parsed are
// reported as errors keyed by file name.
func LoadDir(dir string) ([]Template, map[string]error) {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.toml"))
	sort.Strings(paths)
	var out []Template
	failed := map[string]error{}
	for _, path := range paths {
		t, err := LoadFile(path)
		if err != nil {
			failed[filepath.Base(path)] = err
			continue
		}
		out = append(out, t)
	}
	return out, failed
}

// LoadFile parses one template file.
func LoadFile(path string) (Template, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Template{}, err
	}
	var raw rawTemplate
	if _, err := toml.Decode(string(b), &raw); err != nil {
		return Template{}, err
	}
	t := Template{
		ID:      strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
		Schema:  raw.Schema,
		Name:    raw.Name,
		Person:  raw.Person,
		Icon:    raw.Icon,
		Trigger: raw.Trigger,
	}
	for i, it := range raw.Items {
		item := Item{Text: it.Text, Icon: it.Icon}
		if it.When != nil {
			c, err := parseCondition(it.When)
			if err != nil {
				return Template{}, fmt.Errorf("items[%d].when: %w", i, err)
			}
			item.When = c
		}
		t.Items = append(t.Items, item)
	}
	return t, nil
}

func parseCondition(m map[string]any) (*Condition, error) {
	c := &Condition{Params: map[string]any{}}
	for k, v := range m {
		switch k {
		case "type":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("type must be a string")
			}
			c.Type = s
		case "days":
			days, err := stringList(v)
			if err != nil {
				return nil, fmt.Errorf("days: %w", err)
			}
			c.Days = days
		case "keyword":
			s, _ := v.(string)
			c.Keyword = s
		case "calendar":
			s, _ := v.(string)
			c.Calendar = s
		case "of":
			children, err := parseChildren(v)
			if err != nil {
				return nil, err
			}
			c.Of = children
		default:
			c.Params[k] = v
		}
	}
	return c, nil
}

func parseChildren(v any) ([]*Condition, error) {
	switch x := v.(type) {
	case map[string]any:
		c, err := parseCondition(x)
		if err != nil {
			return nil, err
		}
		return []*Condition{c}, nil
	case []map[string]any:
		var out []*Condition
		for _, m := range x {
			c, err := parseCondition(m)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, nil
	case []any:
		var out []*Condition
		for _, e := range x {
			m, ok := e.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("of: every element must be a condition")
			}
			c, err := parseCondition(m)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, nil
	}
	return nil, fmt.Errorf("of: expected a condition or a list of conditions")
}

func stringList(v any) ([]string, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("expected a list of strings")
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		s, ok := e.(string)
		if !ok {
			return nil, fmt.Errorf("expected a list of strings")
		}
		out = append(out, s)
	}
	return out, nil
}

var clockRE = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// Problems collects validation messages for one template.
type Problems struct {
	Errors   []string
	Warnings []string
}

func (p *Problems) errorf(format string, a ...any) {
	p.Errors = append(p.Errors, fmt.Sprintf(format, a...))
}
func (p *Problems) warningf(format string, a ...any) {
	p.Warnings = append(p.Warnings, fmt.Sprintf(format, a...))
}

// Validate checks a template. calendars holds the calendar ids defined in
// settings.toml, used to check references.
func (t Template) Validate(calendars map[string]bool) Problems {
	var p Problems
	if t.Schema != SchemaVersion {
		p.errorf("schema is %d, this version understands %d", t.Schema, SchemaVersion)
	}
	if strings.TrimSpace(t.Name) == "" {
		p.errorf("name is required")
	}
	t.validateTrigger(&p, calendars)
	if len(t.Items) == 0 {
		p.errorf("at least one item is required")
	}
	if t.Icon != "" && !KnownIcon(t.Icon) {
		p.warningf("icon %q is unknown and will not be shown (known: %s)", t.Icon, strings.Join(IconNames(), ", "))
	}
	for i, it := range t.Items {
		if strings.TrimSpace(it.Text) == "" {
			p.errorf("items[%d]: text is required", i)
		}
		if it.Icon != "" && !KnownIcon(it.Icon) {
			p.warningf("items[%d]: icon %q is unknown and will not be shown", i, it.Icon)
		}
		if it.When != nil {
			validateCondition(&p, fmt.Sprintf("items[%d].when", i), it.When, calendars)
		}
	}
	return p
}

func (t Template) validateTrigger(p *Problems, calendars map[string]bool) {
	tr := t.Trigger
	checkWindow := func() {
		if !clockRE.MatchString(tr.From) || !clockRE.MatchString(tr.To) {
			p.errorf("trigger: from and to must be times like 07:30")
		} else if tr.From >= tr.To {
			p.errorf("trigger: from (%s) must be before to (%s)", tr.From, tr.To)
		}
	}
	switch tr.Type {
	case "schedule":
		if len(tr.Days) == 0 {
			p.errorf("trigger.days is required for a schedule")
		}
		checkDays(p, "trigger.days", tr.Days)
		checkWindow()
		for _, id := range tr.PausedBy {
			if !calendars[id] {
				p.errorf("trigger.paused_by: calendar %q is not defined in settings.toml", id)
			}
		}
	case "event":
		if strings.TrimSpace(tr.Keyword) == "" {
			p.errorf("trigger.keyword is required for an event trigger")
		}
		if tr.ShowBefore != "" {
			if d, err := time.ParseDuration(tr.ShowBefore); err != nil || d <= 0 {
				p.errorf("trigger.show_before %q is not a valid duration (e.g. 2h)", tr.ShowBefore)
			}
		}
		if tr.Calendar != "" && !calendars[tr.Calendar] {
			p.errorf("trigger.calendar: calendar %q is not defined in settings.toml", tr.Calendar)
		}
	case "date":
		if _, err := time.Parse("2006-01-02", tr.Date); err != nil {
			p.errorf("trigger.date %q must be a date like 2026-12-23", tr.Date)
		}
		checkWindow()
	case "":
		p.errorf("trigger.type is required (schedule, event or date)")
	default:
		p.errorf("trigger.type %q is unknown (use schedule, event or date)", tr.Type)
	}
}

func validateCondition(p *Problems, path string, c *Condition, calendars map[string]bool) {
	checkCalendar := func() {
		if c.Calendar != "" && !calendars[c.Calendar] {
			p.errorf("%s: calendar %q is not defined in settings.toml", path, c.Calendar)
		}
	}
	switch c.Type {
	case "always":
	case "weekdays", "weekdays-tomorrow":
		if len(c.Days) == 0 {
			p.errorf("%s: days is required", path)
		}
		checkDays(p, path+".days", c.Days)
	case "event-today", "event-tomorrow":
		if strings.TrimSpace(c.Keyword) == "" {
			p.errorf("%s: keyword is required", path)
		}
		checkCalendar()
	case "calendar-today", "calendar-tomorrow":
		if c.Calendar == "" {
			p.errorf("%s: calendar is required", path)
		}
		checkCalendar()
	case "all", "any":
		if len(c.Of) == 0 {
			p.errorf("%s: of must list at least one condition", path)
		}
		for i, child := range c.Of {
			validateCondition(p, fmt.Sprintf("%s.of[%d]", path, i), child, calendars)
		}
	case "not":
		if len(c.Of) != 1 {
			p.errorf("%s: not takes exactly one condition in of", path)
		}
		for i, child := range c.Of {
			validateCondition(p, fmt.Sprintf("%s.of[%d]", path, i), child, calendars)
		}
	case "weather":
		if len(c.Params) == 0 {
			p.errorf("%s: weather needs at least one of %s", path, strings.Join(weatherParams, ", "))
		}
		for k, v := range c.Params {
			if !contains(weatherParams, k) {
				p.errorf("%s: unknown weather parameter %q (use %s)", path, k, strings.Join(weatherParams, ", "))
			} else if _, ok := number(v); !ok {
				p.errorf("%s: %s must be a number", path, k)
			}
		}
	case "":
		p.errorf("%s: type is required", path)
	default:
		p.errorf("%s: unknown condition type %q", path, c.Type)
	}
}

func checkDays(p *Problems, path string, days []string) {
	for _, d := range days {
		valid := false
		for _, w := range Weekdays {
			if d == w {
				valid = true
				break
			}
		}
		if !valid {
			p.errorf("%s: %q is not a valid day (%s)", path, d, strings.Join(Weekdays, " "))
		}
	}
}

// weatherParams are the parameters of a weather condition. They compare with
// today's forecast: the minimum temperature, the maximum temperature and the
// highest probability of precipitation.
var weatherParams = []string{"temperature_below", "temperature_above", "rain_probability_above"}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// number converts a TOML number (int64 or float64) to float64.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}
