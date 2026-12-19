// Package child starts and supervises the provider implementation process and
// holds the gRPC connection to it.
package child

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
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
	"github.com/NoamCohen48/polybridge/internal/adapter"
	"github.com/NoamCohen48/polybridge/internal/manifest"
)

// ProtocolVersion is the PolyBridge protocol version spoken by this shim.
const ProtocolVersion = "1.0"

const (
	EnvAddr            = "POLYBRIDGE_ADDR"
	EnvProtocolVersion = "POLYBRIDGE_PROTOCOL_VERSION"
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
	adapter adapter.Adapter
	inst    adapter.Instance
	desc    string // the runtime as `polybridge add` takes it, for messages
	cmd     *exec.Cmd
	stdin   io.WriteCloser // held open; the provider exits when it closes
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
	a, cfg, err := adapter.Resolve(m)
	if err != nil {
		return nil, fmt.Errorf("polybridge: %w", err)
	}
	sweepStaleDirs()
	sweepCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	if err := a.Sweep(sweepCtx, processAlive); err != nil {
		fmt.Fprintf(Output, "[polybridge] cleaning up after earlier runs (%s adapter): %v\n", a.Name(), err)
	}
	cancel()

	dir, err := os.MkdirTemp("", fmt.Sprintf("%s%d-", dirPrefix, os.Getpid()))
	if err != nil {
		return nil, fmt.Errorf("polybridge: creating socket dir: %w", err)
	}
	sock := filepath.Join(dir, "s.sock")
	addr := "unix://" + sock

	workDir := m.WorkDir()
	if workDir == "" {
		workDir, _ = os.Getwd()
	}
	name := m.Provider.Name
	if name == "" {
		name = "provider"
	}
	_, random, _ := strings.Cut(strings.TrimPrefix(filepath.Base(dir), dirPrefix), "-")
	c := &Child{m: m, adapter: a, desc: adapter.Describe(m.Runtime), dir: dir, exited: make(chan struct{}), tail: newTail(40),
		inst: adapter.Instance{Name: fmt.Sprintf("polybridge-%s-%d-%s", name, os.Getpid(), strings.ToLower(random))}}

	l, err := a.Launch(ctx, cfg, adapter.Endpoint{SocketDir: dir, Instance: c.inst.Name, OwnerPID: os.Getpid(), WorkDir: workDir})
	if err == nil && len(l.Command) == 0 {
		err = errors.New("no command to run")
	}
	if err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("polybridge: %s adapter: %w", a.Name(), err)
	}
	childAddr := addr // the address as the provider sees it
	if l.SocketDir != "" {
		childAddr = "unix://" + path.Join(l.SocketDir, "s.sock")
	}

	cmd := exec.Command(l.Command[0], l.Command[1:]...)
	cmd.Dir = workDir
	if l.Dir != "" {
		cmd.Dir = l.Dir
	}
	cmd.Env = append(os.Environ(),
		EnvAddr+"="+childAddr,
		EnvProtocolVersion+"="+ProtocolVersion,
	)
	for k, v := range m.Runtime.Env.Set {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	for k, v := range l.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.SysProcAttr = sysProcAttr()
	c.stdin, _ = cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	c.cmd = cmd

	if err := startLocked(cmd, c); err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("polybridge: starting %q in %s: %w", strings.Join(l.Command, " "), cmd.Dir, err)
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
				c.desc, EnvAddr, c.m.StartTimeout(), EnvAddr, c.tail.format())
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
		c.desc, c.m.StartTimeout(), EnvAddr, err, c.tail.format())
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
		c.desc, what, c.waitErr, c.tail.format())
}

// Stop shuts the child down: close its stdin and SIGTERM its process group,
// let the adapter clean up (e.g. remove a container), then SIGKILL.
func (c *Child) Stop() {
	c.once.Do(func() {
		if c.conn != nil {
			c.conn.Close()
		}
		if c.stdin != nil {
			c.stdin.Close()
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
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := c.adapter.Stop(ctx, c.inst); err != nil {
				fmt.Fprintf(Output, "[polybridge] stopping the provider (%s adapter): %v\n", c.adapter.Name(), err)
			}
			cancel()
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
