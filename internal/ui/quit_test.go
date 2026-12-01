package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/petikvx/rclicli/internal/rc"
)

func key(s string) tea.KeyMsg {
	switch s {
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "f10":
		return tea.KeyMsg{Type: tea.KeyF10}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func quitModel() *Model {
	m := New(nil, rc.Location{Fs: "/"}, rc.Location{Fs: "/"})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func TestQuitWithoutJobs(t *testing.T) {
	m := quitModel()
	m.jobs[4] = &job{id: 4, desc: "fini", status: rc.JobStatus{Finished: true, Success: true}}
	_, cmd := m.Update(key("q"))
	if !isQuit(cmd) {
		t.Fatal("un job terminé ne doit pas bloquer la sortie")
	}
}

func TestQuitAsksWhileJobsRun(t *testing.T) {
	m := quitModel()
	m.jobs[7] = &job{id: 7, desc: "copy a → b"}
	m.jobs[8] = &job{id: 8, desc: "sync x → y"}

	_, cmd := m.Update(key("q"))
	if isQuit(cmd) || cmd != nil {
		t.Fatal("q ne doit pas quitter tant que la confirmation n'est pas donnée")
	}
	if m.mode != modeConfirm || !m.quitArmed {
		t.Fatalf("mode %d armed %v", m.mode, m.quitArmed)
	}
	if !strings.Contains(m.dialogText, "2 jobs en cours") {
		t.Fatalf("texte inattendu: %q", m.dialogText)
	}
	if !strings.Contains(m.View(), "rester") {
		t.Fatal("le dialogue de sortie n'est pas affiché")
	}

	// annuler ramène à l'écran précédent
	m.mode = modeJobs
	m.quitArmed = false
	_, cmd = m.Update(key("ctrl+c"))
	if isQuit(cmd) {
		t.Fatal("ctrl+c depuis les jobs doit d'abord demander")
	}
	if m.confirmBack != modeJobs {
		t.Fatalf("retour attendu: jobs, obtenu %d", m.confirmBack)
	}
	m.Update(key("esc"))
	if m.mode != modeJobs || m.quitArmed {
		t.Fatalf("esc doit revenir aux jobs, mode %d armed %v", m.mode, m.quitArmed)
	}

	// confirmer quitte, y compris au second Ctrl+C
	m.Update(key("ctrl+c"))
	_, cmd = m.Update(key("ctrl+c"))
	if !isQuit(cmd) {
		t.Fatal("un second ctrl+c doit forcer la sortie")
	}
}

func TestQuitConfirmKeys(t *testing.T) {
	m := quitModel()
	m.jobs[1] = &job{id: 1, desc: "copy"}
	m.Update(key("f10"))
	_, cmd := m.Update(key("q"))
	if !isQuit(cmd) {
		t.Fatal("q sur le dialogue de sortie doit quitter")
	}

	m = quitModel()
	m.jobs[1] = &job{id: 1, desc: "copy"}
	m.Update(key("q"))
	_, cmd = m.Update(key("enter"))
	if !isQuit(cmd) {
		t.Fatal("entrée doit confirmer la sortie")
	}
}

func TestOtherConfirmUnchanged(t *testing.T) {
	m := quitModel()
	called := false
	m.askConfirm("SUPPRIMER a.txt ?", func() tea.Cmd {
		called = true
		return nil
	})
	m.Update(key("q"))
	if called || m.mode != modeNormal {
		t.Fatal("q doit annuler une confirmation ordinaire")
	}

	m.askConfirm("SUPPRIMER a.txt ?", func() tea.Cmd {
		called = true
		return nil
	})
	m.Update(key("enter"))
	if !called || m.mode != modeNormal {
		t.Fatal("entrée doit valider une confirmation ordinaire")
	}
}
