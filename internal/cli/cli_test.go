package cli

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/NoamCohen48/polybridge/internal/manifest"
)

// sandbox points the plugin and config directories into a temp dir, so tests
// never touch the real ~/.terraform.d or ~/.config.
func sandbox(t *testing.T) (plugins, config string) {
	t.Helper()
	dir := t.TempDir()
	plugins, config = filepath.Join(dir, "plugins"), filepath.Join(dir, "config")
	t.Setenv(EnvPluginDir, plugins)
	t.Setenv(manifest.EnvConfigDir, config)
	t.Setenv("TF_CLI_CONFIG_FILE", filepath.Join(dir, "none"))
	return plugins, config
}

func storeManifest(t *testing.T, config, name, version string) *manifest.Manifest {
	t.Helper()
	m, err := manifest.LoadFile(filepath.Join(config, "providers", "polybridge.local", "polybridge", name, version+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	c := &cmd{out: &out}
	var err error
	switch args[0] {
	case "add":
		err = c.add(args[1:])
	case "list":
		err = c.list(args[1:])
	case "remove":
		err = c.remove(args[1:])
	case "sync":
		err = c.sync(args[1:])
	}
	return out.String(), err
}

func TestParseInterspersed(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	v := fs.String("version", "", "")
	pos, rest, err := parseInterspersed(fs, []string{"hello", "--version", "1.0.0", "--", "uvx", "--from", "x"})
	if err != nil {
		t.Fatal(err)
	}
	if *v != "1.0.0" || !reflect.DeepEqual(pos, []string{"hello"}) || !reflect.DeepEqual(rest, []string{"uvx", "--from", "x"}) {
		t.Fatalf("got version=%q pos=%q rest=%q", *v, pos, rest)
	}
}

func TestAddListRemove(t *testing.T) {
	dir, config := sandbox(t)

	out, err := run(t, "add", "hello", "--version", "0.1.0", "--no-check", "--env", "A=b", "--", "uvx", "hello-provider==0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	inst := filepath.Join(dir, "polybridge.local", "polybridge", "hello", "0.1.0", target())
	if !strings.Contains(out, `hello = { source = "polybridge.local/polybridge/hello", version = "0.1.0" }`) {
		t.Fatalf("no usage snippet in:\n%s", out)
	}
	bin := filepath.Join(inst, "terraform-provider-hello_v0.1.0"+exeSuffix())
	if data, err := os.ReadFile(bin); err != nil || string(data) != Launcher {
		t.Fatalf("no launcher at %s: %v", bin, err)
	}
	if entries, _ := os.ReadDir(inst); len(entries) != 1 {
		t.Fatalf("the plugin directory (hashed by the lock file) must hold only the shim, got %v", entries)
	}
	m := storeManifest(t, config, "hello", "0.1.0")
	if m.Provider.Source != "polybridge.local/polybridge/hello" || m.Runtime.Env.Set["A"] != "b" ||
		!reflect.DeepEqual(m.Runtime.Command, []string{"uvx", "hello-provider==0.1.0"}) || m.Runtime.Cwd != "" {
		t.Fatalf("manifest: %+v", m)
	}

	// A second version sits next to the first; re-adding one replaces it.
	if _, err := run(t, "add", "hello", "--version", "0.2.0", "--no-check", "--cwd", dir, "--", "python3", "-m", "hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "add", "hello", "--version", "0.2.0", "--no-check", "--cwd", dir, "--", "python3", "-m", "hello"); err != nil {
		t.Fatal(err)
	}
	out, err = run(t, "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "0.1.0") || !strings.Contains(out, "python3 -m hello  (in "+dir+")") {
		t.Fatalf("list:\n%s", out)
	}

	if _, err := run(t, "remove", "hello", "--version", "0.1.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(inst)); !os.IsNotExist(err) {
		t.Fatalf("0.1.0 still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(config, "providers", "polybridge.local", "polybridge", "hello", "0.1.0.yaml")); !os.IsNotExist(err) {
		t.Fatalf("0.1.0 manifest still there: %v", err)
	}
	if _, err := run(t, "remove", "hello"); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Join(dir, "polybridge.local"), filepath.Join(config, "providers")} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Fatalf("empty directories left behind in %s: %v", d, err)
		}
	}
	if _, err := run(t, "remove", "hello"); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("removing again: %v", err)
	}
}

func TestAddErrors(t *testing.T) {
	dir, _ := sandbox(t)
	cases := map[string]struct {
		args []string
		want string
	}{
		"no command":         {[]string{"hello", "--version", "1.0.0"}, "missing the command"},
		"no-check without v": {[]string{"hello", "--no-check", "--", "x"}, "--no-check needs --version"},
		"bad name":           {[]string{"Hello", "--version", "1.0.0", "--no-check", "--", "x"}, "lowercase"},
		"bad version":        {[]string{"hello", "--version", "v1", "--no-check", "--", "x"}, "semantic version"},
		"two names":          {[]string{"hello", "uvx", "--version", "1.0.0"}, "one provider name"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := run(t, append([]string{"add"}, tc.args...)...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}

	// A directory polybridge didn't create is never cleared.
	foreign := filepath.Join(dir, "polybridge.local", "polybridge", "x", "1.0.0", target())
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "terraform-provider-x_v1.0.0"+exeSuffix()), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "add", "x", "--version", "1.0.0", "--no-check", "--", "x"); err == nil || !strings.Contains(err.Error(), "didn't install") {
		t.Fatalf("foreign dir: %v", err)
	}
}

func TestSync(t *testing.T) {
	dir := t.TempDir()
	_, config := sandbox(t)
	author := filepath.Join(dir, "author")
	if err := os.MkdirAll(author, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(author, "polybridge.yaml"), []byte(`
provider: { name: other, version: 2.0.0 }
runtime:
  command: [uv, run, provider.py]
  cwd: .
  env: { set: { X: "1" } }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(dir, ProjectFile)
	if err := os.WriteFile(project, []byte(`
providers:
  hello:
    version: 0.1.0
    command: [uvx, hello-provider==0.1.0]
    cwd: sub
  other:
    from: author/polybridge.yaml
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "sync", "--no-check", "--file", project); err != nil {
		t.Fatal(err)
	}
	m := storeManifest(t, config, "other", "2.0.0")
	if m.Runtime.Cwd != author || m.Runtime.Env.Set["X"] != "1" {
		t.Fatalf("from manifest: %+v", m.Runtime)
	}
	m = storeManifest(t, config, "hello", "0.1.0")
	if m.Runtime.Cwd != filepath.Join(dir, "sub") {
		t.Fatalf("cwd not relative to the project file: %q", m.Runtime.Cwd)
	}

	if err := os.WriteFile(project, []byte("providers:\n  wrong:\n    from: author/polybridge.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "sync", "--no-check", "--file", project); err == nil || !strings.Contains(err.Error(), `which is the "other" provider`) {
		t.Fatalf("name mismatch: %v", err)
	}
}

func TestInitSyncsBeforeInvokingEngine(t *testing.T) {
	_, config := sandbox(t)
	binDir := t.TempDir()
	t.Setenv("PATH", binDir)
	t.Setenv("CHECK_MANIFEST", filepath.Join(config, "providers/polybridge.local/polybridge/hello/0.1.0.yaml"))
	engine := filepath.Join(binDir, "tofu")
	script := "#!/bin/sh\n[ -f \"$CHECK_MANIFEST\" ] || exit 9\nprintf '%s\\n' \"$@\"\nexit 7\n"
	if err := os.WriteFile(engine, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	project := filepath.Join(t.TempDir(), ProjectFile)
	var stdout, stderr bytes.Buffer
	args := []string{"init", "--engine", "tofu", "--file", project, "--no-check", "--", "-input=false"}
	if code := Main("test", args, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "no "+project) {
		t.Fatalf("missing project: exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
	}

	if err := os.WriteFile(project, []byte("providers:\n  hello:\n    version: 0.1.0\n    command: [hello-provider]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Main("test", args, &stdout, &stderr); code != 7 {
		t.Fatalf("exit %d, want 7, stderr %q", code, &stderr)
	}
	if !strings.HasSuffix(stdout.String(), "init\n-input=false\n") {
		t.Fatalf("engine arguments missing from %q", &stdout)
	}
}
