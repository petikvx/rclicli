package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// overlayRect returns the top-left position and clamped dimensions of fg
// centered within a width x height area.
func overlayRect(fg string, width, height int) (x, y, fgW, fgH int) {
	fgLines := strings.Split(fg, "\n")
	for _, l := range fgLines {
		if w := lipgloss.Width(l); w > fgW {
			fgW = w
		}
	}
	if fgW > width {
		fgW = width
	}
	fgH = len(fgLines)
	if fgH > height {
		fgH = height
	}
	return (width - fgW) / 2, (height - fgH) / 2, fgW, fgH
}

// clampOverlayPos keeps an fgW x fgH box inside a width x height area.
func clampOverlayPos(x, y, fgW, fgH, width, height int) (int, int) {
	if x+fgW > width {
		x = width - fgW
	}
	if x < 0 {
		x = 0
	}
	if y+fgH > height {
		y = height - fgH
	}
	if y < 0 {
		y = 0
	}
	return x, y
}

// overlayAt draws fg onto bg starting at (x, y), clamped to fit within width x height.
func overlayAt(bg, fg string, x, y, width, height int) string {
	if fg == "" || width <= 0 || height <= 0 {
		return bg
	}
	bgLines := strings.Split(bg, "\n")
	for len(bgLines) < height {
		bgLines = append(bgLines, "")
	}
	if len(bgLines) > height {
		bgLines = bgLines[:height]
	}

	fgLines := strings.Split(fg, "\n")
	_, _, fgW, fgH := overlayRect(fg, width, height)
	if fgW == 0 {
		return strings.Join(bgLines, "\n")
	}
	if len(fgLines) > fgH {
		fgLines = fgLines[:fgH]
	}
	x, y = clampOverlayPos(x, y, fgW, fgH, width, height)
	for i, fl := range fgLines {
		bgLines[y+i] = spliceLine(bgLines[y+i], x, fl, fgW, width)
	}
	return strings.Join(bgLines, "\n")
}

// overlayCenter draws fg in the middle of bg. fg's cells replace the panels
// underneath, including spaces, so the dialog is a solid box and the lists
// stay visible around it.
func overlayCenter(bg, fg string, width, height int) string {
	x, y, _, _ := overlayRect(fg, width, height)
	return overlayAt(bg, fg, x, y, width, height)
}

// spliceLine replaces the width cells of line starting at x with insert.
func spliceLine(line string, x int, insert string, insertW, totalW int) string {
	lw := lipgloss.Width(line)
	if lw < totalW {
		line += strings.Repeat(" ", totalW-lw)
		lw = totalW
	} else if lw > totalW {
		line = ansi.Truncate(line, totalW, "")
		lw = lipgloss.Width(line)
	}
	if lipgloss.Width(insert) > insertW {
		insert = ansi.Truncate(insert, insertW, "")
	} else if gap := insertW - lipgloss.Width(insert); gap > 0 {
		insert += strings.Repeat(" ", gap)
	}
	if x+insertW > lw {
		insert = ansi.Truncate(insert, lw-x, "")
		insertW = lipgloss.Width(insert)
	}
	left := ansi.Cut(line, 0, x)
	right := ""
	if x+insertW < lw {
		right = ansi.Cut(line, x+insertW, lw)
	}
	// Drop whatever style the left piece left open before the dialog paints.
	return left + "\x1b[0m" + insert + right
}
