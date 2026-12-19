// Package cli implements the polybridge command: installing providers into
// Terraform's local plugin directory so `terraform init` finds them.
//
// An installed provider is a directory in Terraform's unpacked mirror layout,
//
//	<plugin-dir>/<host>/<namespace>/<name>/<version>/<os>_<arch>/
//	  terraform-provider-<name>_v<version>   a launcher: exec polybridge shim "$0" "$@"
//
// and how to run the provider's code is kept outside it, in
//
//	<config-dir>/providers/<host>/<namespace>/<name>/<version>.yaml
//
// Terraform's lock file hashes the plugin directory, so it holds only the
// launcher, which is identical for every install (see Launcher).
package cli

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/NoamCohen48/polybridge/internal/child"
	"github.com/NoamCohen48/polybridge/internal/manifest"
	"github.com/NoamCohen48/polybridge/internal/provider"
)

const (
	defaultHost      = "polybridge.local"
	defaultNamespace = "polybridge"
	// EnvPluginDir overrides the plugin directory (tests, unusual setups).
	EnvPluginDir = "POLYBRIDGE_PLUGIN_DIR"
	// ProjectFile lists a project's providers for `polybridge sync`.
	ProjectFile = "polybridge.providers.yaml"
	// probeTimeout bounds the start of the provider during `add`; the first
	// run of e.g. uvx downloads packages.
	probeTimeout = 5 * time.Minute
)

var (
	nameRe    = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	versionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)
	labelRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
)

// Main runs the CLI and returns the exit code.
func Main(version string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	c := &cmd{out: stdout, version: version}
	var err error
	switch args[0] {
	case "add":
		err = c.add(args[1:])
	case "list", "ls":
		err = c.list(args[1:])
	case "remove", "rm":
		err = c.remove(args[1:])
	case "sync":
		err = c.sync(args[1:])
	case "init":
		err = c.init(args[1:], stderr)
	case "version", "--version":
		fmt.Fprintln(stdout, "polybridge", version)
	case "help", "-h", "--help":
		usage(stdout)
	default:
		fmt.Fprintf(stderr, "polybridge: unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(stderr, "polybridge:", strings.TrimPrefix(err.Error(), "polybridge: "))
		var exitErr *exec.ExitError
		if args[0] == "init" && errors.As(err, &exitErr) && exitErr.ExitCode() > 0 {
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprint(w, `polybridge installs providers written in any language for Terraform and OpenTofu.

Usage:
  polybridge add [NAME] [flags] -- COMMAND [ARGS...]   install a provider that COMMAND runs
  polybridge add --from polybridge.yaml [flags]        install from a provider's manifest
  polybridge list                                      list installed providers
  polybridge remove NAME [--version V]                 uninstall
  polybridge sync [--file `+ProjectFile+`]   install every provider a project lists

  polybridge init [--engine terraform|tofu] [-- INIT_ARGS...]
                                                       sync providers and run the engine's init

Examples:
  polybridge add hello -- uvx hello-provider==0.1.0
  polybridge add hello --version 0.1.0 -- python3 -m hello_provider
  polybridge add mydev --cwd . -- uv run provider.py

Installed providers go to Terraform's local plugin directory (`+defaultPluginDirHint()+`,
or $`+EnvPluginDir+`), where terraform init finds them without any CLI configuration.
`)
}

type cmd struct {
	out     io.Writer
	version string
}

// common holds the flags every command that locates installs takes.
type common struct {
	pluginDir, host, namespace string
	configDir                  string // where manifests are kept (manifest.ConfigDir)
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.pluginDir, "plugin-dir", "", "plugin directory (default: $"+EnvPluginDir+", else "+defaultPluginDirHint()+")")
	fs.StringVar(&c.host, "host", defaultHost, "hostname part of the provider source address")
	fs.StringVar(&c.namespace, "namespace", defaultNamespace, "namespace part of the provider source address")
}

func (c *common) resolve() error {
	if !labelRe.MatchString(c.host) || !labelRe.MatchString(c.namespace) {
		return fmt.Errorf("--host and --namespace must be lowercase names, got %q and %q", c.host, c.namespace)
	}
	if c.pluginDir == "" {
		c.pluginDir = os.Getenv(EnvPluginDir)
	}
	if c.pluginDir == "" {
		d, err := defaultPluginDir()
		if err != nil {
			return err
		}
		c.pluginDir = d
	}
	abs, err := filepath.Abs(c.pluginDir)
	if err != nil {
		return err
	}
	c.pluginDir = abs
	c.configDir, err = manifest.ConfigDir()
	return err
}

func (c *common) source(name string) string { return c.host + "/" + c.namespace + "/" + name }

func (c *common) addr(name, version string) manifest.Addr {
	return manifest.Addr{Host: c.host, Namespace: c.namespace, Name: name, Version: version}
}

// pluginPaths is where addr's shim goes for this platform: its directory and
// the binary in it.
func (c *common) pluginPaths(a manifest.Addr) (dir, bin string) {
	dir = filepath.Join(c.pluginDir, a.Host, a.Namespace, a.Name, a.Version, target())
	return dir, filepath.Join(dir, "terraform-provider-"+a.Name+"_v"+a.Version+exeSuffix())
}

func target() string { return runtime.GOOS + "_" + runtime.GOARCH }

// defaultPluginDir is Terraform's (and OpenTofu's) first implied local mirror
// directory.
func defaultPluginDir() (string, error) {
	if runtime.GOOS == "windows" {
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "terraform.d", "plugins"), nil
		}
		return "", errors.New("%APPDATA% is not set; pass --plugin-dir")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w; pass --plugin-dir", err)
	}
	return filepath.Join(home, ".terraform.d", "plugins"), nil
}

func defaultPluginDirHint() string {
	if runtime.GOOS == "windows" {
		return `%APPDATA%\terraform.d\plugins`
	}
	return "~/.terraform.d/plugins"
}

// parseInterspersed parses flags that may come before or after positional
// arguments, stopping at "--". It returns the positional arguments and
// everything after "--".
func parseInterspersed(fs *flag.FlagSet, args []string) (pos, rest []string, err error) {
	for i, a := range args {
		if a == "--" {
			rest = args[i+1:]
			args = args[:i]
			break
		}
	}
	for {
		if err := fs.Parse(args); err != nil {
			return nil, nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, rest, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

// ---------------------------------------------------------------- add

type envFlag map[string]string

func (e envFlag) String() string { return "" }
func (e envFlag) Set(s string) error {
	k, v, ok := strings.Cut(s, "=")
	if !ok || k == "" {
		return fmt.Errorf("want KEY=VALUE, got %q", s)
	}
	e[k] = v
	return nil
}

// spec is one provider to install, from flags or a project file.
type spec struct {
	name, version string
	command       []string
	cwd           string // absolute, or "" for Terraform's working directory
	env           map[string]string
	startTimeout  string
	from          string // manifest file the rest came from, for messages
}

func (c *cmd) add(args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	var loc common
	loc.register(fs)
	s := spec{env: envFlag{}}
	fs.StringVar(&s.version, "version", "", "provider version (default: the version the provider reports)")
	fs.StringVar(&s.cwd, "cwd", "", "directory the provider runs in (default: Terraform's working directory)")
	fs.Var(envFlag(s.env), "env", "KEY=VALUE environment variable for the provider (repeatable)")
	fs.StringVar(&s.startTimeout, "start-timeout", "", "how long the shim waits for the provider to start (default 30s)")
	from := fs.String("from", "", "install from this polybridge.yaml (command, env and cwd as in the file)")
	noCheck := fs.Bool("no-check", false, "don't start the provider to check it (needs NAME and --version)")
	copyBin := fs.Bool("copy", runtime.GOOS == "windows", "copy the polybridge binary instead of installing a launcher script (default on Windows)")
	pos, rest, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return fmt.Errorf("add takes one provider name, got %q; put the command after --", pos)
	}
	if len(pos) == 1 {
		s.name = pos[0]
	}
	switch {
	case *from != "" && len(rest) > 0:
		return errors.New("use either --from or a command after --, not both")
	case *from != "":
		if err := s.fromManifest(*from); err != nil {
			return err
		}
	case len(rest) == 0:
		return errors.New("missing the command that runs the provider, e.g. polybridge add hello -- uvx hello-provider==0.1.0")
	default:
		s.command = rest
	}
	if s.cwd != "" {
		if s.cwd, err = filepath.Abs(s.cwd); err != nil {
			return err
		}
	}
	if err := loc.resolve(); err != nil {
		return err
	}
	return c.install(&loc, s, !*noCheck, *copyBin)
}

// fromManifest fills s from an author's manifest. Flags already set win.
func (s *spec) fromManifest(path string) error {
	m, err := manifest.LoadFile(path)
	if err != nil {
		return err
	}
	s.from = m.Source
	s.command = m.Runtime.Command
	if s.name == "" {
		s.name = m.Provider.Name
	}
	if s.version == "" {
		s.version = m.Provider.Version
	}
	if s.cwd == "" && m.Runtime.Cwd != "" {
		s.cwd = m.WorkDir()
	}
	for k, v := range m.Runtime.Env.Set {
		if _, ok := s.env[k]; !ok {
			s.env[k] = v
		}
	}
	if s.startTimeout == "" {
		s.startTimeout = m.Runtime.StartTimeout
	}
	return nil
}

func (s spec) manifest() *manifest.Manifest {
	m := &manifest.Manifest{
		Provider: manifest.Provider{Name: s.name, Version: s.version},
		Runtime: manifest.Runtime{
			Command:      s.command,
			Cwd:          s.cwd,
			StartTimeout: s.startTimeout,
		},
	}
	if len(s.env) > 0 {
		m.Runtime.Env.Set = s.env
	}
	return m
}

func (c *cmd) install(loc *common, s spec, check, copyBin bool) error {
	m := s.manifest()
	if err := m.Validate(); err != nil {
		return err
	}
	cmdline := strings.Join(s.command, " ")
	if check {
		fmt.Fprintf(c.out, "Starting `%s` to check it... ", cmdline)
		info, err := c.probe(m)
		if err != nil {
			fmt.Fprintln(c.out, "failed")
			return err
		}
		if m.Provider.Name == "" {
			m.Provider.Name = info.Name
		}
		if m.Provider.Version == "" {
			m.Provider.Version = info.Version
		}
		fmt.Fprintf(c.out, "ok (%s %s: %s)\n", orUnknown(info.Name), orUnknown(info.Version), describe(info))
	}
	name, version := m.Provider.Name, m.Provider.Version
	switch {
	case name == "":
		return errors.New("the provider doesn't report its name; pass it: polybridge add NAME -- ...")
	case !nameRe.MatchString(name):
		return fmt.Errorf("provider name %q must be lowercase letters, digits and dashes, starting with a letter", name)
	case version == "" && check:
		return fmt.Errorf("%s doesn't report its version; pass --version", name)
	case version == "":
		return errors.New("--no-check needs --version")
	case !versionRe.MatchString(version):
		return fmt.Errorf("version %q is not a semantic version like 1.2.3", version)
	}
	m.Provider.Source = loc.source(name)

	addr := loc.addr(name, version)
	dir, bin := loc.pluginPaths(addr)
	if err := loc.clearPlugin(addr); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := m.Marshal()
	if err != nil {
		return err
	}
	store := addr.StorePath(loc.configDir)
	// Private: env may hold secrets passed with --env.
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(store, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(store, 0o600); err != nil { // WriteFile keeps an existing file's mode
		return err
	}
	if copyBin {
		self, err := os.Executable()
		if err == nil {
			err = copyFile(self, bin)
		}
		if err != nil {
			return fmt.Errorf("installing the shim at %s: %w", bin, err)
		}
	} else if err := os.WriteFile(bin, []byte(Launcher), 0o755); err != nil {
		return fmt.Errorf("installing the shim at %s: %w", bin, err)
	}

	fmt.Fprintf(c.out, "\nInstalled %s %s\n  shim:    %s\n  command: %s\n\n", m.Provider.Source, version, bin, store)
	fmt.Fprintf(c.out, "Use it with:\n  terraform {\n    required_providers {\n      %s = { source = %q, version = %q }\n    }\n  }\n",
		name, m.Provider.Source, version)
	if !copyBin {
		if msg := checkOnPath(); msg != "" {
			fmt.Fprintf(c.out, "\nNote: %s\n", msg)
		}
	}
	if w := explicitInstallation(); w != "" {
		fmt.Fprintf(c.out, "\nNote: %s sets provider_installation, which turns off the local plugin directory.\n"+
			"Add this to its provider_installation block:\n  filesystem_mirror {\n    path    = %q\n    include = [\"%s/*/*\"]\n  }\n"+
			"and exclude it from the direct block: direct { exclude = [\"%s/*/*\"] }\n", w, loc.pluginDir, loc.host, loc.host)
	}
	return nil
}

func (c *cmd) probe(m *manifest.Manifest) (provider.Info, error) {
	child.Output = io.Discard
	p := *m
	p.Source = "polybridge add"
	if d, err := time.ParseDuration(p.Runtime.StartTimeout); err != nil || d < probeTimeout {
		p.Runtime.StartTimeout = probeTimeout.String()
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	return provider.Probe(ctx, &p)
}

func describe(info provider.Info) string {
	plural := func(n int, what string) string {
		if n == 1 {
			return "1 " + what
		}
		return fmt.Sprintf("%d %ss", n, what)
	}
	return plural(len(info.Resources), "resource") + ", " + plural(len(info.DataSources), "data source")
}

func orUnknown(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

// Launcher is what `add` puts in the plugin directory. Terraform's lock file
// hashes that directory, so its content is the same for every provider,
// version, command, machine, platform and polybridge release: none of those
// change the hash. The provider's own version is guaranteed by the shim's
// version check instead.
const Launcher = `#!/bin/sh
# Installed by polybridge add. Runs the PolyBridge shim, which starts the command
# recorded for this provider (see: polybridge list).
exec "${POLYBRIDGE_BIN:-polybridge}" shim "$0" "$@"
`

// checkOnPath explains how to fix it when the launcher won't find this
// polybridge binary.
func checkOnPath() string {
	want := os.Getenv("POLYBRIDGE_BIN")
	if want == "" {
		want = "polybridge"
	}
	found, err := exec.LookPath(want)
	if err != nil {
		self, _ := os.Executable()
		return fmt.Sprintf("Terraform runs the provider through `%s`, which isn't on your PATH. Add %s to PATH, or set POLYBRIDGE_BIN=%s",
			want, filepath.Dir(self), self)
	}
	self, err1 := os.Executable()
	a, err2 := filepath.EvalSymlinks(found)
	b, err3 := filepath.EvalSymlinks(self)
	if err1 == nil && err2 == nil && err3 == nil && a != b {
		return fmt.Sprintf("Terraform will run the provider through %s, not this binary (%s).", found, self)
	}
	return ""
}

// explicitInstallation names the CLI config file that has its own
// provider_installation block, if any: that disables implied mirror dirs.
func explicitInstallation() string {
	var files []string
	if f := os.Getenv("TF_CLI_CONFIG_FILE"); f != "" {
		files = append(files, f)
	} else if home, err := os.UserHomeDir(); err == nil {
		files = append(files, filepath.Join(home, ".terraformrc"), filepath.Join(home, ".tofurc"))
	}
	for _, f := range files {
		if data, err := os.ReadFile(f); err == nil && strings.Contains(string(data), "provider_installation") {
			return f
		}
	}
	return ""
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// clearPlugin removes an earlier install of addr from the plugin directory
// for this platform. It refuses to touch a directory polybridge didn't fill:
// one with anything but the shim in it, or a shim without a manifest in the
// store.
func (c *common) clearPlugin(addr manifest.Addr) error {
	dir, bin := c.pluginPaths(addr)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	_, storeErr := os.Stat(addr.StorePath(c.configDir))
	if len(entries) > 1 || entries[0].Name() != filepath.Base(bin) || storeErr != nil || !isShim(bin) {
		return fmt.Errorf("%s holds a provider that polybridge didn't install; remove it first", dir)
	}
	return os.Remove(bin)
}

// isShim reports whether path is something `add` writes: the launcher script,
// or (with --copy) a polybridge binary of any version.
func isShim(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if string(data) == Launcher {
		return true
	}
	info, err := buildinfo.Read(bytes.NewReader(data))
	return err == nil && info.Path == shimPackage
}

// shimPackage is the main package of every polybridge binary.
const shimPackage = "github.com/NoamCohen48/polybridge/cmd/polybridge"

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ---------------------------------------------------------------- list

type installed struct {
	addr     manifest.Addr
	store    string // manifest path
	m        *manifest.Manifest
	hasShim  bool // the plugin directory has the shim for this platform
	shimPath string
}

// installs lists every provider polybridge installed, from the manifest store.
func (c *common) installs() ([]installed, error) {
	root := filepath.Join(c.configDir, "providers")
	matches, err := filepath.Glob(filepath.Join(root, "*", "*", "*", "*.yaml"))
	if err != nil {
		return nil, err
	}
	var out []installed
	for _, f := range matches {
		m, err := manifest.LoadFile(f)
		if err != nil {
			continue // damaged: list only what we can read
		}
		rel, _ := filepath.Rel(root, f)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		a := manifest.Addr{Host: parts[0], Namespace: parts[1], Name: parts[2], Version: strings.TrimSuffix(parts[3], ".yaml")}
		_, bin := c.pluginPaths(a)
		_, statErr := os.Lstat(bin)
		out = append(out, installed{addr: a, store: f, m: m, hasShim: statErr == nil, shimPath: bin})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].addr.String() != out[j].addr.String() {
			return out[i].addr.String() < out[j].addr.String()
		}
		return out[i].addr.Version < out[j].addr.Version
	})
	return out, nil
}

func (c *cmd) list(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	var loc common
	loc.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := loc.resolve(); err != nil {
		return err
	}
	all, err := loc.installs()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Fprintln(c.out, "No providers installed.")
		return nil
	}
	w := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SOURCE\tVERSION\tCOMMAND")
	for _, i := range all {
		cmdline := strings.Join(i.m.Runtime.Command, " ")
		if i.m.Runtime.Cwd != "" {
			cmdline += "  (in " + i.m.Runtime.Cwd + ")"
		}
		if !i.hasShim {
			cmdline += "  [no shim in " + loc.pluginDir + "; run add again]"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", i.addr, i.addr.Version, cmdline)
	}
	return w.Flush()
}

// ---------------------------------------------------------------- remove

func (c *cmd) remove(args []string) error {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	var loc common
	loc.register(fs)
	version := fs.String("version", "", "remove only this version (default: every version)")
	pos, _, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: polybridge remove NAME [--version V]")
	}
	if err := loc.resolve(); err != nil {
		return err
	}
	all, err := loc.installs()
	if err != nil {
		return err
	}
	removed := 0
	for _, i := range all {
		if i.addr.String() != loc.source(pos[0]) || (*version != "" && i.addr.Version != *version) {
			continue
		}
		if err := loc.clearPlugin(i.addr); err != nil {
			return err
		}
		dir, _ := loc.pluginPaths(i.addr)
		pruneEmpty(dir, loc.pluginDir)
		if err := os.Remove(i.store); err != nil {
			return err
		}
		pruneEmpty(filepath.Dir(i.store), loc.configDir)
		fmt.Fprintf(c.out, "Removed %s %s\n", i.addr, i.addr.Version)
		removed++
	}
	if removed == 0 {
		what := loc.source(pos[0])
		if *version != "" {
			what += " " + *version
		}
		return fmt.Errorf("%s is not installed", what)
	}
	return nil
}

// pruneEmpty removes dir and its parents while they are empty, up to stop.
func pruneEmpty(dir, stop string) {
	for dir != stop && strings.HasPrefix(dir, stop+string(filepath.Separator)) {
		if os.Remove(dir) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}
