package adapter

import (
	"context"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/NoamCohen48/polybridge/internal/manifest"
)

func TestCheck(t *testing.T) {
	cases := map[string]struct {
		a      Adapter
		values map[string][]string
		want   string
	}{
		"unknown":      {UV{}, map[string][]string{"project": {"."}, "script": {"s"}, "image": {"x"}}, `no parameter "image"`},
		"missing":      {UV{}, map[string][]string{"project": {"."}}, "needs --script"},
		"missing pos":  {Docker{}, nil, "needs <image>"},
		"missing rest": {Exec{}, nil, "needs a command after --"},
		"two values":   {UV{}, map[string][]string{"project": {"a", "b"}, "script": {"s"}}, "takes one value"},
	}
	for name, tc := range cases {
		if _, err := Check(tc.a, tc.values, "/base"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}
	c, err := Check(UV{}, map[string][]string{"project": {"proj"}, "script": {"run.py"}}, "/base")
	if err != nil || c.Get("project") != "/base/proj" || c.Get("script") != "run.py" {
		t.Fatalf("path param not resolved: %+v %v", c, err)
	}
	if c, _ := Check(UV{}, map[string][]string{"project": {"/abs"}, "script": {"s"}}, "/base"); c.Get("project") != "/abs" {
		t.Fatalf("absolute path changed: %q", c.Get("project"))
	}
}

func TestBuiltinParamsDontCollideWithAddFlags(t *testing.T) {
	taken := []string{"plugin-dir", "host", "namespace", "version", "cwd", "env", "start-timeout", "from", "no-check", "copy"}
	for _, n := range Names() {
		a, _ := Get(n)
		for _, p := range a.Params() {
			if slices.Contains(taken, p.Name) {
				t.Errorf("adapter %s: parameter %q collides with a polybridge add flag", n, p.Name)
			}
		}
	}
}

func TestDescribe(t *testing.T) {
	for want, r := range map[string]manifest.Runtime{
		"exec -- uvx hello==1":               {Adapter: "exec", Params: map[string]manifest.StringList{"command": {"uvx", "hello==1"}}},
		"uv /src/p --script hello":           {Adapter: "uv", Params: map[string]manifest.StringList{"project": {"/src/p"}, "script": {"hello"}}},
		`docker img --mount "a b:/c" -- --x`: {Adapter: "docker", Params: map[string]manifest.StringList{"image": {"img"}, "mount": {"a b:/c"}, "args": {"--x"}}},
		"nope":                               {Adapter: "nope"},
	} {
		if got := Describe(r); got != want {
			t.Errorf("Describe(%+v) = %q, want %q", r, got, want)
		}
	}
}

func TestUVLaunch(t *testing.T) {
	c := Config{Values: map[string][]string{"project": {"/p"}, "script": {"provider.py"}}}
	l, _ := UV{}.Launch(context.Background(), c, Endpoint{})
	if !reflect.DeepEqual(l.Command, []string{"uv", "run", "--frozen", "--quiet", "--project", "/p", "/p/provider.py"}) {
		t.Fatalf("got %q", l.Command)
	}
}

func TestResolveMount(t *testing.T) {
	home, _ := os.UserHomeDir()
	for in, want := range map[string]string{
		"./data:/data":    "/work/data:/data",
		"..:/up:ro":       "/:/up:ro",
		"/abs:/abs":       "/abs:/abs",
		"named-vol:/data": "named-vol:/data",
		"~/x:/x":          home + "/x:/x",
	} {
		if got := resolveMount(in, "/work"); got != want {
			t.Errorf("resolveMount(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDockerLaunch(t *testing.T) {
	if exec.Command("docker", "info").Run() != nil {
		t.Skip("no Docker daemon")
	}
	c := Config{
		Values: map[string][]string{"image": {"img:1"}, "mount": {"./d:/d"}, "arg": {"--network=host"}, "args": {"--verbose"}},
		Env:    map[string]string{"TOKEN": "secret", "A": "1"},
	}
	l, err := Docker{}.Launch(context.Background(), c, Endpoint{SocketDir: "/tmp/sock", Instance: "polybridge-x-1-2", OwnerPID: 42, WorkDir: "/work"})
	if err != nil {
		t.Skipf("docker adapter unavailable here: %v", err)
	}
	cmd := strings.Join(l.Command, " ")
	for _, want := range []string{
		"docker run --rm -i --init --name polybridge-x-1-2 --label polybridge.owner=42",
		"-v /tmp/sock:/run/polybridge -e POLYBRIDGE_ADDR -e POLYBRIDGE_PROTOCOL_VERSION -e A -e TOKEN",
		"-v /work/d:/d --network=host img:1 --verbose",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("command %q lacks %q", cmd, want)
		}
	}
	if strings.Contains(cmd, "secret") {
		t.Error("env values must not appear on the command line")
	}
	if l.SocketDir != "/run/polybridge" {
		t.Errorf("SocketDir = %q", l.SocketDir)
	}
}
