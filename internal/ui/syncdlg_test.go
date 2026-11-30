package ui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/petikvx/rclicli/internal/rc"
)

func TestSyncRequestSync(t *testing.T) {
	f := newSyncForm()
	f.src = rc.Location{Fs: "/", Path: "home/a"}
	f.dst = rc.Location{Fs: "scw:", Path: "b/c"}
	f.mode = syncSync
	f.checksum = true
	f.include = "*.jpg, *.png"
	f.maxAge = "7d"
	f.deleteMode = 1 // during
	f.maxDelete = "10"

	method, p, cli, err := f.request()
	if err != nil {
		t.Fatal(err)
	}
	if method != "sync/sync" || p["srcFs"] != "/home/a" || p["dstFs"] != "scw:b/c" {
		t.Errorf("method/params = %s %v", method, p)
	}
	cfg := p["_config"].(map[string]any)
	if cfg["DryRun"] != true || cfg["CheckSum"] != true || cfg["DeleteMode"] != 2 || cfg["MaxDelete"] != 10 || cfg["Transfers"] != 4 {
		t.Errorf("_config = %v", cfg)
	}
	flt := p["_filter"].(map[string]any)
	if !reflect.DeepEqual(flt["IncludeRule"], []string{"*.jpg", "*.png"}) || flt["MaxAge"] != "7d" {
		t.Errorf("_filter = %v", flt)
	}
	want := "rclone sync /home/a scw:b/c --transfers 4 --checkers 8 --dry-run --checksum --include '*.jpg' --include '*.png' --max-age 7d --delete-during --max-delete 10"
	if cli != want {
		t.Errorf("cli =\n %s\nwant\n %s", cli, want)
	}
}

func TestSyncRequestBisync(t *testing.T) {
	f := newSyncForm()
	f.src = rc.Location{Fs: "/", Path: "x"}
	f.dst = rc.Location{Fs: "gd:", Path: ""}
	f.mode = syncBisync
	f.dryRun = false
	f.resync = true
	f.conflict = 1          // newer
	f.ignoreExisting = true // not applicable to bisync, must be ignored

	method, p, cli, err := f.request()
	if err != nil {
		t.Fatal(err)
	}
	if method != "sync/bisync" || p["path1"] != "/x" || p["path2"] != "gd:" || p["resync"] != true ||
		p["conflictResolve"] != "newer" || p["dryRun"] != false {
		t.Errorf("params = %v", p)
	}
	if _, ok := p["_config"].(map[string]any)["IgnoreExisting"]; ok || strings.Contains(cli, "ignore-existing") {
		t.Errorf("ignore-existing leaked into bisync: %v / %s", p, cli)
	}
}

func TestSyncRequestValidation(t *testing.T) {
	f := newSyncForm()
	f.src, f.dst = rc.Location{Fs: "/", Path: "a"}, rc.Location{Fs: "/", Path: "b"}
	f.transfers = "abc"
	if _, _, _, err := f.request(); err == nil {
		t.Error("expected error for invalid transfers")
	}
}

func TestSyncFieldsPerMode(t *testing.T) {
	f := newSyncForm()
	has := func(label string) bool {
		for _, fd := range f.fields() {
			if strings.HasPrefix(fd.label, label) {
				return true
			}
		}
		return false
	}
	if has("Resync") || has("Moment de suppression") {
		t.Error("copy mode shows sync/bisync fields")
	}
	f.mode = syncSync
	if !has("Moment de suppression") || has("Resync") {
		t.Error("sync fields wrong")
	}
	f.mode = syncBisync
	if !has("Resync") || has("Ignorer les fichiers existants") {
		t.Error("bisync fields wrong")
	}
}
