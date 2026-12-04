package ui

import (
	"testing"
	"time"

	"github.com/petikvx/rclicli/internal/rc"
)

func TestEntryMatchesFilter(t *testing.T) {
	if !entryMatchesFilter("*.jpg", "photo.jpg") {
		t.Fatal("glob jpg")
	}
	if entryMatchesFilter("*.jpg", "photo.png") {
		t.Fatal("should not match png")
	}
	if !entryMatchesFilter("foo", "FooBar") {
		t.Fatal("substring case insensitive")
	}
	if !entryMatchesFilter("", "anything") {
		t.Fatal("empty pattern matches all")
	}
}

func TestPanelFilterAndSort(t *testing.T) {
	p := newPanel(rc.Location{Fs: "/", Path: "x"})
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	t1 := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	p.setEntries([]rc.Entry{
		{Name: "b.txt", Size: 100, ModTime: t1},
		{Name: "a.png", Size: 50, ModTime: t0},
		{Name: "dir", IsDir: true, ModTime: t0},
		{Name: "c.jpg", Size: 200, ModTime: t1},
	}, "")
	if len(p.entries) != 5 {
		t.Fatalf("entries %d", len(p.entries))
	}
	if p.entries[0].Name != ".." {
		t.Fatalf("parent link first: %v", p.entries[0].Name)
	}
	if p.entries[1].Name != "dir" {
		t.Fatalf("dirs first: %v", p.entries[0].Name)
	}

	p.setFilter("*.jpg")
	names := entryNames(p)
	if len(names) != 2 { // .. + c.jpg at root... atRoot path "x" not root
		t.Fatalf("at path x, expect .. + 1 match, got %v", names)
	}
	if names[len(names)-1] != "c.jpg" {
		t.Fatalf("filter: %v", names)
	}

	p.setFilter("")
	p.sortBy = sortBySize
	p.sortAsc = false
	p.applyEntries("")
	names = entryNames(p)
	// .., dir, then files by size desc
	var files []string
	for _, n := range names {
		if n != ".." && n != "dir" {
			files = append(files, n)
		}
	}
	if len(files) != 3 || files[0] != "c.jpg" || files[2] != "a.png" {
		t.Fatalf("size desc files: %v", files)
	}
}

func entryNames(p *panel) []string {
	out := make([]string, len(p.entries))
	for i, e := range p.entries {
		out[i] = e.Name
	}
	return out
}

func TestCycleSort(t *testing.T) {
	p := newPanel(rc.Location{Fs: "r:", Path: ""})
	p.setEntries([]rc.Entry{{Name: "a"}}, "")
	if p.sortBy != sortByName || !p.sortAsc {
		t.Fatal("default sort")
	}
	p.cycleSort()
	if p.sortBy != sortByName || p.sortAsc {
		t.Fatal("first cycle -> name desc")
	}
	p.cycleSort()
	if p.sortBy != sortBySize || !p.sortAsc {
		t.Fatal("second cycle -> size asc")
	}
}