// Package rc talks to a rclone remote-control daemon (rclone rcd) over HTTP/JSON.
package rc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is a minimal client for the rclone rc API.
type Client struct {
	BaseURL string // e.g. http://127.0.0.1:5572/
	User    string
	Pass    string
	HTTP    *http.Client
}

// Error is returned when the rc API answers with an error payload.
type Error struct {
	Method  string
	Status  int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Method, e.Message)
}

// Call posts params as JSON to method and decodes the JSON answer into out (may be nil).
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	if params == nil {
		params = map[string]any{}
	}
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	url := strings.TrimRight(c.BaseURL, "/") + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.User != "" {
		req.SetBasicAuth(c.User, c.Pass)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		msg := strings.TrimSpace(string(data))
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return &Error{Method: method, Status: resp.StatusCode, Message: msg}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// Entry is one item of operations/list.
type Entry struct {
	Path     string    `json:"Path"`
	Name     string    `json:"Name"`
	Size     int64     `json:"Size"`
	MimeType string    `json:"MimeType"`
	ModTime  time.Time `json:"ModTime"`
	IsDir    bool      `json:"IsDir"`
}

// Location identifies a directory or file: Fs is "/" for the local disk or "name:" for a remote,
// Path is relative to Fs without leading slash.
type Location struct {
	Fs   string
	Path string
}

// String returns the rclone-style full path ("/home/x" or "scw:bucket/x").
func (l Location) String() string {
	if l.Path == "" {
		return l.Fs
	}
	if strings.HasSuffix(l.Fs, "/") || strings.HasSuffix(l.Fs, ":") {
		return l.Fs + l.Path
	}
	return l.Fs + "/" + l.Path
}

// Join returns the location of a child entry.
func (l Location) Join(name string) Location {
	if l.Path == "" {
		return Location{Fs: l.Fs, Path: name}
	}
	return Location{Fs: l.Fs, Path: l.Path + "/" + name}
}

// Parent returns the parent directory (unchanged at the root).
func (l Location) Parent() Location {
	i := strings.LastIndex(l.Path, "/")
	if i < 0 {
		return Location{Fs: l.Fs}
	}
	return Location{Fs: l.Fs, Path: l.Path[:i]}
}

// ParseLocation turns "scw:bucket/dir", "/home/x" or "relative/dir" (with cwd) into a Location.
func ParseLocation(s, cwd string) Location {
	if i := strings.Index(s, ":"); i > 0 && !strings.Contains(s[:i], "/") {
		return Location{Fs: s[:i+1], Path: strings.Trim(s[i+1:], "/")}
	}
	if !strings.HasPrefix(s, "/") {
		s = strings.TrimRight(cwd, "/") + "/" + s
	}
	return Location{Fs: "/", Path: strings.Trim(cleanSlashes(s), "/")}
}

func cleanSlashes(s string) string {
	parts := []string{}
	for _, p := range strings.Split(s, "/") {
		switch p {
		case "", ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, p)
		}
	}
	return "/" + strings.Join(parts, "/")
}

// ListRemotes returns configured remotes names (without colon).
func (c *Client) ListRemotes(ctx context.Context) ([]string, error) {
	var out struct {
		Remotes []string `json:"remotes"`
	}
	err := c.Call(ctx, "config/listremotes", nil, &out)
	return out.Remotes, err
}

// RemoteInfo describes a configured remote. Only non-secret fields are kept.
type RemoteInfo struct {
	Name     string
	Type     string // s3, drive, mega, sftp…
	Provider string // for s3: AWS, Minio, Scaleway, Other…
}

// RemoteInfo returns the type of a remote via config/get. The answer contains
// the whole config section (with secrets) but only type/provider are decoded.
func (c *Client) RemoteInfo(ctx context.Context, name string) (RemoteInfo, error) {
	var out struct {
		Type     string `json:"type"`
		Provider string `json:"provider"`
	}
	err := c.Call(ctx, "config/get", map[string]any{"name": name}, &out)
	return RemoteInfo{Name: name, Type: out.Type, Provider: out.Provider}, err
}

// ListRemotesInfo returns all remotes with their type.
func (c *Client) ListRemotesInfo(ctx context.Context) ([]RemoteInfo, error) {
	names, err := c.ListRemotes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RemoteInfo, 0, len(names))
	for _, n := range names {
		info, err := c.RemoteInfo(ctx, n)
		if err != nil {
			info = RemoteInfo{Name: n, Type: "?"}
		}
		out = append(out, info)
	}
	return out, nil
}

// List lists a directory.
func (c *Client) List(ctx context.Context, loc Location) ([]Entry, error) {
	var out struct {
		List []Entry `json:"list"`
	}
	err := c.Call(ctx, "operations/list", map[string]any{"fs": loc.Fs, "remote": loc.Path}, &out)
	return out.List, err
}

// Mkdir creates a directory.
func (c *Client) Mkdir(ctx context.Context, loc Location) error {
	return c.Call(ctx, "operations/mkdir", map[string]any{"fs": loc.Fs, "remote": loc.Path}, nil)
}

type jobAnswer struct {
	JobID int64 `json:"jobid"`
}

func (c *Client) async(ctx context.Context, method string, params map[string]any) (int64, error) {
	params["_async"] = true
	var out jobAnswer
	err := c.Call(ctx, method, params, &out)
	return out.JobID, err
}

// Async calls any rc method as an asynchronous job and returns its id.
func (c *Client) Async(ctx context.Context, method string, params map[string]any) (int64, error) {
	return c.async(ctx, method, params)
}

// DeleteFile deletes a single file asynchronously and returns the job id.
func (c *Client) DeleteFile(ctx context.Context, loc Location) (int64, error) {
	return c.async(ctx, "operations/deletefile", map[string]any{"fs": loc.Fs, "remote": loc.Path})
}

// Purge removes a directory and all its content asynchronously.
func (c *Client) Purge(ctx context.Context, loc Location) (int64, error) {
	return c.async(ctx, "operations/purge", map[string]any{"fs": loc.Fs, "remote": loc.Path})
}

// Rmdirs removes empty directories under loc, including loc itself.
func (c *Client) Rmdirs(ctx context.Context, loc Location) error {
	return c.Call(ctx, "operations/rmdirs", map[string]any{
		"fs": loc.Fs, "remote": loc.Path, "leaveRoot": false,
	}, nil)
}

// CopyFile copies one file asynchronously.
func (c *Client) CopyFile(ctx context.Context, src, dst Location) (int64, error) {
	return c.async(ctx, "operations/copyfile", map[string]any{
		"srcFs": src.Fs, "srcRemote": src.Path, "dstFs": dst.Fs, "dstRemote": dst.Path,
	})
}

// MoveFile moves one file asynchronously.
func (c *Client) MoveFile(ctx context.Context, src, dst Location) (int64, error) {
	return c.async(ctx, "operations/movefile", map[string]any{
		"srcFs": src.Fs, "srcRemote": src.Path, "dstFs": dst.Fs, "dstRemote": dst.Path,
	})
}

// RenameFile moves one file synchronously (used for renames in the same directory).
func (c *Client) RenameFile(ctx context.Context, src, dst Location) error {
	return c.Call(ctx, "operations/movefile", map[string]any{
		"srcFs": src.Fs, "srcRemote": src.Path, "dstFs": dst.Fs, "dstRemote": dst.Path,
	}, nil)
}

// CopyDir copies the content of src into dst asynchronously.
func (c *Client) CopyDir(ctx context.Context, src, dst Location) (int64, error) {
	return c.async(ctx, "sync/copy", map[string]any{"srcFs": src.String(), "dstFs": dst.String()})
}

// MoveDir moves the content of src into dst and removes src directories.
func (c *Client) MoveDir(ctx context.Context, src, dst Location) (int64, error) {
	return c.async(ctx, "sync/move", map[string]any{
		"srcFs": src.String(), "dstFs": dst.String(), "deleteEmptySrcDirs": true,
	})
}

// JobStatus is the answer of job/status.
type JobStatus struct {
	ID        int64   `json:"id"`
	Group     string  `json:"group"`
	Finished  bool    `json:"finished"`
	Success   bool    `json:"success"`
	Error     string  `json:"error"`
	Duration  float64 `json:"duration"`
	StartTime string  `json:"startTime"`
}

// JobStatus returns the state of a job.
func (c *Client) JobStatus(ctx context.Context, id int64) (JobStatus, error) {
	var out JobStatus
	err := c.Call(ctx, "job/status", map[string]any{"jobid": id}, &out)
	return out, err
}

// JobStop asks a job to stop.
func (c *Client) JobStop(ctx context.Context, id int64) error {
	return c.Call(ctx, "job/stop", map[string]any{"jobid": id}, nil)
}

// Transfer is a file currently transferring in core/stats.
type Transfer struct {
	Name       string  `json:"name"`
	Size       int64   `json:"size"`
	Bytes      int64   `json:"bytes"`
	Percentage int     `json:"percentage"`
	Speed      float64 `json:"speed"`
}

// Stats is a subset of core/stats.
type Stats struct {
	Bytes          int64      `json:"bytes"`
	TotalBytes     int64      `json:"totalBytes"`
	Speed          float64    `json:"speed"`
	ETA            *float64   `json:"eta"`
	Transfers      int64      `json:"transfers"`
	TotalTransfers int64      `json:"totalTransfers"`
	Errors         int64      `json:"errors"`
	Transferring   []Transfer `json:"transferring"`
}

// Stats returns transfer statistics for a stats group ("" for global, "job/N" for a job).
func (c *Client) Stats(ctx context.Context, group string) (Stats, error) {
	params := map[string]any{}
	if group != "" {
		params["group"] = group
	}
	var out Stats
	err := c.Call(ctx, "core/stats", params, &out)
	return out, err
}

// Noop checks the daemon is alive.
func (c *Client) Noop(ctx context.Context) error {
	return c.Call(ctx, "rc/noop", nil, nil)
}
