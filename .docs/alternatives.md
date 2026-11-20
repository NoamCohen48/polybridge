# Alternatives & inspiration

Research snapshot: 2026-11-15. The goal was to find everything that lets people write IaC providers outside Go, and
to note what each one does well (to borrow) and where it falls short (our gap).

## Summary matrix

| Project | Approach | Languages | Typed per-resource schemas | Full lifecycle (CRUD + plan + import) | Ephemeral / actions / functions | Maturity |
|---|---|---|---|---|---|---|
| **terraform-provider-denobridge** | Go framework provider → JSON-RPC 2.0 over stdio → Deno child | TypeScript (Deno only) | ❌ one generic resource, `props` is a `Dynamic` attribute | ✅ CRUD + `modifyPlan`, ❌ import | ✅ ephemeral + actions | Early (0★, published to TF/OpenTofu registries + JSR) |
| **Pyvider** (+ pyvider-rpcplugin) | Reimplements go-plugin handshake, mTLS, gRPC, tfplugin6 in pure Python | Python only | ✅ | ✅ | Partial | Alpha, active |
| **terraform-provider-universe / multiverse** | Go provider shells out to `executor script <event>`, JSON on stdin/stdout | Any | ❌ `config` is a JSON string | CRUD + exists, no plan control | ❌ | Small hobby project |
| **hashicorp/external** | Runs a program, JSON in and out | Any | ❌ | ❌ data source only | ❌ | Official, stable |
| **non-go-terraform-provider-assessment**, `tf` (Python), `tf-provider` (Rust), terraform-plugin-node-SDK | Native protocol reimplementations per language | One each | ✅ | ✅ (varies) | Varies | Mostly paused / experimental |
| **Pulumi provider protocol** | Language-agnostic gRPC (`provider.proto`), Go SDK is the "nice" layer | Any (gRPC) | ✅ (JSON schema) | ✅ (`Check`/`Diff`/CRUD) | n/a | Production |
| **Pulumi parameterized providers / "Any Terraform Provider"** | One provider binary that changes its schema at runtime from a parameter | n/a | ✅ | ✅ | n/a | Production |
| **Crossplane composition functions** | gRPC server in an OCI container, SDKs in Go/Python/TS | Any | n/a (different domain) | n/a | n/a | Production |

## Details and takeaways

### 1. terraform-provider-denobridge (closest architectural match)
- Repo: https://github.com/brad-jones/terraform-provider-denobridge
- **How it works:** a `terraform-plugin-framework` Go provider. For each resource it launches
  `deno run -q [--allow-*] script.ts` and talks NDJSON JSON-RPC 2.0 on stdin/stdout. The channel is bidirectional
  (built on `sourcegraph/jsonrpc2`), and it documents the protocol with an OpenRPC spec.
- **Methods:** `health`, `shutdown`; resource `create`/`read`/`update`/`delete`/`modifyPlan`; data source `read`;
  ephemeral `open`/`renew`/`close`; action `invoke` + `invokeProgress` notification.
- **Schema:** every resource is the same `denobridge_resource` type with `path`, `props`, `write_only_props`,
  `state` and `sensitive_state`, all of them `types.Dynamic`. Terraform knows nothing about the fields. There's no
  per-attribute validation, no `required`/`computed`, no per-attribute `sensitive`, no docs, and no editor
  completion.
- **Borrow:** NDJSON JSON-RPC over stdio, the OpenRPC spec as the source of truth, the `{exists:false}` read result,
  `writeOnlyProps`, the diagnostics shape with `propPath`, the `requiresReplacement` plan result, progress
  notifications for actions, and an auto-download/managed runtime (Deno download + cache).
- **Differ:** real typed schemas with `getSchema` at startup, any runtime instead of only Deno, import support, and
  one long-lived child per provider process instead of a script per resource.

### 2. Pyvider
- https://pypi.org/project/pyvider/ · docs https://pyvider-one.pages.dev/
- Implements the go-plugin handshake, mTLS and tfplugin6 gRPC directly in Python, with Python 3.11+.
- **Borrow:** the Python authoring ergonomics (decorators, typed attrs classes for schemas).
- **Differ:** we deliberately **don't** reimplement the Terraform protocol per language. The protocol is
  undocumented in places and changes often (now 6.10), and the handshake has sharp edges: mTLS, base64 padding,
  only one line read from stdout. We do that work once, in Go, using HashiCorp's own libraries.

### 3. terraform-provider-universe / multiverse
- https://github.com/operatorequals/terraform-provider-universe
- `executor` + `script` + `id_key`, events `create|read|update|delete|exists`, config as a JSON string, and an `@`
  key prefix to exclude fields from diffs.
- **Borrow:** **the provider name comes from the binary filename.** Copy or rename the shim to
  `terraform-provider-<name>` and you have a new provider. That validates our packaging approach.
- **Differ:** typed schemas, and a persistent process instead of a fork per event.

### 4. hashicorp/external
- Official and dependable, but data source only, by design. It shows demand for "just let me run my script".

### 5. Native non-Go reimplementations (assessment repo, `tf`, `tf-provider`, node SDK)
- https://github.com/smheidrich/non-go-terraform-provider-assessment
- **Lessons we inherit for free by staying in Go:** the handshake line format, required TLS, `PLUGIN_CLIENT_CERT`,
  the go-plugin base64 padding bug, `DynamicValue` msgpack/JSON encoding, and the gRPC health service.
- **Lessons we still must handle in the shim → child layer:**
  - **Orphaned children:** Terraform SIGKILLs the plugin, so the child must notice when its parent dies.
  - **Leftover processes** after crashes.
  - **Dependency strategy** for scripting-language providers. Pre-installing deps, bundling, or install on start
    all have tradeoffs. Our answer is to delegate to the runtime command (`uv run`, `npx`, `docker`), which already
    handles isolation and caching.
  - **Unwritten plan/apply rules** that need trial and error. We encode them once in the shim's default planner.

### 6. Pulumi provider architecture
- https://www.pulumi.com/docs/iac/guides/building-extending/providers/provider-architecture/
- Three layers: (1) a language-agnostic gRPC protocol, (2) generated bindings where you hand-write the JSON
  schema, and (3) a high-level SDK that infers the schema from code (Go only today).
- **Borrow:** the layering. PolyBridge's JSON-RPC protocol is layer 1 and our SDKs are layer 3: Python and TS
  infer schemas from dataclasses/pydantic and zod/TS types. We also borrow the `Check` → `Diff` → CRUD mental
  model, and the provider **schema as a JSON document** that drives docs and codegen.

### 7. Pulumi parameterized providers / "Any Terraform Provider"
- https://www.pulumi.com/docs/iac/concepts/providers/any-terraform-provider/
- One binary whose schema is decided at runtime. That is the same trick our shim plays with Terraform.
- **Bonus:** any provider we produce is a normal Terraform/OpenTofu provider, so Pulumi users can consume
  PolyBridge providers through `pulumi package add terraform-provider …` at **zero extra cost**. That makes a
  native Pulumi adapter a later nice-to-have, not a must.

### 8. Crossplane composition functions
- https://docs.crossplane.io/latest/guides/write-a-composition-function-in-python/
- An "any language" plugin model that works in production: a fixed protocol, an OCI container as the packaging
  unit, and official SDKs in Go/Python/TS with scaffolding CLIs (`up function generate --language=python`).
- **Borrow:** the SDK-per-language plus scaffolding CLI experience, and Docker as a first-class runtime.

## Our gap, in one sentence

Nothing combines **(a) HashiCorp's own Go protocol stack, (b) arbitrary launch commands for any runtime, and
(c) real typed schemas declared dynamically by the child** behind one reusable, documented protocol. PolyBridge
does.

## Sources
- [terraform-provider-denobridge](https://github.com/brad-jones/terraform-provider-denobridge) (source cloned and read: `internal/provider/resource.go`, `templates/guides/json-rpc-protocol.md`)
- [Pyvider on PyPI](https://pypi.org/project/pyvider/), [Pyvider docs](https://pyvider-one.pages.dev/), [pyvider-rpcplugin](https://provide-foundry.pages.dev/packages/pyvider-rpcplugin)
- [terraform-provider-universe](https://github.com/operatorequals/terraform-provider-universe), [terraform-provider-multiverse](https://pkg.go.dev/github.com/mobfox/terraform-provider-multiverse)
- [non-go-terraform-provider-assessment](https://github.com/smheidrich/non-go-terraform-provider-assessment)
- [HashiCorp Discuss: provider frameworks for non-Go](https://discuss.hashicorp.com/t/provider-frameworks-for-python-typescript-anything-non-go/76296)
- [HashiCorp Discuss: framework dynamic resource creation](https://discuss.hashicorp.com/t/terraform-plugin-framework-dynamic-resource-creation/50083)
- [Plugin Framework dynamic data](https://developer.hashicorp.com/terraform/plugin/framework/handling-data/dynamic-data)
- [Pulumi provider architecture](https://www.pulumi.com/docs/iac/guides/building-extending/providers/provider-architecture/)
- [Pulumi parameterized providers](https://pulumi-developer-docs.readthedocs.io/latest/docs/architecture/providers/parameterized.html), [Any Terraform Provider](https://www.pulumi.com/docs/iac/concepts/providers/any-terraform-provider/)
- [Crossplane: write a function in Python](https://docs.crossplane.io/v2.1/guides/write-a-composition-function-in-python/), [function-sdk-typescript](https://github.com/upbound/function-sdk-typescript)
