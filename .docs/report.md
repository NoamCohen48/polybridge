# PolyBridge: Project Plan & Design Report

**Date:** 2026-11-20 · **Status:** design settled for M0, spike in progress
**Supersedes** the parts of `design.md` and `requirements.md` (2026-11-15) that assumed JSON-RPC over stdio. See
[§12 Doc status](#12-doc-status).

---

## 1. Summary

PolyBridge lets people write **Terraform / OpenTofu providers in any language**.

- A prebuilt, generic **Go shim** is a real Terraform provider. It speaks Terraform's plugin protocol (tfplugin6)
  through HashiCorp's own libraries.
- The shim starts the author's code as a **child process** (`uv run provider.py`, `node dist/index.js`, a Rust
  binary, a Docker image…) and talks to it over a **small gRPC protocol** defined in one file,
  `protocol/polybridge/v1/provider.proto`.
- The child declares **real, typed resources** (`mycorp_team`, not an untyped `props` blob) by answering
  `GetSchema`. The code is the single source of truth for the schema.
- **Any language with gRPC support** can implement a provider from the `protoc`-generated stubs. Optional
  per-language **SDKs** (Python first, then TypeScript) turn this into idiomatic APIs, with the schema inferred from
  types.

**The gap it fills:** existing bridges (DenoBridge, universe, `external`) have no typed schemas, and native
reimplementations (Pyvider and others) are single-language and must track an underspecified, fast-moving protocol.
Nothing combines HashiCorp's Go stack, any runtime, and typed schemas declared by the child. Full research is in
[alternatives.md](alternatives.md).

**Reach:** a PolyBridge provider is a standard Terraform provider, so it also works where Terraform providers
already work.

| Engine | How it consumes a PolyBridge provider |
|---|---|
| Terraform, OpenTofu | Natively |
| CDKTF, Terragrunt, Terramate | Through Terraform |
| Pulumi | "Any Terraform Provider" (`pulumi package add terraform-provider …`), to be verified in M1 |
| Crossplane | Through Terraform-based providers (provider-terraform / upjet), not a goal for v1 |

---

## 2. How the design evolved (decision log)

| Date | Question | Outcome |
|---|---|---|
| 11-15 | Prior art? | DenoBridge is closest (Go → JSON-RPC → Deno), but its resources are untyped. **Typed schemas declared by the child** are our main difference |
| 11-15 | Name | **PolyBridge**. Tagline: *Write infrastructure providers in any language. Bridge to any IaC engine.* |
| 11-15 | First design | JSON-RPC 2.0, newline-delimited, over stdin/stdout, with an OpenRPC spec |
| 11-16 | Use Pulumi's provider protocol for the child? | **No.** Terraform's protocol is the hub that most engines consume. Pulumi's data model doesn't fit Terraform's (no sets, different planning, different handling of unknowns and secrets). A Pulumi-provider *adapter* stays a possible M4 extra |
| 11-16 | When is the schema known? | At **runtime**. Terraform calls `GetProviderSchema` in every provider process, so a generic binary works. A release-time `schema.json` is only a cache |
| 11-16 | APIs without decorators (TS, C++) | Builders: TS uses a zod-style builder with inferred types, C++ uses struct registration with member pointers |
| 11-20 | Protocol format | **Switched to protobuf + gRPC.** A `.proto` file gives server stubs in every language from mature tools. PolyBridge maintains **no codegen** of its own. Bonus: stdout is free for logs, and concurrency, cancellation and deadlines are built in |
| 11-20 | Does the `.proto` depend on resource schemas? | **No, they're decoupled.** Resource values travel as JSON bytes, described by the runtime schema (the same pattern as Terraform's `DynamicValue`) |
| 11-20 | Hand-written `schema.yaml`? | **Dropped**, because it can drift from code. The code returns its schema through `GetSchema`. That is the single source of truth, in every language |
| 11-21 | Nested attributes before the SDK? | **Yes.** It changes the protocol's `Schema` message and is the same kind of risk M0 tested. Nested *attributes* only (single/list/set/map); nested *blocks* (legacy syntax) deferred |
| 11-21 | How to plan nested values | Plan hints become **framework plan modifiers on each attribute**, applied at every depth. The hand-written top-level `ModifyPlan` was removed |
| 11-21 | Compatibility | **None needed.** Not in production; break any API when it improves things (recorded in `CLAUDE.md`) |
| 11-21 | Python tooling | **uv + ruff** only, `uv_build` backend |
| 11-21 | Python SDK shape | Resources are `Model` subclasses whose **annotated fields are the schema**. Lifecycle methods run on the data itself: `self` is the plan in `create`, the state in `read`/`delete`. `T \| None` means optional, plain `T` required, `attr()` overrides. `read` signals gone with `raise NotFound()` (not `return None`, which is too easy to do by accident) |
| 11-24 | Validators: where do they run? | **Two layers.** Common checks (length, pattern, one_of, range, integer, size) and cross-attribute rules (conflicting, required_together, at_least_one_of, exactly_one_of) are **declared in the schema and enforced by the shim** at plan time, so every language gets them with no code and no RPC. Anything else goes to optional `Validate*Config` RPCs (capability `validate_config`) |
| 11-24 | Plan hook: how does provider code shape the plan? | **`PlanResource` RPC, opted into per resource type** (`ResourceSchema.custom_plan`) instead of a global capability, so types without a hook cost no RPC. It runs *after* the shim's defaults and plan-hint modifiers and returns the whole plan plus unknown paths and extra `requires_replace` paths. The shim checks that only computed attributes changed, naming the attribute, before Terraform's generic "inconsistent plan" error can fire. Not called on destroy |
| 11-24 | Defaults | **`default_value` (JSON) on the attribute.** Resources use framework defaults (optional+computed, shown in the plan, at any depth). Provider config has no framework defaults, so the shim fills top-level nulls before validate/configure. Data sources: rejected. In Python, `port: int = 80` *is* the Terraform default |
| 11-30 | How do users install a provider? | **The user decides how to run it; the author only publishes code.** `polybridge add hello -- uvx hello-provider==0.1.0` puts a launcher for the one `polybridge` binary into Terraform's implied local mirror dir (`~/.terraform.d/plugins/polybridge.local/polybridge/hello/0.1.0/<os>_<arch>/`) and the command into `~/.config/polybridge`; `terraform init` needs no CLI config. The launcher is identical everywhere, so lock-file hashes are too. Rejected: one shared `polybridge` provider for all (Terraform merges two local names with one source into one provider, so resource names get a shared prefix); a command in the `provider {}` block (the schema is needed before config arrives; parsing `.tf` files ourselves is fragile); a PolyBridge registry serving the shim under any name (hosting); runner presets like `runner = "uvx"` (puts each language's package tools in the shim). Version mismatches are caught by the child reporting its version, not by templating the command |
| 12-18 | Publish providers to the Terraform/OpenTofu registries? | **No.** A registry package has to ship a runnable binary, which means baking in a default runtime command the end user can't choose. That breaks the 11-30 rule that the user decides how a provider runs. Distribution stays: the author publishes an ordinary language package, and users register it with `polybridge add`/`init`. `polybridge release`, registry zips and the registry manifest are dropped |
| 11-20 | Typed access without SDKs | The SDKs derive schema and types from one declaration. The shim validates every child response against the schema at runtime. A schema→proto export for raw-stub languages is a possible later helper, not core |

---

## 3. Architecture

```
┌────────────────────┐ tfplugin6 gRPC  ┌──────────────────────────────┐  polybridge.v1 gRPC   ┌───────────────────────┐
│ Terraform/OpenTofu │◀───────────────▶│ PolyBridge shim (Go)         │──────────────────────▶│ Child process         │
│                    │ go-plugin, mTLS │ terraform-provider-<name>    │  unix socket          │ any language          │
└────────────────────┘                 │                              │  (POLYBRIDGE_ADDR)    │                       │
                                       │ • manifest (polybridge.yaml) │                       │ gRPC server from      │
                                       │ • runtime-built schema       │  stdout/stderr ──▶    │ protoc stubs          │
                                       │ • value codec (tftypes⇄JSON) │  TF_LOG               │ (+ optional SDK)      │
                                       │ • default planner            │                       │                       │
                                       │ • process supervisor         │                       │                       │
                                       └──────────────────────────────┘                       └───────────────────────┘
```

- **Terraform → shim:** HashiCorp's `terraform-plugin-framework` handles the handshake, mTLS and protocol.
- **Shim → child:** the shim is the gRPC **client** and the child is the **server**. The shim picks a
  unix-socket address, starts the child with `POLYBRIDGE_ADDR`, and waits until it answers.
- **Layers in the child:**

```
your code          @app.resource classes (Python) · builder (TS) · plain servicer (anything)
SDK (optional)     schema inference, typed models, unknowns, diagnostics
generated stubs    protoc output from polybridge/v1/provider.proto
transport          gRPC on the unix socket the shim gives you
```

---

## 4. Key decisions

| # | Decision | Why |
|---|---|---|
| D1 | The shim uses **terraform-plugin-framework**, with schemas **built at runtime** from `GetSchema`. Values go through raw `tftypes.Value`, never reflected Go structs | Correct plan semantics for free. **Biggest risk; M0 validates it.** Fallback: `terraform-plugin-go` plus our own planner |
| D2 | **Typed per-resource schemas** declared by the child | The core gap versus DenoBridge and universe |
| D3 | **gRPC + protobuf** between shim and child, over a unix socket | Stubs in every language for free; stdout stays free; concurrency, cancellation and deadlines built in. *Replaces JSON-RPC/stdio* |
| D4 | **One long-lived child per shim process**, started on first need | Interpreter start-up is paid once per Terraform process, not once per resource |
| D5 | **Manifest** (`polybridge.yaml`) next to the binary (written by `polybridge add`), or from `$POLYBRIDGE_MANIFEST`. An embedded trailer is for release builds, later | Needed before configure, because the schema comes before provider config |
| D6 | **The shim owns default planning**: computed values unknown, `requiresReplace`, `useStateForUnknown`. A child plan hook (`PlanResource`) is optional, per resource type | Authors don't need to learn Terraform's planning rules |
| D7 | **Schema from code only** (`GetSchema`). `schema.json` is a generated, hash-checked cache | One source of truth, no drift |
| D8 | **Resource values are JSON bytes plus a list of unknown paths**, not protobuf fields | Keeps `.proto` generic; exact numbers (no double rounding); null vs unknown stays lossless |
| D9 | **No codegen in PolyBridge.** Only `protoc` | The project stays a bridge; nothing to maintain per language |

---

## 5. Protocol: `polybridge.v1.Provider`

| RPC | Purpose | Required |
|---|---|---|
| `GetSchema` | Provider config schema, resources, data sources, capabilities, protocol version | ✅ |
| `ConfigureProvider` | Validated provider config (JSON) | ✅ |
| `CreateResource` / `ReadResource` / `UpdateResource` / `DeleteResource` | Lifecycle. `ReadResource` can return `not_found` | ✅ (Update only if something can change in place) |
| `ReadDataSource` | Data sources | If any are declared |
| `ImportResource` | Import by ID | Optional (capability) |
| `ValidateProviderConfig` / `ValidateResourceConfig` / `ValidateDataSourceConfig` | Custom config checks at validate/plan time, before configure; values may be unknown | Optional (capability `validate_config`; an unimplemented one is skipped) |
| `PlanResource` | Custom plan hook: fill computed values known before apply, mark values unknown, require replacement from the values. Runs after defaults and plan hints; not on destroy | Optional, per type (`ResourceSchema.custom_plan`) |

- **Value encoding (D8):**
  - Objects are UTF-8 JSON with every attribute present. `null` means null.
  - Unknown values are sent as `null`, plus `unknown: [Path]`.
  - Numbers are JSON numbers when exact, otherwise decimal strings.
  - Sets are JSON arrays.
  - Responses (state) must be fully known. The shim checks each response against the schema (types, unknown
    attribute names) and reports violations naming the resource and attribute.
- **Schema message:** each attribute is *either* a structured `Type` (primitive, list, set, map, object) *or*
  `nested` attributes (SINGLE, LIST, SET or MAP nesting, where every inner attribute has its own flags). Attributes
  carry the flags `required`, `optional`, `computed`, `sensitive` and `deprecated`, a description, and plan hints
  (`requires_replace`, `use_state_for_unknown`), at any depth.
- **Plan hint rules at depth:**
  - `requires_replace` inside a list or map element only fires when an *existing* element changes. Adding an
    element is an in-place update.
  - Hints inside set-nested attributes are rejected with a clear error, because set elements have no identity.
    Put the hint on the set itself.
- **Validators (declarative):** `Attribute.validators` (length, pattern in RE2 syntax, one_of, range as decimal
  strings, integer, size) and `Block.rules` (conflicting, required_together, at_least_one_of, exactly_one_of on
  top-level attributes). The shim compiles them into framework validators and rejects a kind that doesn't fit the
  type, bad bounds or a bad regex at start-up. Null and unknown values are skipped, and sensitive values are never
  echoed in messages. Only for configurable attributes. `Attribute.element_validators` runs the same string and
  number kinds on every element of a list, set or map of primitives, reporting at the element (`tags["env"]`,
  `ports[2]`; set elements as "element of acl").
- **Defaults:** `Attribute.default_value` holds JSON in the value encoding and must pass the attribute's validators.
  - Resources, at any depth: the attribute must be optional+computed, and the default becomes a framework default
    shown in the plan.
  - Provider config, top-level only: the attribute must be optional, and the shim fills nulls before
    `ValidateProviderConfig`/`ConfigureProvider`. Unknown values stay unknown.
  - Data sources: not allowed.
- **Plan hook:** `PlanResource` gets `prior` (JSON null on create), `proposed` and `config`, each with unknown
  paths. It returns `planned` (empty keeps `proposed`) with its own `unknown` paths (list and set elements by
  index in the JSON array), `requires_replace` paths and diagnostics. The shim decodes the plan strictly, rejects
  changes to non-computed attributes (descending into list, map and single nested attributes; sets are left to
  Terraform) and checks at apply that Create/Update kept every planned known value, as before.
- **Private state:** Read/Update/Delete/PlanResource requests carry the resource's stored `private` bytes;
  Create/Read/Update/Import responses may return `optional bytes private` (a JSON value). Unset keeps what is
  stored, empty removes it. The shim keeps it under one framework private-state key, so Terraform stores it in
  state but never shows it.
- **Timeouts:** `ResourceSchema.timeouts` gives default durations for create/read/update/delete. The shim adds a
  `timeouts { ... }` block for the declared operations (the name is then reserved), validates durations at plan
  time and calls the RPC with a gRPC deadline. The block never appears in values sent to the provider; the shim
  removes it and puts it back into returned state. Read takes its timeout from state, so a changed value applies
  after the next apply.
- **Errors:** domain problems come back as `diagnostics` (severity, summary, detail, attribute path). A gRPC error
  status means the child crashed or broke the protocol, and is shown as an error diagnostic.

---

## 6. Authoring

**Python SDK** (planned, M1):

```python
from polybridge import Provider, Resource, attr

app = Provider("mycorp")

@app.resource("team")
class Team(Resource):
    id: str = attr(computed=True, use_state_for_unknown=True)
    name: str = attr(required=True, requires_replace=True)
    description: str | None = None

    def create(self, plan, ctx): ...
    def read(self, state, ctx): ...      # None = gone
    def update(self, prior, plan, ctx): ...
    def delete(self, state, ctx): ...

app.serve()   # gRPC server on POLYBRIDGE_ADDR
```

**TypeScript SDK** (M2): a builder (`t.string().required().requiresReplace()`) that infers the static types of
`plan` and `state`.

**Any other language:** run `protoc` on `provider.proto`, implement the servicer, and build the `Schema` message in
`GetSchema` (in code, not a file). The M0 example (`examples/hello-python`) is written this way to prove the raw path.

---

## 7. Shim internals

| Package | Responsibility |
|---|---|
| `cmd/polybridge` | One binary: the CLI, or the shim when its name starts with `terraform-provider-` |
| `internal/cli` | `add / list / remove / sync`: installs into Terraform's local plugin directory |
| `internal/shim` | Shim entry point (`polybridge shim PLUGIN-PATH`). Finds the manifest for the plugin path (store keyed by the address in the path, or a file next to it), serves |
| `internal/manifest` | Finds and parses `polybridge.yaml`; the manifest store (`~/.config/polybridge/providers/...`) |
| `internal/child` | Starts and supervises the child: temp unix socket, process group, `Pdeathsig`, start timeout, stderr/stdout → `tflog`, shutdown |
| `internal/schema` | `polybridge.v1.Schema` → framework schemas (provider, resource, data source) |
| `internal/values` | `tftypes.Value` ⇄ JSON + unknown paths, with strict response validation |
| `internal/provider` | Framework provider, resources and data sources built at runtime; default planner; name/version check (`identity.go`) and `Probe` for the CLI |

**Lifecycle:** Terraform starts the shim → manifest → (first schema/config/CRUD call) start child → `GetSchema` →
serve → when Terraform shuts the plugin down, `Serve` returns → the shim stops the child (SIGTERM, wait, SIGKILL on
the process group). `Pdeathsig` covers SIGKILL of the shim on Linux.

---

## 8. Roadmap

| Milestone | Scope | Exit criteria |
|---|---|---|
| **M0: spike** (now) | `provider.proto`; shim with runtime-built schema, value codec and default planner; child supervisor; raw-stub Python example (`hello_file`); end-to-end with OpenTofu | `tofu apply` creates, updates, replaces, detects drift on and destroys a typed `hello_file` written in Python. D1 confirmed or rejected |
| **M1: MVP** | Python SDK (decorators, type-hint schema, unknown handling, diagnostics); import; nested attributes; validators ✅; `polybridge` CLI (`add`/`list`/`remove`/`sync` ✅; `init` ✅; `schema` later); acceptance tests on Terraform + OpenTofu; Pulumi "Any Terraform Provider" check | All P0 requirements met; quickstart under 10 minutes |
| **M2** | TS SDK; plan hook ✅; schema cache + lazy start; docs generation; Docker preset. No registry distribution (decision 12-18) | First external provider published as a language package and consumed with `polybridge init` |
| **M3: v1.0** | Ephemeral resources, functions, state upgrades ✅, write-only attributes, timeouts ✅, Windows, protocol frozen at v1 | All P1 requirements met |
| **M4** | Actions, list resources, identity import, more SDKs, optional Pulumi-provider adapter, optional schema→proto export | — |

---

## 9. Risks

| Risk | Mitigation |
|---|---|
| Framework assumes static schemas somewhere (D1) | M0 spike first; fallback to `terraform-plugin-go`, contained in `internal/provider` |
| Cold start (Python + gRPC import) × several Terraform processes per command | Schema cache, lazy start; measure in M0/M1 |
| "Provider produced inconsistent result" from bad child output | Shim validates and normalises responses before Terraform sees them |
| Unix sockets through Docker / on Windows | Mount the socket dir for Docker; localhost TCP fallback on Windows |
| Name or trademark collision | Check GitHub, PyPI, npm and both registries before M1 |

---

## 10. Open questions

1. Bundle a Python/Node runtime in releases, or require `uv`/`node` (with an optional managed download)?
2. Is "polybridge" available on GitHub, PyPI, npm and the registries?
3. Expose Terraform private state to SDK authors in v1?
4. One child per shim process versus a pool for CPU-heavy Python providers?
5. ~~Go module path and GitHub org.~~ Resolved: `github.com/NoamCohen48/polybridge`.

---

## 11. M0 status

See the bottom of this file. It is updated as the spike progresses.

---

## 12. Doc status

| File | Status |
|---|---|
| `product.md` | Current |
| `alternatives.md` | Current. Pulumi protocol discussion summarised in §2 above |
| `requirements.md` | Mostly current. **Superseded:** FR-SDK-3 (stdout guard) is no longer needed with gRPC; FR-SDK-5 is now satisfied by the `.proto`; FR-SCH-8 cache inputs come from code only |
| `design.md` | **§3 lifecycle, §4 PBP, §6 SDK internals are superseded** by this report (gRPC, unix socket, no stdout framing, no OpenRPC) |
| `report.md` | This file: the current source of truth |

---

## M0 progress log

### 2026-11-20: spike works end to end, D1 confirmed

**Result:** a typed `hello_file` resource and data source, written in plain Python against the raw `protoc` stubs,
runs through the generic Go shim on **OpenTofu 1.13.9** and **Terraform 1.17.2**. Building
`terraform-plugin-framework` schemas at runtime from `GetSchema` works with no framework workarounds, so **D1 holds
and no fallback is needed.**

**What `make e2e` checks (18 checks, both engines):**

| Scenario | Shows |
|---|---|
| Create, then data source reads it back | CRUD over gRPC, provider config (`root`), computed string and number |
| Plan right after apply is empty | No spurious diffs from the value codec (map, number, computed values) |
| Change `content` | In-place update; `id` kept by `use_state_for_unknown`; `sha256`/`size` re-planned as unknown |
| File edited or deleted outside Terraform | Drift detection through `ReadResource`; `not_found` → re-create |
| Change `path` | `requires_replace` → replacement, old file deleted |
| `state rm` + `import` | Import capability; converges to an empty plan |
| File already exists | Provider error diagnostic, tied to the attribute, shown to the user |
| Destroy | Clean up |
| After everything | No provider processes left |

Real plan output for a content change:

```
  ~ resource "hello_file" "greeting" {
      ~ content = <<-EOT
          - hello from python
          + new text
        EOT
        id      = ".../files/greeting.txt"
      ~ sha256  = "e757de90…" -> (known after apply)
      ~ size    = 18 -> (known after apply)
        tags    = { "env" = "dev", "owner" = "polybridge" }
    }
```

**Other results**
- **Orphans (`make chaos`):** SIGKILL of the shim mid-plan takes down `uv` and Python in under 0.5 s (process group
  + `Pdeathsig` on a locked OS thread + parent-PID watch). 4 of 4 runs passed across both engines. Socket directories
  left by a killed shim are swept on the next start.
- **Value codec:** unit tests cover round trips, unknown → null + paths, exact numbers (2^53+1 and 0.1 go as
  strings), and strict errors that name the path (`tags["env"]: expected a string`). A 30-second fuzz run (~390k
  inputs) found nothing.
- **Cold start:** the Python child (uv + grpc import) starts in **~0.1 s**. A no-change `tofu plan` takes
  **~0.39 s** in total, and Terraform starts the provider 3 times per plan.
  - **Bug found and fixed:** plans first took 3.1 s. The shim dialed before the socket existed, and gRPC's 1 s
    reconnect backoff was paid on every provider start. The shim now waits for the socket and uses a 20 ms backoff.
    This makes the schema cache (M2) less urgent than expected.

**Known limitations, carried into M1**
- ~~The default planner handles top-level attributes only. Nested attributes aren't in the schema yet.~~ Done
  2026-11-21 (see below). Nested *blocks* are still not supported.
- Unknown values inside sets are reported by index; Terraform addresses set elements by value.
- Environment is fully inherited. The allowlist (FR-RUN-6) is still to do.
- No schema cache, no embedded manifest, no `release`. ~~The shim is found through `dev_overrides` and
  `$POLYBRIDGE_MANIFEST`.~~ Since 2026-11-30, `polybridge add`/`sync` install it into the local plugin directory.
- Linux has been tested; the macOS build path exists (`proc_other.go`) but hasn't been run. Windows isn't
  supported.
- No unit tests yet for `schema`, `provider` or `child`; they're covered by e2e only.
- Go module path is a placeholder (`github.com/polybridge/polybridge`).

**Next (M1):** Python SDK (decorators, schema from type hints, typed models, unknown handling), nested attributes,
validators, `polybridge` CLI (`init`, `dev`, `schema`), a Pulumi "Any Terraform Provider" check, and unit tests for
the shim packages.


### 2026-11-21: nested attributes, plan hints at every depth

**Protocol:** `Attribute` now has `oneof kind { Type type; NestedAttributes nested; }`. `NestedAttributes` has a
nesting mode (SINGLE, LIST, SET, MAP) and its own attribute map. `buf breaking` flags the move of `type` into a
oneof. It is wire-compatible, and accepted because the protocol is a pre-1.0 draft.

**Shim:**
- `internal/schema` builds nested attributes recursively for resources, data sources and provider config.
- Each attribute gets framework plan modifiers from its hints, so the framework applies them at every depth. The
  top-level `ModifyPlan` is gone.
- Schema errors name the full path, e.g. `rules[*].port: required cannot be combined with optional or computed`.

**Bug found in terraform-plugin-framework, worked around:** the framework's `UseStateForUnknown` only skips when
the *whole resource* has no state. In a newly added list element it plans `null` for computed values such as `id`,
which the provider then can't fill in. Apply failed with `element 1 is null`. PolyBridge now uses its own modifier
(`useState`), which leaves the value unknown when the attribute has no prior value. There's a regression test for
it.

**e2e, now 29 checks on OpenTofu 1.13.9 and Terraform 1.17.2.** The example gained `metadata` (single, with a
computed `written_at`), `extra_files` (list, `name` requires_replace, `id` use_state_for_unknown) and `acl` (set).
New checks:

| Scenario | Shows |
|---|---|
| Computed values inside nested objects | `extra_files[0].id`, `metadata.written_at` filled by the provider |
| Change `extra_files[0].content` | In-place; nested `id` kept; nested `sha256` and `written_at` recomputed |
| Add a second list element | In-place, **not** a replacement, even though `name` has requires_replace |
| Rename `extra_files[0].name` | Replacement, with `# forces replacement` on the nested attribute |
| Change a set element | In-place update |
| Plan after nested updates | Empty (no spurious diffs from sets or nested values) |
| Companion file deleted outside Terraform | Drift detected inside a nested element |

**Unit tests:** nested schema shapes and types, framework `ValidateImplementation` on generated schemas, every
rejection rule with its path, `existsInState`, and the `useState` regression.


### 2026-11-21: Python SDK (`sdk/python`, package `polybridge`)

**API:**

```python
app = Provider("hello", config=Config)

@app.resource("file")
class File(Resource):
    path: str = attr(requires_replace=True)
    extra_files: list[ExtraFile] | None = None      # nested model -> nested attributes
    id: str = attr(computed=True, use_state_for_unknown=True)

    def create(self, ctx): ...       # self = plan; set computed fields
    def read(self, ctx): ...         # self = state; raise NotFound() if gone
    def update(self, prior, ctx): ...
    def delete(self, ctx): ...
    @classmethod
    def import_(cls, id, ctx): ...   # optional -> enables import
```

- **Types:** `str`, `bool`, `int`, `float` and `Decimal` map to Terraform types, and so do `list[T]`, `set[T]` and
  `dict[str, T]`. A `Model` field, or a `list`/`set`/`dict` of models, becomes single/list/set/map nested
  attributes. Unsupported annotations (unions, `Any`, bare `list`, `dict[int, …]`) fail at start-up with the field
  name.
- **Unknowns:** computed values arrive as the `Unknown` sentinel. A result that still contains one is an error that
  names the path (`extras[0].id: is still unknown; set it before returning`).
- **Numbers:** `int` rejects fractions, big ints travel as strings, `Decimal` stays exact.
- **Errors:**
  - `ProviderError(summary, detail, attribute=...)` becomes a diagnostic on that attribute.
  - `ctx.warn()` adds a warning.
  - Any other exception becomes an error diagnostic with the type, message and the end of the traceback.
  - A wrong return type names the attribute (`name: expected a str, got int`).
- **Context:** attributes set in `@app.configure` (`ctx.client = …`) are shared; diagnostics are per request.
- **Other:** `async def` handlers work, and `python provider.py --schema` prints the schema as JSON.

**Verification:**
- 36 pytest tests (schema inference, codec, servicer driven with protocol messages); ruff clean.
- `examples/hello-python-sdk` reimplements the hello provider with the SDK. It is 155 lines against 260 on raw
  stubs, and passes the **same 29-check e2e scenario on OpenTofu 1.13.9 and Terraform 1.17.2**, plus the orphan
  test.
- A no-change plan takes ~0.45 s against ~0.41 s for raw stubs; the SDK import costs ~40 ms over 3 provider starts.

**Not done yet:** validators, Terraform-side defaults, the `plan` hook, private state and timeouts (all done 11-24, below), ephemeral resources
and functions. There's no `polybridge` CLI (`init`, `dev`), and the SDK isn't published.

### 2026-11-24: validators

**Protocol:**
- `Attribute.validators`: length, pattern, one_of, range, integer and size.
- `Block.rules`: conflicting, required_together, at_least_one_of and exactly_one_of.
- Capability `validate_config`, with `ValidateProviderConfig`, `ValidateResourceConfig` and
  `ValidateDataSourceConfig`.

**Shim** (`internal/schema/validators.go`, `rules.go`, `internal/provider/validate.go`):
- Declarative checks become framework attribute and config validators, so Terraform reports them at plan time
  without calling the child.
- The schema is checked at start-up: kind against type, bounds, the regex, configurable attributes only, and rule
  names.
- Rules only fail on the known values: an unknown attribute could still turn out either way.
- Messages follow the framework's style (`Attribute mode must be an octal file mode such as "0644", got: "999"`).
  Paths are printed readably, and set elements are left out (`acl.access`) because the framework identifies them by
  their whole value. Sensitive values are never shown.
- An unimplemented `Validate*Config` RPC is skipped, so raw implementations can implement only the ones they need.

**Python SDK:**
- `attr(validate=v.between(1, 65535))`, using `from polybridge import validators as v`. Use the module alias:
  a field named `size` shadows a bare `size()` inside the class body (we hit this in the example).
- `int` fields get an `integer` check automatically, so `port = 1.5` fails at plan time, not in `create`.
- `__rules__ = (v.conflicting("mode", "executable"),)` on resource, data source and config classes.
- An optional `validate(self, ctx)` method, which may be async. `self` is the config, with `Unknown` where values
  aren't known yet.
- New `ctx.error(...)` reports several problems at once. A config the SDK can't decode (e.g. `1.5` for an `int`)
  skips `validate()`, because the shim's own checks already report it.
- Validator kinds that don't fit the field's type fail at definition time with the field name.

**Verification:**
- Go table tests for every validator and rule kind, covering unknown/null/sensitive handling and schema errors.
- 25 new pytest tests (61 in total).
- Both examples gained the same validators (`acl.access`, `metadata.owner`, `extra_files` size, `mode` pattern),
  the rule `conflicting(mode, executable)`, and a custom check for duplicate file names. The e2e scenario grew to
  **35 checks**, passing for both examples on OpenTofu 1.13.9 and Terraform 1.17.2. The orphan test passes.
- A no-change plan now takes ~0.47 s, up from ~0.45 s, because of the extra `ValidateResourceConfig` round trip.

**Limits:**
- ~~No per-element validators for primitive collections~~ (added 11-24, `element_validators`). Rules only cover top-level
  attributes. Use `validate()` for rules on nested values.
- Python `re` and Go RE2 differ; patterns are compiled by the shim, so RE2 rules.
- Terraform doesn't print the attribute path of a diagnostic as text; it uses it to highlight the source line.

### 2026-11-24: defaults

**Protocol:** `Attribute.default_value`, JSON in the value encoding; empty means no default. Rules by kind:
- Managed resources: optional+computed, at any depth.
- Provider config: optional, top-level only.
- Data sources: not allowed, because a data source returning a value the user didn't configure gets confusing.

**Shim** (`internal/schema/defaults.go`):
- The JSON is decoded with the strict value codec against the attribute's framework type and checked against the
  attribute's own validators. A bad default (wrong type, unknown field, null, failing `one_of`) is an error at
  start-up naming the attribute.
- Resource defaults become `stringdefault`/`numberdefault`/…/`objectdefault` static defaults, so the plan shows
  them. Big numbers keep their precision.
- Provider defaults are applied by `ProviderDefaults.Apply` in `Configure` and `ValidateConfig`.
- Config rules still see the config as written, so a defaulted attribute counts as "not set". This matches how
  the framework treats defaults.

**Python SDK:**
- The value assigned in the class body is the Terraform default: `port: int = 8080`, `tags: dict[str, str] =
  attr(default={...})`, or a nested model instance. `= None` still means no default.
- A default makes the field optional, and computed in resources. Each Python instance gets a deep copy.
- `block()` now knows its kind (resource / data_source / provider) and rejects defaults where Terraform can't
  honour them, with the field name.
- Callable defaults (`default=list`) were removed; Terraform defaults are static values.

**Examples / e2e (40 checks, both examples, OpenTofu and Terraform):**
- `hello_file.encoding` defaults to `"utf-8"` and is shown in state. Setting `utf-16` updates in place (38
  bytes); unsetting it plans `"utf-16" -> "utf-8"`.
- The data source gained an optional `encoding` without a default.
- Provider `mkdirs` defaults to `true`. The raw example reads `bool(cfg.get("mkdirs"))`, so creating a file in a
  new directory only works if the shim filled in the default. `mkdirs = false` is honoured.

**Limits:**
- No defaults that depend on other values; use `validate()` or compute the value in `create`.
- No provider defaults inside nested attributes.
- Plan modifiers run after defaults, so `requires_replace` on a defaulted attribute replaces the resource when
  the default changes between provider versions.

### 2026-11-24: plan hook

**Protocol:** `PlanResource` RPC and `ResourceSchema.custom_plan`. Request: `prior` (null on create), `proposed`
(after defaults and hints) and `config`, each with unknown paths. Response: `planned` (empty = unchanged),
`unknown`, `requires_replace`, `diagnostics`.

**Shim** (`internal/provider/plan.go`, `values.FromJSONWithUnknown`):
- `ModifyPlan` calls the hook for types that declared it, skipping destroys.
- The returned plan is decoded strictly. Unknown paths must exist, and the root can't be unknown.
- `checkFixed` rejects changes to non-computed attributes with the attribute path, descending into nested
  attributes that contain computed ones (single, list, map; not sets).
- The existing apply-time check (`checkPlanKept`) still guarantees Create/Update return what the plan promised.

**SDK:**
- Optional `plan(self, prior, ctx)` on a Resource. `self` is the proposed plan, `prior` the state or None, and
  `ctx.resource_config` the config as written.
- Set computed fields, set fields to `Unknown`, call `ctx.requires_replace(...)`.
- `codec.encode_plan` lets `Unknown` through and returns its paths. Inside sets, the paths follow their element
  after sorting.

**Examples (both):**
- `plan` computes `sha256`, `size` and `extra_files[*].sha256` from the planned content, so the plan shows them
  instead of "(known after apply)". e2e checks the exact new hash and `size 18 -> 20` in the plan, and that apply
  stores the same hash.
- Changing `metadata.owner` from one team to another forces replacement; setting it the first time doesn't. e2e
  checks "forces replacement".
- 42 checks on both engines for both examples; chaos OK.

**Limits:**
- Not called on destroy (no destroy-time warnings yet).
- `requires_replace` can't address set elements; put it on the set.
- The provider must be configured before planning, as for every other resource RPC. With an unknown provider
  config, the hook sees whatever `configure` made of it.

### 2026-11-24: element validators

- `Attribute.element_validators`: the string and number validator kinds, applied to each element of a list, set
  or map of strings or numbers. The shim compiles them into one collection check that reports every failing
  element at its own path. Nested attributes are rejected; their inner attributes have their own validators.
- SDK: `attr(validate_each=...)`. `list[int]`, `set[int]` and `dict[str, int]` get the whole-number check on
  each element automatically.
- Examples: tag values must not contain whitespace. e2e checks `Attribute tags["env"] must not contain
  whitespace, got: "has space"`. 43 checks on both engines for both examples.

### 2026-11-24: private state

- Protocol: `private` bytes on the Read/Update/Delete/Plan requests; `optional bytes private` on the
  Create/Read/Update/Import responses. Presence matters: unset keeps the stored data, empty removes it, and
  anything else must be JSON (the shim rejects other values and names the RPC).
- Shim (`internal/provider/private.go`): stored under the framework private-state key `polybridge`.
- SDK: `ctx.private`, a dict loaded per request. It is saved after create, read, update and import, and
  read-only in plan and delete. An empty dict clears it; a failed call leaves the stored data alone.
- Examples: each write stores `written_sha256`. Read warns "File changed outside Terraform" when the file no
  longer matches. The raw example's Read leaves `private` unset, which tests "unset keeps". e2e checks the warning
  on drift, that it stops after apply, and that the data is in the state file (base64, twice). 44 checks on both
  engines for both examples.
- Limit: PlanResource can read private state but not change it.

### 2026-11-24: timeouts

- Protocol: `ResourceSchema.timeouts` (`Timeouts{create, read, update, delete}`, Go duration strings). An empty
  operation has no deadline and can't be configured.
- Shim (`internal/schema/timeouts.go`, `internal/provider/timeouts.go`):
  - Adds a `timeouts` SingleNestedBlock with an optional, validated string per declared operation.
  - `resourceDef.typ` is now the provider's view (without the block) and `full` the framework's.
  - `strip` removes the block from every value sent; `attach` puts it back from the plan (create/update), prior
    state (read) or null (import).
  - `withTimeout` picks the configured value or the default and sets a context deadline, which gRPC passes to
    the child. A missed deadline reports `within 1s (timeouts.read)` and suggests a larger value.
- Found while testing: `tftypes.Value.As` hands out the value's own map. `strip`/`attach` copy it, and
  `ProviderDefaults.Apply` (from the defaults work) was fixed: it had been writing defaults into the framework's
  config value. Tests now check that the inputs are unchanged.
- SDK: `__timeouts__ = Timeouts(create="20m", delete=timedelta(minutes=5))`, a frozen dataclass (a dict would trip
  ruff's mutable-class-attribute rule in providers, and keyword arguments catch misspelled operations), checked
  when the schema is built.
  `ctx.time_remaining()` gives the seconds left (from the gRPC deadline) or None.
- Examples: all four operations declared. e2e rejects `read_timeout=soon`, stores `read = "1s"` with no diff,
  then uses the `HELLO_TEST_READ_DELAY=3` hook to show the plan cut off well under 3 s with an error naming
  `timeouts.read`, then returns to the default. 48 checks on both engines for both examples.
- Limits: data sources have no timeouts yet. PlanResource and ImportResource run without a deadline. The
  provider's handler keeps running after the deadline unless it checks `time_remaining()`; only the shim stops
  waiting.

### 2026-11-30: `polybridge` CLI: local installs, version check

- One binary, `cmd/polybridge`. Started as `terraform-provider-*` it is the shim (`internal/shim`), otherwise
  the CLI (`internal/cli`). `cmd/terraform-provider-polybridge` is gone.
- `polybridge add [NAME] [--version V] [--cwd D] [--env K=V] [--from polybridge.yaml] -- COMMAND...`
  - starts the provider once (`provider.Probe`: start, build the schema, check identity, stop; 5 min limit for a
    first `uvx` download), taking the name and version from it when not given. `--no-check` skips this and then
    needs both.
  - writes the launcher `terraform-provider-<name>_v<version>` into
    `<plugin-dir>/polybridge.local/polybridge/<name>/<version>/<os>_<arch>/` (`--copy` copies the binary instead;
    the default on Windows) and the manifest into the store (see "launcher + manifest store" below; the first
    version symlinked the binary and put the manifest next to it). It refuses to clear a directory holding anything
    else, or one it has no store manifest for.
  - plugin dir: `--plugin-dir`, `$POLYBRIDGE_PLUGIN_DIR`, else `~/.terraform.d/plugins`, the first implied local
    mirror directory of both Terraform and OpenTofu (confirmed on both). `--host`/`--namespace` change the address.
  - warns when the CLI config has its own `provider_installation` (which disables implied dirs) and prints the
    `filesystem_mirror` block to add.
- `list`, `remove NAME [--version V]` (prunes empty parents), and `sync`, which installs everything in a checked-in
  `polybridge.providers.yaml` (inline `command`/`cwd`/`env`, or `from:` an author's manifest; paths relative to the
  file).
- Symlinks: on Linux `os.Executable()` resolves them, so the shim finds its manifest next to the path it was
  started as (`argv[0]`), which Terraform sets to the link inside `.terraform/providers`.
- Identity: `GetSchemaResponse.provider_name` / `provider_version`. The shim fails when either differs from the
  manifest (only when both sides say). The Python SDK sends `Provider("hello", version=...)`, or, left out, the
  version of the installed distribution that holds the calling module (via `packages_distributions()`, so a
  `uvx hello-provider==0.3.0` reports 0.3.0). A plain script, or an editable install, reports none.
- Manifest: an empty `runtime.cwd` now means Terraform's working directory (was: the manifest's directory); the
  examples set `cwd: .`. New optional `provider.source`, used for `-debug` reattach.
- e2e: `HOME`, `XDG_*` and the CLI config are sandboxed in `.build/` (uv keeps its real cache), so the real
  `~/.terraform.d` is never touched. It runs `polybridge sync` and a real `terraform init` instead of
  `dev_overrides`, checks `list`, that `add --version 0.3.0` of 0.1.0 code is refused, that a plan of a `--no-check`
  0.2.0 install fails with the version mismatch, and `remove --version`. 54 checks on both engines for both
  examples; chaos passes.
- Not done (registry builds later dropped, see decision 12-18): release builds (embedded manifest, registry zips), `polybridge init`, a project-local plugin directory
  (`terraform.d/plugins` in the working directory). The lock file pins the shim and manifest, not the provider's
  code; pin the package version in the command.

### 2026-11-30 (later): launcher + manifest store, so lock files stay valid

Found while writing `docs/`: Terraform's lock file records a hash of the whole plugin directory, and the first
version of `add` put the symlinked binary *and* the manifest there.
- Re-adding with another command changed the hash, and `plan` failed with "does not match any of the checksums
  recorded in the dependency lock file". Even `init -upgrade` refuses (same version, different checksum looks like
  tampering), so the user had to delete the lock entry.
- `--cwd` and `from:` store absolute paths, so every machine got its own hash: a checked-in lock file could never
  match. Rebuilding or upgrading polybridge changed it too, and so did the platform (Linux vs macOS binaries).

Fix:
- The plugin directory holds only a launcher script, the same bytes for every install:
  `exec "${POLYBRIDGE_BIN:-polybridge}" shim "$0" "$@"`. One hash for every provider, version, command, machine,
  platform and polybridge release. `polybridge` must be on `PATH` (or `POLYBRIDGE_BIN` set); `add` warns when it
  isn't. Windows can't run `#!` scripts, so there `add` copies the binary (`--copy`).
- Manifests live in a store, `<config-dir>/providers/<host>/<namespace>/<name>/<version>.yaml` (config dir:
  `$POLYBRIDGE_CONFIG_DIR`, else `os.UserConfigDir()/polybridge`). The shim reads the address out of the plugin
  path Terraform starts it with (`.../<host>/<ns>/<name>/<version>/<os>_<arch>/terraform-provider-<name>_v<version>`).
  A `polybridge.yaml` next to the binary and `$POLYBRIDGE_MANIFEST` still work, for copies and development.
- The lock file therefore no longer pins the shim binary; the provider's code version is pinned by the version
  check, and the shim is treated like the Terraform binary itself.
- `add` no longer forwards the provider's log lines to the terminal (`child.Output`); errors still include the last
  lines.
- SDK: version detection falls back to the distribution named like the top-level module, so editable installs
  (`uv run` in the provider's own project) report their version too.
- e2e: checks the plugin dir holds only the launcher, that re-adding with another command and rebuilding polybridge
  both leave `plan` working without `init`. 56 checks on both engines for both examples; chaos passes.
- `Context()` now starts with `private = {}`, so unit tests can call resource methods on a bare context (found while documenting testing).

### 2026-12-18: Linux preview artifacts and project setup

- `polybridge init` takes the same install flags as `sync` and runs `terraform init` afterward.
  Choose OpenTofu with `--engine tofu`. Arguments after `--` go to the engine.
- `make preview` builds the CLI archive, the Python SDK wheel and source distribution, and the
  packaged example provider with a `hello-provider` command. The release artifacts support trying
  the preview without a PolyBridge checkout on the consumer machine.
- The repository and preview packages use Apache-2.0. Public distribution is deferred. State migrations
  and a supported version matrix are work for production use.

### 2026-12-18: TypeScript protocol example

`examples/hello-typescript` implements one read-only data source directly against the shared protobuf
service using generated TypeScript types and Node gRPC. The example exercises the same Unix socket,
dynamic schema, and JSON state encoding as the Python providers.

### 2026-12-18: resource state upgrades

Managed resources can advertise prior schema versions and implement `UpgradeResourceState`.
The shim sends the saved JSON to the provider before refresh, checks that the returned state
contains all attributes in the current schema, and carries forward supported operation timeouts.
The Python SDK exposes this as `@app.resource(..., schema_version=..., state_upgraders={...})`.
A migration can jump directly from any advertised version to the current one. Provider private
state stays with the engine.

### 2026-12-18: CI

`.github/workflows/ci.yml` splits verification into four jobs: Go shim (buf lint, vet, gofmt, unit
tests, a 30 s codec fuzz), Python SDK (ruff, pytest), and an end-to-end job per engine (Terraform
1.17.2, OpenTofu 1.13.9) that runs both Python lifecycles, the state upgrade, the TypeScript data
source and the SIGKILL orphan test. `make e2e` takes `ENGINES=` and `make chaos` takes
`CHAOS_ENGINE=` so each job tests exactly one engine. Tool versions are pinned to the ones verified
locally. The repo has no remote yet, so the workflow has only been exercised through the same make
targets on a local machine.

### 2026-12-18: public repo, releases, TypeScript resource

The repo is public at github.com/NoamCohen48/polybridge, and the Go module path now matches it, so
`go install github.com/NoamCohen48/polybridge/cmd/polybridge@latest` works. Pushing a `v*` tag runs
`.github/workflows/release.yml`: the full CI suite (reused through `workflow_call`), a check that the tag
matches both pyproject versions, then a GitHub Release with linux amd64/arm64 CLI archives, the SDK and
example distributions, and SHA256SUMS. `make preview` is split into `preview-cli` (cross-compiles with
GOARCH) and `preview-python`.

The TypeScript example gained a managed resource, `greeting_file`, on the same raw stubs. Its e2e covers
create, update, drift detection, recreation after an out-of-band delete, and destroy on both engines, so
the full resource lifecycle is now proven in a second language.

### 2026-12-18: docs site

User docs moved from `docs/` into an Astro + Starlight site under `site/`, deployed to GitHub Pages at
noamcohen48.github.io/polybridge by `.github/workflows/site.yml` (builds on every change to `site/`, deploys
from `main`). The landing page is a custom Astro page with two tracks, provider authors and end users; the
docs sidebar follows the same split. Design tokens (cool paper, ink, one cobalt accent; Bricolage Grotesque,
IBM Plex Sans and Mono) live in `site/src/styles/tokens.css` and are shared with the Starlight theme. One
source for the docs avoids drift: there is no `docs/` folder any more.

### 2026-12-19: landing page and docs restructure

The landing page was cut to a headline that cycles through languages, two buttons, and one code example; no
feature lists. The docs now separate the language-neutral author guide (`writing-providers`: protocol
contract, dev loop, e2e testing, publishing) from per-SDK pages under `sdks/<language>/` (Python: quickstart,
guide, reference), and troubleshooting has its own page. A review that ran the tutorial for real found that
`--cwd` in the dev-loop commands moved provider files into the checkout, so the docs now use
`uv run --project <checkout>` with no `--cwd`. Release steps moved to `CONTRIBUTING.md`.

### 2026-12-19: code review fixes

One review round over the Go shim and the Python SDK. Fixed: GetSchema is now one call under the start
timeout (the 500 ms per-attempt deadline failed providers with a slow schema); unknown set elements no longer
count as duplicates; `Stop` waits for the whole process group, not just the direct child, before SIGKILL;
stale socket dirs are named `polybridge-sock-*` and only removed when they hold nothing but the socket;
`add`/`remove` only delete a plugin file that is the launcher or a polybridge binary (checked by Go build
info); store manifests are `0600` since `env` may hold secrets; a cancelled first start is not cached. SDK: any
exception in a handler becomes a diagnostic, `NotFound` in `delete` counts as success, `ctx.private = {...}`
works, sets of collections and fields named like lifecycle methods are rejected at schema time, one explicit
`required`/`optional` infers the other, timedelta timeouts format exactly, SIGTERM exits within a second.
Release now checks only the SDK version; all actions are pinned to commit SHAs.

Follow-up: `toFrameworkPath` walks the schema type, so a diagnostic or `requires_replace` path into a set
element stops at the set (the framework addresses set elements by value, not index) instead of becoming a
bogus list index. The TypeScript example now rejects a shim with another protocol major version and exits
when the shim's pid is gone, like the Python examples. Left as is on purpose: `remove --plugin-dir X` deletes
the store manifest even when the same provider is installed in another plugin dir (rare; re-run `add`).

### 2026-12-19: runtime adapters, containers

Running a provider in a container didn't work: the shim's Unix socket lives in a host temp dir, the container
runs as root and makes a socket the shim can't open, a SIGKILLed shim leaves the container running (the
process-group kill reaches only the `docker` CLI), and so on. Instead of special-casing `docker run` in the
command runner, the shim now gets its command from a runtime adapter (`internal/adapter`): `exec` (any command,
the old behaviour), `uv` (a project script, `uv sync` at install time, `uv run --frozen` at run time) and
`docker` (mounts the socket dir at `/run/polybridge`, runs as the user's uid with rootful Docker, labels the
container with the shim's pid, `docker rm -f` on stop, sweeps containers of dead shims on the next start). The
shim keeps the process group, timeouts, logs and SIGTERM→SIGKILL; adapters only describe the launch, prepare at
install time and clean up. The manifest's `runtime.command` became `runtime.adapter` + `runtime.params`, and
`polybridge add NAME ADAPTER [args] [flags] [-- rest]` takes each adapter's params as flags. Problem, options
(stdio rejected) and the plan for user-written adapters (Yaegi) are in `adapters.md`.

`POLYBRIDGE_PARENT_PID` is gone. The shim holds the provider's stdin open and closes it on stop; a killed shim's
stdin is closed by the kernel, and `docker run -i` carries the EOF into the container, which a pid check
can't see. Providers exit on SIGTERM or stdin EOF; the SDK and both examples do. Docker Desktop and macOS are
refused for now (no socket sharing through the VM). A container start costs about 0.75 s, so a plan of the
example took 3.9 s in Docker against 0.6 s locally.

Found on the way: the SDK's SIGTERM handler called `Event.set()` while the main thread waited on the same
event, which can deadlock (the handler runs on the main thread, inside `wait()`). The PARENT_PID watcher's
`os._exit` had hidden it; with it gone, e2e left providers behind. The handler now only records the signal and
the main loop polls. `make e2e-docker chaos-docker` run the e2e scenario and the SIGKILL test with the SDK
example as a container, in CI too.
