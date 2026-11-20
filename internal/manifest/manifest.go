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
	Version string `yaml:"version"`
}

type Runtime struct {
	Command      []string `yaml:"command"`
	Cwd          string   `yaml:"cwd"`
	Env          Env      `yaml:"env"`
	StartTimeout string   `yaml:"startTimeout"`
}

type Env struct {
	Set map[string]string `yaml:"set"`
}

// Load finds the manifest for the shim binary at exePath:
//  1. $POLYBRIDGE_MANIFEST
//  2. polybridge.yaml next to the binary
//
// (An embedded manifest trailer is planned for release builds.)
func Load(exePath string) (*Manifest, error) {
	if p := os.Getenv(EnvManifest); p != "" {
		return loadFile(p, "$"+EnvManifest)
	}
	p := filepath.Join(filepath.Dir(exePath), FileName)
	if _, err := os.Stat(p); err == nil {
		return loadFile(p, "next to the provider binary")
	}
	return nil, fmt.Errorf(
		"polybridge: no manifest found. Put %s next to %s, or set %s to its path",
		FileName, exePath, EnvManifest)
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

func (m *Manifest) validate() error {
	if len(m.Runtime.Command) == 0 {
		return errors.New("runtime.command is required, e.g. [\"uv\", \"run\", \"provider.py\"]")
	}
	if m.Runtime.StartTimeout != "" {
		if _, err := time.ParseDuration(m.Runtime.StartTimeout); err != nil {
			return fmt.Errorf("runtime.startTimeout: %w", err)
		}
	}
	return nil
}

// WorkDir is the directory the child runs in.
func (m *Manifest) WorkDir() string {
	if m.Runtime.Cwd == "" {
		return m.Dir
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
