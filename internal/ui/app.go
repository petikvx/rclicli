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

	// sync dialog and logs
	syncForm  *syncForm
	logs      *rc.LogRing
	logScroll int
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
	started map[int64]string
	errs    []string
}

type doneMsg struct {
	msg string
	err error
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
			m.jobs[id] = &job{id: id, desc: d, started: time.Now()}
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
					msg := fmt.Sprintf("job #%d terminé : %s", u.id, j.desc)
					if strings.Contains(j.desc, "[dry-run]") {
						msg = fmt.Sprintf("simulation #%d terminée – l pour voir ce qui serait fait", u.id)
					}
					m.setStatus(msg, false)
				}
			}
		}
		cmds := []tea.Cmd{jobsTick()}
		if finished {
			cmds = append(cmds, m.refreshBoth())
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
		return m, m.refreshBoth()

	case tea.KeyMsg:
		return m.handleKey(msg)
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

func (m *Model) refreshBoth() tea.Cmd {
	keep := func(i int) string {
		if e, ok := m.panels[i].current(); ok {
			return e.Name
		}
		return ""
	}
	return tea.Batch(m.load(0, keep(0)), m.load(1, keep(1)))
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
				m.quitArmed = false
				return m, tea.Quit
			case "n", "esc":
				m.declineConfirm()
			}
			return m, nil
		}
		switch k.String() {
		case "y", "o", "enter":
			m.mode = modeNormal
			if m.onConfirm != nil {
				return m, m.onConfirm()
			}
		case "n", "esc", "q":
			m.declineConfirm()
		}
		return m, nil
	case modeInput:
		switch k.String() {
		case "enter":
			m.mode = modeNormal
			v := strings.TrimSpace(m.input.Value())
			if v != "" && m.onInput != nil {
				return m, m.onInput(v)
			}
			return m, nil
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
		e, ok := p.current()
		if !ok || !e.IsDir {
			return m, nil
		}
		if e.Name == ".." {
			return m, m.goParent(m.active)
		}
		p.loc = p.loc.Join(e.Name)
		p.selected = map[string]bool{}
		return m, m.load(m.active, "")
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
		active := m.active
		m.askInput("Filtre (vide = tout, glob ex. *.jpg) :", p.filter, func(v string) tea.Cmd {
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
	case "t":
		p.cycleSort()
		m.setStatus("tri : "+strings.TrimSpace(p.sortTitlePart()), false)
	case "k":
		return m, m.killName()
	case "u":
		return m, m.renameFromClipboard()
	case "f2", "r":
		m.mode = modePickRemote
		m.pickTarget = m.active
		m.pickCursor = 0
		return m, m.loadRemotes()
	case "f5", "c":
		return m, m.askTransfer(false)
	case "f6", "m":
		return m, m.askTransfer(true)
	case "f7", "n":
		m.askInput("Nouveau dossier dans "+p.loc.String()+" :", "", func(name string) tea.Cmd {
			loc, c := p.loc.Join(name), m.client
			return func() tea.Msg {
				cx, cancel := ctx()
				defer cancel()
				return doneMsg{msg: "dossier créé : " + loc.String(), err: c.Mkdir(cx, loc)}
			}
		})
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
		p := m.panels[m.pickTarget]
		if m.pickCursor == 0 {
			p.loc = rc.Location{Fs: "/", Path: m.pickHomePath}
		} else {
			p.loc = rc.Location{Fs: m.remotes[m.pickCursor-1].Name + ":"}
		}
		p.selected = map[string]bool{}
		p.entries = nil
		m.mode = modeNormal
		return m, m.load(m.pickTarget, "")
	}
	return m, nil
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
			res := jobsStartedMsg{started: map[int64]string{}}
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

func (m *Model) keyBar() string {
	var keys [][2]string
	switch m.mode {
	case modeJobs:
		keys = [][2]string{{"↑↓", "Choisir"}, {"s", "Stopper"}, {"x", "Effacer finis"}, {"j/Esc", "Retour"}}
	case modeLogs:
		keys = [][2]string{{"↑↓", "Défiler"}, {"End", "Suivre"}, {"l/Esc", "Retour"}}
	case modeSync:
		keys = [][2]string{{"↑↓", "Choisir"}, {"Espace", "Changer"}, {"Entrée", "Éditer/Lancer"}, {"s/Esc", "Fermer"}}
	default:
		keys = [][2]string{{"?", "Aide"}, {"/", "Filtre"}, {"t", "Tri"}, {"r", "Remote"}, {"l", "Logs"}, {"s", "Sync"}, {"c", "Copier"}, {"m", "Déplacer"},
			{"e", "Renommer"}, {"d", "Suppr"}, {"j", "Jobs"}, {"q", "Quitter"}}
	}
	var parts []string
	for _, k := range keys {
		parts = append(parts, keyStyle.Render(" "+k[0]+" ")+keyLabel.Render(" "+k[1]))
	}
	return strings.Join(parts, " ")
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
		w := m.width - 4
		if w > 100 {
			w = 100
		}
		if w < 1 {
			w = 1
		}
		return m.syncView(w, maxH)
	case modeJobs, modeLogs, modeNormal:
		return ""
	default:
		return m.dialog()
	}
}

func (m *Model) View() string {
	if m.width == 0 {
		return "démarrage…"
	}
	paneH := m.jobsPaneHeight()
	h := m.panelHeight() - paneH
	if h < 1 {
		h = 1
	}
	var body string
	switch {
	case m.fullScreen() && (m.mode == modeLogs || (m.mode == modeConfirm && m.confirmBack == modeLogs)):
		body = m.logsView(m.width, h)
	case m.fullScreen():
		body = m.jobsView(m.width, h)
	default:
		body = m.panelsBody(h)
	}
	if fg := m.floating(h); fg != "" {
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
		keys := keyStyle.Render("o/Entrée") + " oui   " + keyStyle.Render("n/Esc") + " non"
		if m.quitArmed {
			keys = keyStyle.Render("o/q/Ctrl+C") + " quitter   " + keyStyle.Render("n/Esc") + " rester"
		}
		return dialogBox.Width(w).Render(m.dialogText + "\n\n" + keys)
	case modeInput:
		m.input.Width = w - 8
		return dialogBox.Width(w).Render(m.dialogText + "\n\n" + m.input.View() + "\n\n" + dimStyle.Render("Entrée valider · Esc annuler"))
	case modePickRemote:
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
		start := 0
		if m.pickCursor >= maxLines && maxLines > 0 {
			start = m.pickCursor - maxLines + 1
		}
		for i := start; i < len(rows) && i < start+maxLines; i++ {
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
		return dialogBox.Render(strings.Join(lines, "\n"))
	case modeHelp:
		return dialogBox.Width(w).Render(helpText)
	}
	return ""
}

const helpText = `rclicli – commander rclone en mode texte

Navigation
  Tab             changer de panneau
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

(une touche pour fermer)`
