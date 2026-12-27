package rc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocation(t *testing.T) {
	cases := []struct {
		in, cwd, want, fs, path string
	}{
		{"scw:bucket/dir/", "/x", "scw:bucket/dir", "scw:", "bucket/dir"},
		{"scw:", "/x", "scw:", "scw:", ""},
		{"/home/petik", "/x", "/home/petik", "/", "home/petik"},
		{"sub/../a", "/home", "/home/a", "/", "home/a"},
		{"/", "/x", "/", "/", ""},
	}
	for _, c := range cases {
		l := ParseLocation(c.in, c.cwd)
		if l.Fs != c.fs || l.Path != c.path || l.String() != c.want {
			t.Errorf("ParseLocation(%q) = %+v (%s), want %s", c.in, l, l.String(), c.want)
		}
	}
	l := Location{Fs: "/", Path: "home"}
	if got := l.Join("a").String(); got != "/home/a" {
		t.Errorf("Join = %s", got)
	}
	if got := l.Parent(); got.Path != "" || got.String() != "/" {
		t.Errorf("Parent = %+v", got)
	}
	if got := (Location{Fs: "s3:", Path: "b/c"}).Parent().String(); got != "s3:b" {
		t.Errorf("Parent = %s", got)
	}
}

func TestClient(t *testing.T) {
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		if u != "u" || p != "p" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		lastBody = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		switch r.URL.Path {
		case "/operations/list":
			_, _ = w.Write([]byte(`{"list":[{"Name":"a","Size":3,"IsDir":false},{"Name":"d","Size":-1,"IsDir":true}]}`))
		case "/sync/copy":
			_, _ = w.Write([]byte(`{"jobid":7}`))
		case "/operations/rmdirs":
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, User: "u", Pass: "p"}
	ctx := context.Background()

	list, err := c.List(ctx, Location{Fs: "scw:", Path: "b"})
	if err != nil || len(list) != 2 || !list[1].IsDir {
		t.Fatalf("List = %v, %v", list, err)
	}
	if lastBody["fs"] != "scw:" || lastBody["remote"] != "b" {
		t.Errorf("List body = %v", lastBody)
	}

	id, err := c.CopyDir(ctx, Location{Fs: "/", Path: "a"}, Location{Fs: "scw:", Path: "b"})
	if err != nil || id != 7 {
		t.Fatalf("CopyDir = %d, %v", id, err)
	}
	if lastBody["srcFs"] != "/a" || lastBody["dstFs"] != "scw:b" || lastBody["_async"] != true {
		t.Errorf("CopyDir body = %v", lastBody)
	}

	if err := c.Rmdirs(ctx, Location{Fs: "scw:", Path: "b/old"}); err != nil {
		t.Fatalf("Rmdirs err = %v", err)
	}
	if lastBody["fs"] != "scw:" || lastBody["remote"] != "b/old" || lastBody["leaveRoot"] != false {
		t.Errorf("Rmdirs body = %v", lastBody)
	}

	err = c.Mkdir(ctx, Location{Fs: "/", Path: "x"})
	if e, ok := err.(*Error); !ok || e.Message != "boom" {
		t.Errorf("Mkdir err = %v", err)
	}
}

func TestLogRing(t *testing.T) {
	r := NewLogRing(3)
	_, _ = r.Write([]byte("a\nb\npar"))
	_, _ = r.Write([]byte("tial\nc\nd\n"))
	lines, total := r.Lines()
	if total != 5 || len(lines) != 3 || lines[0] != "partial" || lines[2] != "d" {
		t.Errorf("lines=%v total=%d", lines, total)
	}
}

func TestLogRingSeparateStreams(t *testing.T) {
	r := NewLogRing(10)
	out, err := r.Writer(), r.Writer()
	_, _ = out.Write([]byte("stdout-partial"))
	_, _ = err.Write([]byte("stderr-line\n"))
	_, _ = out.Write([]byte("-done\n"))
	lines, total := r.Lines()
	if total != 2 || len(lines) != 2 || lines[0] != "stderr-line" || lines[1] != "stdout-partial-done" {
		t.Fatalf("lines=%v total=%d", lines, total)
	}
}
