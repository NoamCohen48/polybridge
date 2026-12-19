---
title: Introduction
description: What PolyBridge is, who it is for, and where to start.
---

PolyBridge lets you write Terraform and OpenTofu providers in any language. A provider is ordinary code, such as
a Python package or a Node program. Terraform still sees a normal, typed provider: plans, diffs, imports and state
work the way they do for any provider written in Go.

One Go binary, `polybridge`, sits between Terraform and your code. Terraform starts it as the provider plugin. It
starts your code as a child process and talks to it over gRPC, using one shared protocol for every provider.

```
Terraform ──plugin protocol──▶ polybridge ──gRPC, Unix socket──▶ your provider process
```

:::note[Status]
PolyBridge is a Linux preview. Terraform 1.17 and OpenTofu 1.13 are tested on every change. APIs may still
change before 1.0.
:::

## Two roles

**Provider authors** write the code that talks to an API or system. They declare resource schemas, implement
create, read, update and delete, and publish the result as an ordinary package for their language. They never
compile or upload a Terraform plugin.

**End users** consume a provider in their Terraform configuration. They install `polybridge` once, then choose
how each provider runs on their machine: a command such as `uvx hello-provider==0.1.0`, their own interpreter,
or a container image. Nothing about the runtime is fixed by the author.

## Where to start

| If you want to | Read |
|---|---|
| Install PolyBridge and run the example | [Install](../install/) |
| Use a provider someone else wrote | [Using providers](../using-providers/) |
| Build a provider in Python, start to finish | [Python quickstart](../sdks/python/quickstart/) |
| Understand what any provider does, and develop, test and publish one | [Writing a provider](../writing-providers/) |
| Look up a Python SDK feature | [Python SDK reference](../sdks/python/reference/) |
| Write a provider in TypeScript, Rust or another language without an SDK | [Writing a provider](../writing-providers/) |
| Look up a command or a config file | [CLI reference](../cli/) and [Configuration files](../configuration/) |
| Fix an error | [Troubleshooting](../troubleshooting/) |
| Understand what happens during a run | [How it works](../how-it-works/) |
