package rc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"sync"
	"time"
)

// Daemon is a running `rclone rcd` subprocess.
type Daemon struct {
	Client *Client
	cmd    *exec.Cmd
	Logs   *LogRing
	done   chan struct{}
	once   sync.Once
}

// StartOptions configures the daemon.
type StartOptions struct {
	Rclone string // path to rclone binary (default "rclone")
	Config string // optional rclone config file
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func randomToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Start launches rclone rcd on a random localhost port protected by random credentials
// and waits until it answers.
func Start(ctx context.Context, opt StartOptions) (*Daemon, error) {
	bin := opt.Rclone
	if bin == "" {
		bin = "rclone"
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	user, pass := "rclicli", randomToken()
	args := []string{"rcd", "--rc-addr", addr, "--rc-user", user, "--rc-pass", pass}
	if opt.Config != "" {
		args = append(args, "--config", opt.Config)
	}
	cmd := exec.Command(bin, args...)
	logs := NewLogRing(2000)
	// stdout and stderr each keep their own partial line, then share the ring
	// so a stray rclone message cannot paint over the interface.
	cmd.Stdout = logs.Writer()
	cmd.Stderr = logs.Writer()
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("lancement de %s: %w", bin, err)
	}
	d := &Daemon{
		Client: &Client{
			BaseURL: "http://" + addr + "/",
			User:    user,
			Pass:    pass,
			HTTP:    &http.Client{},
		},
		cmd:  cmd,
		Logs: logs,
		done: make(chan struct{}),
	}
	go func() { _ = cmd.Wait(); close(d.done) }()

	deadline := time.Now().Add(15 * time.Second)
	for {
		select {
		case <-d.done:
			return nil, fmt.Errorf("rclone rcd s'est arrêté: %s", logs.String())
		default:
		}
		pctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		err := d.Client.Noop(pctx)
		cancel()
		if err == nil {
			return d, nil
		}
		if time.Now().After(deadline) {
			d.Stop()
			return nil, fmt.Errorf("rclone rcd ne répond pas: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Stop asks the daemon to quit, then kills it if needed.
func (d *Daemon) Stop() {
	d.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = d.Client.Call(ctx, "core/quit", nil, nil)
		cancel()
		select {
		case <-d.done:
		case <-time.After(3 * time.Second):
			_ = d.cmd.Process.Kill()
			<-d.done
		}
	})
}
