// Command polybridge is both the CLI and the shim. `polybridge shim PLUGIN-PATH`
// (what the launcher `polybridge add` installs runs), or a copy started under a
// plugin name (terraform-provider-<name>), serves that provider to Terraform;
// otherwise it is the CLI.
package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/NoamCohen48/polybridge/internal/cli"
	"github.com/NoamCohen48/polybridge/internal/shim"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if strings.HasPrefix(filepath.Base(os.Args[0]), "terraform-provider-") {
		shim.Run(os.Args[0], version, os.Args[1:])
		return
	}
	if len(os.Args) >= 3 && os.Args[1] == "shim" {
		shim.Run(os.Args[2], version, os.Args[3:])
		return
	}
	os.Exit(cli.Main(version, os.Args[1:], os.Stdout, os.Stderr))
}
