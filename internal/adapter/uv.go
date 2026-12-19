package adapter

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
)

// UV runs a script of a Python project with uv.
type UV struct{}

func (UV) Name() string        { return "uv" }
func (UV) Description() string { return "Run a Python project's script with uv." }

func (UV) Params() []Param {
	return []Param{
		{Name: "project", Positional: true, Required: true, Path: true, Help: "the project directory (with pyproject.toml)"},
		{Name: "script", Required: true, Help: "the project script to run, or a .py file in the project"},
	}
}

// Prepare syncs the project's environment, so the first start doesn't install
// packages inside the start timeout.
func (UV) Prepare(ctx context.Context, c Config) ([]byte, error) {
	return exec.CommandContext(ctx, "uv", "sync", "--quiet", "--project", c.Get("project")).CombinedOutput()
}

func (UV) Launch(_ context.Context, c Config, _ Endpoint) (Launch, error) {
	project, script := c.Get("project"), c.Get("script")
	if strings.HasSuffix(script, ".py") && !filepath.IsAbs(script) {
		script = filepath.Join(project, script)
	}
	// --frozen: never re-resolve dependencies at start-up; Prepare synced them.
	return Launch{Command: []string{"uv", "run", "--frozen", "--quiet", "--project", project, script}}, nil
}

func (UV) Stop(context.Context, Instance) error            { return nil }
func (UV) Sweep(context.Context, func(pid int) bool) error { return nil }
