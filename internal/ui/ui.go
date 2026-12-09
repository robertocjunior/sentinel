// Package ui holds the shared styles (aligned with navi) and terminal-safe
// rendering helpers.
package ui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// DefaultAccent matches navi's factory accent color.
const (
	DefaultAccent   = "#3582BD"
	DefaultSelected = "#1F4E73"
	ColorMuted      = "#888888"
	ColorDim        = "#5A5A5A"
	ColorGood       = "#04B575"
	ColorWarn       = "#E5C07B"
	ColorErr        = "#FF5F5F"
	ColorWhite      = "#FFFFFF"
	ColorText       = "#E2E6EB"
	ColorSubText    = "#9AA5B1"
	ColorDarkBg     = "#2A2F36"
	ColorBarBg      = "#1C2128"
	ColorBorder     = "#3A414A"
)

// Theme holds lipgloss styles bound to a session renderer so colors render
// accurately across concurrent SSH clients.
type Theme struct {
	R           *lipgloss.Renderer
	Title       lipgloss.Style
	TopBar      lipgloss.Style
	SubBar      lipgloss.Style
	PaneTitle   lipgloss.Style
	PaneTitleOn lipgloss.Style
	Help        lipgloss.Style
	Selected    lipgloss.Style
	SelectedDim lipgloss.Style
	Hover       lipgloss.Style
	Button      lipgloss.Style
	ButtonPri   lipgloss.Style
	ButtonErr   lipgloss.Style
	ButtonOff   lipgloss.Style
	ActionLink  lipgloss.Style
	ErrStyle    lipgloss.Style
	GoodStyle   lipgloss.Style
	WarnStyle   lipgloss.Style
	Muted       lipgloss.Style
	Border      lipgloss.Style
	BorderAct   lipgloss.Style
	StatusBar   lipgloss.Style
}

// NewTheme builds a session-scoped Theme using navi's clean color palette.
func NewTheme(r *lipgloss.Renderer) Theme {
	if r == nil {
		r = lipgloss.DefaultRenderer()
	}
	return Theme{
		R:           r,
		Title:       r.NewStyle().Bold(true).Foreground(lipgloss.Color(ColorWhite)).Background(lipgloss.Color(DefaultAccent)).Padding(0, 1),
		TopBar:      r.NewStyle().Foreground(lipgloss.Color(ColorText)).Background(lipgloss.Color(ColorBarBg)),
		SubBar:      r.NewStyle().Foreground(lipgloss.Color(ColorSubText)),
		PaneTitle:   r.NewStyle().Bold(true).Foreground(lipgloss.Color(ColorMuted)),
		PaneTitleOn: r.NewStyle().Bold(true).Foreground(lipgloss.Color(DefaultAccent)),
		Help:        r.NewStyle().Foreground(lipgloss.Color(ColorMuted)),
		Selected:    r.NewStyle().Foreground(lipgloss.Color(ColorWhite)).Background(lipgloss.Color(DefaultSelected)).Bold(true),
		SelectedDim: r.NewStyle().Foreground(lipgloss.Color(ColorText)).Background(lipgloss.Color("#25303C")),
		Hover:       r.NewStyle().Foreground(lipgloss.Color(ColorWhite)).Background(lipgloss.Color("#2A3B4C")),
		Button:      r.NewStyle().Foreground(lipgloss.Color(ColorWhite)).Background(lipgloss.Color(ColorGood)).Padding(0, 1).Bold(true),
		ButtonPri:   r.NewStyle().Foreground(lipgloss.Color(ColorWhite)).Background(lipgloss.Color(DefaultAccent)).Padding(0, 1).Bold(true),
		ButtonErr:   r.NewStyle().Foreground(lipgloss.Color(ColorWhite)).Background(lipgloss.Color("#B83B3B")).Padding(0, 1).Bold(true),
		ButtonOff:   r.NewStyle().Foreground(lipgloss.Color(ColorSubText)).Background(lipgloss.Color(ColorDarkBg)).Padding(0, 1),
		ActionLink:  r.NewStyle().Foreground(lipgloss.Color(ColorSubText)).Padding(0, 1),
		ErrStyle:    r.NewStyle().Foreground(lipgloss.Color(ColorErr)).Bold(true),
		GoodStyle:   r.NewStyle().Foreground(lipgloss.Color(ColorGood)).Bold(true),
		WarnStyle:   r.NewStyle().Foreground(lipgloss.Color(ColorWarn)).Bold(true),
		Muted:       r.NewStyle().Foreground(lipgloss.Color(ColorMuted)),
		Border:      r.NewStyle().Foreground(lipgloss.Color(ColorBorder)),
		BorderAct:   r.NewStyle().Foreground(lipgloss.Color(DefaultAccent)),
		StatusBar:   r.NewStyle().Foreground(lipgloss.Color(ColorSubText)).Background(lipgloss.Color(ColorBarBg)),
	}
}

// Sanitize strips dangerous characters from untrusted text (service names,
// display names, WinRM stderr, server labels) before it reaches the terminal,
// preventing ANSI/OSC/CSI/Bidi terminal injection.
func Sanitize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029:
			b.WriteRune(' ')
		case r == unicode.ReplacementChar:
			b.WriteRune('?')
		case r == 0x200C || r == 0x200D:
			b.WriteRune(r)
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x180E:
			// drop C0/C1 controls and invisible format characters
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

const maxTruncRunes = 4096

// Truncate cuts s to fit in width visual columns, appending "…" when truncated.
func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if len(s) > maxTruncRunes+8*width {
		n := 0
		for i := range s {
			if n == maxTruncRunes+8*width {
				s = s[:i]
				break
			}
			n++
		}
	}
	if ansi.StringWidth(s) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	return ansi.Truncate(s, width, "…")
}

// PadRight pads s with trailing spaces to exactly width visual columns.
func PadRight(s string, width int) string {
	t := Truncate(s, width)
	w := ansi.StringWidth(t)
	if w >= width {
		return t
	}
	return t + strings.Repeat(" ", width-w)
}
