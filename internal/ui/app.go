// Package ui implements the two-panel terminal interface.
package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/petikvx/rclicli/internal/rc"
)

type mode int

const (
	modeNormal mode = iota
	modePickRemote
	modeConfirm
	modeInput
	modeJobs
	modeHelp
	modeSync
	modeLogs
	modeMenu
)

// Model is the root Bubble Tea model.
type Model struct {
	client *rc.Client
	panels [2]*panel
	active int
	width  int
	height int
	mode   mode
	reqSeq int

	status    string
	statusErr bool

	// stashedFileName is set by k for u when the OS clipboard is unavailable (typical over SSH).
	stashedFileName string

	// remote picker
	remotes      []rc.RemoteInfo
	pickCursor   int
	pickTarget   int
	pickHomePath string

	// confirm / input dialogs
	dialogText  string
	onConfirm   func() tea.Cmd
	confirmBack mode // mode restored when a confirm dialog is declined
	quitArmed   bool // confirm dialog is the "quit while jobs are running" one
	input       textinput.Model
	onInput     func(string) tea.Cmd

	// jobs
	jobs       map[int64]*job
	jobCursor  int
	jobPolling bool

	// sync dialog, logs, and context menu
	syncForm  *syncForm
	logs      *rc.LogRing
	logScroll int
	menu      *contextMenu

	// last left click for double-click detection in panels
	lastClickAt    time.Time
	lastClickPanel int
	lastClickEntry int
	lastClickLoc   rc.Location
}

// New builds the model with the two initial locations.
func New(c *rc.Client, left, right rc.Location) *Model {
	ti := textinput.New()
	ti.CharLimit = 1024
	home, _ := os.UserHomeDir()
	return &Model{
		client:       c,
		panels:       [2]*panel{newPanel(left), newPanel(right)},
		input:        ti,
		jobs:         map[int64]*job{},
		pickHomePath: strings.Trim(home, "/"),
	}
}

// ---- messages ----

type listedMsg struct {
	panel   int
	reqID   int
	entries []rc.Entry
	keep    string
	err     error
}

type remotesMsg struct {
	remotes []rc.RemoteInfo
	err     error
}

type jobsStartedMsg struct {
	started     map[int64]string
	cleanupDirs map[int64]rc.Location
	focusDirs   map[int64]jobFocus
	errs        []string
}

type doneMsg struct {
	msg   string
	err   error
	panel int
	loc   rc.Location
	focus string
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Minute)
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.load(0, ""), m.load(1, ""), m.loadRemotes())
}

func (m *Model) load(i int, keep string) tea.Cmd {
	p := m.panels[i]
	m.reqSeq++
	p.reqID = m.reqSeq
	p.loading = true
	p.err = ""
	loc, id, c := p.loc, p.reqID, m.client
	return func() tea.Msg {
		cx, cancel := ctx()
		defer cancel()
		list, err := c.List(cx, loc)
		return listedMsg{panel: i, reqID: id, entries: list, keep: keep, err: err}
	}
}

func (m *Model) loadRemotes() tea.Cmd {
	c := m.client
	return func() tea.Msg {
		cx, cancel := ctx()
		defer cancel()
		r, err := c.ListRemotesInfo(cx)
		return remotesMsg{remotes: r, err: err}
	}
}

func (m *Model) setStatus(s string, isErr bool) {
	m.status, m.statusErr = s, isErr
}

// listHeight is the number of visible entries in a panel.
func (m *Model) listHeight() int {
	return m.panelHeight() - m.jobsPaneHeight() - 2
}

func (m *Model) panelHeight() int {
	return m.height - 2 // status + key bar
}

// ---- update ----

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case listedMsg:
		p := m.panels[msg.panel]
		if msg.reqID != p.reqID {
			return m, nil
		}
		p.loading = false
		if msg.err != nil {
			p.err = msg.err.Error()
			p.entries = nil
			if !p.atRoot() {
				p.entries = []rc.Entry{{Name: "..", IsDir: true}}
			}
			m.setStatus(msg.err.Error(), true)
			return m, nil
		}
		p.setEntries(msg.entries, msg.keep)
		return m, nil

	case remotesMsg:
		if msg.err != nil {
			m.setStatus(msg.err.Error(), true)
			if m.mode == modePickRemote {
				m.mode = modeNormal
			}
			return m, nil
		}
		m.remotes = msg.remotes
		return m, nil

	case jobsStartedMsg:
		for id, d := range msg.started {
			j := &job{id: id, desc: d, started: time.Now()}
			if dir, ok := msg.cleanupDirs[id]; ok && dir.Path != "" {
				dc := dir
				j.cleanupDir = &dc
			}
			if fd, ok := msg.focusDirs[id]; ok && fd.name != "" {
				fc := fd
				j.focusDir = &fc
			}
			m.jobs[id] = j
		}
		if len(msg.errs) > 0 {
			m.setStatus(strings.Join(msg.errs, " ; "), true)
		} else if len(msg.started) > 0 {
			m.setStatus(fmt.Sprintf("%d job(s) lancé(s) – j pour suivre", len(msg.started)), false)
		}
		return m, m.startPolling()

	case logsTickMsg:
		if m.mode == modeLogs {
			return m, logsTick()
		}
		return m, nil

	case jobsTickMsg:
		ids := m.runningJobs()
		if len(ids) == 0 {
			m.jobPolling = false
			return m, nil
		}
		return m, pollJobs(m.client, ids)

	case jobsPolledMsg:
		finished := false
		var focus *jobFocus
		cmds := []tea.Cmd{jobsTick()}
		for _, u := range msg.updates {
			j := m.jobs[u.id]
			if j == nil {
				continue
			}
			if u.err != nil {
				// job vanished (expired) – consider it finished
				j.status.Finished = true
				j.status.Error = u.err.Error()
				finished = true
				continue
			}
			j.status = u.status
			j.stats = u.stats
			if u.status.Finished {
				finished = true
				if !u.status.Success {
					msg := fmt.Sprintf("job #%d: %s – l pour les logs", u.id, u.status.Error)
					if strings.HasPrefix(j.desc, "bisync") {
						msg += " (1er lancement : cocher Resync dans s)"
					}
					m.setStatus(msg, true)
				} else {
					var f *jobFocus
					if j.focusDir != nil {
						fc := *j.focusDir
						j.focusDir = nil
						f = &fc
						focus = &fc
					}
					if j.cleanupDir != nil {
						dir, c := *j.cleanupDir, m.client
						j.cleanupDir = nil
						cmds = append(cmds, func() tea.Msg {
							cx, cancel := ctx()
							defer cancel()
							dm := doneMsg{msg: "dossier source supprimé : " + dir.String()}
							if f != nil {
								dm.panel, dm.loc, dm.focus = f.panel, f.loc, f.name
							}
							if err := c.Rmdirs(cx, dir); err != nil {
								dm.err = fmt.Errorf("dossier source %s non supprimé : %w", dir.String(), err)
							}
							return dm
						})
					}
					msg := fmt.Sprintf("job #%d terminé : %s", u.id, j.desc)
					if strings.Contains(j.desc, "[dry-run]") {
						msg = fmt.Sprintf("simulation #%d terminée – l pour voir ce qui serait fait", u.id)
					}
					m.setStatus(msg, false)
				}
			}
		}
		if finished {
			cmds = append(cmds, m.refreshWithFocus(focus))
		}
		return m, tea.Batch(cmds...)

	case renamedMsg:
		return m, m.onRenamed(msg)

	case doneMsg:
		if msg.err != nil {
			m.setStatus(msg.err.Error(), true)
		} else {
			m.setStatus(msg.msg, false)
		}
		var focus *jobFocus
		if msg.focus != "" {
			focus = &jobFocus{panel: msg.panel, loc: msg.loc, name: msg.focus}
		}
		return m, m.refreshWithFocus(focus)

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}
	return m, nil
}

func (m *Model) panelAt(x, y, bodyH int) int {
	if m.width < 3 || y < 0 || y >= bodyH || x < 0 || x >= m.width {
		return -1
	}
	lw := (m.width - 1) / 2
	if x < lw {
		return 0
	}
	if x > lw {
		return 1
	}
	return -1
}

func (m *Model) panelEntryAt(i, x, y, bodyH int) int {
	if bodyH < 3 || y < 1 || y >= bodyH-1 {
		return -1
	}
	lw := (m.width - 1) / 2
	if i == 0 && (x <= 0 || x >= lw-1) {
		return -1
	}
	if i == 1 && (x <= lw+1 || x >= m.width-1) {
		return -1
	}
	p := m.panels[i]
	startY := 1
	if p.err != "" {
		startY = 2
	}
	if y < startY {
		return -1
	}
	idx := p.offset + (y - startY)
	if idx < 0 || idx >= len(p.entries) {
		return -1
	}
	return idx
}

const doubleClickWindow = 400 * time.Millisecond

func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress {
		return m, nil
	}
	switch m.mode {
	case modePickRemote:
		return m.mousePicker(msg)
	case modeMenu:
		return m.mouseMenu(msg)
	case modeConfirm:
		return m.mouseConfirm(msg)
	case modeInput:
		return m.mouseInput(msg)
	case modeHelp:
		return m.mouseHelp(msg)
	case modeJobs:
		return m.mouseJobs(msg)
	case modeLogs:
		return m.mouseLogs(msg)
	case modeSync:
		return m.mouseSync(msg)
	case modeNormal:
	default:
		return m, nil
	}
	if msg.Y == m.height-1 && msg.Button == tea.MouseButtonLeft {
		return m.mouseKeyBar(msg.X)
	}
	if m.width < 3 {
		return m, nil
	}
	bodyH, paneH := m.bodyHeights()
	if pi := m.panelAt(msg.X, msg.Y, bodyH); pi >= 0 {
		p := m.panels[pi]
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			p.move(-1, bodyH-2)
			return m, nil
		case tea.MouseButtonWheelDown:
			p.move(1, bodyH-2)
			return m, nil
		case tea.MouseButtonLeft:
			m.active = pi
			if msg.Y == 0 {
				m.lastClickAt = time.Time{}
				return m, m.clickPanelHeader(pi, msg.X)
			}
			entryIdx := m.panelEntryAt(pi, msg.X, msg.Y, bodyH)
			if entryIdx < 0 {
				m.lastClickAt = time.Time{}
				return m, nil
			}
			if msg.Ctrl {
				m.lastClickAt = time.Time{}
				p.cursor = entryIdx
				p.selAnchor = entryIdx
				p.clamp(bodyH - 2)
				p.toggleSelect()
				return m, nil
			}
			if msg.Shift {
				m.lastClickAt = time.Time{}
				lo, hi := p.selAnchor, entryIdx
				if lo > hi {
					lo, hi = hi, lo
				}
				if lo < 0 {
					lo = 0
				}
				if hi >= len(p.entries) {
					hi = len(p.entries) - 1
				}
				for i := lo; i <= hi; i++ {
					if p.entries[i].Name != ".." {
						p.selected[p.entries[i].Name] = true
					}
				}
				p.cursor = entryIdx
				p.clamp(bodyH - 2)
				return m, nil
			}
			now := time.Now()
			isDouble := p.entries[entryIdx].IsDir &&
				m.lastClickPanel == pi &&
				m.lastClickEntry == entryIdx &&
				m.lastClickLoc == p.loc &&
				!m.lastClickAt.IsZero() &&
				now.Sub(m.lastClickAt) <= doubleClickWindow
			p.cursor = entryIdx
			p.selAnchor = entryIdx
			p.clamp(bodyH - 2)
			if isDouble {
				m.lastClickAt = time.Time{}
				return m, m.enterCurrent()
			}
			m.lastClickAt = now
			m.lastClickPanel = pi
			m.lastClickEntry = entryIdx
			m.lastClickLoc = p.loc
			return m, nil
		case tea.MouseButtonRight:
			m.lastClickAt = time.Time{}
			m.active = pi
			entryIdx := m.panelEntryAt(pi, msg.X, msg.Y, bodyH)
			if entryIdx >= 0 {
				p.cursor = entryIdx
				p.clamp(bodyH - 2)
			}
			m.openContextMenu(pi, entryIdx, msg.X, msg.Y)
			return m, nil
		}
		return m, nil
	}
	if msg.Button == tea.MouseButtonLeft && paneH > 0 && msg.Y >= bodyH && msg.Y < bodyH+paneH && msg.X >= 0 && msg.X < m.width {
		m.mode = modeJobs
		m.jobCursor = 0
	}
	return m, nil
}

func (m *Model) startPolling() tea.Cmd {
	if m.jobPolling || len(m.runningJobs()) == 0 {
		return nil
	}
	m.jobPolling = true
	return pollJobs(m.client, m.runningJobs())
}

func (m *Model) refreshWithFocus(f *jobFocus) tea.Cmd {
	keep := func(i int) string {
		if f != nil && f.panel == i && f.name != "" && m.panels[i].loc == f.loc {
			return f.name
		}
		if e, ok := m.panels[i].current(); ok {
			return e.Name
		}
		return ""
	}
	return tea.Batch(m.load(0, keep(0)), m.load(1, keep(1)))
}

func (m *Model) refreshBoth() tea.Cmd {
	return m.refreshWithFocus(nil)
}

func (m *Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.String() == "ctrl+c" {
		if m.quitArmed {
			return m, tea.Quit
		}
		return m.requestQuit()
	}
	switch m.mode {
	case modePickRemote:
		return m.keyPicker(k)
	case modeConfirm:
		if m.quitArmed {
			switch k.String() {
			case "y", "o", "enter", "q", "f10":
				return m, m.acceptConfirm()
			case "n", "esc":
				m.declineConfirm()
			}
			return m, nil
		}
		switch k.String() {
		case "y", "o", "enter":
			return m, m.acceptConfirm()
		case "n", "esc", "q":
			m.declineConfirm()
		}
		return m, nil
	case modeInput:
		switch k.String() {
		case "enter":
			return m, m.acceptInput()
		case "esc":
			m.mode = modeNormal
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(k)
		return m, cmd
	case modeJobs:
		return m.keyJobs(k)
	case modeSync:
		return m.keySync(k)
	case modeLogs:
		return m.keyLogs(k)
	case modeMenu:
		return m.keyMenu(k)
	case modeHelp:
		m.mode = modeNormal
		return m, nil
	}
	return m.keyNormal(k)
}

func (m *Model) keyNormal(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.panels[m.active]
	h := m.listHeight()
	switch k.String() {
	case "f10", "q":
		return m.requestQuit()
	case "tab", "shift+tab":
		m.active = 1 - m.active
	case "up":
		p.move(-1, h)
	case "down":
		p.move(1, h)
	case "pgup":
		p.move(-h, h)
	case "pgdown":
		p.move(h, h)
	case "home":
		p.cursor = 0
		p.clamp(h)
	case "end":
		p.cursor = len(p.entries) - 1
		p.clamp(h)
	case "enter", "right":
		return m, m.enterCurrent()
	case "backspace", "left":
		return m, m.goParent(m.active)
	case " ", "insert":
		p.toggleSelect()
		p.move(1, h)
	case "*", "a":
		for _, e := range p.entries {
			if e.Name == ".." {
				continue
			}
			if p.selected[e.Name] {
				delete(p.selected, e.Name)
			} else {
				p.selected[e.Name] = true
			}
		}
	case "ctrl+r":
		return m, m.load(m.active, func() string { e, _ := p.current(); return e.Name }())
	case "/", "ctrl+s":
		m.askFilter()
	case "t":
		m.cycleActiveSort()
	case "k":
		return m, m.killName()
	case "u":
		return m, m.renameFromClipboard()
	case "f2", "r":
		return m, m.openRemotePicker()
	case "f5", "c":
		return m, m.askTransfer(false)
	case "f6", "m":
		return m, m.askTransfer(true)
	case "f7", "n":
		m.askMkdir()
	case "e", "shift+f6":
		return m, m.askRename()
	case "f8", "delete", "d":
		return m, m.askDelete()
	case "f4", "s":
		m.openSync()
	case "f3", "l":
		m.mode = modeLogs
		m.logScroll = 0
		return m, logsTick()
	case "f9", "j":
		m.mode = modeJobs
		m.jobCursor = 0
	case "f1", "?":
		m.mode = modeHelp
	case "=":
		// same location in the other panel
		o := m.panels[1-m.active]
		o.loc = p.loc
		o.selected = map[string]bool{}
		return m, m.load(1-m.active, "")
	}
	return m, nil
}

func (m *Model) askFilter() {
	active := m.active
	m.askInput("Filtre (vide = tout, glob ex. *.jpg) :", m.panels[active].filter, func(v string) tea.Cmd {
		m.panels[active].setFilter(v)
		if strings.TrimSpace(v) == "" {
			m.setStatus("filtre effacé", false)
		} else {
			n := len(m.panels[active].entries)
			if !m.panels[active].atRoot() {
				n-- // ".."
			}
			m.setStatus(fmt.Sprintf("filtre « %s » : %d entrée(s)", strings.TrimSpace(v), n), false)
		}
		return nil
	})
}

func (m *Model) cycleActiveSort() {
	p := m.panels[m.active]
	p.cycleSort()
	m.setStatus("tri : "+p.sortBadge(), false)
}

func (m *Model) clickPanelHeader(i, x int) tea.Cmd {
	lw := (m.width - 1) / 2
	pw, ox := lw, 0
	if i == 1 {
		pw, ox = m.width-1-lw, lw+1
	}
	innerW := pw - 2
	if innerW < 1 {
		return nil
	}
	_, _, _, titleX1, titleX2, sortX1, sortX2 := m.panels[i].headerLayout(innerW)
	relX := x - ox
	if sortX2 > sortX1 && relX >= sortX1 && relX < sortX2 {
		m.cycleActiveSort()
		return nil
	}
	if titleX2 > titleX1 && relX >= titleX1 && relX < titleX2 {
		return m.openRemotePicker()
	}
	return nil
}

func (m *Model) enterCurrent() tea.Cmd {
	p := m.panels[m.active]
	e, ok := p.current()
	if !ok || !e.IsDir {
		return nil
	}
	if e.Name == ".." {
		return m.goParent(m.active)
	}
	p.loc = p.loc.Join(e.Name)
	p.selected = map[string]bool{}
	return m.load(m.active, "")
}

func (m *Model) openRemotePicker() tea.Cmd {
	m.mode = modePickRemote
	m.pickTarget = m.active
	m.pickCursor = 0
	return m.loadRemotes()
}

func (m *Model) askMkdir() {
	panelIdx := m.active
	parentLoc := m.panels[panelIdx].loc
	m.askInput("Nouveau dossier dans "+parentLoc.String()+" :", "", func(name string) tea.Cmd {
		loc, c := parentLoc.Join(name), m.client
		return func() tea.Msg {
			cx, cancel := ctx()
			defer cancel()
			err := c.Mkdir(cx, loc)
			dm := doneMsg{msg: "dossier créé : " + loc.String(), err: err}
			if err == nil {
				dm.panel, dm.loc, dm.focus = panelIdx, parentLoc, name
			}
			return dm
		}
	})
}

func (m *Model) goParent(i int) tea.Cmd {
	p := m.panels[i]
	if p.atRoot() {
		return nil
	}
	name := p.loc.Path
	if j := strings.LastIndex(name, "/"); j >= 0 {
		name = name[j+1:]
	}
	p.loc = p.loc.Parent()
	p.selected = map[string]bool{}
	return m.load(i, name)
}

func (m *Model) keyPicker(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(m.remotes) + 1 // + local
	switch k.String() {
	case "esc", "q", "f2", "r":
		m.mode = modeNormal
	case "up":
		if m.pickCursor > 0 {
			m.pickCursor--
		}
	case "down":
		if m.pickCursor < n-1 {
			m.pickCursor++
		}
	case "enter":
		return m, m.selectPickedRemote()
	}
	return m, nil
}

func (m *Model) selectPickedRemote() tea.Cmd {
	p := m.panels[m.pickTarget]
	if m.pickCursor == 0 {
		p.loc = rc.Location{Fs: "/", Path: m.pickHomePath}
	} else {
		p.loc = rc.Location{Fs: m.remotes[m.pickCursor-1].Name + ":"}
	}
	p.selected = map[string]bool{}
	p.entries = nil
	m.mode = modeNormal
	return m.load(m.pickTarget, "")
}

func (m *Model) mousePicker(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	n := len(m.remotes) + 1
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if m.pickCursor > 0 {
			m.pickCursor--
		}
		return m, nil
	case tea.MouseButtonWheelDown:
		if m.pickCursor < n-1 {
			m.pickCursor++
		}
		return m, nil
	case tea.MouseButtonLeft:
	default:
		return m, nil
	}
	bodyH, _ := m.bodyHeights()
	box, start, end := m.pickerBox()
	x, y, fgW, fgH := overlayRect(box, m.width, bodyH)
	if msg.X <= x || msg.X >= x+fgW-1 || msg.Y < y || msg.Y >= y+fgH || msg.Y >= bodyH {
		return m, nil
	}
	// border (1) + top padding (1) + title (1) + blank line (1)
	row := start + (msg.Y - (y + 4))
	if row < start || row >= end {
		return m, nil
	}
	m.pickCursor = row
	return m, m.selectPickedRemote()
}

func (m *Model) keyJobs(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	jobs := m.sortedJobs()
	switch k.String() {
	case "esc", "q", "f9", "j":
		m.mode = modeNormal
	case "up":
		if m.jobCursor > 0 {
			m.jobCursor--
		}
	case "down":
		if m.jobCursor < len(jobs)-1 {
			m.jobCursor++
		}
	case "s", "f8":
		if m.jobCursor < len(jobs) && !jobs[m.jobCursor].status.Finished {
			id, c := jobs[m.jobCursor].id, m.client
			return m, func() tea.Msg {
				cx, cancel := ctx()
				defer cancel()
				err := c.JobStop(cx, id)
				return doneMsg{msg: fmt.Sprintf("arrêt du job #%d demandé", id), err: err}
			}
		}
	case "x":
		// clear finished jobs
		for id, j := range m.jobs {
			if j.status.Finished {
				delete(m.jobs, id)
			}
		}
		m.jobCursor = 0
	}
	return m, nil
}

func (m *Model) askConfirm(text string, f func() tea.Cmd) {
	m.dialogText, m.onConfirm, m.mode = text, f, modeConfirm
	m.confirmBack = modeNormal
	m.quitArmed = false
}

func (m *Model) acceptConfirm() tea.Cmd {
	if m.quitArmed {
		m.quitArmed = false
		return tea.Quit
	}
	m.mode = modeNormal
	if m.onConfirm != nil {
		return m.onConfirm()
	}
	return nil
}

func (m *Model) confirmButtons() (yesKey, yesLabel, noKey, noLabel string) {
	if m.quitArmed {
		return "o/q/Ctrl+C", " quitter", "n/Esc", " rester"
	}
	return "o/Entrée", " oui", "n/Esc", " non"
}

func (m *Model) confirmBox() (box string, yesX1, yesX2, noX1, noX2, btnRowOffset int) {
	w := m.width - 10
	if w > 80 {
		w = 80
	}
	yesKey, yesLabel, noKey, noLabel := m.confirmButtons()
	yesText := keyStyle.Render(" "+yesKey+" ") + yesLabel
	gap := "   "
	noText := keyStyle.Render(" "+noKey+" ") + noLabel
	keys := yesText + gap + noText

	// dialogBox has border (1) + left padding (2)
	yesX1 = 3
	yesX2 = yesX1 + lipgloss.Width(yesText)
	noX1 = yesX2 + lipgloss.Width(gap)
	noX2 = noX1 + lipgloss.Width(noText)

	box = dialogBox.Width(w).Render(m.dialogText + "\n\n" + keys)
	// last two lines are bottom padding (1) and bottom border (1)
	btnRowOffset = len(strings.Split(box, "\n")) - 3
	return box, yesX1, yesX2, noX1, noX2, btnRowOffset
}

func (m *Model) mouseConfirm(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	bodyH, _ := m.bodyHeights()
	box, yesX1, yesX2, noX1, noX2, btnRowOffset := m.confirmBox()
	x, y, _, fgH := overlayRect(box, m.width, bodyH)
	if btnRowOffset < 2 || y+btnRowOffset >= bodyH || fgH < 4 || msg.Y != y+btnRowOffset {
		return m, nil
	}
	relX := msg.X - x
	switch {
	case relX >= yesX1 && relX < yesX2:
		return m, m.acceptConfirm()
	case relX >= noX1 && relX < noX2:
		m.declineConfirm()
	}
	return m, nil
}

func (m *Model) declineConfirm() {
	m.mode = m.confirmBack
	m.quitArmed = false
	m.onConfirm = nil
}

// requestQuit leaves at once when nothing is running. Otherwise it asks,
// because stopping the interface also stops the rclone daemon and its jobs.
// Cancelling returns to the screen the user was on. A second Ctrl+C,
// or q / F10 on that dialog, quits anyway.
func (m *Model) requestQuit() (tea.Model, tea.Cmd) {
	n := len(m.runningJobs())
	if n == 0 || m.quitArmed {
		return m, tea.Quit
	}
	back := m.mode
	if back == modeConfirm {
		back = modeNormal
	}
	var text string
	if n == 1 {
		text = "1 job en cours.\nQuitter l'interrompt.\n\nQuitter quand même ?"
	} else {
		text = fmt.Sprintf("%d jobs en cours.\nQuitter les interrompt.\n\nQuitter quand même ?", n)
	}
	m.askConfirm(text, func() tea.Cmd { return tea.Quit })
	m.quitArmed = true
	m.confirmBack = back
	return m, nil
}

func (m *Model) acceptInput() tea.Cmd {
	m.mode = modeNormal
	v := strings.TrimSpace(m.input.Value())
	if v != "" && m.onInput != nil {
		return m.onInput(v)
	}
	return nil
}

func (m *Model) inputBox() (box string, okX1, okX2, cancelX1, cancelX2, btnRowOffset int) {
	w := m.width - 10
	if w > 80 {
		w = 80
	}
	m.input.Width = w - 8
	okText := keyStyle.Render(" Entrée ") + " valider"
	gap := "   "
	cancelText := keyStyle.Render(" Esc ") + " annuler"
	btns := okText + gap + cancelText

	okX1 = 3
	okX2 = okX1 + lipgloss.Width(okText)
	cancelX1 = okX2 + lipgloss.Width(gap)
	cancelX2 = cancelX1 + lipgloss.Width(cancelText)

	box = dialogBox.Width(w).Render(m.dialogText + "\n\n" + m.input.View() + "\n\n" + btns)
	btnRowOffset = len(strings.Split(box, "\n")) - 3
	return box, okX1, okX2, cancelX1, cancelX2, btnRowOffset
}

func (m *Model) mouseInput(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	bodyH, _ := m.bodyHeights()
	box, okX1, okX2, cancelX1, cancelX2, btnRowOffset := m.inputBox()
	x, y, _, fgH := overlayRect(box, m.width, bodyH)
	if btnRowOffset < 2 || y+btnRowOffset >= bodyH || fgH < 4 || msg.Y != y+btnRowOffset {
		return m, nil
	}
	relX := msg.X - x
	switch {
	case relX >= okX1 && relX < okX2:
		return m, m.acceptInput()
	case relX >= cancelX1 && relX < cancelX2:
		m.mode = modeNormal
	}
	return m, nil
}

func (m *Model) mouseHelp(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button == tea.MouseButtonLeft {
		m.mode = modeNormal
	}
	return m, nil
}

func (m *Model) askInput(text, value string, f func(string) tea.Cmd) {
	m.dialogText, m.onInput, m.mode = text, f, modeInput
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.input.Focus()
}

func describe(entries []rc.Entry) string {
	if len(entries) == 1 {
		return entries[0].Name
	}
	return fmt.Sprintf("%d éléments", len(entries))
}

func (m *Model) askTransfer(move bool) tea.Cmd {
	src, dst := m.panels[m.active], m.panels[1-m.active]
	items := src.targets()
	if len(items) == 0 {
		return nil
	}
	if src.loc == dst.loc {
		m.setStatus("source et destination identiques", true)
		return nil
	}
	verb := "Copier"
	if move {
		verb = "Déplacer"
	}
	text := fmt.Sprintf("%s %s\n  de   %s\n  vers %s ?", verb, describe(items), src.loc.String(), dst.loc.String())
	srcLoc, dstLoc, c := src.loc, dst.loc, m.client
	m.askConfirm(text, func() tea.Cmd {
		src.selected = map[string]bool{}
		return func() tea.Msg {
			cx, cancel := ctx()
			defer cancel()
			res := jobsStartedMsg{started: map[int64]string{}, cleanupDirs: map[int64]rc.Location{}}
			for _, e := range items {
				s, d := srcLoc.Join(e.Name), dstLoc.Join(e.Name)
				var id int64
				var err error
				switch {
				case e.IsDir && move:
					id, err = c.MoveDir(cx, s, d)
				case e.IsDir:
					id, err = c.CopyDir(cx, s, d)
				case move:
					id, err = c.MoveFile(cx, s, d)
				default:
					id, err = c.CopyFile(cx, s, d)
				}
				if err != nil {
					res.errs = append(res.errs, err.Error())
					continue
				}
				op := "copy"
				if move {
					op = "move"
				}
				res.started[id] = fmt.Sprintf("%s %s → %s", op, s.String(), d.String())
				if e.IsDir && move {
					res.cleanupDirs[id] = s
				}
			}
			return res
		}
	})
	return nil
}

func (m *Model) askDelete() tea.Cmd {
	p := m.panels[m.active]
	items := p.targets()
	if len(items) == 0 {
		return nil
	}
	text := fmt.Sprintf("SUPPRIMER %s dans %s ?\n  (les dossiers sont supprimés avec tout leur contenu)", describe(items), p.loc.String())
	loc, c := p.loc, m.client
	m.askConfirm(text, func() tea.Cmd {
		p.selected = map[string]bool{}
		return func() tea.Msg {
			cx, cancel := ctx()
			defer cancel()
			res := jobsStartedMsg{started: map[int64]string{}}
			for _, e := range items {
				t := loc.Join(e.Name)
				var id int64
				var err error
				if e.IsDir {
					id, err = c.Purge(cx, t)
				} else {
					id, err = c.DeleteFile(cx, t)
				}
				if err != nil {
					res.errs = append(res.errs, err.Error())
					continue
				}
				res.started[id] = "delete " + t.String()
			}
			return res
		}
	})
	return nil
}

// ---- view ----

var (
	keyStyle    = lipgloss.NewStyle().Background(lipgloss.Color("#005f87")).Foreground(lipgloss.Color("#ffffff"))
	keyLabel    = lipgloss.NewStyle().Foreground(lipgloss.Color("#d0d0d0"))
	statusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#87d787"))
	jobStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffd75f"))
	sepStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#5fafff"))
	dialogBox   = lipgloss.NewStyle().Border(lipgloss.DoubleBorder()).BorderForeground(lipgloss.Color("#ffd75f")).Padding(1, 2)
)

type keyBarItem struct {
	key   string
	label string
	act   string
}

func (m *Model) keyBarItems() []keyBarItem {
	switch m.mode {
	case modeJobs:
		return []keyBarItem{
			{"↑↓", "Choisir", ""},
			{"s", "Stopper", ""},
			{"x", "Effacer finis", ""},
			{"j/Esc", "Retour", "back"},
		}
	case modeLogs:
		return []keyBarItem{
			{"↑↓", "Défiler", ""},
			{"End", "Suivre", "logEnd"},
			{"l/Esc", "Retour", "back"},
		}
	case modeSync:
		return []keyBarItem{
			{"↑↓", "Choisir", ""},
			{"Espace", "Changer", ""},
			{"Entrée", "Éditer/Lancer", ""},
			{"s/Esc", "Fermer", "back"},
		}
	case modeMenu:
		return []keyBarItem{
			{"↑↓", "Choisir", ""},
			{"Entrée/Clic", "Exécuter", ""},
			{"Esc", "Fermer", "back"},
		}
	default:
		return []keyBarItem{
			{"?", "Aide", "help"},
			{"/", "Filtre", "filter"},
			{"t", "Tri", "sort"},
			{"r", "Remote", "remote"},
			{"l", "Logs", "logs"},
			{"s", "Sync", "sync"},
			{"c", "Copier", ""},
			{"m", "Déplacer", ""},
			{"e", "Renommer", ""},
			{"d", "Suppr", ""},
			{"j", "Jobs", "jobs"},
			{"q", "Quitter", ""},
		}
	}
}

func (m *Model) keyBar() string {
	items := m.keyBarItems()
	parts := make([]string, 0, len(items))
	for _, k := range items {
		parts = append(parts, keyStyle.Render(" "+k.key+" ")+keyLabel.Render(" "+k.label))
	}
	return strings.Join(parts, " ")
}

func (m *Model) mouseKeyBar(x int) (tea.Model, tea.Cmd) {
	if x < 0 || x >= m.width {
		return m, nil
	}
	cur := 0
	for i, it := range m.keyBarItems() {
		if i > 0 {
			cur++ // single space separator
		}
		seg := keyStyle.Render(" "+it.key+" ") + keyLabel.Render(" "+it.label)
		w := lipgloss.Width(seg)
		if x >= cur && x < cur+w {
			return m, m.runKeyBarAction(it.act)
		}
		cur += w
	}
	return m, nil
}

func (m *Model) runKeyBarAction(act string) tea.Cmd {
	switch act {
	case "back":
		if m.mode == modeMenu {
			m.closeMenu()
			return nil
		}
		if m.mode == modeSync && m.syncForm != nil && m.syncForm.editing {
			m.syncForm.editing = false
			m.syncForm.input.Blur()
		}
		m.mode = modeNormal
	case "logEnd":
		m.logScroll = 0
	case "help":
		m.mode = modeHelp
	case "filter":
		m.askFilter()
	case "sort":
		m.cycleActiveSort()
	case "remote":
		return m.openRemotePicker()
	case "logs":
		m.mode = modeLogs
		m.logScroll = 0
		return logsTick()
	case "sync":
		m.openSync()
	case "jobs":
		m.mode = modeJobs
		m.jobCursor = 0
	}
	return nil
}

func (m *Model) statusLine() string {
	left := m.status
	st := statusStyle
	if m.statusErr {
		st = errStyle
	}
	right := ""
	if m.jobsPaneHeight() == 0 {
		right = m.jobsSummary()
	}
	space := m.width - lipgloss.Width(right) - 1
	if space < 0 {
		space = 0
	}
	return st.Render(fit(" "+left, space)) + " " + jobStyle.Render(right)
}

// fullScreen is the jobs or logs view, which replaces the panels. A confirm
// opened from there (quitting while a job runs) stays on that view.
func (m *Model) fullScreen() bool {
	if m.mode == modeJobs || m.mode == modeLogs {
		return true
	}
	return m.mode == modeConfirm && (m.confirmBack == modeJobs || m.confirmBack == modeLogs)
}

func (m *Model) panelsBody(h int) string {
	if h < 1 || m.width < 3 {
		return ""
	}
	lw := (m.width - 1) / 2
	rw := m.width - 1 - lw
	sep := sepStyle.Render(strings.TrimRight(strings.Repeat("┃\n", h), "\n"))
	return lipgloss.JoinHorizontal(lipgloss.Top,
		m.panels[0].view(lw, h, m.active == 0),
		sep,
		m.panels[1].view(rw, h, m.active == 1))
}

// floating is the dialog drawn over the current screen. Jobs and logs stay
// full screen; every other box keeps the panels visible around it.
func (m *Model) floating(maxH int) string {
	switch m.mode {
	case modeSync:
		return m.syncView(m.syncDialogWidth(), maxH)
	case modeJobs, modeLogs, modeNormal, modeMenu:
		return ""
	default:
		return m.dialog()
	}
}

func (m *Model) bodyHeights() (bodyH, paneH int) {
	paneH = m.jobsPaneHeight()
	bodyH = m.panelHeight() - paneH
	if bodyH < 1 {
		bodyH = 1
	}
	return bodyH, paneH
}

func (m *Model) View() string {
	if m.width == 0 {
		return "démarrage…"
	}
	h, paneH := m.bodyHeights()
	var body string
	switch {
	case m.fullScreen() && (m.mode == modeLogs || (m.mode == modeConfirm && m.confirmBack == modeLogs)):
		body = m.logsView(m.width, h)
	case m.fullScreen():
		body = m.jobsView(m.width, h)
	default:
		body = m.panelsBody(h)
	}
	if m.mode == modeMenu && m.menu != nil {
		fg, x, y, _ := m.menuView(h)
		if fg != "" {
			body = overlayAt(body, fg, x, y, m.width, h)
		}
	} else if fg := m.floating(h); fg != "" {
		body = overlayCenter(body, fg, m.width, h)
	}
	bar := lipgloss.NewStyle().MaxWidth(m.width).Render(m.keyBar())
	if paneH > 0 {
		return lipgloss.JoinVertical(lipgloss.Left, body, m.jobsPane(m.width), m.statusLine(), bar)
	}
	return lipgloss.JoinVertical(lipgloss.Left, body, m.statusLine(), bar)
}

func (m *Model) dialog() string {
	w := m.width - 10
	if w > 80 {
		w = 80
	}
	switch m.mode {
	case modeConfirm:
		box, _, _, _, _, _ := m.confirmBox()
		return box
	case modeInput:
		box, _, _, _, _, _ := m.inputBox()
		return box
	case modePickRemote:
		box, _, _ := m.pickerBox()
		return box
	case modeHelp:
		return dialogBox.Width(w).Render(helpText)
	}
	return ""
}

func (m *Model) pickerBox() (box string, start, end int) {
	var lines []string
	lines = append(lines, fmt.Sprintf("Remote pour le panneau %s :", map[int]string{0: "gauche", 1: "droit"}[m.pickTarget]), "")
	type row struct{ name, typ string }
	rows := []row{{"local", "disque  /" + m.pickHomePath}}
	nameW := len("local")
	for _, r := range m.remotes {
		t := r.Type
		if r.Provider != "" {
			t += " (" + r.Provider + ")"
		}
		rows = append(rows, row{r.Name + ":", t})
		if len(r.Name)+1 > nameW {
			nameW = len(r.Name) + 1
		}
	}
	maxLines := m.panelHeight() - 10
	if maxLines < 0 {
		maxLines = 0
	}
	start = 0
	if m.pickCursor >= maxLines && maxLines > 0 {
		start = m.pickCursor - maxLines + 1
	}
	end = start + maxLines
	if end > len(rows) {
		end = len(rows)
	}
	for i := start; i < end; i++ {
		name := fit(" "+rows[i].name, nameW+3)
		typ := fit(rows[i].typ, 30)
		if i == m.pickCursor {
			lines = append(lines, cursorActive.Render(name+typ))
		} else {
			lines = append(lines, name+dimStyle.Render(typ))
		}
	}
	if len(m.remotes) == 0 {
		lines = append(lines, dimStyle.Render(" (chargement des remotes…)"))
	}
	return dialogBox.Render(strings.Join(lines, "\n")), start, end
}

const helpText = `rclicli – commander rclone en mode texte

Navigation
  Tab / clic      changer de panneau (clic Jobs : détails, titre : Remote/Tri)
  Clic G / 2×clic sélectionner / ouvrir un dossier (Ctrl/Shift+clic : multi-sél.)
  Clic D / Molette menu contextuel / défiler (panneaux, Jobs, Logs, Sync, Remote)
  ↑↓ PgUp PgDn    se déplacer       Home/End  début/fin
  Entrée / →      ouvrir le dossier
  ← / Ret. arr.   dossier parent
  Espace / Ins    sélectionner      a / *  inverser la sélection

Actions
  r   choisir le remote (ou local) du panneau
  c   copier vers l'autre panneau
  m   déplacer vers l'autre panneau
  e   renommer (dialogue)
  k   couper le nom : supprimer le fichier (nom gardé pour u, presse-papiers si possible)
  u   coller le nom : renommer avec le presse-papiers ou le nom du dernier k
  n   nouveau dossier
  d   supprimer (ou Suppr)
  s   sync / copy / bisync avec options
  =   même emplacement dans l'autre panneau
  Ctrl+R   rafraîchir le listing
  / ou Ctrl+S   filtrer le panneau actif (glob, ex. *.jpg)
  t   cycle de tri (nom / taille / date, ↑↓)

Vues
  j   jobs (progression ; s = stopper, x = effacer les finis)
  l   logs de rclone (résultat des dry-run)
  ?   cette aide
  q   quitter (demande confirmation s'il reste des jobs)

Les touches F1–F10 façon Midnight Commander marchent aussi.

© PetiK 2026 · (une touche pour fermer)`
