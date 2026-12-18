---
title: Install
description: Put the polybridge binary on your PATH. It is the only thing PolyBridge itself needs.
---

PolyBridge is one binary, `polybridge`. It is both the CLI you run and the plugin Terraform runs, so install it
once per machine, including CI.

You also need Terraform or OpenTofu, plus whatever runs the providers you use (for Python providers that is
usually [uv](https://docs.astral.sh/uv/)).

## Download a release

Download the archive for your machine from
[GitHub Releases](https://github.com/NoamCohen48/polybridge/releases) and put `polybridge` on your `PATH`:

```bash
tar -xzf polybridge_<version>_linux_amd64.tar.gz -C ~/.local/bin polybridge
polybridge version
```

Archives are built for Linux on x86-64 (`amd64`) and ARM (`arm64`). Each release also has a `SHA256SUMS` file;
check downloads with `sha256sum --check --ignore-missing SHA256SUMS`.

## Or build it with Go

With Go 1.27 or newer:

```bash
go install github.com/NoamCohen48/polybridge/cmd/polybridge@latest
polybridge version
```

The binary lands in `$(go env GOPATH)/bin`. Make sure that directory is on your `PATH`. A binary built this way
reports its version as `polybridge dev`.

## Make sure Terraform can find it

Terraform starts `polybridge` through `PATH`, so it has to be on the `PATH` that Terraform sees, not only your
shell's. If it can't be, set `POLYBRIDGE_BIN=/full/path/to/polybridge` in Terraform's environment.

## Next

- [Using providers](../using-providers/): install a provider someone else wrote.
- [Python quickstart](../sdks/python/quickstart/): write a provider and apply it.
