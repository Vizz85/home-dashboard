package webapp

import (
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Vizz85/home-dashboard/internal/domain/agenda"
	"github.com/Vizz85/home-dashboard/internal/domain/datelists"
	"github.com/Vizz85/home-dashboard/internal/domain/lists"
	"github.com/Vizz85/home-dashboard/internal/domain/screenpower"
	"github.com/Vizz85/home-dashboard/internal/i18n"
	"github.com/Vizz85/home-dashboard/internal/platform/sysinfo"
	"github.com/Vizz85/home-dashboard/internal/web/auth"
)

type listView struct {
	Key      string
	Name     string
	Icon     string
	Subtitle string
	Done     int
	Total    int
	Complete bool
	Items    []itemView
}

type itemView struct {
	Text   string
	Icon   string
	Ticked bool
	By     string // "Mamma, 07:12"
}

func (h *Handler) userNames() map[string]string {
	names := map[string]string{}
	for _, u := range h.Auth.Users() {
		names[u.ID] = u.Name
	}
	return names
}

// datedWhen formats "sabato 12 dicembre, dalle 14:00".
func (h *Handler) datedWhen(l datelists.List) string {
	tr := h.Translator
	when := l.Date
	if d, err := time.ParseInLocation("2006-01-02", l.Date, h.Location); err == nil {
		when = i18n.Capitalize(tr.LongDate(d))
	}
	switch {
	case l.From == "00:00" && l.To == "24:00":
		return when
	case l.To == "24:00":
		return when + ", " + tr.T("from", l.From)
	case l.From == "00:00":
		return when + ", " + tr.T("until", l.To)
	default:
		return when + ", " + tr.T("when_window", l.From, l.To)
	}
}

func (h *Handler) listViews() []listView {
	names := h.userNames()
	var out []listView
	for _, l := range h.Lists.Upcoming() {
		lv := listView{Key: l.Key, Name: l.Name, Icon: lists.Icon(l.Icon), Total: len(l.Items)}
		if l.Event != nil {
			lv.Subtitle = h.Translator.T("list_event", l.Event.Title, i18n.Clock(l.Event.Start.In(h.Location)))
		} else if u := l.Until.In(h.Location); u.Equal(agenda.StartOfDay(u)) {
			lv.Subtitle = h.Translator.T("all_day")
		} else if !l.Until.IsZero() {
			lv.Subtitle = h.Translator.T("until", i18n.Clock(u))
		}
		ticked := h.Ticks.Ticked(l.Key)
		for _, it := range l.Items {
			iv := itemView{Text: it.Text, Icon: lists.Icon(it.Icon)}
			if tk, ok := ticked[it.Text]; ok {
				iv.Ticked = true
				name := names[tk.By]
				if name == "" {
					name = tk.By
				}
				iv.By = name + ", " + i18n.Clock(tk.At.In(h.Location))
				lv.Done++
			}
			lv.Items = append(lv.Items, iv)
		}
		lv.Complete = lv.Total > 0 && lv.Done == lv.Total
		out = append(out, lv)
	}
	return out
}

// --- status page ---

type statusData struct {
	Version string
	User    auth.User
	Now     string
	System  []statusRow
	Sources []statusRow
	Logs    []logRow
}

type statusRow struct {
	Label string
	Value string
	Bad   bool
}

type logRow struct {
	Time    string
	Level   string
	Message string
	Attrs   string
	Error   bool
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	now := h.Clock.Now().In(h.Location)
	d := statusData{Version: h.Version, User: u, Now: i18n.Clock(now)}
	tr := h.Translator.T

	d.System = append(d.System,
		statusRow{Label: tr("status_version"), Value: h.Version},
		statusRow{Label: tr("status_uptime"), Value: h.since(h.Started, now)},
	)
	if h.System != nil {
		in := h.System()
		if in.TemperatureC != nil {
			d.System = append(d.System, statusRow{Label: tr("status_temperature"), Value: fmt.Sprintf("%.0f °C", *in.TemperatureC), Bad: *in.TemperatureC >= 70})
		}
		if in.Throttled != nil {
			row := statusRow{Label: tr("status_power"), Value: tr("status_ok")}
			if p := sysinfo.ThrottleProblems(*in.Throttled); len(p) > 0 {
				texts := make([]string, len(p))
				for i, k := range p {
					texts[i] = tr(k)
				}
				row.Value, row.Bad = strings.Join(texts, ", "), true
			}
			d.System = append(d.System, row)
		}
		if in.MemTotalMB > 0 {
			d.System = append(d.System, statusRow{Label: tr("status_memory"), Value: tr("status_free_of", in.MemAvailMB, in.MemTotalMB), Bad: in.MemAvailMB < 100})
		}
		if in.DiskTotalMB > 0 {
			d.System = append(d.System, statusRow{Label: tr("status_disk"), Value: tr("status_free_of", in.DiskFreeMB, in.DiskTotalMB), Bad: in.DiskFreeMB < 500})
		}
	}

	for _, st := range h.Agenda.Status() {
		label := st.CalendarID
		if c, ok := h.Agenda.Calendar(st.CalendarID); ok && c.Label != "" {
			label = c.Label
		}
		d.Sources = append(d.Sources, h.sourceRow(tr("status_calendar", label), st.LastSuccess, st.LastError, now,
			tr("status_events", st.Events)))
	}
	ws := h.Weather.Status()
	d.Sources = append(d.Sources, h.sourceRow(tr("status_weather"), ws.LastSuccess, ws.LastError, now, ""))
	d.Sources = append(d.Sources, statusRow{Label: tr("status_templates"), Value: tr("status_loaded", len(h.Lists.Templates()))})
	d.Sources = append(d.Sources, h.backupRow(now))
	if h.Screens != nil {
		for _, st := range h.Screens() {
			d.Sources = append(d.Sources, h.tabletRow(st, now))
		}
	}

	for _, e := range h.Logs.Recent() {
		d.Logs = append(d.Logs, logRow{
			Time:    h.when(e.Time.In(h.Location), now),
			Level:   e.Level.String(),
			Message: e.Message,
			Attrs:   redact(e.Attrs),
			Error:   e.Level >= slog.LevelError,
		})
	}
	h.render(w, http.StatusOK, "status", d)
}

func (h *Handler) tabletRow(st screenpower.State, now time.Time) statusRow {
	tr := h.Translator.T
	row := statusRow{Label: tr("status_tablet", st.ScreenID)}
	var parts []string
	if in := st.Info; !st.InfoAt.IsZero() {
		if in.ScreenOn != nil {
			if *in.ScreenOn {
				parts = append(parts, tr("tablet_screen_on"))
			} else {
				parts = append(parts, tr("tablet_screen_off"))
			}
		}
		if in.Battery != nil {
			parts = append(parts, tr("tablet_battery", *in.Battery))
			// With battery protection the charge stays between 40 and 60 %.
			if *in.Battery > 85 || *in.Battery < 20 {
				row.Bad = true
			}
		}
		if in.Plugged != nil && !*in.Plugged {
			parts = append(parts, tr("tablet_unplugged"))
			row.Bad = true
		}
	}
	if st.LastCommand != "" {
		parts = append(parts, tr("tablet_last_"+st.LastCommand, h.when(st.LastAt.In(h.Location), now)))
	}
	for _, e := range []string{st.LastError, st.InfoError} {
		if e != "" {
			parts = append(parts, tr("status_last_error", redact(e)))
			row.Bad = true
		}
	}
	if len(parts) == 0 {
		parts = append(parts, tr("status_pending"))
	}
	row.Value = strings.Join(parts, " · ")
	return row
}

// backupStale is how old the last good backup may be before it is flagged:
// one night missed is fine, two are not.
const backupStale = 36 * time.Hour

func (h *Handler) backupRow(now time.Time) statusRow {
	tr := h.Translator.T
	var b BackupStatus
	ok := false
	if h.Backup != nil {
		b, ok = h.Backup()
	}
	if !ok {
		return statusRow{Label: tr("status_backup"), Value: tr("status_backup_off")}
	}
	last, _ := time.Parse(time.RFC3339, b.LastSuccess)
	row := h.sourceRow(tr("status_backup"), last, b.Error, now, "")
	if !last.IsZero() {
		if b.Error == "" && b.File != "" {
			row.Value += " · " + tr("status_megabytes", strings.Replace(fmt.Sprintf("%.1f", float64(b.Bytes)/(1<<20)), ".", ",", 1))
		}
		if now.Sub(last) > backupStale {
			row.Bad = true
		}
	}
	return row
}

func (h *Handler) sourceRow(label string, ok time.Time, lastErr string, now time.Time, extra string) statusRow {
	tr := h.Translator.T
	row := statusRow{Label: label}
	lastErr = redact(lastErr)
	switch {
	case ok.IsZero() && lastErr == "":
		row.Value = tr("status_pending")
	case ok.IsZero():
		row.Value, row.Bad = tr("status_never", lastErr), true
	default:
		row.Value = tr("status_updated", h.when(ok.In(h.Location), now))
		if extra != "" {
			row.Value += " · " + extra
		}
		if lastErr != "" {
			row.Value += " · " + tr("status_last_error", lastErr)
			row.Bad = true
		}
	}
	return row
}

// when formats a time as "07:12" today, otherwise "lun 7 dic 07:12".
func (h *Handler) when(t, now time.Time) string {
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return i18n.Clock(t)
	}
	tr := h.Translator
	return fmt.Sprintf("%s %d %s %s", tr.WeekdayShort(t), t.Day(), tr.Months[t.Month()-1][:3], i18n.Clock(t))
}

// since formats the uptime as "3 g 4 h" or "25 min".
func (h *Handler) since(start, now time.Time) string {
	d := now.Sub(start)
	switch {
	case d < time.Hour:
		return h.Translator.T("duration_minutes", int(d.Minutes()))
	case d < 24*time.Hour:
		return h.Translator.T("duration_hours", int(d.Hours()), int(d.Minutes())%60)
	default:
		return h.Translator.T("duration_days", int(d.Hours())/24, int(d.Hours())%24)
	}
}

var urlRE = regexp.MustCompile(`(https?://[^/\s"']+)[^\s"']*`)

// redact shortens URLs in error messages to their host. Calendar addresses
// are secrets, and query strings only make the page harder to read.
func redact(s string) string {
	return urlRE.ReplaceAllString(s, "$1/…")
}
