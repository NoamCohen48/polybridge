---
title: Writing a provider
description: What every PolyBridge provider does, in any language, and how to develop, test and publish one.
---

A PolyBridge provider is an ordinary program that serves the PolyBridge gRPC protocol. `polybridge` starts it,
translates between Terraform and the protocol, and enforces Terraform's rules, so the program only has to
implement your resources.

There are two ways to write one:

- **With an SDK.** Python has one: start with the [Python quickstart](../sdks/python/quickstart/). The SDK
  implements everything on this page for you; read on only for the background.
- **On the protocol directly,** in any language with gRPC. Generate server stubs from
  [`provider.proto`](https://github.com/NoamCohen48/polybridge/blob/main/protocol/polybridge/v1/provider.proto)
  with your language's usual generator and implement `ProviderService`. Two examples do this:
  - [TypeScript](https://github.com/NoamCohen48/polybridge/blob/main/examples/hello-typescript/README.md): a data
    source and a managed resource with Node gRPC.
  - [Raw Python](https://github.com/NoamCohen48/polybridge/blob/main/examples/hello-python/provider.py): the same
    provider as the SDK example, on generated stubs.

## The contract

The shim starts your provider with these environment variables, on top of Terraform's environment:

| Variable | Meaning |
|---|---|
| `POLYBRIDGE_ADDR` | Where to listen, e.g. `unix:///tmp/pb-1234-5678/s.sock`. Serve gRPC on this unix socket, without TLS |
| `POLYBRIDGE_PROTOCOL_VERSION` | The protocol version the shim speaks, e.g. `1.0` |

Your program must:

1. Listen on `POLYBRIDGE_ADDR` within the start timeout (30 s by default).
2. Answer `GetSchema`. The shim retries it until you're ready.
3. Keep serving until it's stopped, then exit: on SIGTERM, and when **stdin reaches end of file**. The shim holds
   your stdin open and closes it when Terraform is done; if the shim is killed, the kernel closes it. Don't read
   stdin for anything else. After SIGTERM the shim waits 3 seconds, then sends SIGKILL to your process group.

The SDKs do all of this. Reading stdin until EOF is what lets a provider in a container notice the shim is gone:
`docker run -i` passes the end of file into the container, where a process-group kill can't reach.

Write logs to stdout or stderr. The shim forwards each line to Terraform's log (`TF_LOG=DEBUG`).

## The development loop

Install your working copy once, with a runtime that always runs your current code. Leave out `--cwd`, so the
provider runs in Terraform's working directory and relative paths in configurations mean what users expect:

```bash
polybridge add hello uv ~/src/hello-provider --script hello-provider   # Python
polybridge add greeting exec -- node ~/src/greeting/dist/provider.js   # Node
```

Every Terraform command starts the provider fresh, so after an edit just run `terraform plan` or `apply` again.
Two changes need more:

- **A new version.** The provider reports its version in `GetSchema`, and the shim refuses to run it if that
  differs from the installed one. Run the `add` line again, update `required_providers`, and run
  `terraform init -upgrade`.
- **A schema change.** Terraform picks it up on the next command, but existing state must still fit the new
  schema. See [State upgrades](#state-upgrades).

Anything the provider prints goes to Terraform's log: `TF_LOG=DEBUG terraform plan 2>&1 | grep polybridge`.

## RPCs

| RPC | When | Required |
|---|---|---|
| `GetSchema` | Once per Terraform run, first | yes |
| `ConfigureProvider` | Once, with the `provider {}` block | yes |
| `CreateResource`, `ReadResource`, `UpdateResource`, `DeleteResource` | The resource lifecycle | yes, for resources |
| `ReadDataSource` | Data sources | yes, for data sources |
| `UpgradeResourceState` | Before using state saved under an older schema | If the resource advertises the stored version |
| `ImportResource` | `terraform import` | if `capabilities.import_resource` |
| `ValidateProviderConfig`, `ValidateResourceConfig`, `ValidateDataSourceConfig` | Plan time, for custom checks | if `capabilities.validate_config` |
| `PlanResource` | Plan, for types with `custom_plan` | if a resource sets `custom_plan` |

### `GetSchema`

Return your schema, your name and version, and the capabilities you implement:

```
GetSchemaResponse {
  protocol_version: "1.0"
  provider_name:    "hello"           // the shim refuses to run if this or the version differs from the install
  provider_version: "0.1.0"
  schema: { provider: Block, resources: {"file": ResourceSchema}, data_sources: {...} }
  capabilities: { import_resource: true, validate_config: false }
}
```

Resource types are named without the provider prefix (`"file"`, not `"hello_file"`). Each `Attribute` has a type
(primitive, list, set, map, object) or nested attributes, and the flags `required`, `optional`, `computed`
and `sensitive`, and an optional `deprecation_message`. Plan behaviour goes in `plan` (`PlanHints`:
`requires_replace`, `use_state_for_unknown`). It can also have declarative `validators`, `element_validators`
and a `default_value`, and a `Block` can have `rules` across its attributes (`ConfigRule`). The shim builds the Terraform schema from this, and enforces the flags, validators and defaults
itself.

## Values

Resource values travel as **JSON bytes**: one object with every attribute of the type, `null` for unset ones. Extra
fields alongside them describe what JSON can't:

- **Unknown values** (computed values before apply, or values that depend on other resources) appear as `null` in
  the JSON plus an entry in the request's `repeated Path unknown` field. A `Path` is a list of steps: attribute name, list
  index or map key.
- **Numbers** are JSON numbers, or decimal strings when a JSON number can't hold them exactly. Accept both. The
  shim keeps them exact (no float rounding).
- **Sets** are JSON arrays.

Your responses are checked against the schema. A wrong type, a missing attribute or an unknown value left after
apply is reported to the user with the attribute's path, not as a crash.

## Errors

Every response has `repeated Diagnostic diagnostics`:

```
Diagnostic { severity: SEVERITY_ERROR, summary: "File already exists", detail: "...", attribute: Path }
```

Return diagnostics for errors users should see. A gRPC error status is reported as a provider failure.

`ReadResource` signals that the object is gone with `not_found: true`. Terraform drops it from state and plans to
create it again.

## State upgrades

Set the managed resource's `ResourceSchema.version` and advertise its supported prior versions in
`state_upgrade_versions`. For a saved version in that list, the shim sends `type`, `prior_version`, and
`prior_state` to `UpgradeResourceState`. The prior state is the engine's saved JSON object, so it can
contain renamed fields or old types. Legacy flatmap state is outside this protocol.

Return a complete JSON object matching the current schema, including explicit nulls. Every advertised
version upgrades directly to the current one. The shim validates the result before handing it back to
the engine and handles the `timeouts` block outside the provider. The request does not carry private state
or provider configuration, so the handler should be a repeatable transformation of the saved JSON.

## Optional features

| Feature | How |
|---|---|
| Private state | `private` bytes (JSON) in Create/Read/Update/Import responses; sent back in later requests. Unset keeps what's stored, empty removes it |
| Timeouts | `ResourceSchema.timeouts` (Go durations). The gRPC deadline of each call is the configured timeout |
| Plan hook | `ResourceSchema.custom_plan = true`, then answer `PlanResource` with the planned value, unknown paths and extra `requires_replace` paths |

The `.proto` file documents every field. For how each is used, see the matching section of the
[Python SDK reference](../sdks/python/reference/).

## Testing end to end

Run real Terraform against the provider with `HOME` pointed at a throwaway directory, so the test never touches
your own `~/.terraform.d` or `~/.config`:

```bash
#!/usr/bin/env bash
set -euo pipefail
WORK="$(mktemp -d)"
UV_CACHE_DIR="$(uv cache dir)" UV_PYTHON_INSTALL_DIR="$(uv python dir)"
export UV_CACHE_DIR UV_PYTHON_INSTALL_DIR          # Python providers: keep uv's real cache
export HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/home/.config" XDG_DATA_HOME="$WORK/home/.local/share"
export CHECKPOINT_DISABLE=1
unset TF_CLI_CONFIG_FILE

polybridge add hello uv "$PWD" --script hello-provider
cp tests/tf/main.tf "$WORK/" && cd "$WORK"
terraform init
terraform apply -auto-approve
terraform plan -detailed-exitcode      # 0: no changes after apply
terraform destroy -auto-approve
```

The PolyBridge repo's [`scripts/e2e.sh`](https://github.com/NoamCohen48/polybridge/blob/main/scripts/e2e.sh) does
this at length: updates, drift, replacement, import, validation and timeouts, on both Terraform and OpenTofu.

## Publishing

Publish the provider the way your language publishes anything: PyPI, npm, a container registry, a binary on a
release page. Nothing goes to the Terraform registry. Then tell users how to install it, for example in your
README:

````markdown
```bash
polybridge add hello exec -- uvx hello-provider==0.3.0
```

```hcl
terraform {
  required_providers {
    hello = { source = "polybridge.local/polybridge/hello", version = "0.3.0" }
  }
}
```
````

Users choose how to run it, so document the package and version, and treat the command as a suggestion.

**A container image** works with `polybridge add hello docker ghcr.io/me/hello:0.3.0`. Make the provider the
image's entrypoint. The container runs as the user's uid and gid (with rootful Docker), so don't depend on running as root
or on a writable home directory. The socket directory is mounted at `/run/polybridge`; the rest of the host is
hidden unless the user adds `--mount`. See
[`examples/hello-python-sdk/Dockerfile`](https://github.com/NoamCohen48/polybridge/blob/main/examples/hello-python-sdk/Dockerfile).

Before each release:

- Bump the version. It's the provider version users put in `required_providers`.
- Don't break existing state. Renaming or retyping an attribute breaks resources users already have. Add new
  attributes as optional or computed, or add a [state upgrade](#state-upgrades).
- Mention changes that force replacement (new `requires_replace` attributes) in your changelog.
