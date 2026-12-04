package ui

import (
	"testing"

	"github.com/petikvx/rclicli/internal/rc"
)

func TestClipboardNameForRename(t *testing.T) {
	ok := map[string]string{
		"foo.txt":       "foo.txt",
		"  bar.txt  ":   "bar.txt",
		"baz\r\nignored": "baz",
		"a\nb":          "a",
	}
	for in, want := range ok {
		got, err := clipboardNameForRename(in)
		if err != nil || got != want {
			t.Errorf("%q → %q, %v ; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "  ", "\n"} {
		if _, err := clipboardNameForRename(in); err == nil {
			t.Errorf("%q should be rejected", in)
		}
	}
}

func TestRenameFromClipboardValidate(t *testing.T) {
	p := newPanel(rc.Location{Fs: "/", Path: "x"})
	p.setEntries([]rc.Entry{{Name: "a.txt"}, {Name: "b.txt"}}, "")
	const old = "a.txt"
	newName, err := clipboardNameForRename("  c.txt\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRename(p, old, newName); err != nil {
		t.Fatalf("valid rename: %v", err)
	}
	if err := validateRename(p, old, old); err == nil {
		t.Fatal("unchanged name should fail")
	}
}