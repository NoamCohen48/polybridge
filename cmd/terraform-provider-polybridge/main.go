// Command terraform-provider-polybridge is the generic PolyBridge shim. Copy or
// symlink it as terraform-provider-<name>; it reads polybridge.yaml, launches
// the provider implementation and serves it to Terraform/OpenTofu.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/polybridge/polybridge/internal/manifest"
	"github.com/polybridge/polybridge/internal/provider"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	debug := flag.Bool("debug", false, "run with support for debuggers (prints TF_REATTACH_PROVIDERS)")
	flag.Parse()

	exe, err := os.Executable()
	if err != nil {
		fail(err)
	}
	m, err := manifest.Load(exe)
	if err != nil {
		fail(err)
	}
	name := m.Provider.Name
	if name == "" {
		name = manifest.NameFromBinary(exe)
	}
	v := m.Provider.Version
	if v == "" {
		v = version
	}

	bridge := provider.NewBridge(m)
	defer bridge.Shutdown()

	err = providerserver.Serve(context.Background(), provider.New(name, v, bridge), providerserver.ServeOpts{
		Address: "registry.terraform.io/polybridge/" + name,
		Debug:   *debug,
	})
	if err != nil {
		bridge.Shutdown()
		fail(err)
	}
}

func fail(err error) {
	// stdout is reserved for the go-plugin handshake; errors go to stderr.
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
