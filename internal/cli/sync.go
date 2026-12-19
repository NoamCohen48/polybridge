package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/NoamCohen48/polybridge/internal/manifest"
)

// projectFile is polybridge.providers.yaml: the providers a project uses,
// checked in so every machine and CI installs the same ones.
//
//	providers:
//	  hello:
//	    version: 0.1.0                       # optional when the provider reports it
//	    adapter: docker                      # how to run it: exec, uv, docker
//	    params: { image: ghcr.io/me/hello:0.1.0 }  # relative paths: relative to this file
//	    cwd: ./provider                      # relative to this file; default: Terraform's directory
//	    env: { LOG_LEVEL: debug }
//	  other:
//	    from: ../other/polybridge.yaml       # or take all of that from a manifest
type projectFile struct {
	Providers map[string]projectEntry `yaml:"providers"`
}

type projectEntry struct {
	Version      string                         `yaml:"version"`
	Adapter      string                         `yaml:"adapter"`
	Params       map[string]manifest.StringList `yaml:"params"`
	Cwd          string                         `yaml:"cwd"`
	Env          map[string]string              `yaml:"env"`
	StartTimeout string                         `yaml:"startTimeout"`
	From         string                         `yaml:"from"`
}

type syncOptions struct {
	loc     common
	file    string
	noCheck bool
	copyBin bool
}

func (o *syncOptions) register(fs *flag.FlagSet) {
	o.loc.register(fs)
	fs.StringVar(&o.file, "file", ProjectFile, "project file listing the providers")
	fs.BoolVar(&o.noCheck, "no-check", false, "don't start each provider to check it (every entry needs a version)")
	fs.BoolVar(&o.copyBin, "copy", runtime.GOOS == "windows", "copy the polybridge binary instead of installing a launcher script (default on Windows)")
}

func (c *cmd) sync(args []string) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	var options syncOptions
	options.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("sync takes no arguments, got %q", fs.Args())
	}
	return c.syncProviders(options)
}

func (c *cmd) syncProviders(options syncOptions) error {
	if err := options.loc.resolve(); err != nil {
		return err
	}
	specs, err := readProject(options.file)
	if err != nil {
		return err
	}
	for i, s := range specs {
		if i > 0 {
			fmt.Fprintln(c.out)
		}
		fmt.Fprintf(c.out, "== %s\n", s.name)
		if err := c.install(&options.loc, s, !options.noCheck, options.copyBin); err != nil {
			return fmt.Errorf("%s (in %s): %w", s.name, options.file, err)
		}
	}
	return nil
}

func readProject(path string) ([]spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no %s here; create one, or pass --file", path)
		}
		return nil, err
	}
	var pf projectFile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&pf); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if len(pf.Providers) == 0 {
		return nil, fmt.Errorf("%s lists no providers", path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	base := filepath.Dir(abs)
	rel := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(base, p)
	}

	names := make([]string, 0, len(pf.Providers))
	for n := range pf.Providers {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []spec
	for _, n := range names {
		e := pf.Providers[n]
		s := spec{name: n, version: e.Version, cwd: rel(e.Cwd), env: map[string]string{}, startTimeout: e.StartTimeout}
		for k, v := range e.Env {
			s.env[k] = v
		}
		switch {
		case e.From != "" && (e.Adapter != "" || len(e.Params) > 0):
			return nil, fmt.Errorf("%s: provider %q sets both from and adapter", path, n)
		case e.From != "":
			s.name = ""
			if err := s.fromManifest(rel(e.From)); err != nil {
				return nil, err
			}
			if s.name != n && s.name != "" {
				return nil, fmt.Errorf("%s: provider %q comes from %s, which is the %q provider", path, n, e.From, s.name)
			}
			s.name = n
		case e.Adapter == "":
			return nil, fmt.Errorf("%s: provider %q needs an adapter (or from)", path, n)
		default:
			s.adapter, s.base, s.params = e.Adapter, base, map[string][]string{}
			for k, v := range e.Params {
				s.params[k] = v
			}
		}
		out = append(out, s)
	}
	return out, nil
}
