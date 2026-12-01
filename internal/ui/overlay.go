package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// overlayCenter draws fg in the middle of bg. fg's cells replace the panels
// underneath, including spaces, so the dialog is a solid box and the lists
// stay visible around it.
func overlayCenter(bg, fg string, width, height int) string {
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
	fgW := 0
	for _, l := range fgLines {
		if w := lipgloss.Width(l); w > fgW {
			fgW = w
		}
	}
	if fgW > width {
		fgW = width
	}
	if fgW == 0 {
		return strings.Join(bgLines, "\n")
	}
	if len(fgLines) > height {
		fgLines = fgLines[:height]
	}
	x := (width - fgW) / 2
	y := (height - len(fgLines)) / 2
	for i, fl := range fgLines {
		bgLines[y+i] = spliceLine(bgLines[y+i], x, fl, fgW, width)
	}
	return strings.Join(bgLines, "\n")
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
