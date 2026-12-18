package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
)

func (c *cmd) init(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	engine := fs.String("engine", "terraform", "engine to initialize: terraform or tofu")
	var options syncOptions
	options.register(fs)

	var initArgs []string
	if split := slices.Index(args, "--"); split >= 0 {
		args, initArgs = args[:split], args[split+1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("pass engine init arguments after --")
	}
	if *engine != "terraform" && *engine != "tofu" {
		return fmt.Errorf("unknown engine %q, choose terraform or tofu", *engine)
	}

	command := exec.Command(*engine, append([]string{"init"}, initArgs...)...)
	if command.Err != nil {
		return fmt.Errorf("locating %s: %w", *engine, command.Err)
	}
	if err := c.syncProviders(options); err != nil {
		return err
	}

	command.Stdin = os.Stdin
	command.Stdout = c.out
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s init: %w", *engine, err)
	}
	return nil
}
