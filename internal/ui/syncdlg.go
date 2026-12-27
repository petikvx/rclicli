package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/petikvx/rclicli/internal/rc"
)

const (
	syncCopy = iota
	syncSync
	syncBisync
)

var (
	syncModes      = []string{"copy", "sync", "bisync"}
	deleteModes    = []string{"after", "during", "before"}
	deleteModeVals = []int{3, 2, 1} // rclone DeleteMode values
	conflictModes  = []string{"none", "newer", "older", "larger", "smaller", "path1", "path2"}
)

// syncForm holds the sync/bisync dialog state. It is kept between openings so
// the user finds back their last options.
type syncForm struct {
	mode     int
	src, dst rc.Location

	dryRun, checksum, sizeOnly, ignoreExisting, update, trackRenames bool
	emptyDirs, deleteExcluded                                        bool
	transfers, checkers                                              string
	include, exclude, maxAge, minSize, maxSize                       string

	// sync
	deleteMode int
	maxDelete  string
	backupDir  string

	// bisync
	resync, resilient, force, checkAccess bool
	conflict                              int
	maxDeletePct                          string

	cursor  int
	offset  int
	editing bool
	input   textinput.Model
	err     string
}

func newSyncForm() *syncForm {
	ti := textinput.New()
	ti.CharLimit = 1024
	return &syncForm{
		mode: syncCopy, dryRun: true,
		transfers: "4", checkers: "8",
		maxDelete: "", maxDeletePct: "50",
		input: ti,
	}
}

type fieldKind int

const (
	kHeader fieldKind = iota
	kBool
	kEnum
	kText
	kAction
)

type field struct {
	kind  fieldKind
	label string
	flag  string // equivalent CLI flag, shown as hint
	b     *bool
	s     *string
	enum  *int
	vals  []string
	act   string
}

func (f *syncForm) fields() []field {
	fs := []field{
		{kind: kEnum, label: "Mode", enum: &f.mode, vals: syncModes},
		{kind: kAction, label: "⇄ Inverser source / destination", act: "swap"},
		{kind: kBool, label: "Dry-run (simulation, rien n'est modifié)", flag: "--dry-run", b: &f.dryRun},
		{kind: kHeader, label: "Comparaison"},
		{kind: kBool, label: "Checksum", flag: "--checksum", b: &f.checksum},
		{kind: kBool, label: "Taille uniquement", flag: "--size-only", b: &f.sizeOnly},
	}
	if f.mode != syncBisync {
		fs = append(fs,
			field{kind: kBool, label: "Ignorer les fichiers existants", flag: "--ignore-existing", b: &f.ignoreExisting},
			field{kind: kBool, label: "Ne pas écraser les plus récents", flag: "--update", b: &f.update},
		)
	}
	fs = append(fs,
		field{kind: kHeader, label: "Performances"},
		field{kind: kText, label: "Transferts parallèles", flag: "--transfers", s: &f.transfers},
		field{kind: kText, label: "Checkers", flag: "--checkers", s: &f.checkers},
		field{kind: kHeader, label: "Filtres (motifs séparés par des virgules)"},
		field{kind: kText, label: "Inclure", flag: "--include", s: &f.include},
		field{kind: kText, label: "Exclure", flag: "--exclude", s: &f.exclude},
		field{kind: kText, label: "Âge max (ex. 7d, 2h)", flag: "--max-age", s: &f.maxAge},
		field{kind: kText, label: "Taille min (ex. 10k)", flag: "--min-size", s: &f.minSize},
		field{kind: kText, label: "Taille max (ex. 1G)", flag: "--max-size", s: &f.maxSize},
		field{kind: kBool, label: "Copier les dossiers vides", flag: "--create-empty-src-dirs", b: &f.emptyDirs},
	)
	switch f.mode {
	case syncSync:
		fs = append(fs,
			field{kind: kHeader, label: "Suppression sur la destination"},
			field{kind: kEnum, label: "Moment de suppression", flag: "--delete-*", enum: &f.deleteMode, vals: deleteModes},
			field{kind: kBool, label: "Supprimer aussi les exclus", flag: "--delete-excluded", b: &f.deleteExcluded},
			field{kind: kBool, label: "Détecter les renommages", flag: "--track-renames", b: &f.trackRenames},
			field{kind: kText, label: "Max suppressions (vide = illimité)", flag: "--max-delete", s: &f.maxDelete},
			field{kind: kText, label: "Dossier de sauvegarde (backup-dir)", flag: "--backup-dir", s: &f.backupDir},
		)
	case syncBisync:
		fs = append(fs,
			field{kind: kHeader, label: "Bisync"},
			field{kind: kBool, label: "Resync (obligatoire au 1er lancement)", flag: "--resync", b: &f.resync},
			field{kind: kEnum, label: "Résolution des conflits", flag: "--conflict-resolve", enum: &f.conflict, vals: conflictModes},
			field{kind: kText, label: "Max suppressions (%)", flag: "--max-delete", s: &f.maxDeletePct},
			field{kind: kBool, label: "Ignorer la limite (force)", flag: "--force", b: &f.force},
			field{kind: kBool, label: "Résilient (réessayer après erreurs)", flag: "--resilient", b: &f.resilient},
			field{kind: kBool, label: "Vérifier RCLONE_TEST (check-access)", flag: "--check-access", b: &f.checkAccess},
		)
	}
	fs = append(fs, field{kind: kAction, label: "▶ Lancer", act: "run"})
	return fs
}

func splitPatterns(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@%+,", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// request builds the rc call and the equivalent rclone command line.
func (f *syncForm) request() (method string, params map[string]any, cli string, err error) {
	src, dst := f.src.String(), f.dst.String()
	cfg := map[string]any{}
	flt := map[string]any{}
	args := []string{"rclone", syncModes[f.mode], shellQuote(src), shellQuote(dst)}
	add := func(a ...string) { args = append(args, a...) }

	atoi := func(name, v string, min int) (int, error) {
		n, e := strconv.Atoi(strings.TrimSpace(v))
		if e != nil || n < min {
			return 0, fmt.Errorf("%s : nombre entier ≥ %d attendu", name, min)
		}
		return n, nil
	}
	t, err := atoi("Transferts", f.transfers, 1)
	if err != nil {
		return
	}
	c, err := atoi("Checkers", f.checkers, 1)
	if err != nil {
		return
	}
	cfg["Transfers"], cfg["Checkers"] = t, c
	add("--transfers", strconv.Itoa(t), "--checkers", strconv.Itoa(c))

	if f.dryRun {
		cfg["DryRun"] = true
		add("--dry-run")
	}
	if f.checksum {
		cfg["CheckSum"] = true
		add("--checksum")
	}
	if f.sizeOnly {
		cfg["SizeOnly"] = true
		add("--size-only")
	}
	if f.mode != syncBisync {
		if f.ignoreExisting {
			cfg["IgnoreExisting"] = true
			add("--ignore-existing")
		}
		if f.update {
			cfg["UpdateOlder"] = true
			add("--update")
		}
	}
	if inc := splitPatterns(f.include); len(inc) > 0 {
		flt["IncludeRule"] = inc
		for _, p := range inc {
			add("--include", shellQuote(p))
		}
	}
	if exc := splitPatterns(f.exclude); len(exc) > 0 {
		flt["ExcludeRule"] = exc
		for _, p := range exc {
			add("--exclude", shellQuote(p))
		}
	}
	for _, o := range []struct{ v, key, flag string }{
		{f.maxAge, "MaxAge", "--max-age"},
		{f.minSize, "MinSize", "--min-size"},
		{f.maxSize, "MaxSize", "--max-size"},
	} {
		if v := strings.TrimSpace(o.v); v != "" {
			flt[o.key] = v
			add(o.flag, shellQuote(v))
		}
	}

	params = map[string]any{}
	switch f.mode {
	case syncCopy, syncSync:
		method = "sync/" + syncModes[f.mode]
		params["srcFs"], params["dstFs"] = src, dst
		if f.emptyDirs {
			params["createEmptySrcDirs"] = true
			add("--create-empty-src-dirs")
		}
		if f.mode == syncSync {
			cfg["DeleteMode"] = deleteModeVals[f.deleteMode]
			add("--delete-" + deleteModes[f.deleteMode])
			if f.deleteExcluded {
				flt["DeleteExcluded"] = true
				add("--delete-excluded")
			}
			if f.trackRenames {
				cfg["TrackRenames"] = true
				add("--track-renames")
			}
			if v := strings.TrimSpace(f.maxDelete); v != "" {
				var n int
				if n, err = atoi("Max suppressions", v, 0); err != nil {
					return
				}
				cfg["MaxDelete"] = n
				add("--max-delete", strconv.Itoa(n))
			}
			if v := strings.TrimSpace(f.backupDir); v != "" {
				cfg["BackupDir"] = v
				add("--backup-dir", shellQuote(v))
			}
		}
	case syncBisync:
		method = "sync/bisync"
		params["path1"], params["path2"] = src, dst
		params["dryRun"] = f.dryRun
		if f.emptyDirs {
			params["createEmptySrcDirs"] = true
			add("--create-empty-src-dirs")
		}
		if f.resync {
			params["resync"] = true
			add("--resync")
		}
		if f.conflict > 0 {
			params["conflictResolve"] = conflictModes[f.conflict]
			add("--conflict-resolve", conflictModes[f.conflict])
		}
		if v := strings.TrimSpace(f.maxDeletePct); v != "" && v != "50" {
			var n int
			if n, err = atoi("Max suppressions (%)", v, 0); err != nil {
				return
			}
			params["maxDelete"] = n
			add("--max-delete", strconv.Itoa(n))
		}
		if f.force {
			params["force"] = true
			add("--force")
		}
		if f.resilient {
			params["resilient"] = true
			add("--resilient")
		}
		if f.checkAccess {
			params["checkAccess"] = true
			add("--check-access")
		}
	}
	params["_config"] = cfg
	if len(flt) > 0 {
		params["_filter"] = flt
	}
	return method, params, strings.Join(args, " "), nil
}

func (f *syncForm) moveCursor(delta int) {
	fs := f.fields()
	i := f.cursor
	for {
		i += delta
		if i < 0 || i >= len(fs) {
			return
		}
		if fs[i].kind != kHeader {
			f.cursor = i
			return
		}
	}
}

func (f *syncForm) clampCursor() {
	fs := f.fields()
	if f.cursor >= len(fs) {
		f.cursor = len(fs) - 1
	}
	if fs[f.cursor].kind == kHeader {
		f.moveCursor(1)
	}
}

// ---- integration with the model ----

func (m *Model) openSync() {
	if m.syncForm == nil {
		m.syncForm = newSyncForm()
	}
	f := m.syncForm
	f.src, f.dst = m.panels[m.active].loc, m.panels[1-m.active].loc
	f.err, f.editing = "", false
	f.clampCursor()
	m.mode = modeSync
}

func (m *Model) keySync(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := m.syncForm
	if f.editing {
		switch k.String() {
		case "enter", "tab":
			fs := f.fields()
			*fs[f.cursor].s = strings.TrimSpace(f.input.Value())
			f.editing = false
			f.input.Blur()
			return m, nil
		case "esc":
			f.editing = false
			f.input.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		f.input, cmd = f.input.Update(k)
		return m, cmd
	}
	fs := f.fields()
	cur := fs[f.cursor]
	f.err = ""
	switch k.String() {
	case "esc", "q", "f4", "s":
		m.mode = modeNormal
	case "up", "shift+tab":
		f.moveCursor(-1)
	case "down", "tab":
		f.moveCursor(1)
	case "end":
		f.cursor = len(fs) - 1
	case "home":
		f.cursor = 0
	case " ", "left", "right", "enter":
		delta := 1
		if k.String() == "left" {
			delta = -1
		}
		switch cur.kind {
		case kBool:
			*cur.b = !*cur.b
		case kEnum:
			n := len(cur.vals)
			*cur.enum = ((*cur.enum+delta)%n + n) % n
			f.clampCursor()
		case kText:
			if k.String() == "enter" || k.String() == " " {
				f.editing = true
				f.input.SetValue(*cur.s)
				f.input.CursorEnd()
				f.input.Focus()
			}
		case kAction:
			if k.String() != "enter" && k.String() != " " {
				break
			}
			switch cur.act {
			case "swap":
				f.src, f.dst = f.dst, f.src
			case "run":
				return m, m.launchSync()
			}
		}
	}
	return m, nil
}

func (m *Model) launchSync() tea.Cmd {
	f := m.syncForm
	if f.src == f.dst {
		f.err = "source et destination identiques"
		return nil
	}
	method, params, cli, err := f.request()
	if err != nil {
		f.err = err.Error()
		return nil
	}
	desc := fmt.Sprintf("%s %s → %s", syncModes[f.mode], f.src.String(), f.dst.String())
	if f.mode == syncBisync {
		desc = fmt.Sprintf("bisync %s ↔ %s", f.src.String(), f.dst.String())
	}
	if f.dryRun {
		desc += " [dry-run]"
	}
	c := m.client
	run := func() tea.Cmd {
		return func() tea.Msg {
			cx, cancel := ctx()
			defer cancel()
			id, err := c.Async(cx, method, params)
			if err != nil {
				return jobsStartedMsg{errs: []string{err.Error()}}
			}
			return jobsStartedMsg{started: map[int64]string{id: desc}}
		}
	}
	if f.dryRun || f.mode == syncCopy {
		m.mode = modeNormal
		return run()
	}
	warn := "sync rend la destination IDENTIQUE à la source :\nles fichiers absents de la source seront SUPPRIMÉS de\n  " + f.dst.String()
	if f.mode == syncBisync {
		warn = "bisync va propager créations, modifications ET suppressions\ndans les deux sens entre\n  " + f.src.String() + "\n  " + f.dst.String()
	}
	m.askConfirm(warn+"\n\n"+dimStyle.Render(cli)+"\n\nLancer pour de vrai ?", run)
	return nil
}

var (
	headerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffd75f")).Bold(true)
	labelStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#d0d0d0"))
	valueStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#87d787"))
	runStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffffff")).Background(lipgloss.Color("#00875f")).Bold(true)
)

func (m *Model) syncDialogWidth() int {
	w := m.width - 4
	if w > 100 {
		w = 100
	}
	if w < 1 {
		w = 1
	}
	return w
}

func (m *Model) commitSyncEdit() {
	f := m.syncForm
	if !f.editing {
		return
	}
	fs := f.fields()
	*fs[f.cursor].s = strings.TrimSpace(f.input.Value())
	f.editing = false
	f.input.Blur()
}

func (m *Model) mouseSync(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	f := m.syncForm
	if f == nil {
		m.mode = modeNormal
		return m, nil
	}
	if msg.Y == m.height-1 && msg.Button == tea.MouseButtonLeft {
		return m.mouseKeyBar(msg.X)
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if !f.editing {
			f.moveCursor(-1)
		}
		return m, nil
	case tea.MouseButtonWheelDown:
		if !f.editing {
			f.moveCursor(1)
		}
		return m, nil
	case tea.MouseButtonLeft:
	default:
		return m, nil
	}

	bodyH, _ := m.bodyHeights()
	box, rowsY, visibleFieldIdx := m.syncLayout(m.syncDialogWidth(), bodyH)
	x, y, fgW, fgH := overlayRect(box, m.width, bodyH)
	if msg.X <= x || msg.X >= x+fgW-1 || msg.Y < y || msg.Y >= y+fgH {
		if f.editing {
			m.commitSyncEdit()
		}
		return m, nil
	}
	row := msg.Y - (y + rowsY)
	if row < 0 || row >= len(visibleFieldIdx) || visibleFieldIdx[row] < 0 {
		return m, nil
	}
	if f.editing {
		m.commitSyncEdit()
	}
	fs := f.fields()
	fi := visibleFieldIdx[row]
	f.cursor = fi
	f.err = ""
	cur := fs[fi]
	switch cur.kind {
	case kBool:
		*cur.b = !*cur.b
	case kEnum:
		n := len(cur.vals)
		*cur.enum = (*cur.enum + 1) % n
		f.clampCursor()
	case kText:
		f.editing = true
		f.input.SetValue(*cur.s)
		f.input.CursorEnd()
		f.input.Focus()
	case kAction:
		switch cur.act {
		case "swap":
			f.src, f.dst = f.dst, f.src
		case "run":
			return m, m.launchSync()
		}
	}
	return m, nil
}

func (m *Model) syncView(w, maxH int) string {
	box, _, _ := m.syncLayout(w, maxH)
	return box
}

func (m *Model) syncLayout(w, maxH int) (box string, rowsY int, visibleFieldIdx []int) {
	f := m.syncForm
	inner := w - 6 // border + padding
	labelW := 40
	var head []string
	arrow := "→"
	if f.mode == syncBisync {
		arrow = "↔"
	}
	head = append(head,
		headerStyle.Render("Synchronisation"),
		"",
		labelStyle.Render("Source      ")+fitLeft(f.src.String(), inner-12),
		labelStyle.Render("Destination ")+fitLeft(f.dst.String(), inner-12),
		dimStyle.Render(fmt.Sprintf("            %s", arrow)),
	)

	fs := f.fields()
	var rows []string
	var fieldIdx []int
	cursorRow := 0
	for i, fd := range fs {
		var line string
		switch fd.kind {
		case kHeader:
			rows = append(rows, "", headerStyle.Render(fd.label))
			fieldIdx = append(fieldIdx, -1, -1)
			continue
		case kBool:
			box := "[ ]"
			if *fd.b {
				box = "[x]"
			}
			line = fit(" "+box+" "+fd.label, inner)
		case kEnum:
			line = fit(" "+fit(fd.label, labelW)+"‹ "+fd.vals[*fd.enum]+" ›", inner)
		case kText:
			v := *fd.s
			if f.editing && i == f.cursor {
				f.input.Width = inner - labelW - 4
				line = " " + fit(fd.label, labelW) + f.input.View()
			} else {
				if v == "" {
					v = "—"
				}
				line = fit(" "+fit(fd.label, labelW)+v, inner)
			}
		case kAction:
			line = fit(" "+fd.label, inner)
			if fd.act == "run" {
				rows = append(rows, "")
				fieldIdx = append(fieldIdx, -1)
			}
		}
		if i == f.cursor {
			cursorRow = len(rows)
			if !(fd.kind == kText && f.editing) {
				line = cursorActive.Render(line)
			}
		} else if fd.kind == kAction && fd.act == "run" {
			line = runStyle.Render(line)
		} else if fd.kind == kText && *fd.s != "" || fd.kind == kBool && *fd.b {
			line = valueStyle.Render(line)
		}
		rows = append(rows, line)
		fieldIdx = append(fieldIdx, i)
	}

	_, _, cli, err := f.request()
	var foot []string
	errMsg := f.err
	if err != nil && errMsg == "" {
		errMsg = err.Error()
	}
	if cli != "" {
		foot = append(foot, "", dimStyle.Render(lipgloss.NewStyle().Width(inner).Render("$ "+cli)))
	}
	if errMsg != "" {
		foot = append(foot, errStyle.Render(errMsg))
	}
	help := "↑↓ choisir · Espace/←→ changer · Entrée éditer/lancer · Esc fermer"
	if f.editing {
		help = "Entrée valider · Esc annuler"
	}
	foot = append(foot, "", dimStyle.Render(help))

	// scroll the field rows if the dialog is taller than the screen
	footH := lipgloss.Height(strings.Join(foot, "\n"))
	avail := maxH - 4 - len(head) - footH
	if avail < 3 {
		avail = 3
	}
	if len(rows) > avail {
		if cursorRow < f.offset {
			f.offset = cursorRow
		}
		if cursorRow >= f.offset+avail {
			f.offset = cursorRow - avail + 1
		}
		if f.offset > len(rows)-avail {
			f.offset = len(rows) - avail
		}
		rows = rows[f.offset : f.offset+avail]
		visibleFieldIdx = fieldIdx[f.offset : f.offset+avail]
	} else {
		f.offset = 0
		visibleFieldIdx = fieldIdx
	}

	// dialogBox has top border (1) and Padding(0, 2) (0 top padding)
	rowsY = 1 + len(head)
	body := strings.Join(head, "\n") + "\n" + strings.Join(rows, "\n") + "\n" + strings.Join(foot, "\n")
	box = dialogBox.Padding(0, 2).Width(w - 2).Render(body)
	return box, rowsY, visibleFieldIdx
}
