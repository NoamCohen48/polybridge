// Package adapter defines how the shim runs a provider implementation. Each way
// of running one (a plain command, a uv project, a container image) is an
// Adapter. The adapter describes the launch; the shim starts and supervises the
// process (process group, start timeout, logs, shutdown), so an adapter can't
// weaken those guarantees. See .docs/adapters.md.
package adapter

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NoamCohen48/polybridge/internal/manifest"
)

// Adapter is one way of running a provider.
type Adapter interface {
	Name() string
	Description() string
	// Params lists the adapter's parameters. They become `polybridge add` flags
	// and are checked against the saved config.
	Params() []Param
	// Prepare runs at install time (`polybridge add`, `sync`), outside the start
	// timeout: pull the image, sync dependencies. The output is shown on error.
	Prepare(ctx context.Context, c Config) (output []byte, err error)
	// Launch describes how to start the provider. It must not start it.
	Launch(ctx context.Context, c Config, ep Endpoint) (Launch, error)
	// Stop cleans up after the shim has signalled and waited for the process
	// group, e.g. removes a container. May be a no-op.
	Stop(ctx context.Context, inst Instance) error
	// Sweep removes what shims that were SIGKILLed left behind; alive reports
	// whether an owner shim pid is still running.
	Sweep(ctx context.Context, alive func(pid int) bool) error
}

// Param is one adapter parameter.
type Param struct {
	Name string
	Help string
	// Positional parameters can be given as words after the adapter name, in
	// order: `polybridge add hello docker <image>`. They work as flags too.
	Positional bool
	Required   bool
	// List parameters take any number of values (a repeatable flag).
	List bool
	// Path values are file paths, made absolute at install time.
	Path bool
	// Rest takes everything after `--` (exec's command, docker's container args).
	Rest    bool
	Default string
}

// Config is an adapter's parameter values, checked against its Params.
type Config struct {
	Values map[string][]string
	// Env is the environment the user configured for the provider (--env).
	Env map[string]string
}

// Get is the value of a single-valued parameter (defaults are filled in by Check).
func (c Config) Get(name string) string {
	if v := c.Values[name]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// List is the values of a parameter.
func (c Config) List(name string) []string { return c.Values[name] }

// Endpoint is what the shim prepared for one run.
type Endpoint struct {
	// SocketDir is the host folder the provider must create s.sock in.
	SocketDir string
	// Instance is a name unique to this run, e.g. for a container.
	Instance string
	// OwnerPID is the shim's pid, for labelling what Sweep should find.
	OwnerPID int
	// WorkDir is the absolute directory the provider runs from.
	WorkDir string
}

// Launch is how to start the provider.
type Launch struct {
	Command []string
	// Dir is where to run Command; "" means Endpoint.WorkDir.
	Dir string
	// Env is added to the provider's environment.
	Env map[string]string
	// SocketDir is Endpoint.SocketDir as the provider sees it, when that
	// differs (a mount in a container). "" means the same path.
	SocketDir string
}

// Instance identifies a run for Stop.
type Instance struct {
	Name string
}

var registry = map[string]Adapter{}

func register(a Adapter) { registry[a.Name()] = a }

func init() {
	register(Exec{})
	register(UV{})
	register(Docker{})
}

// Get returns the adapter called name.
func Get(name string) (Adapter, error) {
	if a, ok := registry[name]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("unknown adapter %q; available: %s", name, strings.Join(Names(), ", "))
}

// Names lists the adapters, sorted.
func Names() []string {
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Resolve checks a manifest's runtime against its adapter and returns both.
// Relative path parameters resolve against the manifest's directory.
func Resolve(m *manifest.Manifest) (Adapter, Config, error) {
	a, err := Get(m.Runtime.Adapter)
	if err != nil {
		return nil, Config{}, err
	}
	values := map[string][]string{}
	for k, v := range m.Runtime.Params {
		values[k] = v
	}
	c, err := Check(a, values, m.Dir)
	if err != nil {
		return nil, Config{}, err
	}
	c.Env = m.Runtime.Env.Set
	return a, c, nil
}

// Check validates values against a's parameters: no unknown names, required
// ones present, one value for single-valued ones. Defaults are filled in and
// relative path values made absolute against base ("" leaves them).
func Check(a Adapter, values map[string][]string, base string) (Config, error) {
	known := map[string]Param{}
	for _, p := range a.Params() {
		known[p.Name] = p
	}
	out := map[string][]string{}
	for k, v := range values {
		p, ok := known[k]
		if !ok {
			return Config{}, fmt.Errorf("adapter %s has no parameter %q (it has: %s)", a.Name(), k, paramNames(a))
		}
		if !p.List && !p.Rest && len(v) > 1 {
			return Config{}, fmt.Errorf("adapter %s: %s takes one value, got %q", a.Name(), k, v)
		}
		if p.Path && base != "" {
			v = append([]string(nil), v...)
			for i, s := range v {
				if s != "" && !filepath.IsAbs(s) {
					v[i] = filepath.Join(base, s)
				}
			}
		}
		if len(v) > 0 {
			out[k] = v
		}
	}
	for _, p := range a.Params() {
		if _, ok := out[p.Name]; ok {
			continue
		}
		if p.Default != "" {
			out[p.Name] = []string{p.Default}
		} else if p.Required {
			return Config{}, fmt.Errorf("adapter %s needs %s", a.Name(), usageOf(p))
		}
	}
	return Config{Values: out}, nil
}

func paramNames(a Adapter) string {
	var names []string
	for _, p := range a.Params() {
		names = append(names, p.Name)
	}
	return strings.Join(names, ", ")
}

func usageOf(p Param) string {
	switch {
	case p.Rest:
		return "a " + p.Name + " after --"
	case p.Positional:
		return "<" + p.Name + ">"
	}
	return "--" + p.Name
}

// Describe renders a runtime the way `polybridge add` takes it, for messages
// and `polybridge list`: "docker ghcr.io/me/hello:1.0 --mount ./d:/d".
func Describe(r manifest.Runtime) string {
	a, err := Get(r.Adapter)
	if err != nil {
		return r.Adapter
	}
	parts := []string{a.Name()}
	var rest []string
	for _, p := range a.Params() {
		v := r.Params[p.Name]
		if len(v) == 0 || (len(v) == 1 && v[0] == p.Default) {
			continue
		}
		switch {
		case p.Rest:
			rest = v
		case p.Positional:
			parts = append(parts, quoteAll(v)...)
		default:
			for _, s := range v {
				parts = append(parts, "--"+p.Name, quote(s))
			}
		}
	}
	if len(rest) > 0 {
		parts = append(append(parts, "--"), quoteAll(rest)...)
	}
	return strings.Join(parts, " ")
}

func quoteAll(v []string) []string {
	out := make([]string, len(v))
	for i, s := range v {
		out[i] = quote(s)
	}
	return out
}

func quote(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\"'$\\") {
		return fmt.Sprintf("%q", s)
	}
	return s
}
