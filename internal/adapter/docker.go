package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Docker runs the provider from a container image.
//
// The shim's socket folder is mounted at /run/polybridge, so the provider
// listens there exactly as it would outside a container. The container is
// named after the run and labelled with the shim's pid: Stop removes it, and
// Sweep removes containers whose shim died without stopping them. The
// provider's stdin is the shim's pipe (docker run -i), so it also sees EOF when
// the shim dies.
type Docker struct{}

const (
	dockerSocketDir   = "/run/polybridge"
	dockerOwnerLabel  = "polybridge.owner"
	dockerHostLabel   = "polybridge.host"
	dockerDesktopHint = "Docker Desktop runs containers in a VM, where the shim's Unix socket can't be shared; " +
		"the docker adapter needs a native Docker Engine on Linux for now"
)

func (Docker) Name() string        { return "docker" }
func (Docker) Description() string { return "Run the provider from a container image." }

func (Docker) Params() []Param {
	return []Param{
		{Name: "image", Positional: true, Required: true, Help: "the image, e.g. ghcr.io/me/hello:1.0"},
		{Name: "mount", List: true, Help: "bind mount HOST:CONTAINER[:OPTIONS] (repeatable); a relative HOST is relative to where the provider runs"},
		{Name: "pass-env", List: true, Help: "pass this variable from Terraform's environment into the container (repeatable)"},
		{Name: "arg", List: true, Help: "extra docker run flag, e.g. --arg=--network=host (repeatable)"},
		{Name: "args", Rest: true, Help: "arguments for the container's entrypoint, after --"},
	}
}

// Prepare pulls the image. An image that only exists locally (built here) is
// fine too.
func (Docker) Prepare(ctx context.Context, c Config) ([]byte, error) {
	image := c.Get("image")
	out, err := exec.CommandContext(ctx, "docker", "pull", "--quiet", image).CombinedOutput()
	if err != nil && exec.CommandContext(ctx, "docker", "image", "inspect", image).Run() == nil {
		return out, nil
	}
	return out, err
}

func (Docker) Launch(ctx context.Context, c Config, ep Endpoint) (Launch, error) {
	if runtime.GOOS != "linux" {
		return Launch{}, errors.New("the docker adapter only works on Linux for now: " + dockerDesktopHint)
	}
	info, err := exec.CommandContext(ctx, "docker", "info", "--format", "{{.OperatingSystem}}\n{{json .SecurityOptions}}").CombinedOutput()
	if err != nil {
		return Launch{}, fmt.Errorf("can't reach Docker (docker info: %v): %s", err, bytes.TrimSpace(info))
	}
	osName, secOpts, _ := strings.Cut(string(info), "\n")
	if strings.Contains(osName, "Docker Desktop") {
		return Launch{}, errors.New(dockerDesktopHint)
	}
	host, _ := os.Hostname()

	args := []string{"docker", "run", "--rm", "-i", "--init",
		"--name", ep.Instance,
		"--label", dockerOwnerLabel + "=" + strconv.Itoa(ep.OwnerPID),
		"--label", dockerHostLabel + "=" + host,
	}
	// The provider creates the socket. With rootful Docker it must run as the
	// shim's user, or the shim can't connect to a root-owned socket. Rootless
	// Docker already maps the container's root to the user.
	if !strings.Contains(secOpts, "rootless") {
		args = append(args, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
	}
	args = append(args, "-v", ep.SocketDir+":"+dockerSocketDir,
		"-e", "POLYBRIDGE_ADDR", "-e", "POLYBRIDGE_PROTOCOL_VERSION")
	names := make([]string, 0, len(c.Env))
	for k := range c.Env {
		names = append(names, k)
	}
	sort.Strings(names)
	names = append(names, c.List("pass-env")...)
	for _, k := range names {
		args = append(args, "-e", k) // the value comes from the docker CLI's environment
	}
	for _, m := range c.List("mount") {
		args = append(args, "-v", resolveMount(m, ep.WorkDir))
	}
	args = append(args, c.List("arg")...)
	args = append(args, c.Get("image"))
	args = append(args, c.List("args")...)
	return Launch{Command: args, SocketDir: dockerSocketDir}, nil
}

// resolveMount makes a relative host path ("./data:/data") absolute against
// dir. Absolute paths and named volumes pass through.
func resolveMount(m, dir string) string {
	src, rest, ok := strings.Cut(m, ":")
	if !ok {
		return m
	}
	switch {
	case src == "~" || strings.HasPrefix(src, "~/"):
		if home, err := os.UserHomeDir(); err == nil {
			src = filepath.Join(home, strings.TrimPrefix(src, "~"))
		}
	case src == "." || src == ".." || strings.HasPrefix(src, "./") || strings.HasPrefix(src, "../"):
		src = filepath.Join(dir, src)
	}
	return src + ":" + rest
}

func (Docker) Stop(ctx context.Context, inst Instance) error {
	out, err := exec.CommandContext(ctx, "docker", "rm", "-f", inst.Name).CombinedOutput()
	if err != nil && !bytes.Contains(out, []byte("No such container")) {
		return fmt.Errorf("docker rm -f %s: %v: %s", inst.Name, err, bytes.TrimSpace(out))
	}
	return nil
}

// Sweep removes containers started by shims on this host that are no longer
// running.
func (Docker) Sweep(ctx context.Context, alive func(pid int) bool) error {
	host, _ := os.Hostname()
	out, err := exec.CommandContext(ctx, "docker", "ps", "-a",
		"--filter", "label="+dockerOwnerLabel,
		"--filter", "label="+dockerHostLabel+"="+host,
		"--format", `{{.ID}} {{.Label "`+dockerOwnerLabel+`"}}`).Output()
	if err != nil {
		return fmt.Errorf("docker ps: %w", err)
	}
	var stale []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		id, owner, ok := strings.Cut(line, " ")
		pid, err := strconv.Atoi(owner)
		if !ok || err != nil || pid <= 0 || pid == os.Getpid() || alive(pid) {
			continue
		}
		stale = append(stale, id)
	}
	if len(stale) == 0 {
		return nil
	}
	if out, err := exec.CommandContext(ctx, "docker", append([]string{"rm", "-f"}, stale...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("docker rm -f: %v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}
