package lists

import "sort"

// icons maps the icon names allowed in list templates to emoji. Emoji keep the
// set easy to extend and are readable for children who cannot read yet; the
// Pi needs the fonts-noto-color-emoji package to show them.
var icons = map[string]string{
	"backpack":   "🎒",
	"ball":       "⚽",
	"bag":        "👜",
	"bath":       "🛁",
	"bed":        "🛏️",
	"bike":       "🚲",
	"book":       "📚",
	"box":        "🧸",
	"bread":      "🥪",
	"calendar":   "📅",
	"car":        "🚗",
	"cup":        "🥣",
	"door":       "🚪",
	"gift":       "🎁",
	"glasses":    "👓",
	"hairbrush":  "💇",
	"hat":        "🧢",
	"helmet":     "⛑️",
	"jacket":     "🧥",
	"key":        "🔑",
	"light":      "💡",
	"medicine":   "💊",
	"moon":       "🌙",
	"music":      "🎵",
	"pajamas":    "🛌",
	"pencil":     "✏️",
	"phone":      "📱",
	"recycle":    "♻️",
	"scarf":      "🧣",
	"shirt":      "👕",
	"shoe":       "👟",
	"sun":        "☀️",
	"suitcase":   "🧳",
	"toilet":     "🚽",
	"toothbrush": "🪥",
	"trash":      "🗑️",
	"umbrella":   "☂️",
	"wash":       "🧼",
	"water":      "💧",
	"wave":       "🏊",
}

// KnownIcon reports whether name can be used as an icon.
func KnownIcon(name string) bool {
	_, ok := icons[name]
	return ok
}

// Icon returns the emoji for name, or "" when the name is unknown.
func Icon(name string) string { return icons[name] }

// IconNames lists the known icon names, sorted.
func IconNames() []string {
	out := make([]string, 0, len(icons))
	for k := range icons {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
