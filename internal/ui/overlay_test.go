package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/petikvx/rclicli/internal/rc"
)

func TestOverlayCenter(t *testing.T) {
	bg := strings.Repeat("L", 20) + "\n" + strings.Repeat("L", 20)
	out := ansi.Strip(overlayCenter(bg, "DIALOG", 20, 2))
	lines := strings.Split(out, "\n")
	if len(lines) != 2 || lines[1] != strings.Repeat("L", 20) {
		t.Fatalf("deuxième ligne = %q", lines)
	}
	if lines[0] != "LLLLLLLDIALOGLLLLLLL" {
		t.Fatalf("première ligne = %q", lines[0])
	}
	if lipgloss.Width(lines[0]) != 20 {
		t.Fatalf("largeur %d", lipgloss.Width(lines[0]))
	}
}

func TestOverlayKeepsStyle(t *testing.T) {
	row := lipgloss.NewStyle().Background(lipgloss.Color("#005f87")).Render(strings.Repeat("a", 30))
	bg := row + "\n" + row
	fg := lipgloss.NewStyle().Background(lipgloss.Color("#ffd75f")).Render("HELLO")
	out := overlayCenter(bg, fg, 30, 2)
	plain := ansi.Strip(strings.Split(out, "\n")[0])
	if plain != strings.Repeat("a", 12)+"HELLO"+strings.Repeat("a", 13) &&
		plain != strings.Repeat("a", 13)+"HELLO"+strings.Repeat("a", 12) {
		t.Fatalf("ligne stylée = %q", plain)
	}
	if w := lipgloss.Width(strings.Split(out, "\n")[0]); w != 30 {
		t.Fatalf("largeur %d", w)
	}
}

func TestDialogOverlaysPanels(t *testing.T) {
	m := fakeModel(100, 36)
	m.panels[0].setEntries([]rc.Entry{{Name: "zz-unique.jpg", Size: 10}}, "")
	m.askConfirm("Confirmer l'opération ?", nil)
	view := m.View()
	plain := ansi.Strip(view)
	if !strings.Contains(plain, "Confirmer l'opération") {
		t.Fatal("dialogue absent")
	}
	if !strings.Contains(plain, "pc:ams") || !strings.Contains(plain, "zz-unique.jpg") {
		t.Fatalf("les panneaux ont disparu:\n%s", plain)
	}
	lines := strings.Split(view, "\n")
	if len(lines) != 36 {
		t.Fatalf("hauteur %d, attendu 36", len(lines))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w > 100 {
			t.Errorf("ligne %d largeur %d", i, w)
		}
	}
	if strings.Contains(ansi.Strip(lines[0]), "Confirmer") {
		t.Fatal("le dialogue a remplacé la première ligne")
	}
}

func TestSyncOverlaysPanels(t *testing.T) {
	m := fakeModel(120, 40)
	m.panels[0].setEntries([]rc.Entry{{Name: "zz-unique.jpg", Size: 1}}, "")
	m.openSync()
	view := m.View()
	plain := ansi.Strip(view)
	if !strings.Contains(plain, "Synchronisation") || !strings.Contains(plain, "zz-uniqu") || !strings.Contains(plain, "pc:ams") {
		t.Fatalf("le sync a remplacé les panneaux:\n%s", plain)
	}
	lines := strings.Split(view, "\n")
	if len(lines) != 40 {
		t.Fatalf("hauteur %d, attendu 40", len(lines))
	}
	for _, l := range strings.Split(plain, "\n") {
		if !strings.Contains(l, "Synchronisation") {
			continue
		}
		side := 10
		if len(l) < side {
			t.Fatalf("ligne trop courte: %q", l)
		}
		if strings.TrimSpace(l[:side]) == "" {
			t.Fatalf("rien des panneaux à gauche du dialogue: %q", l)
		}
	}
}

func TestQuitDialogOverlaysJobs(t *testing.T) {
	m := fakeModel(100, 36)
	m.mode = modeJobs
	m.Update(key("ctrl+c"))
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "Quitter quand même") || !strings.Contains(plain, "#71") {
		t.Fatalf("la confirmation de sortie doit rester sur la vue jobs:\n%s", plain)
	}
}
