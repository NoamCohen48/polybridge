# PolyBridge planning docs

> **PolyBridge**: write Terraform / OpenTofu providers in any language.

| Doc | What it answers |
|---|---|
| **[report.md](report.md)** | **Current source of truth:** plan, design after the gRPC switch, decision log, M0 results |
| [adapters.md](adapters.md) | How providers are run: runtime adapters (`exec`, `uv`, `docker`), containers, why not stdio, user adapters later |
| [product.md](product.md) | Why this exists, who it's for, how it's positioned, what success looks like |
| [requirements.md](requirements.md) | What it must do (functional and non-functional), with IDs and priorities |
| [design.md](design.md) | How it works: architecture, wire protocol, schema and value model, lifecycle, packaging, roadmap |
| [alternatives.md](alternatives.md) | Prior art we studied, what we borrow, and where we differ |

Status: **draft / planning**. Last updated 2026-11-15.

## One-paragraph summary

PolyBridge is a generic Go "shim" that speaks Terraform's native plugin protocol (tfplugin6). It hands every
operation to a child process launched from a user-defined command (`uv run provider.py`,
`npx tsx src/index.ts`, `docker run -i …`, a Rust binary, …). The two talk over a small, documented JSON-RPC 2.0
protocol. The child declares **real, typed resource schemas** when it starts, so users get first-class
`mycloud_bucket` resources with validation, plan diffs, import and docs. That is the gap left by existing bridges,
which expose one untyped "props" blob. Thin per-language SDKs (Python and TypeScript first) make authoring a provider
feel native.
