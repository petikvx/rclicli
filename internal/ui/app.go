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

	// remote picker
	remotes      []rc.RemoteInfo
	pickCursor   int
	pickTarget   int
	pickHomePath string

	// confirm / input dialogs
	dialogText string
	onConfirm  func() tea.Cmd
	input      textinput.Model
	onInput    func(string) tea.Cmd

	// jobs
	jobs       map[int64]*job
	jobCursor  int
	jobPolling bool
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
	return tea.Batch(m.load(0, ""), m.load(1, ""))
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

func (m *Model) setStatus(s string, isErr bool) {
	m.status, m.statusErr = s, isErr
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
			m.mode = modeNormal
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
			m.setStatus(fmt.Sprintf("%d job(s) lancé(s) – F9 pour suivre", len(msg.started)), false)
		}
		return m, m.startPolling()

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
					m.setStatus(fmt.Sprintf("job #%d: %s", u.id, u.status.Error), true)
				} else {
					m.setStatus(fmt.Sprintf("job #%d terminé : %s", u.id, j.desc), false)
				}
			}
		}
		cmds := []tea.Cmd{jobsTick()}
		if finished {
			cmds = append(cmds, m.refreshBoth())
		}
		return m, tea.Batch(cmds...)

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
		return m, tea.Quit
	}
	switch m.mode {
	case modePickRemote:
		return m.keyPicker(k)
	case modeConfirm:
		switch k.String() {
		case "y", "o", "enter":
			m.mode = modeNormal
			if m.onConfirm != nil {
				return m, m.onConfirm()
			}
		case "n", "esc", "q":
			m.mode = modeNormal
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
	case modeHelp:
		m.mode = modeNormal
		return m, nil
	}
	return m.keyNormal(k)
}

func (m *Model) keyNormal(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.panels[m.active]
	h := m.panelHeight() - 2
	switch k.String() {
	case "f10", "q":
		return m, tea.Quit
	case "tab", "shift+tab":
		m.active = 1 - m.active
	case "up", "k":
		p.move(-1, h)
	case "down", "j":
		p.move(1, h)
	case "pgup":
		p.move(-h, h)
	case "pgdown":
		p.move(h, h)
	case "home", "g":
		p.cursor = 0
		p.clamp(h)
	case "end", "G":
		p.cursor = len(p.entries) - 1
		p.clamp(h)
	case "enter", "right", "l":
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
	case "backspace", "left", "h":
		return m, m.goParent(m.active)
	case " ", "insert":
		p.toggleSelect()
		p.move(1, h)
	case "*":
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
	case "f2", "r":
		m.mode = modePickRemote
		m.pickTarget = m.active
		m.pickCursor = 0
		c := m.client
		return m, func() tea.Msg {
			cx, cancel := ctx()
			defer cancel()
			r, err := c.ListRemotesInfo(cx)
			return remotesMsg{remotes: r, err: err}
		}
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
	case "f8", "delete", "d":
		return m, m.askDelete()
	case "f9", "J":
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
	case "up", "k":
		if m.pickCursor > 0 {
			m.pickCursor--
		}
	case "down", "j":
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
	case "esc", "q", "f9", "J":
		m.mode = modeNormal
	case "up", "k":
		if m.jobCursor > 0 {
			m.jobCursor--
		}
	case "down", "j":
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
		keys = [][2]string{{"↑↓", "Choisir"}, {"s", "Stopper"}, {"x", "Purger finis"}, {"Esc", "Retour"}}
	default:
		keys = [][2]string{{"F1", "Aide"}, {"F2", "Remote"}, {"F5", "Copier"}, {"F6", "Déplacer"},
			{"F7", "Mkdir"}, {"F8", "Suppr"}, {"F9", "Jobs"}, {"F10", "Quitter"}}
	}
	var parts []string
	for _, k := range keys {
		parts = append(parts, keyStyle.Render(k[0])+keyLabel.Render(k[1]))
	}
	return strings.Join(parts, " ")
}

func (m *Model) statusLine() string {
	left := m.status
	st := statusStyle
	if m.statusErr {
		st = errStyle
	}
	right := m.jobsSummary()
	space := m.width - lipgloss.Width(right) - 1
	if space < 0 {
		space = 0
	}
	return st.Render(fit(" "+left, space)) + " " + jobStyle.Render(right)
}

func (m *Model) View() string {
	if m.width == 0 {
		return "démarrage…"
	}
	h := m.panelHeight()
	var body string
	if m.mode == modeJobs {
		body = m.jobsView(m.width, h)
	} else {
		lw := (m.width - 1) / 2
		rw := m.width - 1 - lw
		sep := sepStyle.Render(strings.TrimRight(strings.Repeat("┃\n", h), "\n"))
		body = lipgloss.JoinHorizontal(lipgloss.Top,
			m.panels[0].view(lw, h, m.active == 0),
			sep,
			m.panels[1].view(rw, h, m.active == 1))
	}

	if d := m.dialog(); d != "" {
		body = lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, d,
			lipgloss.WithWhitespaceChars(" "))
	}
	bar := lipgloss.NewStyle().MaxWidth(m.width).Render(m.keyBar())
	return lipgloss.JoinVertical(lipgloss.Left, body, m.statusLine(), bar)
}

func (m *Model) dialog() string {
	w := m.width - 10
	if w > 80 {
		w = 80
	}
	switch m.mode {
	case modeConfirm:
		return dialogBox.Width(w).Render(m.dialogText + "\n\n" + keyStyle.Render("o/Entrée") + " oui   " + keyStyle.Render("n/Esc") + " non")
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

Tab           changer de panneau
↑↓ PgUp PgDn  se déplacer        Home/End  début/fin
Entrée / →    ouvrir le dossier  ← / Retour arrière  dossier parent
Espace / Ins  sélectionner       *  inverser la sélection
F2 / r        choisir le remote (ou local) du panneau
=             même emplacement dans l'autre panneau
Ctrl+R        rafraîchir
F5 / c        copier vers l'autre panneau
F6 / m        déplacer vers l'autre panneau
F7 / n        créer un dossier
F8 / d / Suppr supprimer
F9 / J        jobs (progression, s = stopper)
F10 / q       quitter

(une touche pour fermer)`
