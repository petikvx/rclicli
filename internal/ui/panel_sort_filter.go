package ui

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/petikvx/rclicli/internal/rc"
)

type panelSortBy int

const (
	sortByName panelSortBy = iota
	sortBySize
	sortByDate
)

func entryMatchesFilter(pattern, name string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return true
	}
	np, nn := strings.ToLower(pattern), strings.ToLower(name)
	if strings.ContainsAny(pattern, "*?[") {
		ok, err := path.Match(np, nn)
		if err == nil {
			return ok
		}
	}
	return strings.Contains(nn, np)
}

func (p *panel) setFilter(pattern string) {
	p.filter = strings.TrimSpace(pattern)
	p.applyEntries(p.entryNameAtCursor())
}

func (p *panel) cycleSort() {
	switch {
	case p.sortBy == sortByName && p.sortAsc:
		p.sortAsc = false
	case p.sortBy == sortByName:
		p.sortBy = sortBySize
		p.sortAsc = true
	case p.sortBy == sortBySize && p.sortAsc:
		p.sortAsc = false
	case p.sortBy == sortBySize:
		p.sortBy = sortByDate
		p.sortAsc = true
	case p.sortBy == sortByDate && p.sortAsc:
		p.sortAsc = false
	default:
		p.sortBy = sortByName
		p.sortAsc = true
	}
	p.applyEntries(p.entryNameAtCursor())
}

func (p *panel) entryNameAtCursor() string {
	if e, ok := p.current(); ok {
		return e.Name
	}
	return ""
}

func (p *panel) filteredRaw() []rc.Entry {
	if p.filter == "" {
		out := make([]rc.Entry, len(p.rawEntries))
		copy(out, p.rawEntries)
		return out
	}
	out := make([]rc.Entry, 0, len(p.rawEntries))
	for _, e := range p.rawEntries {
		if entryMatchesFilter(p.filter, e.Name) {
			out = append(out, e)
		}
	}
	return out
}

func (p *panel) compareEntries(a, b rc.Entry) bool {
	switch p.sortBy {
	case sortBySize:
		if a.Size != b.Size {
			return a.Size < b.Size
		}
	case sortByDate:
		az, bz := a.ModTime.IsZero(), b.ModTime.IsZero()
		switch {
		case az && bz:
		case az:
			return false
		case bz:
			return true
		default:
			if !a.ModTime.Equal(b.ModTime) {
				return a.ModTime.Before(b.ModTime)
			}
		}
	}
	return strings.ToLower(a.Name) < strings.ToLower(b.Name)
}

func (p *panel) sortList(list []rc.Entry) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].IsDir != list[j].IsDir {
			return list[i].IsDir
		}
		less := p.compareEntries(list[i], list[j])
		if !p.sortAsc {
			return !less
		}
		return less
	})
}

func (p *panel) sortTitlePart() string {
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
	if p.sortBy == sortByName && p.sortAsc {
		return ""
	}
	return fmt.Sprintf("[tri: %s %s] ", field, arrow)
}

func (p *panel) filterTitlePart() string {
	if p.filter == "" {
		return ""
	}
	return fmt.Sprintf("[filtre: %s] ", p.filter)
}

func highlightMatch(displayName, pattern string) string {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return displayName
	}
	base := strings.TrimSuffix(displayName, "/")
	suffix := ""
	if strings.HasSuffix(displayName, "/") {
		suffix = "/"
	}
	if strings.ContainsAny(pattern, "*?[") {
		if entryMatchesFilter(pattern, base) {
			return matchStyle.Render(displayName)
		}
		return displayName
	}
	lowerName := strings.ToLower(base)
	lowerPat := strings.ToLower(pattern)
	idx := strings.Index(lowerName, lowerPat)
	if idx < 0 {
		return displayName
	}
	end := idx + len(lowerPat)
	return base[:idx] + matchStyle.Render(base[idx:end]) + base[end:] + suffix
}