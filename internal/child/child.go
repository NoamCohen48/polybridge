// Package child starts and supervises the provider implementation process and
// holds the gRPC connection to it.
package child

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/credentials/insecure"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/manifest"
)

// ProtocolVersion is the PolyBridge protocol version spoken by this shim.
const ProtocolVersion = "1.0"

const (
	EnvAddr            = "POLYBRIDGE_ADDR"
	EnvProtocolVersion = "POLYBRIDGE_PROTOCOL_VERSION"
	EnvParentPID       = "POLYBRIDGE_PARENT_PID"
)

// Output receives the child's stdout and stderr, line by line. The shim's
// stderr reaches Terraform's log (TF_LOG); the CLI discards it, since errors
// already carry the last lines.
var Output io.Writer = os.Stderr

// Child is a running provider implementation.
type Child struct {
	Client pbv1.ProviderServiceClient
	Schema *pbv1.GetSchemaResponse

	m       *manifest.Manifest
	cmd     *exec.Cmd
	conn    *grpc.ClientConn
	dir     string
	exited  chan struct{}
	waitErr error
	tail    *tail
	once    sync.Once
}

// Start launches the child described by m, waits until it serves gRPC, and
// fetches its schema.
func Start(ctx context.Context, m *manifest.Manifest) (*Child, error) {
	sweepStaleDirs()
	dir, err := os.MkdirTemp("", fmt.Sprintf("%s%d-", dirPrefix, os.Getpid()))
	if err != nil {
		return nil, fmt.Errorf("polybridge: creating socket dir: %w", err)
	}
	sock := filepath.Join(dir, "s.sock")
	addr := "unix://" + sock

	c := &Child{m: m, dir: dir, exited: make(chan struct{}), tail: newTail(40)}

	cmd := exec.Command(m.Runtime.Command[0], m.Runtime.Command[1:]...)
	cmd.Dir = m.WorkDir()
	cmd.Env = append(os.Environ(),
		EnvAddr+"="+addr,
		EnvProtocolVersion+"="+ProtocolVersion,
		fmt.Sprintf("%s=%d", EnvParentPID, os.Getpid()),
	)
	for k, v := range m.Runtime.Env.Set {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.SysProcAttr = sysProcAttr()
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	c.cmd = cmd

	if err := startLocked(cmd, c); err != nil {
		os.RemoveAll(dir)
		where := cmd.Dir
		if where == "" {
			where, _ = os.Getwd()
		}
		return nil, fmt.Errorf("polybridge: starting %q in %s: %w", strings.Join(m.Runtime.Command, " "), where, err)
	}
	go c.pump(stdout, "stdout")
	go c.pump(stderr, "stderr")

	// Don't dial before the child is listening: a failed first dial puts gRPC
	// into reconnect backoff (1s by default), which every Terraform command pays
	// several times.
	if err := c.awaitSocket(ctx, sock); err != nil {
		c.Stop()
		return nil, err
	}
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff:           backoff.Config{BaseDelay: 20 * time.Millisecond, Multiplier: 1.6, Jitter: 0.2, MaxDelay: time.Second},
			MinConnectTimeout: 2 * time.Second,
		}))
	if err != nil {
		c.Stop()
		return nil, fmt.Errorf("polybridge: connecting to %s: %w", addr, err)
	}
	c.conn = conn
	c.Client = pbv1.NewProviderServiceClient(conn)

	if err := c.awaitSchema(ctx); err != nil {
		c.Stop()
		return nil, err
	}
	return c, nil
}

// dirPrefix names the shim's socket dirs: polybridge-sock-<shim pid>-<random>.
const dirPrefix = "polybridge-sock-"

// sweepStaleDirs removes socket dirs left by shims that were SIGKILLed (which
// can't clean up). It only touches dirs that hold nothing but the socket, so
// it never deletes anything else that happens to match the name.
func sweepStaleDirs() {
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), dirPrefix+"*-*"))
	for _, d := range matches {
		pidText, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(d), dirPrefix), "-")
		pid, err := strconv.Atoi(pidText)
		if err != nil || pid <= 0 || pid == os.Getpid() || processAlive(pid) {
			continue
		}
		entries, err := os.ReadDir(d)
		if err != nil || len(entries) > 1 || (len(entries) == 1 && entries[0].Name() != "s.sock") {
			continue
		}
		os.Remove(filepath.Join(d, "s.sock"))
		os.Remove(d)
	}
}

// awaitSocket waits until the child has created its unix socket.
func (c *Child) awaitSocket(ctx context.Context, sock string) error {
	deadline := time.Now().Add(c.m.StartTimeout())
	for {
		if _, err := os.Stat(sock); err == nil {
			return nil
		}
		select {
		case <-c.exited:
			return c.exitError("exited before it started listening")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("polybridge: provider %q did not listen on $%s within %s. Does it call add_insecure_port(os.environ[%q])?%s",
				strings.Join(c.m.Runtime.Command, " "), EnvAddr, c.m.StartTimeout(), EnvAddr, c.tail.format())
		}
	}
}

// awaitSchema retries GetSchema until the child is listening, exits, or the
// start timeout passes.
// One call, waiting for the connection: a provider may take a while to build
// its schema, and retrying with short deadlines would cancel it every time.
func (c *Child) awaitSchema(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, c.m.StartTimeout())
	defer cancel()
	go func() {
		select {
		case <-c.exited:
			cancel()
		case <-ctx.Done():
		}
	}()
	resp, err := c.Client.GetSchema(ctx,
		&pbv1.GetSchemaRequest{ProtocolVersion: ProtocolVersion},
		grpc.WaitForReady(true))
	if err == nil {
		c.Schema = resp
		return nil
	}
	select {
	case <-c.exited:
		return c.exitError("exited before it was ready")
	default:
	}
	return fmt.Errorf("polybridge: provider %q did not answer GetSchema within %s on $%s (last error: %v)%s",
		strings.Join(c.m.Runtime.Command, " "), c.m.StartTimeout(), EnvAddr, err, c.tail.format())
}

// Exited reports whether the child process has exited, with a descriptive error.
func (c *Child) Exited() error {
	select {
	case <-c.exited:
		return c.exitError("exited unexpectedly")
	default:
		return nil
	}
}

func (c *Child) exitError(what string) error {
	return fmt.Errorf("polybridge: provider process %q %s (%v)%s",
		strings.Join(c.m.Runtime.Command, " "), what, c.waitErr, c.tail.format())
}

// Stop shuts the child down: SIGTERM to its process group, then SIGKILL.
func (c *Child) Stop() {
	c.once.Do(func() {
		if c.conn != nil {
			c.conn.Close()
		}
		if c.cmd != nil && c.cmd.Process != nil {
			// SIGTERM the whole group, give it 3 seconds, then SIGKILL what is
			// left. The direct child (uv, npx, sh) may exit at once while its own
			// children are still stopping or ignore SIGTERM, so wait on the group,
			// not just the child.
			pid := c.cmd.Process.Pid
			signalGroup(pid, syscall.SIGTERM)
			deadline := time.Now().Add(3 * time.Second)
			select {
			case <-c.exited:
			case <-time.After(time.Until(deadline)):
			}
			for groupAlive(pid) && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			signalGroup(pid, syscall.SIGKILL) // no-op once the group is gone
			<-c.exited
		}
		os.RemoveAll(c.dir)
	})
}

// pump forwards child output to the shim's stderr, which go-plugin forwards to
// Terraform's log (TF_LOG), and keeps a tail for error messages.
func (c *Child) pump(r io.Reader, stream string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		c.tail.add(line)
		fmt.Fprintf(Output, "[polybridge child %s] %s\n", stream, line)
	}
}

// tail keeps the last n lines of child output.
type tail struct {
	mu    sync.Mutex
	n     int
	lines []string
}

func newTail(n int) *tail { return &tail{n: n} }

func (t *tail) add(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, s)
	if len(t.lines) > t.n {
		t.lines = t.lines[len(t.lines)-t.n:]
	}
}

func (t *tail) format() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.lines) == 0 {
		return ""
	}
	return "\n\nLast output from the provider process:\n  " + strings.Join(t.lines, "\n  ")
}
