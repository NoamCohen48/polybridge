// Package manifest finds and parses polybridge.yaml, which tells the shim how to
// launch the provider implementation (the "child").
package manifest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// EnvManifest overrides manifest discovery (used by `polybridge dev` and tests).
const EnvManifest = "POLYBRIDGE_MANIFEST"

// FileName is the manifest file looked up next to the shim binary.
const FileName = "polybridge.yaml"

// APIVersion is the manifest format version.
const APIVersion = "polybridge.dev/v1alpha1"

const defaultStartTimeout = 30 * time.Second

type Manifest struct {
	APIVersion string   `yaml:"apiVersion"`
	Provider   Provider `yaml:"provider"`
	Runtime    Runtime  `yaml:"runtime"`

	// Dir is the directory containing the manifest; relative paths resolve against it.
	Dir string `yaml:"-"`
	// Source describes where the manifest was found, for error messages.
	Source string `yaml:"-"`
}

type Provider struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version,omitempty"`
	// Source is the provider's Terraform address, e.g.
	// "polybridge.local/polybridge/hello". Only used for -debug reattach.
	Source string `yaml:"source,omitempty"`
}

// Runtime says how to run the provider: which adapter (internal/adapter) and
// its parameters.
type Runtime struct {
	Adapter string `yaml:"adapter"`
	// Params are the adapter's parameters, e.g. {image: ghcr.io/me/hello:1.0}.
	// Relative paths in path parameters resolve against the manifest's directory.
	Params map[string]StringList `yaml:"params,omitempty"`
	// Cwd is where the child runs, relative to the manifest's directory.
	// Empty: the shim's own working directory, which is Terraform's.
	Cwd          string `yaml:"cwd,omitempty"`
	Env          Env    `yaml:"env,omitempty"`
	StartTimeout string `yaml:"startTimeout,omitempty"`
}

type Env struct {
	Set map[string]string `yaml:"set,omitempty"`
}

// StringList is a parameter value: a YAML scalar or a list of scalars.
type StringList []string

func (l *StringList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		*l = StringList{n.Value}
		return nil
	case yaml.SequenceNode:
		var out []string
		if err := n.Decode(&out); err != nil {
			return err
		}
		*l = out
		return nil
	}
	return fmt.Errorf("line %d: want a string or a list of strings", n.Line)
}

func (l StringList) MarshalYAML() (any, error) {
	if len(l) == 1 {
		return l[0], nil
	}
	return []string(l), nil
}

// Load finds the manifest for the shim binary at exePath:
//  1. $POLYBRIDGE_MANIFEST
//  2. polybridge.yaml next to the binary
//  3. the store written by `polybridge add`, keyed by the provider address that
//     Terraform's plugin layout spells out in exePath
//     (.../<host>/<namespace>/<name>/<version>/<os>_<arch>/terraform-provider-<name>_v<version>)
//
// `polybridge add` uses the store, not a file next to the binary, because
// Terraform's lock file hashes the plugin directory: the command, often with
// machine-specific paths, must not be part of it.
func Load(exePath string) (*Manifest, error) {
	if p := os.Getenv(EnvManifest); p != "" {
		return loadFile(p, "$"+EnvManifest)
	}
	p := filepath.Join(filepath.Dir(exePath), FileName)
	if _, err := os.Stat(p); err == nil {
		return loadFile(p, "next to the provider binary")
	}
	addr, ok := AddrFromPluginPath(exePath)
	if !ok {
		return nil, fmt.Errorf("polybridge: no manifest found. Put %s next to %s, or set %s to its path",
			FileName, exePath, EnvManifest)
	}
	dir, err := ConfigDir()
	if err != nil {
		return nil, err
	}
	p = addr.StorePath(dir)
	if _, err := os.Stat(p); err != nil {
		return nil, fmt.Errorf("polybridge: %s %s is not installed on this machine (no %s). Install it with "+
			"`polybridge add %s --version %s <adapter> ...` or `polybridge sync`", addr, addr.Version, p, addr.Name, addr.Version)
	}
	return loadFile(p, "installed by polybridge add")
}

// EnvConfigDir overrides where `polybridge add` keeps installed manifests.
const EnvConfigDir = "POLYBRIDGE_CONFIG_DIR"

// ConfigDir is polybridge's own configuration directory: $POLYBRIDGE_CONFIG_DIR,
// else <user config dir>/polybridge (~/.config/polybridge on Linux).
func ConfigDir() (string, error) {
	if d := os.Getenv(EnvConfigDir); d != "" {
		return filepath.Abs(d)
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("polybridge: finding the config directory: %w; set %s", err, EnvConfigDir)
	}
	return filepath.Join(d, "polybridge"), nil
}

// Addr is an installed provider: its Terraform source address and version.
type Addr struct {
	Host, Namespace, Name, Version string
}

func (a Addr) String() string { return a.Host + "/" + a.Namespace + "/" + a.Name }

// StorePath is where `polybridge add` keeps the manifest of a.
func (a Addr) StorePath(configDir string) string {
	return filepath.Join(configDir, "providers", a.Host, a.Namespace, a.Name, a.Version+".yaml")
}

// AddrFromPluginPath reads the address out of a plugin path in Terraform's
// unpacked layout, e.g. .../polybridge.local/polybridge/hello/0.1.0/linux_amd64/terraform-provider-hello_v0.1.0.
func AddrFromPluginPath(exe string) (Addr, bool) {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(exe)), "/")
	if len(parts) < 6 {
		return Addr{}, false
	}
	n := len(parts)
	a := Addr{Host: parts[n-6], Namespace: parts[n-5], Name: parts[n-4], Version: parts[n-3]}
	if !strings.Contains(parts[n-2], "_") || NameFromBinary(exe) != a.Name || a.Host == "" || a.Namespace == "" {
		return Addr{}, false
	}
	return a, true
}

func loadFile(path, source string) (*Manifest, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("polybridge: reading manifest %s (%s): %w", abs, source, err)
	}
	var m Manifest
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("polybridge: parsing manifest %s: %w", abs, err)
	}
	m.Dir = filepath.Dir(abs)
	m.Source = abs
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("polybridge: invalid manifest %s: %w", abs, err)
	}
	return &m, nil
}

// Validate checks a manifest built in code, as `polybridge add` does.
func (m *Manifest) Validate() error { return m.validate() }

// Marshal returns m as YAML, with apiVersion filled in.
func (m *Manifest) Marshal() ([]byte, error) {
	out := *m
	if out.APIVersion == "" {
		out.APIVersion = APIVersion
	}
	return yaml.Marshal(&out)
}

// LoadFile reads the manifest at path.
func LoadFile(path string) (*Manifest, error) { return loadFile(path, path) }

func (m *Manifest) validate() error {
	if m.APIVersion != "" && m.APIVersion != APIVersion {
		return fmt.Errorf("apiVersion %q is not supported, use %q", m.APIVersion, APIVersion)
	}
	if m.Runtime.Adapter == "" {
		return errors.New("runtime.adapter is required, e.g. exec, uv or docker")
	}
	if m.Runtime.StartTimeout != "" {
		if _, err := time.ParseDuration(m.Runtime.StartTimeout); err != nil {
			return fmt.Errorf("runtime.startTimeout: %w", err)
		}
	}
	return nil
}

// WorkDir is the directory the child runs in; "" means the shim's own.
func (m *Manifest) WorkDir() string {
	if m.Runtime.Cwd == "" {
		return ""
	}
	if filepath.IsAbs(m.Runtime.Cwd) {
		return m.Runtime.Cwd
	}
	return filepath.Join(m.Dir, m.Runtime.Cwd)
}

// StartTimeout is how long the shim waits for the child to answer GetSchema.
func (m *Manifest) StartTimeout() time.Duration {
	if d, err := time.ParseDuration(m.Runtime.StartTimeout); err == nil && d > 0 {
		return d
	}
	return defaultStartTimeout
}

// NameFromBinary derives the provider type name from a Terraform plugin binary
// name: "terraform-provider-hello_v0.1.0" -> "hello".
func NameFromBinary(exePath string) string {
	base := filepath.Base(exePath)
	base = strings.TrimSuffix(base, filepath.Ext(base)) // .exe on Windows
	base = strings.TrimPrefix(base, "terraform-provider-")
	if i := strings.Index(base, "_v"); i > 0 {
		base = base[:i]
	}
	return base
}
