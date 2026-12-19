# Runtime adapters and containers

**Date:** 2026-12-19 · **Status:** decided; built-in adapters `exec`, `uv` and `docker` are being built. User
adapters are planned, not built.

## Problem

Before adapters, the shim knew one way to run a provider: run the command it was given (`uv run …`, `npx …`). That
works for local processes but not for containers. `polybridge add hello -- docker run ghcr.io/me/hello` looks like it
should work, but it fails or misbehaves in six ways:

1. **The container can't reach the shim.** The shim makes a Unix socket in a host temp folder and passes the path in
   `POLYBRIDGE_ADDR`. `docker run` neither mounts that folder nor passes host environment variables in.
2. **Containers are left behind.** The shim kills the `docker` CLI process, but the container belongs to the Docker
   daemon and keeps running. After a SIGKILL of Terraform it runs forever.
3. **The parent-PID watch kills the provider.** Providers watched `POLYBRIDGE_PARENT_PID` to exit when the shim died.
   That PID doesn't exist in the container's PID namespace, so an SDK provider exited within a second.
4. **Socket permissions.** With rootful Docker the provider runs as root in the container and creates the socket as
   root; the shim, running as the user, can't connect to it.
5. **macOS (and Docker Desktop on Linux).** Containers run in a VM, and a Unix socket in a bind-mounted folder does
   not work across that boundary.
6. **First-run pulls.** Pulling the image can take longer than the start timeout.

## Options considered

### Switch the transport to stdin/stdout

This would fix 1, 4 and 5: `docker run -i` carries stdio for free. Rejected:

- **The provider is the gRPC server, and servers can't serve over a pipe.** gRPC over stdio is easy for the client
  (the Go shim can wrap any byte stream), but Python's `grpcio` and Node's `@grpc/grpc-js` servers only listen on a
  port or a socket. The usual workaround is a relay inside the provider from stdio to a local socket, which is the
  socket again plus code every provider in every language would need.
- **stdout would belong to the protocol.** One stray `print()` corrupts the HTTP/2 framing. That was a real problem
  in the first (JSON-RPC over stdio) design. Today stdout goes to Terraform's log and printing is harmless.
- **It doesn't fix 2 or 6.** Containers still need `--rm`, a name or label, cleanup, and pulls outside the timeout.

The contract stays: *listen where `POLYBRIDGE_ADDR` says*. Every gRPC server can listen on a Unix socket or
`host:port` already.

### Patch Docker into the generic command runner

Detect `docker run` in the command and inject flags. Rejected as fragile: it guesses at a command line the user
wrote, and every new runtime would add another special case.

### Runtime adapters (chosen)

Each way of running a provider is an **adapter** that implements one contract. Docker is one adapter among others,
not a special case in the shim.

## Design

### The contract

```go
type Adapter interface {
    Name() string
    Description() string
    Params() []Param // drives the CLI flags and validates the saved config
    // Prepare runs at `polybridge add`/`sync` time, outside the start timeout:
    // pull the image, sync dependencies.
    Prepare(ctx context.Context, c Config) error
    // Launch describes how to start the provider; it does not start it.
    Launch(ctx context.Context, c Config, ep Endpoint) (Launch, error)
    // Stop cleans up after the shim has signalled the process group
    // (e.g. docker rm -f). It may be a no-op.
    Stop(ctx context.Context, inst Instance) error
    // Sweep removes what shims that were SIGKILLed left behind.
    Sweep(ctx context.Context, alive func(pid int) bool) error
}
```

- **The adapter describes the launch, the shim runs it.** `Launch` returns the command, extra environment, working
  folder, and the socket folder *as the provider sees it*. The shim still owns process control: its own process
  group, `Pdeathsig`, log forwarding, the start timeout, SIGTERM then SIGKILL. A buggy adapter can't weaken those
  guarantees.
- **Each adapter chooses the address the provider gets.** `exec` and `uv`: the host socket path. `docker` on Linux: the
  same socket folder bind-mounted at `/run/polybridge`. `docker` on macOS (later): a TCP port published on
  `127.0.0.1`, which gRPC servers support natively. This is what stdio would have bought, without changing the
  contract.
- **`Prepare` runs at install time**, not on every start, so `terraform plan` stays fast and slow pulls/installs
  never hit the start timeout.

### Shim-gone signal: stdin closes

`POLYBRIDGE_PARENT_PID` is gone. The shim gives every provider a stdin pipe it never writes to, and the provider exits
when stdin reaches EOF. The kernel closes the pipe when the shim dies, even by SIGKILL, and `docker run -i` carries
the EOF into the container. It works on every OS and through any wrapper (`uv`, `npx`, `docker`, `ssh`). A provider
that ignores it is still covered by the process-group kill and, for Docker, `docker rm -f` plus the sweep.

### Saved config

```yaml
runtime:
  adapter: docker
  params:
    image: ghcr.io/me/hello:1.0
    mount: ["./data:/data"]
  env: { set: { TOKEN: "..." } }
  startTimeout: 60s
```

`adapter` is required: there is no default runtime, the person installing a provider always picks it.

### CLI

```sh
polybridge add hello exec -- ./target/release/hello
polybridge add hello uv ~/src/hello-provider --script hello-provider
polybridge add hello docker ghcr.io/me/hello:1.0 --mount ./data:/data --arg --network=host
```

The runtime is a word after the name, and each adapter's parameters become its flags.

### Built-in adapters (first round)

| Adapter | Params | Notes |
|---|---|---|
| `exec` | `command` (after `--`) | Escape hatch for anything else. |
| `uv` | `project` (path), `script` | `Prepare` runs `uv sync`; start is `uv run --frozen --quiet --project P SCRIPT`. |
| `docker` | `image`, `mount`, `arg` | `--rm -i --init`, unique `--name`, `polybridge.owner`/`polybridge.host` labels, socket folder mounted at `/run/polybridge`, `--user uid:gid` on rootful Docker, `-e` for every configured env var. `Stop` runs `docker rm -f`; `Sweep` removes labelled containers whose owner shim is dead. `Prepare` pulls the image. Linux with a native daemon only for now; Docker Desktop is detected and refused with a clear error. |

Next: `python`, `node`, `npm`, then Podman and macOS (TCP) for `docker`.

## Later: user adapters in Go

Users should be able to add adapters of their own. Plan: an adapter is a single `.go` file implementing the same
interface, run by the embedded Go interpreter [Yaegi](https://github.com/traefik/yaegi) (Traefik uses it for its
plugins).

- Lookup order: the project's `polybridge/adapters/`, then `~/.config/polybridge/adapters/`, then the built-ins. A
  user adapter can override a built-in.
- `polybridge add` copies the adapter file into the saved install, so an installed provider keeps working if the
  adapter changes or is deleted.
- The built-ins stay compiled into the binary, with their source embedded so `polybridge adapters show docker`
  prints a working example; a test runs them through the interpreter too.
- Costs: several MB of binary size (Yaegi's stdlib symbol tables), interpreter gaps around advanced generics and
  reflection (adapters are short and plain), and adapters run with the user's permissions, the same trust as the
  provider command.

Rejected for user adapters:

- **Go `plugin` (`.so`):** must match polybridge's exact Go and dependency versions, so every release breaks every
  plugin; no Windows.
- **Adapters as separate programs:** work in any language, but must be compiled and installed.
- **Declarative YAML templates:** cover simple runtimes, but can't hold real logic (picking a free port, checking the
  platform).
