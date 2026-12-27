package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

type menuItem struct {
	label string
	key   string
	run   func() tea.Cmd
}

type contextMenu struct {
	title  string
	items  []menuItem
	cursor int
	x, y   int
}

var menuBox = lipgloss.NewStyle().
	Border(lipgloss.RoundedBorder()).
	BorderForeground(borderActive).
	Padding(0, 1)

func (m *Model) openContextMenu(panelIdx, entryIdx, x, y int) {
	p := m.panels[panelIdx]
	var title string
	var items []menuItem

	if entryIdx >= 0 && entryIdx < len(p.entries) {
		e := p.entries[entryIdx]
		if e.Name == ".." {
			title = "Dossier parent"
			items = append(items, menuItem{label: "Ouvrir", key: "Entrée", run: func() tea.Cmd {
				return m.goParent(panelIdx)
			}})
		} else {
			if n := len(p.selected); n > 0 {
				title = fmt.Sprintf("%d élément(s) sélectionné(s)", n)
			} else if e.IsDir {
				title = e.Name + "/"
			} else {
				title = e.Name
			}
			if e.IsDir {
				items = append(items, menuItem{label: "Ouvrir", key: "Entrée", run: m.enterCurrent})
			}
			selLabel := "Sélectionner"
			if p.selected[e.Name] {
				selLabel = "Désélectionner"
			}
			items = append(items,
				menuItem{label: "Copier vers l'autre panneau", key: "c", run: func() tea.Cmd { return m.askTransfer(false) }},
				menuItem{label: "Déplacer vers l'autre panneau", key: "m", run: func() tea.Cmd { return m.askTransfer(true) }},
				menuItem{label: "Renommer", key: "e", run: m.askRename},
				menuItem{label: selLabel, key: "Espace", run: func() tea.Cmd { p.toggleSelect(); return nil }},
				menuItem{label: "Supprimer", key: "d", run: m.askDelete},
			)
		}
	}

	items = append(items,
		menuItem{label: "Nouveau dossier", key: "n", run: func() tea.Cmd { m.askMkdir(); return nil }},
		menuItem{label: "Synchroniser (sync)…", key: "s", run: func() tea.Cmd { m.openSync(); return nil }},
		menuItem{label: "Choisir remote…", key: "r", run: m.openRemotePicker},
		menuItem{label: "Rafraîchir", key: "Ctrl+R", run: func() tea.Cmd {
			keep := ""
			if e, ok := p.current(); ok {
				keep = e.Name
			}
			return m.load(panelIdx, keep)
		}},
	)

	m.menu = &contextMenu{title: title, items: items, x: x, y: y}
	m.mode = modeMenu
}

func (m *Model) closeMenu() {
	m.menu = nil
	m.mode = modeNormal
}

func (m *Model) execMenuItem(idx int) tea.Cmd {
	menu := m.menu
	if menu == nil || idx < 0 || idx >= len(menu.items) {
		m.closeMenu()
		return nil
	}
	run := menu.items[idx].run
	m.closeMenu()
	if run == nil {
		return nil
	}
	return run()
}

func (m *Model) keyMenu(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.menu == nil {
		m.mode = modeNormal
		return m, nil
	}
	switch k.String() {
	case "esc", "q", "left":
		m.closeMenu()
	case "up":
		if m.menu.cursor > 0 {
			m.menu.cursor--
		}
	case "down":
		if m.menu.cursor < len(m.menu.items)-1 {
			m.menu.cursor++
		}
	case "home":
		m.menu.cursor = 0
	case "end":
		m.menu.cursor = len(m.menu.items) - 1
	case "enter", "right":
		return m, m.execMenuItem(m.menu.cursor)
	}
	return m, nil
}

func (m *Model) menuView(maxH int) (box string, x, y int, headerLines int) {
	menu := m.menu
	if menu == nil {
		return "", 0, 0, 0
	}
	labelW, keyW := 0, 0
	for _, it := range menu.items {
		if w := runewidth.StringWidth(it.label); w > labelW {
			labelW = w
		}
		if w := runewidth.StringWidth(it.key); w > keyW {
			keyW = w
		}
	}
	rowW := labelW + 2 + keyW
	maxW := m.width - 6
	if maxW > 48 {
		maxW = 48
	}
	if maxW < 20 {
		maxW = 20
	}
	if rowW < maxW && menu.title != "" {
		if tw := runewidth.StringWidth(menu.title); tw > rowW {
			if tw > maxW {
				tw = maxW
			}
			rowW = tw
		}
	}

	var lines []string
	if menu.title != "" {
		lines = append(lines, headerStyle.Render(fit(menu.title, rowW)))
		headerLines = 1
	}
	for i, it := range menu.items {
		label := fit(it.label, labelW)
		key := runewidth.FillLeft(it.key, rowW-labelW)
		if i == menu.cursor {
			lines = append(lines, cursorActive.Render(label+key))
		} else {
			lines = append(lines, label+dimStyle.Render(key))
		}
	}
	box = menuBox.Render(strings.Join(lines, "\n"))
	_, _, fgW, fgH := overlayRect(box, m.width, maxH)
	x, y = clampOverlayPos(menu.x, menu.y, fgW, fgH, m.width, maxH)
	return box, x, y, headerLines
}

func (m *Model) mouseMenu(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.menu == nil {
		m.mode = modeNormal
		return m, nil
	}
	if msg.Y == m.height-1 && msg.Button == tea.MouseButtonLeft {
		return m.mouseKeyBar(msg.X)
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if m.menu.cursor > 0 {
			m.menu.cursor--
		}
		return m, nil
	case tea.MouseButtonWheelDown:
		if m.menu.cursor < len(m.menu.items)-1 {
			m.menu.cursor++
		}
		return m, nil
	case tea.MouseButtonRight:
		bodyH, _ := m.bodyHeights()
		if pi := m.panelAt(msg.X, msg.Y, bodyH); pi >= 0 {
			m.active = pi
			entryIdx := m.panelEntryAt(pi, msg.X, msg.Y, bodyH)
			if entryIdx >= 0 {
				p := m.panels[pi]
				p.cursor = entryIdx
				p.clamp(bodyH - 2)
			}
			m.openContextMenu(pi, entryIdx, msg.X, msg.Y)
		} else {
			m.closeMenu()
		}
		return m, nil
	case tea.MouseButtonLeft:
	default:
		return m, nil
	}

	bodyH, _ := m.bodyHeights()
	box, x, y, headerLines := m.menuView(bodyH)
	_, _, fgW, fgH := overlayRect(box, m.width, bodyH)
	if msg.X < x || msg.X >= x+fgW || msg.Y < y || msg.Y >= y+fgH {
		m.closeMenu()
		return m, nil
	}
	// border (1) + optional title line
	idx := msg.Y - (y + 1 + headerLines)
	if msg.X <= x || msg.X >= x+fgW-1 || idx < 0 || idx >= len(m.menu.items) {
		return m, nil
	}
	return m, m.execMenuItem(idx)
}
