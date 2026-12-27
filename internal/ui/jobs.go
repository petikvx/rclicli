package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/petikvx/rclicli/internal/rc"
)

// jobFocus remembers which entry to place the cursor on once a job succeeds.
type jobFocus struct {
	panel int
	loc   rc.Location
	name  string
}

// job is an rc async job started by the app.
type job struct {
	id         int64
	desc       string
	started    time.Time
	status     rc.JobStatus
	stats      rc.Stats
	cleanupDir *rc.Location // removed if empty once MoveDir finishes successfully
	focusDir   *jobFocus    // entry to focus once MoveDir (rename) finishes successfully
}

func (j *job) percent() int {
	if j.status.Finished && j.status.Success {
		return 100
	}
	if j.stats.TotalBytes > 0 {
		return int(j.stats.Bytes * 100 / j.stats.TotalBytes)
	}
	if len(j.stats.Transferring) == 1 {
		return j.stats.Transferring[0].Percentage
	}
	return 0
}

func (j *job) state() string {
	switch {
	case !j.status.Finished:
		return "en cours"
	case j.status.Success:
		return "terminé"
	default:
		return "erreur"
	}
}

type jobUpdate struct {
	id     int64
	status rc.JobStatus
	stats  rc.Stats
	err    error
}

type jobsPolledMsg struct{ updates []jobUpdate }
type jobsTickMsg struct{}

func jobsTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return jobsTickMsg{} })
}

func pollJobs(c *rc.Client, ids []int64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var ups []jobUpdate
		for _, id := range ids {
			u := jobUpdate{id: id}
			u.status, u.err = c.JobStatus(ctx, id)
			if u.err == nil {
				u.stats, _ = c.Stats(ctx, fmt.Sprintf("job/%d", id))
			}
			ups = append(ups, u)
		}
		return jobsPolledMsg{updates: ups}
	}
}

func (m *Model) sortedJobs() []*job {
	out := make([]*job, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, j)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].id > out[b].id })
	return out
}

func (m *Model) runningJobs() []int64 {
	var ids []int64
	for id, j := range m.jobs {
		if !j.status.Finished {
			ids = append(ids, id)
		}
	}
	return ids
}

func progressBar(pct, w int) string {
	if w < 3 {
		return ""
	}
	if pct > 100 {
		pct = 100
	}
	fill := pct * w / 100
	return lipgloss.NewStyle().Foreground(lipgloss.Color("#5fafff")).Render(strings.Repeat("█", fill)) +
		dimStyle.Render(strings.Repeat("░", w-fill))
}

func fmtETA(eta *float64) string {
	if eta == nil {
		return "-"
	}
	return (time.Duration(*eta) * time.Second).String()
}

// jobsViewLines builds the lines of the full-screen jobs view and maps each
// visible line index to its job index (-1 for empty placeholder).
func (m *Model) jobsViewLines(innerW, innerH int) (lines []string, lineJob []int) {
	jobs := m.sortedJobs()
	if len(jobs) == 0 {
		return []string{dimStyle.Render(" aucun job")}, []int{-1}
	}
	add := func(line string, jobIdx int) {
		lines = append(lines, line)
		lineJob = append(lineJob, jobIdx)
	}
	for i, j := range jobs {
		state := j.state()
		st := dimStyle
		switch state {
		case "en cours":
			st = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffd75f"))
		case "terminé":
			st = lipgloss.NewStyle().Foreground(lipgloss.Color("#87d787"))
		case "erreur":
			st = errStyle
		}
		head := fmt.Sprintf("#%-4d %-9s %s", j.id, state, j.desc)
		head = fit(head, innerW)
		if i == m.jobCursor {
			head = cursorActive.Render(head)
		} else {
			head = st.Render(head)
		}
		add(head, i)
		info := fmt.Sprintf("%3d%% %s/%s  %s/s  ETA %s  fichiers %d/%d",
			j.percent(), humanSize(j.stats.Bytes), humanSize(j.stats.TotalBytes),
			humanSize(int64(j.stats.Speed)), fmtETA(j.stats.ETA),
			j.stats.Transfers, j.stats.TotalTransfers)
		barW := innerW - 8 - len([]rune(info))
		if barW > 40 {
			barW = 40
		}
		if j.status.Finished {
			// no progress bar for a finished job: just what was done and how long it took
			info = "durée " + fmtDuration(j.status.Duration)
			if j.stats.TotalTransfers > 0 || j.stats.Bytes > 0 {
				info = fmt.Sprintf("%s transférés, %d fichier(s), %s", humanSize(j.stats.Bytes), j.stats.Transfers, info)
			}
			add(dimStyle.Render("      "+info), i)
		} else {
			add("      "+progressBar(j.percent(), barW)+" "+info, i)
		}
		if j.status.Error != "" {
			add(errStyle.Render(fit("      "+j.status.Error, innerW)), i)
		}
		for _, t := range j.stats.Transferring {
			add(dimStyle.Render(fit(fmt.Sprintf("        %3d%% %s", t.Percentage, t.Name), innerW)), i)
		}
	}
	if len(lines) > innerH {
		lines = lines[:innerH]
		lineJob = lineJob[:innerH]
	}
	return lines, lineJob
}

// jobsView renders the job list full screen.
func (m *Model) jobsView(w, h int) string {
	innerW, innerH := w-2, h-2
	lines, _ := m.jobsViewLines(innerW, innerH)
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(borderActive).
		Width(innerW).Height(innerH).Render(strings.Join(lines, "\n"))
}

func (m *Model) mouseJobs(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Y == m.height-1 && msg.Button == tea.MouseButtonLeft {
		return m.mouseKeyBar(msg.X)
	}
	jobs := m.sortedJobs()
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if m.jobCursor > 0 {
			m.jobCursor--
		}
	case tea.MouseButtonWheelDown:
		if m.jobCursor < len(jobs)-1 {
			m.jobCursor++
		}
	case tea.MouseButtonLeft:
		bodyH, _ := m.bodyHeights()
		if bodyH < 3 || msg.Y < 1 || msg.Y >= bodyH-1 || msg.X <= 0 || msg.X >= m.width-1 {
			return m, nil
		}
		_, lineJob := m.jobsViewLines(m.width-2, bodyH-2)
		row := msg.Y - 1
		if row >= 0 && row < len(lineJob) && lineJob[row] >= 0 {
			m.jobCursor = lineJob[row]
		}
	}
	return m, nil
}

// jobsSummary is the one-line summary shown in the status bar.
func (m *Model) jobsSummary() string {
	run := m.runningJobs()
	if len(run) == 0 {
		return ""
	}
	var bytes, total int64
	var speed float64
	for _, id := range run {
		j := m.jobs[id]
		bytes += j.stats.Bytes
		total += j.stats.TotalBytes
		speed += j.stats.Speed
	}
	pct := 0
	if total > 0 {
		pct = int(bytes * 100 / total)
	}
	return fmt.Sprintf("%d job(s) actif(s) %d%% %s/s", len(run), pct, humanSize(int64(speed)))
}

// ---- bottom jobs pane, always visible under the panels when there are jobs ----

// jobsPaneCap is the maximum number of content lines of the bottom pane.
func (m *Model) jobsPaneCap() int {
	c := m.panelHeight() / 3
	if c < 3 {
		c = 3
	}
	if c > 12 {
		c = 12
	}
	return c
}

func fmtDuration(sec float64) string {
	d := time.Duration(sec * float64(time.Second))
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	default:
		return d.Round(time.Second).String()
	}
}

// jobsPaneLines builds the content lines of the bottom pane, most useful first:
// running jobs (with their files in transfer as long as there is room), then
// the most recent finished jobs.
func (m *Model) jobsPaneLines(innerW, maxLines int) []string {
	var running, finished []*job
	for _, j := range m.sortedJobs() {
		if j.status.Finished {
			finished = append(finished, j)
		} else {
			running = append(running, j)
		}
	}
	// room for files under running jobs: keep up to 2 lines for finished jobs
	keepFinished := len(finished)
	if keepFinished > 2 {
		keepFinished = 2
	}
	fileBudget := maxLines - len(running) - keepFinished
	runStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#ffd75f"))
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#87d787"))

	var lines []string
	for _, j := range running {
		right := fmt.Sprintf(" %3d%% %s/%s %s/s ETA %s %d/%d",
			j.percent(), humanSize(j.stats.Bytes), humanSize(j.stats.TotalBytes),
			humanSize(int64(j.stats.Speed)), fmtETA(j.stats.ETA),
			j.stats.Transfers, j.stats.TotalTransfers)
		barW := 20
		head := fmt.Sprintf("▶ #%d ", j.id)
		descW := innerW - runewidth.StringWidth(head) - len([]rune(right)) - barW - 1
		if descW < 20 {
			descW += barW + 1
			barW = 0
		}
		line := runStyle.Render(head+fit(j.desc, descW)) + " "
		if barW > 0 {
			line += progressBar(j.percent(), barW)
		}
		lines = append(lines, line+right)
		for _, t := range j.stats.Transferring {
			if fileBudget <= 0 {
				break
			}
			fileBudget--
			lines = append(lines, dimStyle.Render(fit(fmt.Sprintf("     %3d%% %s/s  %s", t.Percentage, humanSize(int64(t.Speed)), t.Name), innerW)))
		}
	}
	for _, j := range finished {
		if len(lines) >= maxLines {
			break
		}
		head := fmt.Sprintf("✓ #%d ", j.id)
		st := okStyle
		right := " — " + fmtDuration(j.status.Duration)
		if !j.status.Success {
			head = fmt.Sprintf("✗ #%d ", j.id)
			st = errStyle
			right = " — " + j.status.Error
		}
		rw := runewidth.StringWidth(right)
		if rw > innerW/2 {
			right = fit(right, innerW/2)
			rw = innerW / 2
		}
		descW := innerW - runewidth.StringWidth(head) - rw
		lines = append(lines, st.Render(fit(head+fit(j.desc, descW)+right, innerW)))
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return lines
}

// jobsPaneHeight returns the total height of the bottom pane (0 if hidden).
func (m *Model) jobsPaneHeight() int {
	if len(m.jobs) == 0 || m.fullScreen() {
		return 0
	}
	return len(m.jobsPaneLines(m.width-2, m.jobsPaneCap())) + 2
}

func (m *Model) jobsPane(w int) string {
	innerW := w - 2
	lines := m.jobsPaneLines(innerW, m.jobsPaneCap())
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(borderInactive).
		Width(innerW).Render(strings.Join(lines, "\n"))
	title := " Jobs "
	if s := m.jobsSummary(); s != "" {
		title += "· " + s + " "
	}
	title += "· j : détails, stop "
	title = fit(title, innerW-2)
	title = strings.TrimRight(title, " ") + " "
	rest := innerW - 1 - runewidth.StringWidth(title)
	if rest < 0 {
		rest = 0
	}
	bs := lipgloss.NewStyle().Foreground(borderInactive)
	bl := strings.Split(box, "\n")
	bl[0] = bs.Render("╭─") + jobStyle.Render(title) + bs.Render(strings.Repeat("─", rest)+"╮")
	return strings.Join(bl, "\n")
}
