package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/petikvx/rclicli/internal/rc"
)

func runBatch(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, runBatch(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func TestMoveDirCleanup(t *testing.T) {
	var rmdirsCalls []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/operations/rmdirs" {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			rmdirsCalls = append(rmdirsCalls, body)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := &rc.Client{BaseURL: srv.URL}
	m := New(c, rc.Location{Fs: "/", Path: "src"}, rc.Location{Fs: "scw:", Path: "dst"})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	// Register a MoveDir job with cleanupDir, plus one whose cleanupDir is a remote root (must be ignored)
	m.Update(jobsStartedMsg{
		started: map[int64]string{
			1: "move /src/sub → scw:dst/sub",
			2: "move /src/fail → scw:dst/fail",
			3: "move scw: → /dst",
		},
		cleanupDirs: map[int64]rc.Location{
			1: {Fs: "/", Path: "src/sub"},
			2: {Fs: "/", Path: "src/fail"},
			3: {Fs: "scw:", Path: ""},
		},
	})
	if m.jobs[1].cleanupDir == nil || m.jobs[3].cleanupDir != nil {
		t.Fatalf("unexpected cleanupDir state: j1=%v j3=%v", m.jobs[1].cleanupDir, m.jobs[3].cleanupDir)
	}

	// Job 2 fails: must NOT call rmdirs
	_, cmd := m.Update(jobsPolledMsg{updates: []jobUpdate{
		{id: 2, status: rc.JobStatus{ID: 2, Finished: true, Success: false, Error: "boom"}},
	}})
	for _, msg := range runBatch(cmd) {
		if _, ok := msg.(doneMsg); ok {
			t.Fatalf("failed job should not trigger rmdirs: %v", msg)
		}
	}
	if len(rmdirsCalls) != 0 {
		t.Fatalf("expected 0 rmdirs calls after failed job, got %v", rmdirsCalls)
	}

	// Job 1 succeeds: must call rmdirs on /src/sub with leaveRoot: false
	_, cmd = m.Update(jobsPolledMsg{updates: []jobUpdate{
		{id: 1, status: rc.JobStatus{ID: 1, Finished: true, Success: true}},
	}})
	gotDone := false
	for _, msg := range runBatch(cmd) {
		if dm, ok := msg.(doneMsg); ok {
			gotDone = true
			if dm.err != nil || !strings.Contains(dm.msg, "/src/sub") {
				t.Fatalf("unexpected doneMsg: %+v", dm)
			}
		}
	}
	if !gotDone || len(rmdirsCalls) != 1 {
		t.Fatalf("expected 1 rmdirs call and doneMsg, got done=%v calls=%v", gotDone, rmdirsCalls)
	}
	if rmdirsCalls[0]["fs"] != "/" || rmdirsCalls[0]["remote"] != "src/sub" || rmdirsCalls[0]["leaveRoot"] != false {
		t.Fatalf("unexpected rmdirs payload: %v", rmdirsCalls[0])
	}
}
