package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/petikvx/rclicli/internal/rc"
)

func mouseRightClick(x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonRight}
}

func mouseLeftClick(x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
}

func TestMouseSwitchPanels(t *testing.T) {
	for _, width := range []int{120, 121} {
		m := fakeModel(width, 40)
		lw := (width - 1) / 2
		bodyH, paneH := m.bodyHeights()
		if paneH == 0 {
			t.Fatal("expected jobs pane to be visible in fakeModel")
		}

		// Click right panel
		m.Update(mouseLeftClick(lw+1, 5))
		if m.active != 1 {
			t.Fatalf("width %d: clicking right panel at x=%d gave active=%d, want 1", width, lw+1, m.active)
		}

		// Click separator: keep active=1
		m.Update(mouseLeftClick(lw, 5))
		if m.active != 1 {
			t.Fatalf("width %d: clicking separator at x=%d changed active to %d", width, lw, m.active)
		}

		// Click left panel
		m.Update(mouseLeftClick(lw-1, bodyH-1))
		if m.active != 0 {
			t.Fatalf("width %d: clicking left panel at x=%d gave active=%d, want 0", width, lw-1, m.active)
		}

		// Click far edge of right panel
		m.Update(mouseLeftClick(width-1, 0))
		if m.active != 1 {
			t.Fatalf("width %d: clicking right edge at x=%d gave active=%d, want 1", width, width-1, m.active)
		}

		// Click status bar / empty far-right of key bar: keep active=1 and modeNormal
		m.Update(mouseLeftClick(5, bodyH+paneH))
		m.Update(mouseLeftClick(width-1, bodyH+paneH+1))
		if m.active != 1 || m.mode != modeNormal {
			t.Fatalf("width %d: clicking status/empty key bar changed state: active=%d mode=%d", width, m.active, m.mode)
		}

		// Click jobs pane: open modeJobs and reset cursor
		m.jobCursor = 3
		m.Update(mouseLeftClick(10, bodyH))
		if m.mode != modeJobs || m.jobCursor != 0 {
			t.Fatalf("width %d: clicking jobs pane gave mode=%d jobCursor=%d, want modeJobs/0", width, m.mode, m.jobCursor)
		}
	}
}

func TestMouseIgnoredOutsideNormalOrLeftPress(t *testing.T) {
	m := fakeModel(120, 40)
	lw := (m.width - 1) / 2

	// Non-press / middle-button events ignored
	m.Update(tea.MouseMsg{X: lw + 10, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonMiddle})
	m.Update(tea.MouseMsg{X: lw + 10, Y: 5, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
	m.Update(tea.MouseMsg{X: lw + 10, Y: 5, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	if m.active != 0 || m.mode != modeNormal {
		t.Fatalf("ignored mouse event changed state: active=%d mode=%d", m.active, m.mode)
	}

	// Non-normal modes don't switch panels on stray clicks
	for _, md := range []mode{modeInput, modeLogs} {
		m.mode = md
		m.active = 0
		m.Update(mouseLeftClick(lw+10, 5))
		if m.active != 0 || m.mode != md {
			t.Fatalf("mode %d: click changed state to active=%d mode=%d", md, m.active, m.mode)
		}
	}

	// No jobs pane: clicking bottom row of body activates panel, not modeJobs
	m.mode = modeNormal
	m.jobs = nil
	bodyH, paneH := m.bodyHeights()
	if paneH != 0 {
		t.Fatalf("expected paneH=0 without jobs, got %d", paneH)
	}
	m.Update(mouseLeftClick(lw+10, bodyH-1))
	if m.active != 1 || m.mode != modeNormal {
		t.Fatalf("without jobs pane, click gave active=%d mode=%d", m.active, m.mode)
	}

	// Narrow terminal ignored safely
	m.width = 2
	m.active = 0
	m.Update(mouseLeftClick(1, 1))
	if m.active != 0 {
		t.Fatalf("narrow terminal click changed active to %d", m.active)
	}
}

func findTextPos(view, needle string) (x, y int, ok bool) {
	for row, line := range strings.Split(ansi.Strip(view), "\n") {
		if idx := strings.Index(line, needle); idx >= 0 {
			return len([]rune(line[:idx])), row, true
		}
	}
	return 0, 0, false
}

func TestMousePickRemote(t *testing.T) {
	m := fakeModel(120, 40)
	m.remotes = []rc.RemoteInfo{
		{Name: "scw", Type: "s3", Provider: "Scaleway"},
		{Name: "gdrive", Type: "drive"},
		{Name: "mega", Type: "mega"},
	}
	m.mode = modePickRemote
	m.pickTarget = 1
	m.pickCursor = 0

	// Click directly on "gdrive:" line in the rendered view
	x, y, ok := findTextPos(m.View(), "gdrive:")
	if !ok {
		t.Fatal("gdrive: not found in picker view")
	}
	_, cmd := m.Update(mouseLeftClick(x, y))
	if m.mode != modeNormal || cmd == nil {
		t.Fatalf("expected picker to close and trigger load, got mode=%d cmd=%v", m.mode, cmd)
	}
	if m.panels[1].loc.Fs != "gdrive:" {
		t.Fatalf("panel 1 loc.Fs = %q, want gdrive:", m.panels[1].loc.Fs)
	}

	// Click on "local" row
	m.mode = modePickRemote
	m.pickTarget = 0
	m.pickCursor = 2
	x, y, ok = findTextPos(m.View(), "local")
	if !ok {
		t.Fatal("local not found in picker view")
	}
	_, cmd = m.Update(mouseLeftClick(x, y))
	if m.mode != modeNormal || cmd == nil || m.panels[0].loc.Fs != "/" {
		t.Fatalf("clicking local failed: mode=%d cmd=%v fs=%q", m.mode, cmd, m.panels[0].loc.Fs)
	}

	// Click on title, border, or outside: stays in picker
	m.mode = modePickRemote
	m.pickTarget = 0
	m.pickCursor = 1
	tx, ty, ok := findTextPos(m.View(), "Remote pour le panneau")
	if !ok {
		t.Fatal("picker title not found")
	}
	m.Update(mouseLeftClick(tx, ty)) // title
	m.Update(mouseLeftClick(0, 0))   // outside
	box, _, _ := m.pickerBox()
	bodyH, _ := m.bodyHeights()
	bx, by, _, _ := overlayRect(box, m.width, bodyH)
	m.Update(mouseLeftClick(bx, by+4)) // left border
	if m.mode != modePickRemote {
		t.Fatalf("non-row click closed picker: mode=%d", m.mode)
	}

	// Wheel scrolling moves pickCursor
	m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.pickCursor != 2 {
		t.Fatalf("wheel down gave pickCursor=%d, want 2", m.pickCursor)
	}
	m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	if m.pickCursor != 1 {
		t.Fatalf("wheel up gave pickCursor=%d, want 1", m.pickCursor)
	}

	// Scrolled list: click visible item after scrolling with wheel/cursor
	m = fakeModel(120, 18) // panelHeight=16, maxLines=6
	m.remotes = nil
	for i := 1; i <= 10; i++ {
		m.remotes = append(m.remotes, rc.RemoteInfo{Name: fmt.Sprintf("rem%02d", i), Type: "s3"})
	}
	m.mode = modePickRemote
	m.pickTarget = 0
	m.pickCursor = 9 // scrolled window
	x, y, ok = findTextPos(m.View(), "rem08:")
	if !ok {
		t.Fatal("rem08: not found in scrolled picker view")
	}
	m.Update(mouseLeftClick(x, y))
	if m.mode != modeNormal || m.panels[0].loc.Fs != "rem08:" {
		t.Fatalf("scrolled click gave mode=%d fs=%q, want modeNormal/rem08:", m.mode, m.panels[0].loc.Fs)
	}

	// Empty remotes: clicking loading hint does nothing
	m = fakeModel(120, 40)
	m.remotes = nil
	m.mode = modePickRemote
	x, y, ok = findTextPos(m.View(), "chargement des remotes")
	if !ok {
		t.Fatal("loading hint not found")
	}
	m.Update(mouseLeftClick(x, y))
	if m.mode != modePickRemote {
		t.Fatal("clicking loading hint should not close picker")
	}
}

func TestMousePanelTreeLeftClickAndWheel(t *testing.T) {
	m := fakeModel(120, 40)
	m.panels[0].setEntries([]rc.Entry{
		{Name: "photos", IsDir: true},
		{Name: "notes.txt", Size: 42},
	}, "")
	m.panels[1].setEntries([]rc.Entry{
		{Name: "videos", IsDir: true},
		{Name: "a.mp4", Size: 100},
	}, "")

	// Click file in inactive right panel: switches panel and moves cursor, stays in same dir
	x, y, ok := findTextPos(m.View(), "a.mp4")
	if !ok {
		t.Fatal("a.mp4 not found")
	}
	_, cmd := m.Update(mouseLeftClick(x, y))
	if cmd != nil || m.active != 1 || m.panels[1].cursor != 1 {
		t.Fatalf("clicking file gave active=%d cursor=%d cmd=%v", m.active, m.panels[1].cursor, cmd)
	}

	// Single click on folder in left panel: activates panel 0 and selects photos without entering
	x, y, ok = findTextPos(m.View(), "photos/")
	if !ok {
		t.Fatal("photos/ not found")
	}
	_, cmd = m.Update(mouseLeftClick(x, y))
	if cmd != nil || m.active != 0 || m.panels[0].cursor != 1 || m.panels[0].loc.Path != "ams" {
		t.Fatalf("single click on folder gave active=%d cursor=%d path=%q cmd=%v", m.active, m.panels[0].cursor, m.panels[0].loc.Path, cmd)
	}

	// Second click on same folder after window expires: still does not enter
	m.lastClickAt = time.Now().Add(-doubleClickWindow - time.Millisecond)
	_, cmd = m.Update(mouseLeftClick(x, y))
	if cmd != nil || m.panels[0].loc.Path != "ams" {
		t.Fatalf("slow second click should not enter folder: path=%q cmd=%v", m.panels[0].loc.Path, cmd)
	}

	// Double-click on folder: enters photos
	_, cmd = m.Update(mouseLeftClick(x, y))
	if cmd == nil || m.active != 0 || m.panels[0].loc.Path != "ams/photos" {
		t.Fatalf("double-click on folder gave active=%d path=%q cmd=%v", m.active, m.panels[0].loc.Path, cmd)
	}

	// Double-click on ".." in left panel: goes to parent (single click only selects)
	m.panels[0].setEntries(nil, "")
	x, y, ok = findTextPos(m.View(), "../")
	if !ok {
		t.Fatal("../ not found")
	}
	_, cmd = m.Update(mouseLeftClick(x, y))
	if cmd != nil || m.panels[0].loc.Path != "ams/photos" {
		t.Fatalf("single click on .. should not go parent: path=%q cmd=%v", m.panels[0].loc.Path, cmd)
	}
	_, cmd = m.Update(mouseLeftClick(x, y))
	if cmd == nil || m.panels[0].loc.Path != "ams" {
		t.Fatalf("double-click on .. gave path=%q cmd=%v", m.panels[0].loc.Path, cmd)
	}

	// Error row at y=1 is ignored; double-click ".." at y=2 works
	m.panels[0].err = "boom"
	m.panels[0].entries = []rc.Entry{{Name: "..", IsDir: true}}
	m.panels[0].offset = 0
	m.panels[0].cursor = 0
	_, cmd = m.Update(mouseLeftClick(5, 1))
	if cmd != nil || m.panels[0].loc.Path != "ams" {
		t.Fatalf("clicking error row should be ignored, got path=%q cmd=%v", m.panels[0].loc.Path, cmd)
	}
	m.Update(mouseLeftClick(5, 2))
	_, cmd = m.Update(mouseLeftClick(5, 2))
	if cmd == nil || m.panels[0].loc.Path != "" {
		t.Fatalf("double-clicking .. below error row gave path=%q cmd=%v", m.panels[0].loc.Path, cmd)
	}

	// Wheel moves panel cursor
	m.panels[0].err = ""
	m.panels[0].loc = rc.Location{Fs: "pc:", Path: "ams"}
	m.panels[0].setEntries([]rc.Entry{{Name: "a.txt"}, {Name: "b.txt"}, {Name: "c.txt"}}, "")
	m.Update(tea.MouseMsg{X: 5, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.panels[0].cursor != 1 {
		t.Fatalf("wheel down gave cursor=%d, want 1", m.panels[0].cursor)
	}
	m.Update(tea.MouseMsg{X: 5, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	if m.panels[0].cursor != 0 {
		t.Fatalf("wheel up gave cursor=%d, want 0", m.panels[0].cursor)
	}
}

func TestMouseContextMenu(t *testing.T) {
	m := fakeModel(120, 40)
	m.panels[0].setEntries([]rc.Entry{
		{Name: "photos", IsDir: true},
		{Name: "notes.txt", Size: 42},
	}, "")

	// Right-click on file notes.txt
	x, y, ok := findTextPos(m.View(), "notes.txt")
	if !ok {
		t.Fatal("notes.txt not found")
	}
	m.Update(mouseRightClick(x, y))
	if m.mode != modeMenu || m.menu == nil {
		t.Fatalf("expected context menu, got mode=%d menu=%v", m.mode, m.menu)
	}
	if m.panels[0].cursor != 2 {
		t.Fatalf("right click did not move cursor to notes.txt (got %d)", m.panels[0].cursor)
	}
	plain := ansi.Strip(m.View())
	for _, want := range []string{"notes.txt", "Copier", "Déplacer", "Renommer", "Supprimer"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("context menu missing %q:\n%s", want, plain)
		}
	}

	// Click "Copier vers l'autre panneau" -> opens confirm dialog
	cx, cy, ok := findTextPos(m.View(), "Copier vers l'autre panneau")
	if !ok {
		t.Fatal("Copier item not found")
	}
	m.Update(mouseLeftClick(cx, cy))
	if m.mode != modeConfirm || !strings.Contains(m.dialogText, "Copier notes.txt") {
		t.Fatalf("clicking Copier gave mode=%d dialog=%q", m.mode, m.dialogText)
	}

	// Right-click on empty space: no Copier/Supprimer, has Nouveau dossier
	m.mode = modeNormal
	m.Update(mouseRightClick(10, 10))
	if m.mode != modeMenu {
		t.Fatal("expected menu on empty space")
	}
	plain = ansi.Strip(m.View())
	if strings.Contains(plain, "Supprimer") {
		t.Fatalf("empty-space menu should not show Supprimer:\n%s", plain)
	}
	nx, ny, ok := findTextPos(m.View(), "Nouveau dossier")
	if !ok {
		t.Fatal("Nouveau dossier not found")
	}
	// Click "Nouveau dossier" -> opens input dialog
	m.Update(mouseLeftClick(nx, ny))
	if m.mode != modeInput || !strings.Contains(m.dialogText, "Nouveau dossier") {
		t.Fatalf("clicking Nouveau dossier gave mode=%d dialog=%q", m.mode, m.dialogText)
	}
	m.Update(key("esc"))

	// Right-click on empty space again, then click outside to close
	m.Update(mouseRightClick(10, 10))
	if m.mode != modeMenu {
		t.Fatal("expected menu on empty space")
	}
	m.Update(mouseLeftClick(100, 1))
	if m.mode != modeNormal || m.menu != nil {
		t.Fatalf("clicking outside menu did not close it: mode=%d", m.mode)
	}

	// Right-click bottom-right corner: menu stays within terminal bounds
	m.Update(mouseRightClick(118, 25))
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 40 {
		t.Fatalf("view height=%d, want 40", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > 120 {
			t.Fatalf("line %d width %d > 120", i, w)
		}
	}

	// Right-click folder "photos/" -> menu opens with Ouvrir, then reopen via right-click on photos/
	px, py, ok := findTextPos(m.View(), "photos/")
	if !ok {
		t.Fatal("photos/ not found")
	}
	m.Update(mouseRightClick(px, py))
	if m.menu == nil || !strings.Contains(m.menu.title, "photos/") {
		t.Fatalf("expected photos/ menu, got %+v", m.menu)
	}
	// Wheel down + Enter executes item 1 (Copier)
	m.Update(tea.MouseMsg{X: px, Y: py, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.menu.cursor != 1 {
		t.Fatalf("menu wheel down cursor=%d, want 1", m.menu.cursor)
	}
	m.Update(key("enter"))
	if m.mode != modeConfirm || !strings.Contains(m.dialogText, "Copier photos") {
		t.Fatalf("enter on menu gave mode=%d dialog=%q", m.mode, m.dialogText)
	}
}

func TestMouseConfirm(t *testing.T) {
	m := fakeModel(120, 40)
	confirmed := false
	m.askConfirm("SUPPRIMER notes.txt ?", func() tea.Cmd {
		confirmed = true
		return nil
	})

	// Click outside or on message text: ignored
	tx, ty, ok := findTextPos(m.View(), "SUPPRIMER")
	if !ok {
		t.Fatal("dialog text not found")
	}
	m.Update(mouseLeftClick(0, 0))
	m.Update(mouseLeftClick(tx, ty))
	if m.mode != modeConfirm || confirmed {
		t.Fatalf("non-button click changed state: mode=%d confirmed=%v", m.mode, confirmed)
	}

	// Click on "oui" button -> confirms
	ox, oy, ok := findTextPos(m.View(), "oui")
	if !ok {
		t.Fatal("oui button not found")
	}
	m.Update(mouseLeftClick(ox, oy))
	if !confirmed || m.mode != modeNormal {
		t.Fatalf("clicking oui gave confirmed=%v mode=%d", confirmed, m.mode)
	}

	// Click on "n/Esc" button -> cancels without confirming
	confirmed = false
	m.askConfirm("SUPPRIMER notes.txt ?", func() tea.Cmd {
		confirmed = true
		return nil
	})
	nx, ny, ok := findTextPos(m.View(), "n/Esc")
	if !ok {
		t.Fatal("n/Esc button not found")
	}
	m.Update(mouseLeftClick(nx, ny))
	if confirmed || m.mode != modeNormal {
		t.Fatalf("clicking n/Esc gave confirmed=%v mode=%d", confirmed, m.mode)
	}

	// Quit confirmation over modeJobs: "rester" returns to modeJobs, "quitter" quits
	m = fakeModel(120, 40)
	m.mode = modeJobs
	m.Update(key("ctrl+c"))
	rx, ry, ok := findTextPos(m.View(), "rester")
	if !ok {
		t.Fatal("rester button not found")
	}
	m.Update(mouseLeftClick(rx, ry))
	if m.mode != modeJobs || m.quitArmed {
		t.Fatalf("clicking rester gave mode=%d armed=%v", m.mode, m.quitArmed)
	}
	m.Update(key("ctrl+c"))
	qx, qy, ok := findTextPos(m.View(), "quitter")
	if !ok {
		t.Fatal("quitter button not found")
	}
	_, cmd := m.Update(mouseLeftClick(qx, qy))
	if !isQuit(cmd) {
		t.Fatal("clicking quitter should return tea.Quit")
	}
}

func findTextOnRow(view string, row int, needle string) (x int, ok bool) {
	lines := strings.Split(ansi.Strip(view), "\n")
	if row < 0 || row >= len(lines) {
		return 0, false
	}
	if idx := strings.Index(lines[row], needle); idx >= 0 {
		return len([]rune(lines[row][:idx])), true
	}
	return 0, false
}

func TestMouseKeyBar(t *testing.T) {
	m := fakeModel(160, 40)
	barY := m.height - 1

	// Safe clickable items in modeNormal
	cases := []struct {
		label string
		want  mode
	}{
		{"Aide", modeHelp},
		{"Filtre", modeInput},
		{"Remote", modePickRemote},
		{"Logs", modeLogs},
		{"Sync", modeSync},
		{"Jobs", modeJobs},
	}
	for _, tc := range cases {
		m.mode = modeNormal
		x, ok := findTextOnRow(m.View(), barY, tc.label)
		if !ok {
			t.Fatalf("keyBar item %q not found", tc.label)
		}
		m.Update(mouseLeftClick(x, barY))
		if m.mode != tc.want {
			t.Fatalf("clicking keyBar %q gave mode=%d, want %d", tc.label, m.mode, tc.want)
		}
	}

	// Tri cycles sort directly
	m.mode = modeNormal
	x, ok := findTextOnRow(m.View(), barY, "Tri")
	if !ok {
		t.Fatal("keyBar item Tri not found")
	}
	m.Update(mouseLeftClick(x, barY))
	if m.panels[m.active].sortAsc {
		t.Fatal("clicking keyBar Tri should toggle sort order")
	}

	// Destructive / non-enabled keyBar buttons are ignored
	for _, label := range []string{"Copier", "Déplacer", "Renommer", "Suppr", "Quitter"} {
		m.mode = modeNormal
		x, ok := findTextOnRow(m.View(), barY, label)
		if !ok {
			t.Fatalf("keyBar item %q not found", label)
		}
		_, cmd := m.Update(mouseLeftClick(x, barY))
		if m.mode != modeNormal || cmd != nil {
			t.Fatalf("clicking keyBar %q should be ignored, got mode=%d cmd=%v", label, m.mode, cmd)
		}
	}

	// Retour / Fermer in full-screen views and dialogs
	for _, md := range []mode{modeJobs, modeLogs} {
		m.mode = md
		x, ok := findTextOnRow(m.View(), barY, "Retour")
		if !ok {
			t.Fatalf("mode %d: Retour not found in keyBar", md)
		}
		m.Update(mouseLeftClick(x, barY))
		if m.mode != modeNormal {
			t.Fatalf("mode %d: clicking Retour gave mode=%d", md, m.mode)
		}
	}
	m.mode = modeLogs
	m.logScroll = 5
	x, ok = findTextOnRow(m.View(), barY, "Suivre")
	if !ok {
		t.Fatal("Suivre not found in logs keyBar")
	}
	m.Update(mouseLeftClick(x, barY))
	if m.logScroll != 0 {
		t.Fatalf("clicking Suivre gave logScroll=%d, want 0", m.logScroll)
	}
	m.openSync()
	x, ok = findTextOnRow(m.View(), barY, "Fermer")
	if !ok {
		t.Fatal("Fermer not found in sync keyBar")
	}
	m.Update(mouseLeftClick(x, barY))
	if m.mode != modeNormal {
		t.Fatalf("clicking Fermer in sync gave mode=%d", m.mode)
	}
	m.openContextMenu(0, -1, 10, 10)
	x, ok = findTextOnRow(m.View(), barY, "Fermer")
	if !ok {
		t.Fatal("Fermer not found in menu keyBar")
	}
	m.Update(mouseLeftClick(x, barY))
	if m.mode != modeNormal || m.menu != nil {
		t.Fatalf("clicking Fermer in menu gave mode=%d", m.mode)
	}
}

func TestMouseJobsAndLogs(t *testing.T) {
	m := fakeModel(120, 40)
	m.mode = modeJobs
	m.jobCursor = 0

	// Click on finished job #62 in jobsView
	x, y, ok := findTextPos(m.View(), "#62")
	if !ok {
		t.Fatal("#62 not found in jobsView")
	}
	m.Update(mouseLeftClick(x, y))
	if m.jobCursor != 1 {
		t.Fatalf("clicking #62 gave jobCursor=%d, want 1", m.jobCursor)
	}
	// Wheel down / up in jobsView
	m.Update(tea.MouseMsg{X: 10, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.jobCursor != 2 {
		t.Fatalf("jobs wheel down gave jobCursor=%d, want 2", m.jobCursor)
	}
	m.Update(tea.MouseMsg{X: 10, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	if m.jobCursor != 1 {
		t.Fatalf("jobs wheel up gave jobCursor=%d, want 1", m.jobCursor)
	}

	// Logs wheel scrolling clamped to [0, maxScroll]
	ring := rc.NewLogRing(100)
	for i := 0; i < 60; i++ {
		ring.Write([]byte(fmt.Sprintf("line %02d\n", i)))
	}
	m.SetLogs(ring)
	m.mode = modeLogs
	m.logScroll = 0
	m.Update(tea.MouseMsg{X: 10, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	if m.logScroll != 3 {
		t.Fatalf("logs wheel up gave logScroll=%d, want 3", m.logScroll)
	}
	m.Update(tea.MouseMsg{X: 10, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.logScroll != 0 {
		t.Fatalf("logs wheel down gave logScroll=%d, want 0", m.logScroll)
	}
	m.Update(tea.MouseMsg{X: 10, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.logScroll != 0 {
		t.Fatalf("logs wheel down below 0 gave logScroll=%d", m.logScroll)
	}
}

func TestMouseSync(t *testing.T) {
	m := fakeModel(120, 40)
	m.jobs = nil
	m.openSync()
	f := m.syncForm

	// Click "Dry-run" checkbox -> toggles false
	x, y, ok := findTextPos(m.View(), "Dry-run")
	if !ok {
		t.Fatal("Dry-run not found")
	}
	m.Update(mouseLeftClick(x, y))
	if f.dryRun {
		t.Fatal("clicking Dry-run should toggle it off")
	}

	// Click "Inverser source / destination" -> swaps src and dst
	origSrc, origDst := f.src, f.dst
	x, y, ok = findTextPos(m.View(), "Inverser source")
	if !ok {
		t.Fatal("swap action not found")
	}
	m.Update(mouseLeftClick(x, y))
	if f.src != origDst || f.dst != origSrc {
		t.Fatalf("swap failed: src=%v dst=%v", f.src, f.dst)
	}

	// Click "Mode" enum -> advances from copy to sync
	x, y, ok = findTextPos(m.View(), "‹ copy ›")
	if !ok {
		t.Fatal("Mode enum not found")
	}
	m.Update(mouseLeftClick(x, y))
	if f.mode != syncSync {
		t.Fatalf("clicking Mode gave %d, want syncSync", f.mode)
	}

	// Click text field "Transferts parallèles" -> enters editing mode, then click another field to commit
	x, y, ok = findTextPos(m.View(), "Transferts parallèles")
	if !ok {
		t.Fatal("Transferts parallèles not found")
	}
	m.Update(mouseLeftClick(x, y))
	if !f.editing {
		t.Fatal("clicking text field should enter editing mode")
	}
	f.input.SetValue("12")
	cx, cy, ok := findTextPos(m.View(), "Checksum")
	if !ok {
		t.Fatal("Checksum not found")
	}
	m.Update(mouseLeftClick(cx, cy))
	if f.editing || f.transfers != "12" || !f.checksum {
		t.Fatalf("clicking Checksum while editing gave editing=%v transfers=%q checksum=%v", f.editing, f.transfers, f.checksum)
	}

	// Wheel moves cursor
	before := f.cursor
	m.Update(tea.MouseMsg{X: cx, Y: cy, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if f.cursor <= before {
		t.Fatalf("sync wheel down did not move cursor forward: before=%d after=%d", before, f.cursor)
	}
}

func TestMouseMultiSelectAndHeader(t *testing.T) {
	m := fakeModel(120, 40)
	m.panels[0].setEntries([]rc.Entry{
		{Name: "a.txt"},
		{Name: "b.txt"},
		{Name: "c.txt"},
		{Name: "d.txt"},
	}, "")

	// Ctrl+click toggles b.txt and d.txt
	bx, by, ok := findTextPos(m.View(), "b.txt")
	if !ok {
		t.Fatal("b.txt not found")
	}
	m.Update(tea.MouseMsg{X: bx, Y: by, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: true})
	if !m.panels[0].selected["b.txt"] {
		t.Fatal("ctrl+click should select b.txt")
	}
	// Ctrl+click on ".." is ignored
	ux, uy, ok := findTextPos(m.View(), "../")
	if !ok {
		t.Fatal("../ not found")
	}
	m.Update(tea.MouseMsg{X: ux, Y: uy, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: true})
	if m.panels[0].selected[".."] {
		t.Fatal("ctrl+click should never select ..")
	}

	// Plain click on a.txt sets anchor, Shift+click on c.txt selects a.txt, b.txt, c.txt
	m.panels[0].selected = map[string]bool{}
	ax, ay, ok := findTextPos(m.View(), "a.txt")
	if !ok {
		t.Fatal("a.txt not found")
	}
	cx, cy, ok := findTextPos(m.View(), "c.txt")
	if !ok {
		t.Fatal("c.txt not found")
	}
	m.Update(mouseLeftClick(ax, ay))
	m.Update(tea.MouseMsg{X: cx, Y: cy, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Shift: true})
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if !m.panels[0].selected[name] {
			t.Fatalf("shift+click missing %s in selection: %v", name, m.panels[0].selected)
		}
	}
	if m.panels[0].selected["d.txt"] {
		t.Fatal("shift+click should not select d.txt")
	}

	// Header click on sort badge cycles sort
	sx, ok := findTextOnRow(m.View(), 0, "nom ↑")
	if !ok {
		t.Fatal("nom ↑ not found on row 0")
	}
	m.Update(mouseLeftClick(sx, 0))
	if m.panels[0].sortAsc || !strings.Contains(m.status, "tri :") {
		t.Fatalf("clicking header sort badge failed: sortAsc=%v status=%q", m.panels[0].sortAsc, m.status)
	}

	// Header click on path opens remote picker for that panel
	px, ok := findTextOnRow(m.View(), 0, "mega:")
	if !ok {
		t.Fatal("mega: not found on row 0")
	}
	m.Update(mouseLeftClick(px, 0))
	if m.mode != modePickRemote || m.pickTarget != 1 {
		t.Fatalf("clicking right panel header path gave mode=%d pickTarget=%d", m.mode, m.pickTarget)
	}
}

func TestMouseInputAndHelp(t *testing.T) {
	m := fakeModel(120, 40)
	m.mode = modeHelp
	m.Update(mouseLeftClick(20, 10))
	if m.mode != modeNormal {
		t.Fatalf("clicking help did not close it: mode=%d", m.mode)
	}

	got := ""
	m.askInput("Nom :", "hello", func(v string) tea.Cmd {
		got = v
		return nil
	})
	vx, vy, ok := findTextPos(m.View(), "valider")
	if !ok {
		t.Fatal("valider button not found")
	}
	m.Update(mouseLeftClick(vx, vy))
	if got != "hello" || m.mode != modeNormal {
		t.Fatalf("clicking valider gave got=%q mode=%d", got, m.mode)
	}

	got = ""
	m.askInput("Nom :", "world", func(v string) tea.Cmd {
		got = v
		return nil
	})
	ax, ay, ok := findTextPos(m.View(), "annuler")
	if !ok {
		t.Fatal("annuler button not found")
	}
	m.Update(mouseLeftClick(ax, ay))
	if got != "" || m.mode != modeNormal {
		t.Fatalf("clicking annuler gave got=%q mode=%d", got, m.mode)
	}
}
