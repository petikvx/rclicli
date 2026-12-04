package ui

import (
	"fmt"
	"strings"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/petikvx/rclicli/internal/rc"
)

// clipboardNameForRename normalizes text from the clipboard into a single file name.
func clipboardNameForRename(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("presse-papiers vide")
	}
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "" {
		return "", fmt.Errorf("presse-papiers vide")
	}
	return s, nil
}

func currentFile(p *panel) (rc.Entry, bool) {
	e, ok := p.current()
	if !ok || e.Name == ".." || e.IsDir {
		return rc.Entry{}, false
	}
	return e, true
}

// killName copies the file name to the clipboard (best effort), remembers it for u, and deletes the file.
func (m *Model) killName() tea.Cmd {
	p := m.panels[m.active]
	e, ok := currentFile(p)
	if !ok {
		m.setStatus("k : sélectionnez un fichier (pas un dossier)", true)
		return nil
	}
	name := e.Name
	m.stashedFileName = name

	msg := "nom gardé pour u, suppression lancée : " + name
	if err := clipboard.WriteAll(name); err != nil {
		msg = "presse-papiers indisponible ; " + msg
	} else {
		msg = "nom copié, suppression lancée : " + name
	}
	m.setStatus(msg, false)

	loc, c := p.loc.Join(name), m.client
	return func() tea.Msg {
		cx, cancel := ctx()
		defer cancel()
		id, err := c.DeleteFile(cx, loc)
		if err != nil {
			return jobsStartedMsg{errs: []string{err.Error()}}
		}
		return jobsStartedMsg{started: map[int64]string{id: "delete " + loc.String()}}
	}
}

func (m *Model) renameNameFromClipboard() (string, error) {
	if raw, err := clipboard.ReadAll(); err == nil {
		if name, err := clipboardNameForRename(raw); err == nil {
			return name, nil
		}
	}
	if m.stashedFileName != "" {
		return m.stashedFileName, nil
	}
	if _, err := clipboard.ReadAll(); err != nil {
		return "", fmt.Errorf("presse-papiers : %w", err)
	}
	return "", fmt.Errorf("presse-papiers vide (faites k sur un fichier pour garder un nom)")
}

// renameFromClipboard renames the file under the cursor to the clipboard contents (or the name from k).
func (m *Model) renameFromClipboard() tea.Cmd {
	i := m.active
	p := m.panels[i]
	e, ok := currentFile(p)
	if !ok {
		m.setStatus("u : sélectionnez un fichier (pas un dossier)", true)
		return nil
	}
	newName, err := m.renameNameFromClipboard()
	if err != nil {
		m.setStatus(err.Error(), true)
		return nil
	}
	oldName, loc, c := e.Name, p.loc, m.client
	if err := validateRename(p, oldName, newName); err != nil {
		m.setStatus(err.Error(), true)
		return nil
	}
	src, dst := loc.Join(oldName), loc.Join(newName)
	return func() tea.Msg {
		cx, cancel := ctx()
		defer cancel()
		err := c.RenameFile(cx, src, dst)
		return renamedMsg{panel: i, newName: newName, msg: oldName + " renommé en " + newName, err: err}
	}
}