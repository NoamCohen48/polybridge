// Package shim runs the PolyBridge shim: the Terraform plugin side that reads a
// manifest, starts the provider implementation and serves it to the engine.
package shim

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/NoamCohen48/polybridge/internal/manifest"
	"github.com/NoamCohen48/polybridge/internal/provider"
)

// Run serves the provider. argv0 is the path the engine started us with: for
// a symlinked plugin that is the link (next to its manifest), whereas
// os.Executable resolves to the link's target on Linux.
func Run(argv0, version string, args []string) {
	fs := flag.NewFlagSet(filepath.Base(argv0), flag.ExitOnError)
	debug := fs.Bool("debug", false, "run with support for debuggers (prints TF_REATTACH_PROVIDERS)")
	_ = fs.Parse(args)

	exe, err := PluginPath(argv0)
	if err != nil {
		fail(err)
	}
	m, err := manifest.Load(exe)
	if err != nil {
		fail(err)
	}
	if m.Provider.Name == "" {
		m.Provider.Name = manifest.NameFromBinary(exe)
	}
	name := m.Provider.Name
	v := m.Provider.Version
	if v == "" {
		v = version
	}
	source := m.Provider.Source
	if source == "" {
		source = "registry.terraform.io/polybridge/" + name
	}

	bridge := provider.NewBridge(m)
	defer bridge.Shutdown()

	err = providerserver.Serve(context.Background(), provider.New(name, v, bridge), providerserver.ServeOpts{
		Address: source,
		Debug:   *debug,
	})
	if err != nil {
		bridge.Shutdown()
		fail(err)
	}
}

// PluginPath is the absolute path of the plugin as started, without resolving
// symlinks. Falls back to os.Executable when argv0 is a bare name (PATH lookup).
func PluginPath(argv0 string) (string, error) {
	if filepath.Base(argv0) != argv0 {
		return filepath.Abs(argv0)
	}
	return os.Executable()
}

func fail(err error) {
	// stdout is reserved for the go-plugin handshake; errors go to stderr.
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
