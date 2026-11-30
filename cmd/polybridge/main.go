// Command polybridge is both the CLI and the shim. Started under a plugin name
// (terraform-provider-<name>, as `polybridge add` installs it), it serves that
// provider to Terraform; otherwise it is the CLI.
package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/polybridge/polybridge/internal/cli"
	"github.com/polybridge/polybridge/internal/shim"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if strings.HasPrefix(filepath.Base(os.Args[0]), "terraform-provider-") {
		shim.Run(os.Args[0], version, os.Args[1:])
		return
	}
	os.Exit(cli.Main(version, os.Args[1:], os.Stdout, os.Stderr))
}
