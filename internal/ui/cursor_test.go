package ui

import (
	"net/http"
	"net/http/httptest"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/petikvx/rclicli/internal/rc"
)

func TestCursorKeptAfterDelete(t *testing.T) {
	p := newPanel(rc.Location{Fs: "/", Path: "dir"})
	p.setEntries([]rc.Entry{
		{Name: "a.txt"},
		{Name: "b.txt"},
		{Name: "c.txt"},
		{Name: "d.txt"},
	}, "")

	// Cursor on c.txt (index 3), delete c.txt -> stays at index 3 (now d.txt)
	p.cursor = 3
	p.setEntries([]rc.Entry{
		{Name: "a.txt"},
		{Name: "b.txt"},
		{Name: "d.txt"},
	}, "c.txt")
	if p.cursor != 3 || p.entries[p.cursor].Name != "d.txt" {
		t.Fatalf("after deleting middle item: cursor=%d entries=%v", p.cursor, entryNames(p))
	}

	// Cursor on last item d.txt (index 3), delete d.txt -> clamps to index 2 (b.txt)
	p.setEntries([]rc.Entry{
		{Name: "a.txt"},
		{Name: "b.txt"},
	}, "d.txt")
	if p.cursor != 2 || p.entries[p.cursor].Name != "b.txt" {
		t.Fatalf("after deleting last item: cursor=%d entries=%v", p.cursor, entryNames(p))
	}

	// Entering a new dir (keepName == "") still resets cursor to 0
	p.setEntries([]rc.Entry{{Name: "x.txt"}, {Name: "y.txt"}}, "")
	if p.cursor != 0 {
		t.Fatalf("expected cursor reset to 0 on empty keepName, got %d", p.cursor)
	}
}

func TestFocusAfterMkdirAndDirRename(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/operations/list":
			_, _ = w.Write([]byte(`{"list":[{"Name":"aaa","IsDir":true},{"Name":"newdir","IsDir":true},{"Name":"renamed","IsDir":true}]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	m := New(&rc.Client{BaseURL: srv.URL}, rc.Location{Fs: "/", Path: "src"}, rc.Location{Fs: "/", Path: "dst"})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	// doneMsg from Mkdir produces a listedMsg on panel 0 with keep="newdir"
	_, cmd := m.Update(doneMsg{
		msg:   "dossier créé : /src/newdir",
		panel: 0,
		loc:   rc.Location{Fs: "/", Path: "src"},
		focus: "newdir",
	})
	for _, msg := range runBatch(cmd) {
		m.Update(msg)
	}
	if e, ok := m.panels[0].current(); !ok || e.Name != "newdir" {
		t.Fatalf("expected cursor on newdir, got %+v ok=%v", e, ok)
	}

	// Directory rename job succeeds -> focuses renamed directory
	m.Update(jobsStartedMsg{
		started:     map[int64]string{9: "rename /src/old → renamed"},
		cleanupDirs: map[int64]rc.Location{9: {Fs: "/", Path: "src/old"}},
		focusDirs:   map[int64]jobFocus{9: {panel: 0, loc: rc.Location{Fs: "/", Path: "src"}, name: "renamed"}},
	})
	_, cmd = m.Update(jobsPolledMsg{updates: []jobUpdate{
		{id: 9, status: rc.JobStatus{ID: 9, Finished: true, Success: true}},
	}})
	queue := runBatch(cmd)
	for len(queue) > 0 {
		msg := queue[0]
		queue = queue[1:]
		if _, ok := msg.(jobsTickMsg); ok {
			continue
		}
		_, next := m.Update(msg)
		queue = append(queue, runBatch(next)...)
	}
	if e, ok := m.panels[0].current(); !ok || e.Name != "renamed" {
		t.Fatalf("expected cursor on renamed, got %+v ok=%v", e, ok)
	}
}
