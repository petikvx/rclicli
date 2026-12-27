package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/petikvx/rclicli/internal/rc"
)

// panel is one side of the commander.
type panel struct {
	loc      rc.Location
	entries  []rc.Entry // includes a synthetic ".." entry when not at root
	rawEntries []rc.Entry
	filter   string
	sortBy   panelSortBy
	sortAsc  bool
	cursor    int
	offset    int
	selAnchor int
	selected  map[string]bool
	loading  bool
	err      string
	reqID    int // id of the last list request, to drop stale answers
}

func newPanel(loc rc.Location) *panel {
	return &panel{loc: loc, selected: map[string]bool{}, sortBy: sortByName, sortAsc: true}
}

func (p *panel) atRoot() bool { return p.loc.Path == "" }

func (p *panel) setEntries(list []rc.Entry, keepName string) {
	p.rawEntries = append(p.rawEntries[:0], list...)
	p.applyEntries(keepName)
}

func (p *panel) applyEntries(keepName string) {
	list := p.filteredRaw()
	p.sortList(list)
	p.entries = p.entries[:0]
	if !p.atRoot() {
		p.entries = append(p.entries, rc.Entry{Name: "..", IsDir: true})
	}
	p.entries = append(p.entries, list...)
	names := map[string]bool{}
	for _, e := range p.rawEntries {
		names[e.Name] = true
	}
	for n := range p.selected {
		if !names[n] {
			delete(p.selected, n)
		}
	}
	prevCursor := p.cursor
	p.cursor = 0
	if keepName != "" {
		found := false
		for i, e := range p.entries {
			if e.Name == keepName {
				p.cursor = i
				found = true
				break
			}
		}
		if !found && prevCursor > 0 {
			p.cursor = prevCursor
		}
	}
	p.clamp(0)
}

func (p *panel) current() (rc.Entry, bool) {
	if p.cursor < 0 || p.cursor >= len(p.entries) {
		return rc.Entry{}, false
	}
	return p.entries[p.cursor], true
}

// targets returns the selected entries, or the entry under the cursor if nothing is selected.
func (p *panel) targets() []rc.Entry {
	var out []rc.Entry
	for _, e := range p.entries {
		if p.selected[e.Name] && e.Name != ".." {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		if e, ok := p.current(); ok && e.Name != ".." {
			out = append(out, e)
		}
	}
	return out
}

func (p *panel) move(delta, height int) {
	p.cursor += delta
	p.clamp(height)
}

func (p *panel) clamp(height int) {
	if p.cursor >= len(p.entries) {
		p.cursor = len(p.entries) - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
	if height <= 0 {
		return
	}
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+height {
		p.offset = p.cursor - height + 1
	}
	if p.offset < 0 {
		p.offset = 0
	}
}

func (p *panel) toggleSelect() {
	e, ok := p.current()
	if !ok || e.Name == ".." {
		return
	}
	if p.selected[e.Name] {
		delete(p.selected, e.Name)
	} else {
		p.selected[e.Name] = true
	}
}

func humanSize(n int64) string {
	if n < 0 {
		return "?"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%c", float64(n)/float64(div), "KMGTPE"[exp])
}

// fitLeft is like fit but keeps the end of the string (useful for paths).
func fitLeft(s string, w int) string {
	if w <= 1 || runewidth.StringWidth(s) <= w {
		return fit(s, w)
	}
	r := []rune(s)
	for runewidth.StringWidth(string(r)) > w-1 {
		r = r[1:]
	}
	return "…" + string(r)
}

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) > w {
		return runewidth.Truncate(s, w, "…")
	}
	return runewidth.FillRight(s, w)
}

var (
	borderActive   = lipgloss.Color("#5fafff")
	borderInactive = lipgloss.Color("#585858")
	dirStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#87afff")).Bold(true)
	selStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffd75f")).Bold(true)
	cursorActive   = lipgloss.NewStyle().Background(lipgloss.Color("#005f87")).Foreground(lipgloss.Color("#ffffff"))
	cursorInactive = lipgloss.NewStyle().Background(lipgloss.Color("#3a3a3a"))
	dimStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#808080"))
	errStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff5f5f"))
	matchStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#87ff87")).Bold(true)
)

func (p *panel) sortBadge() string {
	field := "nom"
	switch p.sortBy {
	case sortBySize:
		field = "taille"
	case sortByDate:
		field = "date"
	}
	arrow := "↑"
	if !p.sortAsc {
		arrow = "↓"
	}
	return field + " " + arrow
}

// headerLayout returns the rendered title, optional right-side sort badge,
// dash count between them, and their x-ranges relative to the panel's left edge.
func (p *panel) headerLayout(innerW int) (title, sortText string, rest int, titleX1, titleX2, sortX1, sortX2 int) {
	total := innerW - 1 // between "╭─" and "╮"
	if total < 1 {
		return "", "", 0, 0, 0, 0, 0
	}
	sortText = " " + p.sortBadge() + " "
	sortW := runewidth.StringWidth(sortText)
	if total < sortW+8 {
		sortText = ""
		sortW = 0
	}
	titleMax := total - sortW
	if sortW > 0 {
		titleMax-- // keep at least one "─" between title and sort badge
	}
	title = " " + p.loc.String() + " "
	if p.loading {
		title += "⟳ "
	}
	title += p.filterTitlePart()
	if n := len(p.selected); n > 0 {
		title += fmt.Sprintf("[%d sél.] ", n)
	}
	if max := titleMax - 1; max > 0 && runewidth.StringWidth(title) > max {
		if max > 2 {
			r := []rune(title)
			for len(r) > 0 && runewidth.StringWidth(string(r)) > max-1 {
				r = r[1:]
			}
			title = "…" + string(r)
		} else {
			title = runewidth.Truncate(title, max, "…")
		}
	}
	title = strings.TrimRight(title, " ") + " "
	if titleMax > 0 && runewidth.StringWidth(title) > titleMax {
		title = runewidth.Truncate(title, titleMax, "")
	}
	titleW := runewidth.StringWidth(title)
	rest = total - titleW - sortW
	if rest < 0 {
		rest = 0
	}
	titleX1 = 2 // after "╭─"
	titleX2 = titleX1 + titleW
	if sortW > 0 {
		sortX1 = titleX2 + rest
		sortX2 = sortX1 + sortW
	}
	return title, sortText, rest, titleX1, titleX2, sortX1, sortX2
}

// view renders the panel in a box of total size w x h.
func (p *panel) view(w, h int, active bool) string {
	innerW, innerH := w-2, h-2
	if innerW < 1 || innerH < 1 {
		return ""
	}
	p.clamp(innerH)

	showDate := innerW >= 44
	sizeW, dateW := 8, 16
	nameW := innerW - sizeW - 1
	if showDate {
		nameW -= dateW + 1
	}

	lines := make([]string, 0, innerH)
	switch {
	case p.loading && len(p.entries) == 0:
		lines = append(lines, dimStyle.Render(fit(" chargement…", innerW)))
	case p.err != "":
		lines = append(lines, errStyle.Render(fit(" "+p.err, innerW)))
	case !p.loading && p.atRoot() && len(p.entries) == 0:
		lines = append(lines, dimStyle.Render(fit(" (vide)", innerW)))
	}
	for i := p.offset; i < len(p.entries) && len(lines) < innerH; i++ {
		e := p.entries[i]
		name, size, date := e.Name, humanSize(e.Size), ""
		if e.IsDir {
			name += "/"
			size = "<DIR>"
		}
		if e.Name == ".." {
			size = "<UP>"
		}
		if !e.ModTime.IsZero() {
			date = e.ModTime.Local().Format("2006-01-02 15:04")
		}
		mark := " "
		if p.selected[e.Name] {
			mark = "*"
		}
		nameCell := fit(name, nameW-1)
		if p.filter != "" && e.Name != ".." && entryMatchesFilter(p.filter, e.Name) {
			nameCell = highlightMatch(nameCell, p.filter)
		}
		line := mark + nameCell + " " + fmt.Sprintf("%*s", sizeW, size)
		if showDate {
			line += " " + fit(date, dateW)
		}
		line = fit(line, innerW)
		switch {
		case i == p.cursor && active:
			line = cursorActive.Render(line)
		case i == p.cursor:
			line = cursorInactive.Render(line)
		case p.selected[e.Name]:
			line = selStyle.Render(line)
		case e.IsDir:
			line = dirStyle.Render(line)
		}
		lines = append(lines, line)
	}
	for len(lines) < innerH {
		lines = append(lines, strings.Repeat(" ", innerW))
	}

	color := borderInactive
	if active {
		color = borderActive
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(color).
		Width(innerW).Height(innerH).
		Render(strings.Join(lines, "\n"))

	// put the location as title in the top border
	title, sortText, rest, _, _, _, _ := p.headerLayout(innerW)
	tStyle := lipgloss.NewStyle().Foreground(color).Bold(active)
	boxLines := strings.Split(box, "\n")
	bs := lipgloss.NewStyle().Foreground(color)
	top := bs.Render("╭─") + tStyle.Render(title) + bs.Render(strings.Repeat("─", rest))
	if sortText != "" {
		top += tStyle.Render(sortText)
	}
	boxLines[0] = top + bs.Render("╮")
	return strings.Join(boxLines, "\n")
}
