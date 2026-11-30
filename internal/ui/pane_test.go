package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/petikvx/rclicli/internal/rc"
)

func fakeModel(w, h int) *Model {
	m := New(nil, rc.Location{Fs: "pc:", Path: "ams"}, rc.Location{Fs: "mega:"})
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	eta := 8.0
	run := &job{id: 71, desc: "copy pc:ams/Big.Mistakes.S01 → mega:Big.Mistakes.S01"}
	run.stats = rc.Stats{Bytes: 1900 << 20, TotalBytes: 2600 << 20, Speed: 91.6 * (1 << 20), ETA: &eta, Transfers: 8, TotalTransfers: 16}
	for i := 1; i <= 8; i++ {
		run.stats.Transferring = append(run.stats.Transferring, rc.Transfer{Name: fmt.Sprintf("Big.Mistakes.S01E0%d.mp4", i), Percentage: 10 * i, Speed: 11 << 20})
	}
	m.jobs[71] = run
	m.jobs[62] = &job{id: 62, desc: "delete mega:Djeddah", status: rc.JobStatus{Finished: true, Success: true, Duration: 1.234}}
	m.jobs[55] = &job{id: 55, desc: "delete mega:نفحات مجالس سورية", status: rc.JobStatus{Finished: true, Success: true, Duration: 0.4}}
	m.jobs[48] = &job{id: 48, desc: "copy a → b", status: rc.JobStatus{Finished: true, Error: "permission denied"}}
	return m
}

func TestJobsPane(t *testing.T) {
	m := fakeModel(120, 40)
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 40 {
		t.Errorf("view has %d lines, want 40", len(lines))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w > 120 {
			t.Errorf("line %d is %d wide: %q", i, w, l)
		}
	}
	if !strings.Contains(view, "#71") || !strings.Contains(view, "S01E01") || !strings.Contains(view, "#62") {
		t.Error("pane misses running job, its files, or finished jobs")
	}
	if cap := m.jobsPaneCap(); m.jobsPaneHeight() > cap+2 {
		t.Errorf("pane height %d exceeds cap %d", m.jobsPaneHeight(), cap+2)
	}
	if os.Getenv("SHOW_VIEW") != "" {
		fmt.Println(view)
	}

	// no jobs: no pane
	m.jobs = map[int64]*job{}
	if m.jobsPaneHeight() != 0 {
		t.Error("pane should be hidden without jobs")
	}
}
