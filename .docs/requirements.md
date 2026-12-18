# PolyBridge: Requirements

Priority: **P0** = MVP (M1), **P1** = v1.0, **P2** = later.
Terms: **shim** = the Go Terraform provider binary. **Child** = the user's provider process. **PBP** = the PolyBridge
Protocol (JSON-RPC between shim and child).

## 1. Functional requirements

### 1.1 Engine compatibility
| ID | Requirement | Pri |
|---|---|---|
| FR-ENG-1 | The shim serves Terraform Plugin Protocol **v6** and works with Terraform ≥ 1.5 and OpenTofu ≥ 1.6 | P0 |
| FR-ENG-2 | The provider's local name and type prefix come from the binary name (`terraform-provider-<name>`) or the embedded manifest, not from hard-coded Go | P0 |
| FR-ENG-3 | Works with `dev_overrides`, filesystem/network mirrors, and the public Terraform and OpenTofu registries | P1 |
| FR-ENG-4 | Plugin protocol v5 fallback for older Terraform | P2 |

### 1.2 Launching the child
| ID | Requirement | Pri |
|---|---|---|
| FR-RUN-1 | The launch command is configured in a manifest (`polybridge.yaml`): `command`, `args`, `cwd`, `env` | P0 |
| FR-RUN-2 | Built-in runtime presets for `uv` (Python), `node`/`npx`/`tsx`, `deno`, `bun`, `docker`/`podman`, and `exec` (any binary) | P0: uv, node, exec · P1: docker, deno, bun |
| FR-RUN-3 | The child starts **lazily**, only when an operation needs it. Schema requests can be served from cache | P1 |
| FR-RUN-4 | One long-lived child per shim process. Every RPC for that Terraform run goes through it | P0 |
| FR-RUN-5 | The child is always killed when the shim exits, including when the shim is SIGKILLed. Docker containers are removed | P0 |
| FR-RUN-6 | Environment passthrough is allowlist-based. The provider config block can supply extra env and secrets | P1 |
| FR-RUN-7 | Managed runtime: optionally download and cache `uv`/`node` when they aren't on PATH | P2 |

### 1.3 Schema
| ID | Requirement | Pri |
|---|---|---|
| FR-SCH-1 | The child declares the provider config schema, resources, and data sources through `getSchema` | P0 |
| FR-SCH-2 | Types: string, number, bool, list, set, map, object, dynamic, with arbitrary nesting | P0 |
| FR-SCH-3 | Attribute flags: required, optional, computed, sensitive, write-only, deprecated, description (plain and markdown) | P0 (write-only P1) |
| FR-SCH-4 | Nested attributes (single/list/set/map) and nested blocks | P1 |
| FR-SCH-5 | Declarative plan behaviour per attribute: `requiresReplace`, `useStateForUnknown`, `default`, sensitive inheritance | P0 |
| FR-SCH-6 | Declarative validators: enum, regex, min/max length, min/max value, conflictsWith, exactlyOneOf | P1 |
| FR-SCH-7 | Schema versioning with an `upgradeState` hook | P1 |
| FR-SCH-8 | The schema is cached on disk, keyed by manifest and source hash, and invalidated on change | P1 |

### 1.4 Resource lifecycle
| ID | Requirement | Pri |
|---|---|---|
| FR-RES-1 | `create`, `read`, `update`, `delete` | P0 |
| FR-RES-2 | `read` can report "gone" so Terraform removes the resource from state | P0 |
| FR-RES-3 | **Default planner in the shim:** computed attributes become unknown on create, `requiresReplace` triggers replacement, `useStateForUnknown` is honoured. A child with no plan hook still produces correct plans | P0 |
| FR-RES-4 | Optional `plan` hook: the child can modify planned values, set unknowns, or force replacement | P1 |
| FR-RES-5 | `import` by ID string. Identity-based import (Terraform 1.12+ resource identity) | P0 / P2 |
| FR-RES-6 | `validate` hook for cross-field validation, with diagnostics tied to attribute paths | P1 |
| FR-RES-7 | Timeouts per operation, configurable in the manifest and per resource | P1 |
| FR-RES-8 | Private state: an opaque blob the child can store per resource | P2 |
| FR-RES-9 | `move` hooks (`moved` blocks across resource types) | P2 |

### 1.5 Other provider features
| ID | Requirement | Pri |
|---|---|---|
| FR-OTH-1 | Provider configuration: `configure` RPC with the validated config, results usable as client context | P0 |
| FR-OTH-2 | Data sources (`read`) | P0 |
| FR-OTH-3 | Ephemeral resources (`open`/`renew`/`close`) | P1 |
| FR-OTH-4 | Provider-defined functions | P1 |
| FR-OTH-5 | Actions (`invoke` with progress) | P2 |
| FR-OTH-6 | List resources / query (Terraform 1.14 `terraform query`) | P2 |

### 1.6 Diagnostics and observability
| ID | Requirement | Pri |
|---|---|---|
| FR-DIA-1 | The child returns structured diagnostics (severity, summary, detail, attribute path), which become Terraform diagnostics | P0 |
| FR-DIA-2 | Uncaught exceptions in the child become an error diagnostic with the message and a trimmed stack trace | P0 |
| FR-DIA-3 | Child stderr and `log` notifications reach Terraform logging (`TF_LOG`, `TF_LOG_PROVIDER`) at the right level | P0 |
| FR-DIA-4 | A crash, early exit or unparseable output produces a clear error that names the command, exit code and last stderr lines | P0 |
| FR-DIA-5 | `POLYBRIDGE_TRACE=1` dumps every PBP message to a file | P1 |

### 1.7 SDKs
| ID | Requirement | Pri |
|---|---|---|
| FR-SDK-1 | Python SDK (3.10+): a decorator/class API, schema inferred from type hints, dataclasses or pydantic. Sync and async handlers | P0 |
| FR-SDK-2 | TypeScript SDK (Node 20+, Deno, Bun): a class API with the schema inferred from zod | P1 |
| FR-SDK-3 | SDKs protect the protocol channel: an accidental `print`/`console.log` must not corrupt it | P0 |
| FR-SDK-4 | Concurrent request handling (Terraform runs up to 10 operations in parallel by default) | P0 |
| FR-SDK-5 | The protocol is fully specified (OpenRPC + JSON Schema), so anyone can write an SDK without reading Go code | P0 |
| FR-SDK-6 | Community SDK guide; Go/Rust/C# SDKs later | P2 |

### 1.8 CLI and tooling (`polybridge`)
| ID | Requirement | Pri |
|---|---|---|
| FR-CLI-1 | `polybridge init <name> --lang python\|ts` scaffolds a project | P0 |
| FR-CLI-2 | `polybridge dev` builds or places the shim, writes `dev_overrides`, and restarts on change | P0 |
| FR-CLI-3 | `polybridge schema` prints the resolved schema (PBP JSON and Terraform's `providers schema -json` shape) | P0 |
| FR-CLI-4 | `polybridge test` runs the protocol conformance suite and user scenarios against the child **without Terraform** | P1 |
| FR-CLI-5 | `polybridge docs` generates registry-format docs from the schema and examples | P1 |
| ~~FR-CLI-6~~ | ~~`polybridge release` produces per-OS/arch zips, `SHA256SUMS`, GPG signature hooks and `terraform-registry-manifest.json`~~ Dropped: registry packages force a default runtime the user can't change (see report decision 12-18) | — |
| FR-CLI-7 | GitHub Actions template for releasing to the registries | P1 |

## 2. Non-functional requirements
| ID | Requirement | Target | Pri |
|---|---|---|---|
| NFR-PERF-1 | Shim overhead per RPC, excluding user code | < 5 ms p50, < 20 ms p99 | P0 |
| NFR-PERF-2 | Shim startup to handshake | < 50 ms | P0 |
| NFR-PERF-3 | `terraform plan` with no resources from this provider doesn't start the child (schema served from cache) | yes | P1 |
| NFR-PERF-4 | Payload size | Handles state objects ≥ 10 MB | P1 |
| NFR-REL-1 | No orphaned child processes or containers after any shim exit path | 0 in the CI kill test | P0 |
| NFR-REL-2 | Deterministic: the same inputs give the same plan; no spurious diffs from value normalisation (number precision, set ordering, null vs empty) | Conformance tests | P0 |
| NFR-REL-3 | Numbers round-trip without precision loss (big ints, decimals) | Encoded as strings when needed | P0 |
| NFR-PORT-1 | Shim binaries for linux/darwin/windows × amd64/arm64 | CI matrix | P0 linux+darwin, P1 windows |
| NFR-SEC-1 | The child runs with the user's permissions. Nothing is executed that isn't in the manifest, and no shell interpolation of user-provided values | | P0 |
| NFR-SEC-2 | Sensitive values are never logged by the shim, and are redacted in `POLYBRIDGE_TRACE` | | P0 |
| NFR-SEC-3 | Release artifacts are checksummed and signed. A manifest embedded in the binary prevents tampering | | P1 |
| NFR-COMPAT-1 | PBP is versioned (semver). The shim supports N and N-1 minor versions; additive changes are capability-gated | | P0 |
| NFR-DX-1 | Quickstart takes < 10 min from zero to `apply` | | P0 |
| NFR-DX-2 | Every user-facing error says what happened **and** what to do next | | P0 |
| NFR-TEST-1 | The shim has unit, integration (fake child) and acceptance tests (real Terraform + OpenTofu) | ≥ 80% shim coverage | P0 |

## 3. Constraints and assumptions
- Terraform calls `GetProviderSchema` **before** `ConfigureProvider`, and in every process it starts. **The schema
  must not depend on provider config values.** Any dynamic schema has to be derived from the manifest, code or
  environment.
- Terraform starts the provider binary several times per command (validate, plan and apply are separate processes).
  Child cold start is paid each time. This is why FR-RUN-3 and FR-SCH-8 exist.
- Terraform resolves providers by `source` address plus the binary name. Each PolyBridge provider is therefore its
  own binary or copy, which `polybridge release` produces automatically.
- HashiCorp doesn't officially support non-Go providers, but our shim **is** a Go provider built on official
  libraries, so this concern doesn't apply to us.

## 4. Out of scope (v1)
Native Pulumi/CDK adapters, a hosted registry, GUI tooling, Windows Docker runtime, and SDKs beyond Python and TS.
