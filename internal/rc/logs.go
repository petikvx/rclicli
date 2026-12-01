package rc

import (
	"strings"
	"sync"
)

// LogRing keeps the last lines written to it. It is safe for concurrent use.
// The daemon plugs both stdout and stderr on it, each through its own Writer
// so a partial line from one stream cannot merge with the other.
type LogRing struct {
	mu      sync.Mutex
	max     int
	lines   []string
	partial string
	total   int // number of complete lines ever written
}

// logWriter is one stream feeding a ring. partial belongs to this stream only.
type logWriter struct {
	ring    *LogRing
	partial string
}

// NewLogRing returns a ring keeping at most max lines.
func NewLogRing(max int) *LogRing {
	return &LogRing{max: max}
}

// Writer returns a writer that appends to the ring. Two writers keep separate
// incomplete lines.
func (r *LogRing) Writer() *logWriter {
	return &logWriter{ring: r}
}

func (r *LogRing) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.partial = r.ingest(r.partial, p)
	return len(p), nil
}

func (w *logWriter) Write(p []byte) (int, error) {
	w.ring.mu.Lock()
	defer w.ring.mu.Unlock()
	w.partial = w.ring.ingest(w.partial, p)
	return len(p), nil
}

// ingest splits p on newlines and appends the complete ones. Caller holds r.mu.
func (r *LogRing) ingest(partial string, p []byte) string {
	s := partial + string(p)
	parts := strings.Split(s, "\n")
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
	return parts[len(parts)-1]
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
