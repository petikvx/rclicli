package rc

import (
	"strings"
	"sync"
)

// LogRing keeps the last lines written to it. It is safe for concurrent use and
// is plugged on the daemon stderr so the UI can show rclone logs.
type LogRing struct {
	mu      sync.Mutex
	max     int
	lines   []string
	partial string
	total   int // number of complete lines ever written
}

// NewLogRing returns a ring keeping at most max lines.
func NewLogRing(max int) *LogRing {
	return &LogRing{max: max}
}

func (r *LogRing) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.partial + string(p)
	parts := strings.Split(s, "\n")
	r.partial = parts[len(parts)-1]
	for _, l := range parts[:len(parts)-1] {
		l = strings.TrimRight(l, "\r")
		if l == "" {
			continue
		}
		r.lines = append(r.lines, l)
		r.total++
	}
	if over := len(r.lines) - r.max; over > 0 {
		r.lines = append([]string(nil), r.lines[over:]...)
	}
	return len(p), nil
}

// Lines returns a copy of the kept lines and the total count of lines ever written.
func (r *LogRing) Lines() ([]string, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...), r.total
}

// String returns everything kept, for error messages.
func (r *LogRing) String() string {
	l, _ := r.Lines()
	return strings.Join(l, "\n")
}
