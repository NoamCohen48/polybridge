---
title: Other languages
description: Write a provider in any language by implementing the PolyBridge gRPC protocol directly.
---

Only Python has an SDK so far, but any language with gRPC works. Generate server stubs from
[`protocol/polybridge/v1/provider.proto`](https://github.com/NoamCohen48/polybridge/blob/main/protocol/polybridge/v1/provider.proto) with your language's usual
`protoc` plugin or binding generator and implement `ProviderService`.

- [Tiny TypeScript provider](https://github.com/NoamCohen48/polybridge/blob/main/examples/hello-typescript/README.md) implements one read-only data source using
  generated TypeScript bindings and Node gRPC.
- [Raw Python provider](https://github.com/NoamCohen48/polybridge/blob/main/examples/hello-python/provider.py) implements managed resources and data sources
  using generated Python stubs.

## The contract

The shim starts your command with these environment variables, on top of Terraform's environment:

| Variable | Meaning |
|---|---|
| `POLYBRIDGE_ADDR` | Where to listen, e.g. `unix:///tmp/pb-1234-5678/s.sock`. Serve gRPC on this unix socket, without TLS |
| `POLYBRIDGE_PROTOCOL_VERSION` | The protocol version the shim speaks, e.g. `1.0` |
| `POLYBRIDGE_PARENT_PID` | The shim's process id. Exit if it goes away (the shim also kills your process group, and on Linux sets a parent-death signal) |

Your program must:

1. Listen on `POLYBRIDGE_ADDR` within the start timeout (30 s by default).
2. Answer `GetSchema`. The shim retries it until you're ready.
3. Keep serving until it's stopped. The shim sends SIGTERM to your process group when Terraform is done, then
   SIGKILL after 3 seconds.

Write logs to stdout or stderr. The shim forwards each line to Terraform's log (`TF_LOG=DEBUG`).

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
(primitive, list, set, map, object) or nested attributes, and the flags `required`, `optional`, `computed`,
`sensitive`, `requires_replace` and `use_state_for_unknown`. It can also have declarative validators and a
`default_value`. The shim builds the Terraform schema from this, and enforces the flags, validators and defaults
itself.

## Values

Resource values travel as **JSON bytes**: one object with every attribute of the type, `null` for unset ones. Extra
fields alongside them describe what JSON can't:

- **Unknown values** (computed values before apply, or values that depend on other resources) appear as `null` in
  the JSON plus an entry in a `repeated Path ..._unknown` field. A `Path` is a list of steps: attribute name, list
  index or map key.
- **Numbers** are JSON numbers, and the shim keeps them exact (no float rounding).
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
[Python SDK reference](../python-sdk/).
