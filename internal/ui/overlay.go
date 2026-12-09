package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Overlay composites box over base at (x, y) while preserving surrounding ANSI
// styled cells from base (matching navi's modal/context-menu overlay behavior).
func Overlay(base, box string, x, y, width, height int) string {
	baseLines := strings.Split(base, "\n")
	for len(baseLines) < height {
		baseLines = append(baseLines, "")
	}
	boxLines := strings.Split(box, "\n")
	bw := lipgloss.Width(box)

	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if width > 0 && x+bw > width {
		x = max(width-bw, 0)
	}
	if height > 0 && y+len(boxLines) > height {
		y = max(height-len(boxLines), 0)
	}

	for i, bl := range boxLines {
		row := y + i
		if row < 0 || row >= len(baseLines) {
			continue
		}
		orig := baseLines[row]
		left := ansi.Cut(orig, 0, x)
		if lw := ansi.StringWidth(left); lw < x {
			left += strings.Repeat(" ", x-lw)
		}
		right := ""
		if width > x+bw {
			right = ansi.Cut(orig, x+bw, width)
		}
		baseLines[row] = left + "\x1b[0m" + bl + "\x1b[0m" + right
	}

	if height > 0 && len(baseLines) > height {
		baseLines = baseLines[:height]
	}
	return strings.Join(baseLines, "\n")
}

// OverlayCentered composites box centered over base.
func OverlayCentered(base, box string, width, height int) string {
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	x := max((width-bw)/2, 0)
	y := max((height-bh)/2, 0)
	return Overlay(base, box, x, y, width, height)
}
