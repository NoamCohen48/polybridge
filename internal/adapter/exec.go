package adapter

import "context"

// Exec runs any command: the escape hatch for runtimes without an adapter.
type Exec struct{}

func (Exec) Name() string        { return "exec" }
func (Exec) Description() string { return "Run any command, e.g. a compiled binary." }

func (Exec) Params() []Param {
	return []Param{{Name: "command", Rest: true, Required: true, Help: "the command and its arguments, after --"}}
}

func (Exec) Prepare(context.Context, Config) ([]byte, error) { return nil, nil }

func (Exec) Launch(_ context.Context, c Config, _ Endpoint) (Launch, error) {
	return Launch{Command: c.List("command")}, nil
}

func (Exec) Stop(context.Context, Instance) error            { return nil }
func (Exec) Sweep(context.Context, func(pid int) bool) error { return nil }
