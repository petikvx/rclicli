package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/petikvx/rclicli/internal/rc"
)

type renamedMsg struct {
	panel   int
	newName string
	msg     string
	err     error
}

// validateRename checks a new name for the entry oldName in panel p.
func validateRename(p *panel, oldName, newName string) error {
	switch {
	case newName == "" || newName == oldName:
		return fmt.Errorf("nom inchangé")
	case newName == "." || newName == "..":
		return fmt.Errorf("nom invalide : %s", newName)
	case strings.ContainsAny(newName, "/\\"):
		return fmt.Errorf("le nom ne doit pas contenir de / (utilise m pour déplacer)")
	}
	for _, e := range p.entries {
		if e.Name == newName {
			return fmt.Errorf("%s existe déjà", newName)
		}
	}
	return nil
}

// askRename opens an input prefilled with the name of the entry under the cursor.
// Files are renamed with a direct operations/movefile; directories with a
// sync/move job (server-side when the backend supports it).
func (m *Model) askRename() tea.Cmd {
	i := m.active
	p := m.panels[i]
	e, ok := p.current()
	if !ok || e.Name == ".." {
		return nil
	}
	if p.atRoot() && e.IsDir && bucketTypes[m.remoteType(p.loc.Fs)] {
		// top level of a bucket-based remote: these are buckets, which cannot
		// be renamed; rclone would copy everything into a new bucket.
		m.setStatus("impossible de renommer un bucket ("+m.remoteType(p.loc.Fs)+") : utilise s (sync) pour tout recopier si c'est voulu", true)
		return nil
	}
	oldName, isDir, loc, c := e.Name, e.IsDir, p.loc, m.client
	m.askInput("Renommer "+oldName+" en :", oldName, func(newName string) tea.Cmd {
		if err := validateRename(p, oldName, newName); err != nil {
			m.setStatus(err.Error(), true)
			return nil
		}
		src, dst := loc.Join(oldName), loc.Join(newName)
		if isDir {
			return func() tea.Msg {
				cx, cancel := ctx()
				defer cancel()
				id, err := c.MoveDir(cx, src, dst)
				if err != nil {
					return jobsStartedMsg{errs: []string{err.Error()}}
				}
				return jobsStartedMsg{
					started:     map[int64]string{id: "rename " + src.String() + " → " + newName},
					cleanupDirs: map[int64]rc.Location{id: src},
					focusDirs:   map[int64]jobFocus{id: {panel: i, loc: loc, name: newName}},
				}
			}
		}
		return func() tea.Msg {
			cx, cancel := ctx()
			defer cancel()
			err := c.RenameFile(cx, src, dst)
			return renamedMsg{panel: i, newName: newName, msg: oldName + " renommé en " + newName, err: err}
		}
	})
	return nil
}

func (m *Model) onRenamed(msg renamedMsg) tea.Cmd {
	if msg.err != nil {
		m.setStatus(msg.err.Error(), true)
		return m.refreshBoth()
	}
	m.stashedFileName = ""
	m.setStatus(msg.msg, false)
	cmds := []tea.Cmd{m.load(msg.panel, msg.newName)}
	if o := 1 - msg.panel; m.panels[o].loc == m.panels[msg.panel].loc {
		keep := ""
		if e, ok := m.panels[o].current(); ok {
			keep = e.Name
		}
		cmds = append(cmds, m.load(o, keep))
	}
	return tea.Batch(cmds...)
}

// bucketTypes are backends whose top-level directories are buckets/containers.
var bucketTypes = map[string]bool{
	"s3": true, "b2": true, "gcs": true, "azureblob": true, "swift": true,
	"qingstor": true, "oos": true,
}

// remoteType returns the backend type of a remote fs ("scw:" -> "s3"), or "" if unknown.
func (m *Model) remoteType(fs string) string {
	name := strings.TrimSuffix(fs, ":")
	for _, r := range m.remotes {
		if r.Name == name {
			return r.Type
		}
	}
	return ""
}
