# PolyBridge: Design

Status: draft for review · 2026-11-15
Read with: [requirements.md](requirements.md) (IDs referenced as FR-/NFR-) and [alternatives.md](alternatives.md).

---

## 1. Architecture overview

```
┌────────────────────┐  tfplugin6 gRPC   ┌───────────────────────────────┐  PBP: JSON-RPC 2.0   ┌──────────────────────────┐
│ Terraform/OpenTofu │◀─────────────────▶│ PolyBridge shim (Go)          │◀────────────────────▶│ Child process            │
│ core               │  (go-plugin,      │ terraform-provider-<name>     │  NDJSON over stdio   │ `uv run provider.py`     │
└────────────────────┘   mTLS, handshake)│                               │                      │ `npx tsx src/index.ts`   │
                                         │ ┌──────────┐ ┌──────────────┐ │                      │ `docker run -i img`      │
                                         │ │ manifest │ │ schema cache │ │   stderr ──▶ tflog   │ `./my-rust-provider`     │
                                         │ └──────────┘ └──────────────┘ │                      │                          │
                                         │ framework provider built at   │                      │  PolyBridge SDK          │
                                         │ runtime from child's schema   │                      │  (python / ts / ...)     │
                                         └───────────────────────────────┘                      └──────────────────────────┘
```

Three deliverables:
1. **Shim**: a single Go codebase that compiles to one generic binary. `polybridge release` copies it as
   `terraform-provider-<name>` and attaches a manifest.
2. **PBP (PolyBridge Protocol)**: a versioned JSON-RPC 2.0 contract, specified in OpenRPC + JSON Schema under
   `protocol/`. This is the product's real API and is what SDKs target.
3. **SDKs + CLI**: `polybridge` for Python and `@polybridge/sdk` for TS, plus the `polybridge` CLI (Go,
   which shares code with the shim).

### Key design decisions
| # | Decision | Why | Alternatives rejected |
|---|---|---|---|
| D1 | The shim uses **terraform-plugin-framework** with schemas **built at runtime** from the child's `getSchema`. Data goes through `Raw tftypes.Value`, never reflected Go structs | Framework gives correct plan semantics (unknown computed values, replacement, write-only, ephemeral, functions, actions) for free. Runtime-built `schema.Schema` values are supported; only *reflected structs* are fragile (see forum thread in alternatives) | Raw `terraform-plugin-go` (tfprotov6): full control but we'd re-implement the planner. **Kept as fallback** if a spike hits a framework wall |
| D2 | **Typed per-resource schemas** declared by the child | The main gap versus DenoBridge and universe | A single dynamic `props` attribute |
| D3 | Transport = **JSON-RPC 2.0, NDJSON over the child's stdin/stdout** | Works in every language with no deps, and works through `docker run -i` and `uv run`. Proven by DenoBridge | gRPC (heavy for scripting languages), Unix socket (awkward through Docker/Windows), Content-Length framing (LSP-style, more parsing for no gain) |
| D4 | **One long-lived child per shim process**, started lazily | Amortises interpreter start-up over all RPCs in that process | Fork per operation (universe), which is too slow for 100+ resources |
| D5 | The manifest is **embedded in the release binary** (appended trailer), with a sidecar file or env override in dev | Survives Terraform's plugin cache copy, is tamper-evident, and means a single file | Provider config block, which can't work because the schema is needed before configure |
| D6 | **The shim owns the default planning logic.** The child's `plan` hook is optional | Most authors never think about unknowns. Correct by default (FR-RES-3) | Make every SDK re-implement planning |
| D7 | LSP-style lifecycle (`initialize` / `shutdown` / `exit`, `$/cancel`, `$/log`) | Familiar, battle-tested pattern for "editor ↔ language server in any language" | Ad-hoc `health` only |

---

## 2. Provider identity, packaging and discovery

Terraform finds providers by `source` address → `terraform-provider-<type>_v<version>` in the plugin dir/cache/mirror.
Terraform unpacks the **whole release zip**, so we can ship code alongside the binary.

### 2.1 Manifest: `polybridge.yaml`
> As built (2026-12-19): `runtime.preset`/`command` became `runtime.adapter` + `runtime.params`, with
> `exec`, `uv` and `docker` adapters compiled in. See `adapters.md`.

```yaml
apiVersion: polybridge.dev/v1alpha1
provider:
  name: mycorp                 # type prefix → mycorp_team
  version: 0.3.0
  source: registry.terraform.io/mycorp/mycorp   # informational, used by `release`/docs
protocol: "0.1"                # PBP version the child speaks
runtime:
  preset: uv                   # uv | node | npx | tsx | deno | bun | docker | exec
  command: ["uv", "run", "--frozen", "provider.py"]   # optional override; preset fills defaults
  cwd: "."                     # relative to the manifest/binary dir
  env:
    passthrough: ["MYCORP_*", "HTTPS_PROXY", "NO_PROXY"]
    set: { PYTHONUNBUFFERED: "1" }
  startTimeout: 30s
  requestTimeout: 20m          # default per-RPC, overridable per resource op
schema:
  cache: true                  # FR-SCH-8
  hashInputs: ["provider.py", "src/**", "uv.lock"]   # cache key inputs (plus manifest)
```

### 2.2 How the shim finds its manifest (first match wins)
1. `POLYBRIDGE_MANIFEST=/path/to/polybridge.yaml` (env, used by dev and tests)
2. Embedded trailer in its own executable. `release` appends `<yaml bytes><len:uint64><magic "PBMANIF1">`, and the
   shim reads `os.Executable()` from the end.
3. `polybridge.yaml` next to the executable (zip sidecar)
4. Otherwise it fails with a clear error (NFR-DX-2)

### 2.3 Release layout (`polybridge release`)
```
terraform-provider-mycorp_0.3.0_linux_amd64.zip
├── terraform-provider-mycorp_v0.3.0      # generic shim + embedded manifest
├── polybridge.yaml                        # copy, for humans
├── schema.json                            # pre-computed schema → zero child start for schema-only calls
└── app/                                   # provider source: provider.py, pyproject.toml, uv.lock (or dist/ for TS)
terraform-provider-mycorp_0.3.0_SHA256SUMS(.sig)
terraform-provider-mycorp_0.3.0_manifest.json   # terraform-registry-manifest: protocol_versions ["6.0"]
```
For Docker runtime `app/` is omitted. The manifest pins the image by digest.

### 2.4 Dev loop (`polybridge dev`)
- Builds or locates the shim, symlinks it as `~/.polybridge/dev/terraform-provider-mycorp`, and sets
  `POLYBRIDGE_MANIFEST`.
- Writes or merges `~/.terraformrc` / `TF_CLI_CONFIG_FILE` with
  `dev_overrides { "mycorp/mycorp" = "~/.polybridge/dev" }`.
- Disables the schema cache, so every Terraform invocation re-reads the code.

---

## 3. Process lifecycle

```
Terraform            Shim                                   Child
   │ exec shim          │                                      │
   │──────────────────▶│ read manifest, load schema cache     │
   │◀── handshake ──────│ (go-plugin, via framework)           │
   │ GetProviderSchema  │                                      │
   │──────────────────▶│ cache hit? ─yes─▶ respond (no child) │
   │                    │ miss ─▶ spawn ──────────────────────▶│ SDK boots, guards stdout
   │                    │──── initialize ─────────────────────▶│
   │                    │◀─── {protocolVersion, capabilities} ─│
   │                    │──── getSchema ──────────────────────▶│
   │◀── schema ─────────│◀─── schema doc ──────────────────────│  (write cache)
   │ ConfigureProvider  │──── provider.configure ─────────────▶│
   │ Plan/Apply/Read…   │──── resource.* (concurrent ids) ────▶│
   │ StopProvider       │──── $/cancel (all in-flight) ───────▶│
   │ (process exit)     │──── shutdown → exit ────────────────▶│ exits
   │                    │  grace 5s → SIGTERM → 2s → SIGKILL   │
```

### 3.1 Spawning
- Use `exec.CommandContext` with **no shell**, with argv taken straight from the manifest (NFR-SEC-1).
- Put the child in its own process group, so we can kill the whole tree (`uv` → python, `npx` → node).
- Linux: set `SysProcAttr.Pdeathsig = SIGKILL`.
- All OSes: the SDK contract says that **EOF on stdin means exit immediately**. When the shim is SIGKILLed the pipe
  closes and the child exits. The SDK also polls `getppid()` every 2 s as a belt-and-braces check (lesson from the
  assessment repo).
- Docker preset: `docker run -i --rm --init --label polybridge.owner=<shim-pid> --name pb-<name>-<rand> <image>`.
  On shutdown the shim runs `docker rm -f`. On startup it sweeps containers whose owner pid is dead.

### 3.2 Stdout protection (FR-SDK-3)
Stray `print()` calls are the most common way script-based plugins break.
- **Python SDK:** at `serve()`, `fd = os.dup(1)`, then `os.dup2(2, 1)`. The protocol writes to the private fd, and
  `print`/C extensions go to stderr.
- **Node SDK:** capture the real `process.stdout.write`, then rebind `process.stdout.write` and `console.log` to
  stderr.
- **Shim:** any stdout line that isn't valid JSON-RPC is logged at WARN with a hint ("did your provider print to
  stdout?") and skipped. It doesn't crash.

### 3.3 Logging (FR-DIA-3)
- Each child stderr line goes to `tflog` at DEBUG, prefixed with the child's name.
- `$/log {level, message, fields}` notification from the child → `tflog` at that level. `TF_LOG_PROVIDER=debug`
  shows it.
- `POLYBRIDGE_TRACE=/tmp/pb.jsonl` writes the full PBP transcript with sensitive paths redacted (NFR-SEC-2).

### 3.4 Concurrency
- Terraform runs up to `-parallelism` (default 10) operations at once, and every gRPC handler blocks on a PBP
  request with a unique id.
- The child declares `capabilities.concurrency: N`. The shim uses a semaphore so at most N requests are in flight.
  Default: 1 for `exec`, 10 for SDKs (asyncio, or worker threads for sync handlers in Python).

### 3.5 Cancellation and timeouts
- If a gRPC context is cancelled or Terraform calls `StopProvider`, the shim sends `$/cancel {id}`. SDKs expose this
  as a cancellation token or `asyncio.CancelledError`.
- When the per-request timeout passes, the shim sends `$/cancel` and returns an error diagnostic. If the child stops
  responding to `ping`, the shim restarts it once.

---

## 4. PBP: PolyBridge Protocol v0.1

**Framing:** one compact JSON object per line (UTF-8, `\n`). **Envelope:** JSON-RPC 2.0, and both sides may send
requests and notifications.
**Errors:** domain errors are returned as `result.diagnostics`. A JSON-RPC `error` means a protocol or crash failure
(the SDK converts uncaught exceptions to `error` with `data.stack`).

### 4.1 Methods
| Method | Dir | Params → Result | Req'd |
|---|---|---|---|
| `initialize` | S→C | `{protocolVersion, shim:{version}, engine:{name?,version?}, features:[...]}` → `{protocolVersion, provider:{name,version}, capabilities}` | ✅ |
| `getSchema` | S→C | `{}` → Schema document (§5) | ✅ |
| `provider.validateConfig` | S→C | `{config, unknown}` → `{diagnostics}` | |
| `provider.configure` | S→C | `{config, unknown, engine}` → `{diagnostics}` | ✅ |
| `resource.validate` | S→C | `{type, config, unknown}` → `{diagnostics}` | |
| `resource.plan` | S→C | `{type, prior, proposed, config, unknown, private}` → `{planned, unknown, requiresReplace:[path], private, diagnostics}` | |
| `resource.create` | S→C | `{type, planned, config, unknown}` → `{state, private?, diagnostics}` | ✅ |
| `resource.read` | S→C | `{type, state, private}` → `{state \| null, private?, diagnostics}` (`null` = gone) | ✅ |
| `resource.update` | S→C | `{type, prior, planned, config, unknown, private}` → `{state, private?, diagnostics}` | ✅* |
| `resource.delete` | S→C | `{type, prior, private}` → `{diagnostics}` | ✅ |
| `resource.import` | S→C | `{type, id}` → `{resources:[{type, state, private?}], diagnostics}` | |
| `resource.upgradeState` | S→C | `{type, fromVersion, rawState}` → `{state, diagnostics}` | |
| `dataSource.read` | S→C | `{type, config, unknown}` → `{state, diagnostics}` | ✅** |
| `ephemeral.open` / `.renew` / `.close` | S→C | DenoBridge-style shapes + `renewAt` | |
| `function.call` | S→C | `{name, args:[...]}` → `{result, error?:{message, argIndex?}}` | |
| `action.invoke` | S→C | `{type, config}` → `{diagnostics}`, progress via `$/progress` | |
| `ping` | S→C | `{}` → `{}` | ✅ |
| `shutdown` / `exit` | S→C | request / notification | ✅ |
| `$/cancel` | S→C | notif `{id}` | |
| `$/log` | C→S | notif `{level, message, fields?}` | |
| `$/progress` | C→S | notif `{token, message}` | |

\* only if any attribute can change in place. \*\* only if the child declares data sources.
Capabilities (`planHook`, `import`, `upgradeState`, `ephemeral`, `functions`, `actions`, `concurrency`) decide which
optional methods the shim calls, and which Terraform features it advertises (`ServerCapabilities`).

### 4.2 Value encoding (the hard part, NFR-REL-2/3)
Terraform values (cty) have **unknown** and **null** values plus sets, which JSON can't express directly.
- **Null:** JSON `null`. Missing optional attributes are always sent as explicit `null`, so the full object shape is
  present.
- **Unknown:** values are sent as JSON with unknowns replaced by `null`, plus a side list
  `"unknown": [["tags","env"], ["id"]]` of attribute paths (string = attribute/map key, int = list index). This keeps
  the data clean for naive implementations and stays lossless. SDKs show these values as a `Unknown` sentinel.
- **Number:** a JSON number if it can be exactly represented as float64 or int53, otherwise a decimal **string**.
  The schema type tells the decoder which one it has. SDKs give `int`/`Decimal` (Python) and `number`/`bigint`
  (TS).
- **Set:** a JSON array. Order isn't significant, so the shim canonicalises before comparing.
- **Dynamic:** `{"type": <cty type JSON>, "value": ...}` (the same as Terraform's JSON plan output).
- **Sensitive** and **write-only** are schema-level flags, not value-level. Write-only attributes appear in
  `config`/`planned` for create and update, and the shim always nulls them before persisting state.

Path for diagnostics and requiresReplace: `["rules", 0, "port"]`.

### 4.3 Example
```json
→ {"jsonrpc":"2.0","id":7,"method":"resource.create","params":{"type":"team","planned":{"name":"platform","description":null,"id":null},"config":{"name":"platform","description":null,"id":null},"unknown":[["id"]]}}
← {"jsonrpc":"2.0","id":7,"result":{"state":{"name":"platform","description":null,"id":"t-123"},"diagnostics":[]}}
```
Resource `type` is the **unprefixed** name (`team`). The shim adds the `mycorp_` prefix.

### 4.4 Versioning (NFR-COMPAT-1)
- `protocolVersion` uses semver `MAJOR.MINOR`. A shim supports its own minor version and the one before it within a
  major.
- New optional methods and fields are gated by `capabilities`/`features`. They never become required within a major.

---

## 5. Schema document
JSON, close to `terraform providers schema -json`, so the mapping is mechanical and docs tooling can reuse it.
```json
{
  "provider": { "attributes": { "endpoint": {"type":"string","optional":true},
                                "token": {"type":"string","optional":true,"sensitive":true} } },
  "resources": {
    "team": {
      "version": 1,
      "description": "A team in MyCorp.",
      "attributes": {
        "id":          {"type":"string","computed":true,"plan":{"useStateForUnknown":true}},
        "name":        {"type":"string","required":true,"plan":{"requiresReplace":true},
                        "validators":[{"lengthBetween":[1,64]},{"regex":"^[a-z0-9-]+$"}]},
        "description": {"type":"string","optional":true},
        "members":     {"type":["set","string"],"optional":true,"computed":true,"default":[]},
        "settings":    {"nested":{"mode":"single","attributes":{
                          "visibility":{"type":"string","optional":true,"validators":[{"oneOf":["public","private"]}]}}},
                        "optional":true},
        "api_secret":  {"type":"string","optional":true,"writeOnly":true}
      },
      "blocks": {}
    }
  },
  "dataSources": { "team": { "attributes": { "name": {"type":"string","required":true}, "id": {"type":"string","computed":true} } } },
  "ephemeralResources": {},
  "functions": { "slugify": { "parameters":[{"name":"s","type":"string"}], "return":"string" } }
}
```
**Mapping in the shim** (`internal/schema`): `type` (cty type JSON) → framework attribute kind (`StringAttribute`,
`ListAttribute{ElementType}`, `ObjectAttribute`, `DynamicAttribute`). `nested` → `SingleNested`/`ListNested`/… Plan
hints become built-in plan modifiers (`stringplanmodifier.RequiresReplace()`, `UseStateForUnknown()`). Validators
become a fixed library of framework validators. Unknown validator keys produce a schema error at startup, never a
silent ignore.

**Default planner** (D6): the framework already marks computed attributes without config as unknown when anything
changes. Plan modifiers from hints run next. Then, if `capabilities.planHook`, the shim calls `resource.plan` with
the result, and the child may override `planned`/`unknown`/`requiresReplace`. The shim validates the response
against Terraform's rules: it may not change a configured non-computed value. Violations become provider errors that
point at the child, not "Provider produced inconsistent result" bugs that point at us.

---

## 6. SDK design (Python first)

```python
from polybridge import Provider, Resource, DataSource, attr, Unknown, Diagnostics
from pydantic import BaseModel

class Config(BaseModel):
    endpoint: str = "https://api.mycorp.dev"
    token: str | None = attr(sensitive=True, default=None)

app = Provider("mycorp", config=Config)

@app.configure
async def configure(cfg: Config, ctx):
    ctx.client = MyCorpClient(cfg.endpoint, cfg.token or os.environ["MYCORP_TOKEN"])

@app.resource("team", version=1)
class Team(Resource):
    id: str = attr(computed=True, use_state_for_unknown=True)
    name: str = attr(required=True, requires_replace=True, pattern=r"^[a-z0-9-]+$")
    description: str | None = None
    members: set[str] = attr(default=frozenset())

    async def create(self, plan: "Team", ctx) -> "Team": ...
    async def read(self, state: "Team", ctx) -> "Team | None": ...
    async def update(self, prior: "Team", plan: "Team", ctx) -> "Team": ...
    async def delete(self, state: "Team", ctx) -> None: ...
    async def import_(self, id: str, ctx) -> "Team": ...       # optional → capabilities.import

app.serve()   # guards stdout, runs the NDJSON loop on asyncio, handles $/cancel, stdin-EOF exit
```
- The schema comes from type hints, `attr()` metadata, docstrings (→ descriptions) and pydantic `Field`. Running
  `python provider.py --schema` prints it, which is how `polybridge schema` and the release-time `schema.json` work.
- Sync handlers run in a thread pool. Async handlers run on the loop.
- Typed models are built from `planned`/`state`, and `Unknown` values are kept for fields in `unknown`.
- Exceptions become a JSON-RPC error with the stack trace, which the shim shows as an error diagnostic.
  `ctx.diagnostics.warn(...)` and `.error(path=...)` are available for the structured kind.
- **TS SDK** is the same shape: `new Provider("mycorp")`, `provider.resource("team", { schema: z.object(...), create,
  read, update, delete })`. It runs on Node, Deno and Bun.

---

## 7. Repository layout
```
polybridge/
├── protocol/                     # SOURCE OF TRUTH
│   ├── pbp.openrpc.json
│   ├── schema/*.json             # JSON Schema for schema doc + every message
│   └── conformance/              # language-neutral test vectors (request → expected response class)
├── shim/                         # Go module: github.com/<org>/polybridge/shim
│   ├── main.go                   # terraform-provider-polybridge
│   └── internal/{manifest,runtime,pbp,schema,values,provider,cache,trace}
├── cli/                          # Go: `polybridge` (init, dev, schema, test, docs, release); imports shim/internal
├── sdk/python/                   # PyPI: polybridge
├── sdk/typescript/               # npm/JSR: @polybridge/sdk
├── templates/{python,typescript} # used by `polybridge init`
├── examples/{hello-python,hello-ts,docker-rust,github-teams}
├── tests/acceptance/             # real terraform + tofu matrix
└── .docs/
```
Types for Go, Python and TS are **generated** from `protocol/schema` so they can't drift.

---

## 8. Testing strategy
| Layer | What | How |
|---|---|---|
| Unit (Go) | `values` encode/decode round-trips (unknown, null, sets, big numbers, dynamic); schema mapping; manifest parsing | Table tests + fuzzing on `values` |
| Shim integration | Shim ↔ **fake child** (a Go test binary speaking PBP) driven through `tfprotov6` calls | `terraform-plugin-go` test server, no Terraform |
| SDK conformance | Every SDK runs `protocol/conformance` vectors | `polybridge test --conformance` |
| Acceptance | Example providers × {Terraform 1.5, latest, OpenTofu 1.6, latest} × {linux, darwin} | `terraform-plugin-testing` + a tofu run in CI |
| Chaos | SIGKILL the shim mid-apply and check for no orphans; child crashes; child prints garbage; slow child + timeout | NFR-REL-1 |
| Perf | 500 no-op resources plan/apply; measure overhead vs a native Go equivalent | NFR-PERF-1 |

---

## 9. Security model
- PolyBridge providers have the **same trust level as any provider binary**. Running the child is equivalent to
  running provider code.
- No shell: argv comes from the manifest, and user HCL values are never interpolated into argv.
- Env is allowlist-only (plus `TF_*`-free), so we don't leak cloud credentials to third-party providers by accident.
- The embedded manifest plus `SHA256SUMS` signing cover code integrity for `app/` (`release` records per-file hashes
  in the manifest, and the shim verifies them at start, P1).
- Secrets: values from sensitive or write-only attributes are redacted in traces and never written to logs by the
  shim.

---

## 10. Roadmap
| Milestone | Scope | Exit criteria |
|---|---|---|
| **M0: Spike** (1–2 wk) | Shim with runtime-built framework schema; `values` codec; Python "hello" child (hand-written, no SDK); `dev_overrides` | `terraform apply` creates a typed `hello_file` resource from Python; **D1 validated** (or switch to `terraform-plugin-go`) |
| **M1: MVP** | PBP v0.1 spec + codegen; Python SDK (CRUD, import, data sources, configure, diagnostics, stdout guard, concurrency); default planner + hints; `init`/`dev`/`schema`; orphan-safe lifecycle; acceptance on TF+tofu | P0 requirements green; quickstart < 10 min |
| **M2: v0.x public** | TS SDK; `plan` hook; validators; schema cache + lazy start; `release` + GoReleaser/GH Action; `docs`; Docker preset | First external provider published to the OpenTofu registry |
| **M3: v1.0** | Ephemeral resources, functions, upgradeState, write-only, timeouts, conformance suite, Windows | All P1 green; protocol frozen at 1.0 |
| **M4** | Actions, list resources/query, identity import, managed runtime download, more SDKs (Go/Rust/C#), Pulumi docs | — |

---

## 11. Risks and mitigations
| Risk | Impact | Mitigation |
|---|---|---|
| Framework assumes static schemas in a hidden way | Blocks D1 | M0 spike first. Fallback to `terraform-plugin-go` + our own planner, which is contained inside `internal/provider` |
| Cold start of interpreters × several Terraform processes per run | Slow plans | Schema cache + lazy start; `uv run --frozen`; docs on `--offline`; long-lived child per process |
| "Provider produced inconsistent result" errors caused by sloppy child output | Bad UX, blamed on us | The shim validates child responses against the plan rules and normalises sets and number formats before returning them to Terraform |
| PBP design mistakes ossify | Painful migrations | `0.x` until M3, capability gating, conformance vectors |
| Name collision / trademark ("Terra*", "polybridge" taken) | Rename cost | Check GitHub, PyPI, npm and the registries before M1 |
| HashiCorp licence / registry policy changes | Distribution | Support the OpenTofu registry and private mirrors from day one |

---

## 12. Open questions
1. Should the release zip bundle a Python/Node runtime (hermetic) by default, or rely on `uv`/`node` being present
   with optional managed download? (Product Q1)
2. Do we expose Terraform **private state** to SDK authors in v1, or keep it internal (used by the shim only for
   schema version)?
3. One child per shim process versus a **pool** for CPU-heavy Python providers (GIL)? Start with one, and measure.
4. Can we support multiple providers from one codebase (a monorepo emitting `mycorp` and `mycorp-internal`)? Likely
   yes through multiple manifests.
5. How should `engine.name` be detected (Terraform vs OpenTofu) for providers that need to branch? There may be no
   reliable signal, so it's optional.
