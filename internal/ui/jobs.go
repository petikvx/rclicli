package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/petikvx/rclicli/internal/rc"
)

// job is an rc async job started by the app.
type job struct {
	id      int64
	desc    string
	started time.Time
	status  rc.JobStatus
	stats   rc.Stats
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

// jobsView renders the job list full screen.
func (m *Model) jobsView(w, h int) string {
	innerW := w - 2
	var lines []string
	jobs := m.sortedJobs()
	if len(jobs) == 0 {
		lines = append(lines, dimStyle.Render(" aucun job"))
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
		lines = append(lines, head)
		info := fmt.Sprintf("%3d%% %s/%s  %s/s  ETA %s  fichiers %d/%d",
			j.percent(), humanSize(j.stats.Bytes), humanSize(j.stats.TotalBytes),
			humanSize(int64(j.stats.Speed)), fmtETA(j.stats.ETA),
			j.stats.Transfers, j.stats.TotalTransfers)
		barW := innerW - 8 - len([]rune(info))
		if barW > 40 {
			barW = 40
		}
		lines = append(lines, "      "+progressBar(j.percent(), barW)+" "+info)
		if j.status.Error != "" {
			lines = append(lines, errStyle.Render(fit("      "+j.status.Error, innerW)))
		}
		for _, t := range j.stats.Transferring {
			lines = append(lines, dimStyle.Render(fit(fmt.Sprintf("        %3d%% %s", t.Percentage, t.Name), innerW)))
		}
	}
	innerH := h - 2
	if len(lines) > innerH {
		lines = lines[:innerH]
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(borderActive).
		Width(innerW).Height(innerH).Render(strings.Join(lines, "\n"))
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
