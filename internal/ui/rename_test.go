package ui

import (
	"testing"

	"github.com/petikvx/rclicli/internal/rc"
)

func TestValidateRename(t *testing.T) {
	p := newPanel(rc.Location{Fs: "/", Path: "x"})
	p.setEntries([]rc.Entry{{Name: "a.txt"}, {Name: "b.txt"}, {Name: "dir", IsDir: true}}, "")
	ok := []string{"c.txt", "A.txt", "nouveau nom.txt"}
	bad := []string{"", "a.txt", "b.txt", "dir", "..", ".", "sub/c.txt", `x\y`}
	for _, n := range ok {
		if err := validateRename(p, "a.txt", n); err != nil {
			t.Errorf("%q refusé : %v", n, err)
		}
	}
	for _, n := range bad {
		if err := validateRename(p, "a.txt", n); err == nil {
			t.Errorf("%q accepté", n)
		}
	}
}

func TestRemoteType(t *testing.T) {
	m := New(nil, rc.Location{Fs: "/"}, rc.Location{Fs: "/"})
	m.remotes = []rc.RemoteInfo{{Name: "scw", Type: "s3"}, {Name: "mega", Type: "mega"}}
	if m.remoteType("scw:") != "s3" || !bucketTypes[m.remoteType("scw:")] {
		t.Error("scw: doit être un remote à buckets")
	}
	if bucketTypes[m.remoteType("mega:")] || m.remoteType("/") != "" {
		t.Error("mega: et local ne sont pas à buckets")
	}
}
