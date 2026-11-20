# PolyBridge: Product

## Tagline
**Write infrastructure providers in any language. Bridge to any IaC engine.**

## Problem
Terraform and OpenTofu are the standard way to manage infrastructure, but extending them means writing a **Go**
provider. Many teams want to manage something Terraform doesn't cover: an internal platform API, a SaaS without a
provider, a homegrown CMDB, a database's users and grants. Those teams' engineers, SDKs and business logic are
usually in Python or TypeScript. Today they choose between:

1. **Learning Go and the plugin framework.** That's a steep curve for a side task, and it means maintaining a
   codebase in a language the team doesn't use.
2. **`external` / `null_resource` + `local-exec` hacks.** No real lifecycle, no drift detection, no import, and
   fragile state.
3. **Generic script bridges** (universe, DenoBridge). These give a lifecycle but **no typed schema**: everything is
   one `props` blob, so no validation, no docs, no editor completion and confusing diffs.
4. **Per-language reimplementations of the Terraform protocol** (Pyvider and others). These lock you to one language
   and inherit every quirk of an underspecified, fast-moving protocol.

## Solution
PolyBridge is a **generic, prebuilt Go shim** plus a **small language-neutral protocol** plus **thin SDKs**.

- The shim is a real Terraform provider built on HashiCorp's own Go libraries, so protocol correctness comes for
  free.
- It launches *your* code with *your* command (`uv run`, `npx`, `node`, `docker run`, `cargo run`, a compiled
  binary) and talks to it over JSON-RPC on stdio.
- Your code declares **real resource types with typed schemas** at startup. Users write `mycorp_team`, not
  `polybridge_resource { props = {...} }`.
- SDKs make that idiomatic. A Python provider is a decorated class with a pydantic or dataclass model, and a
  TypeScript provider is a class with a zod schema.

```python
# provider.py: run with `uv run provider.py`
from polybridge import Provider, Resource, attr

app = Provider(name="mycorp")

@app.resource("team")
class Team(Resource):
    name: str = attr(required=True, requires_replace=True)
    description: str | None = attr()
    id: str = attr(computed=True)

    def create(self, plan, ctx):
        t = ctx.client.teams.create(name=plan.name, description=plan.description)
        return {**plan, "id": t.id}

    def read(self, state, ctx):
        t = ctx.client.teams.get(state.id)
        return None if t is None else {**state, "description": t.description}

    def update(self, prior, plan, ctx): ...
    def delete(self, state, ctx): ...

if __name__ == "__main__":
    app.serve()
```

```hcl
terraform {
  required_providers {
    mycorp = { source = "mycorp/mycorp" }
  }
}

resource "mycorp_team" "platform" {
  name        = "platform"
  description = "Platform engineering"
}
```

## Target users
| Persona | Need | Why PolyBridge |
|---|---|---|
| **Platform / DevOps engineer** at a mid-size company | Manage internal APIs as code next to cloud resources | Writes the provider in the language the internal SDK is already in |
| **SaaS vendor** without a Terraform provider | Ship one quickly and reuse their existing Python/TS SDK | Weeks instead of months, with one source of truth |
| **Data / ML engineer** | Manage warehouse objects, feature stores, model registries | Python-native |
| **OSS tinkerer / homelab user** | Automate niche things (DNS at a small registrar, home router, Proxmox) | A low barrier, with Docker for isolation |

## Value proposition
- **Native feel for end users:** typed attributes, `terraform validate` errors on the right attribute,
  `sensitive` and write-only values, import, generated docs, and Registry-publishable.
- **Native feel for authors:** idiomatic SDKs, hot iteration with `polybridge dev`, and a conformance test runner
  that works without Terraform.
- **Any runtime:** the launch command is just configuration.
- **Protocol stability for us:** HashiCorp protocol churn is absorbed in one Go codebase, and SDKs only track the
  much smaller PolyBridge protocol.
- **Free Pulumi reach:** output is a standard TF/OpenTofu provider, which Pulumi can consume through "Any Terraform
  Provider".

## Positioning
| | PolyBridge | DenoBridge | Pyvider | universe/external |
|---|---|---|---|---|
| Any language/runtime | ✅ | Deno only | Python only | ✅ |
| Typed per-resource schemas | ✅ | ❌ | ✅ | ❌ |
| Uses HashiCorp's Go protocol stack | ✅ | ✅ | ❌ (reimplemented) | ✅ |
| Import, plan hooks, docs gen | ✅ | partial | ✅ | ❌ |

See [alternatives.md](alternatives.md) for the full research.

## Non-goals (for v1)
- Not a new IaC engine or state format.
- Not a replacement for well-maintained Go providers (AWS, GCP and others). Large, performance-critical providers
  should stay in Go.
- No reimplementation of the Terraform protocol in each language.
- No hosted service, registry or SaaS. Publishing goes to the existing Terraform/OpenTofu registries or a private
  mirror.
- No native Pulumi provider protocol adapter in v1 (Pulumi reaches us through "Any Terraform Provider").

## Success metrics
| Horizon | Metric |
|---|---|
| MVP (M1) | A Python provider with ≥3 typed resources passes plan/apply/import/destroy on both Terraform and OpenTofu, on Linux and macOS |
| v1.0 | Python and TS SDKs; a provider published to the OpenTofu and Terraform registries from a PolyBridge template; docs generated |
| Adoption (6 months after 1.0) | ≥10 third-party providers built on PolyBridge; ≥500 GitHub stars |
| Experience | Hello-world to a working `terraform apply` in **under 10 minutes** following the quickstart |
| Performance | Added overhead per operation **< 20 ms p50** over a native Go provider, excluding user code and child cold start |

## Primary user journey
1. `polybridge init mycorp --lang python` creates a provider project with `polybridge.yaml`, `provider.py`, tests
   and an example `.tf` file.
2. `polybridge dev` builds a local shim, writes the Terraform `dev_overrides` config, and runs in watch mode.
3. The author writes resources and runs `polybridge test`, the conformance suite plus their own cases, without
   Terraform.
4. `terraform plan/apply` runs in `examples/` against the dev provider.
5. `polybridge docs` generates registry-format docs from the schema.
6. `polybridge release` produces `terraform-provider-mycorp_<ver>_<os>_<arch>.zip`, `SHA256SUMS` and a manifest,
   ready for GoReleaser, GitHub releases, the registry or a filesystem mirror.

## Open product questions
1. **Distribution of the runtime:** should a released provider bundle its interpreter and deps (a hermetic
   `uv`/node bundle or an OCI image), or require them on the user's machine? Proposed: both, chosen in the
   manifest. Default to a "managed runtime" that downloads `uv`/`node` on first use, the way DenoBridge downloads
   Deno.
2. **Licensing:** MPL-2.0 like most of the Terraform ecosystem, or Apache-2.0? Proposed: Apache-2.0 for the
   shim and SDKs.
3. **Name check:** the availability of "polybridge" on GitHub, PyPI, npm and the registries is not yet verified.
