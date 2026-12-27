package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/petikvx/rclicli/internal/rc"
)

// SetLogs plugs the rclone daemon log buffer into the UI.
func (m *Model) SetLogs(r *rc.LogRing) { m.logs = r }

type logsTickMsg struct{}

func logsTick() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg { return logsTickMsg{} })
}

func (m *Model) keyLogs(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	page := m.panelHeight() - 2
	switch k.String() {
	case "esc", "q", "f3", "l":
		m.mode = modeNormal
	case "up":
		m.logScroll++
	case "down":
		m.logScroll--
	case "pgup":
		m.logScroll += page
	case "pgdown":
		m.logScroll -= page
	case "end":
		m.logScroll = 0
	case "home":
		m.logScroll = 1 << 30
	}
	if m.logScroll < 0 {
		m.logScroll = 0
	}
	return m, nil
}

func (m *Model) maxLogScroll(innerH int) int {
	if m.logs == nil {
		return 0
	}
	lines, _ := m.logs.Lines()
	maxScroll := len(lines) - innerH
	if maxScroll < 0 {
		return 0
	}
	return maxScroll
}

func (m *Model) mouseLogs(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Y == m.height-1 && msg.Button == tea.MouseButtonLeft {
		return m.mouseKeyBar(msg.X)
	}
	bodyH, _ := m.bodyHeights()
	maxScroll := m.maxLogScroll(bodyH - 2)
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.logScroll += 3
		if m.logScroll > maxScroll {
			m.logScroll = maxScroll
		}
	case tea.MouseButtonWheelDown:
		m.logScroll -= 3
		if m.logScroll < 0 {
			m.logScroll = 0
		}
	}
	return m, nil
}

var (
	logNotice = lipgloss.NewStyle().Foreground(lipgloss.Color("#87d787"))
	logError  = errStyle
)

// logsView shows the last rclone log lines; logScroll = 0 follows the tail.
func (m *Model) logsView(w, h int) string {
	innerW, innerH := w-2, h-2
	var lines []string
	if m.logs != nil {
		lines, _ = m.logs.Lines()
	}
	maxScroll := len(lines) - innerH
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.logScroll > maxScroll {
		m.logScroll = maxScroll
	}
	end := len(lines) - m.logScroll
	start := end - innerH
	if start < 0 {
		start = 0
	}
	var out []string
	if len(lines) == 0 {
		out = append(out, dimStyle.Render(" aucun log pour l'instant (les dry-run et les erreurs de rclone apparaissent ici)"))
	}
	for _, l := range lines[start:end] {
		st := lipgloss.NewStyle()
		switch {
		case strings.Contains(l, "ERROR"):
			st = logError
		case strings.Contains(l, "NOTICE"):
			st = logNotice
		}
		out = append(out, st.Render(fit(l, innerW)))
	}
	title := " Logs rclone "
	if m.logScroll > 0 {
		title += "(défilement — End pour suivre) "
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(borderActive).
		Width(innerW).Height(innerH).Render(strings.Join(out, "\n"))
	bl := strings.Split(box, "\n")
	bs := lipgloss.NewStyle().Foreground(borderActive)
	rest := innerW - 1 - len([]rune(title))
	if rest < 0 {
		rest = 0
	}
	bl[0] = bs.Render("╭─" + title + strings.Repeat("─", rest) + "╮")
	return strings.Join(bl, "\n")
}
