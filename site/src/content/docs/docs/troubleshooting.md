---
title: Troubleshooting
description: Common errors when running PolyBridge providers, and how to fix them.
---

Find the error you see below. For anything else, [turn on debug logging](#see-everything).

## Plugin fails to start

```
Failed to load plugin schemas … Unrecognized remote plugin message
```

The launcher started but `polybridge` couldn't run the provider, and Terraform only shows a generic error. Find
the real one with:

```bash
TF_LOG=DEBUG terraform plan 2>&1 | grep polybridge
```

The usual causes:

- **`… is not installed on this machine`.** The launcher is there but the stored runtime isn't, for example after
  deleting the config directory or with a different `POLYBRIDGE_CONFIG_DIR`. Run `polybridge sync`, or the
  `polybridge add` line again.
- **`polybridge: not found`.** Terraform can't find `polybridge` on its `PATH`. Put it there, or set
  `POLYBRIDGE_BIN=/full/path/to/polybridge` in Terraform's environment.

## Version mismatch

```
version mismatch: Terraform is using hello 0.3.0, but `exec -- uvx hello-provider` started hello 0.2.0
```

The runtime runs other code than the version you installed. Pin the version in the command or image tag
(`uvx hello-provider==0.3.0`, `ghcr.io/me/hello:0.3.0`), or install the version it does run and use that in `required_providers`. Provider
authors see this after bumping `version`: run `polybridge add` again.

## `terraform init` can't find the provider

```
Failed to query available provider packages … polybridge.local/polybridge/hello
```

The provider isn't installed on this machine (common in CI, or after a fresh checkout), or Terraform isn't
looking in `~/.terraform.d/plugins`. Run `polybridge sync` or check `polybridge list`. If it is installed,
your CLI configuration has a `provider_installation` block. Add the `filesystem_mirror` block that `add` prints
(see [Using providers](../using-providers/#where-things-go)).

## Provider didn't start in time

```
provider "…" did not listen on $POLYBRIDGE_ADDR within 30s
```

The provider started but never served. It's slow to start (raise `--start-timeout`), or it isn't a PolyBridge
provider (check the runtime in `polybridge list`). The error includes the provider's last lines of output.

## Provider exited at start-up

```
provider process "…" exited before it started listening
```

The provider failed. The last lines of its output are in the error, typically a Python traceback or "command not
found". Run the command yourself to see it in full (`docker run --rm IMAGE` for the docker adapter). It will complain
that `POLYBRIDGE_ADDR` isn't set, which is expected, but import errors show up before that.

With the docker adapter, `can't reach Docker` means the `docker` CLI can't talk to the daemon, and a message about
Docker Desktop means the socket can't be shared with its VM: use a native Docker Engine on Linux.

## Lock file checksum mismatch

```
the cached package … does not match any of the checksums recorded in the dependency lock file
```

The plugin directory changed under the lock file. This happens with `--copy` installs (the default on Windows)
after a polybridge upgrade, or with installs made by older polybridge versions. Delete the provider's block from
`.terraform.lock.hcl` and run `terraform init` again.

## Operation timed out

```
The provider did not finish read for "file" within 1m0s (timeouts.read)
```

The operation hit its timeout. Raise it in the resource, `timeouts { read = "5m" }`, if the resource supports
that.

## See everything

```bash
TF_LOG=DEBUG terraform plan 2>&1 | grep polybridge
```

This shows the shim's messages and every line your provider printed.
