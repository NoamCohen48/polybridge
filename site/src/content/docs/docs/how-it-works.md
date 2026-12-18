---
title: How it works
description: What happens when Terraform runs a PolyBridge provider, and how to fix common problems.
---

```
terraform plan
   │  starts the plugin from .terraform/providers/polybridge.local/polybridge/hello/0.1.0/linux_amd64/
   ▼
terraform-provider-hello_v0.1.0        launcher: exec polybridge shim "$0" "$@"
   │
   ▼
polybridge shim                         Go, speaks Terraform's plugin protocol (tfplugin6)
   │  reads ~/.config/polybridge/providers/polybridge.local/polybridge/hello/0.1.0.yaml
   │  starts the command:  uvx hello-provider==0.1.0     (POLYBRIDGE_ADDR=unix:///tmp/pb-…/s.sock)
   ▼
your provider                           serves polybridge.v1 over gRPC on that socket
```

1. **Install** (`polybridge add`). A launcher goes into `~/.terraform.d/plugins/…`, which Terraform and OpenTofu
   search on their own. The command goes into `~/.config/polybridge/…`. The launcher is identical for every
   provider, so the hash Terraform records in `.terraform.lock.hcl` is the same on every machine and platform, and
   for every command and polybridge version.
2. **`terraform init`** finds the launcher and records its hash.
3. **Each Terraform command** starts the plugin. The shim reads the provider's address from the path it was
   started from, loads the matching command, and starts your provider in Terraform's working directory.
4. **Start-up check.** The shim calls `GetSchema`, refuses to continue if the name or version differs from the
   install, and builds the Terraform schema from the answer.
5. **Every operation** (validate, plan, apply, refresh, import) goes to your provider as one RPC. Along the way the
   shim does the Terraform-specific work:
   - plan rules: computed values, `requires_replace`, `use_state_for_unknown`, defaults;
   - declarative validators;
   - timeouts;
   - checking that your answers match the schema, and naming the attribute when they don't.
6. **When Terraform is done,** it stops the shim, and the shim stops your provider (SIGTERM, then SIGKILL). If the
   shim is killed outright, your provider dies with it.

Terraform starts plugins several times in one command (validate, plan and apply are separate processes), so a
provider starts more than once per `terraform apply`. Keep start-up fast: import heavy modules lazily and connect
to APIs in `configure`, not at import.

## Troubleshooting

**`hello 0.1.0 is not installed on this machine`**
The configuration uses a provider this machine hasn't installed (common in CI, or after a fresh checkout). Run
`polybridge sync`, or the `polybridge add` line from the provider's docs.

**`version mismatch: Terraform is using hello 0.3.0, but `…` started hello 0.2.0`**
The command runs other code than the version you installed. Pin the version in the command
(`uvx hello-provider==0.3.0`), or install the version it does run and use that in `required_providers`. Provider
authors see this after bumping `version`: run `polybridge add` again.

**`Failed to query available provider packages` … `polybridge.local` during `terraform init`**
Terraform isn't looking in `~/.terraform.d/plugins`. Either the provider isn't installed (`polybridge list`), or
your CLI configuration has a `provider_installation` block. Add the `filesystem_mirror` block that `add` prints
(see [Using providers](../using-providers/#where-things-go)).

**The plugin fails to start, with `polybridge: not found` in the log**
Terraform can't find `polybridge` on its `PATH`. Put it there, or set `POLYBRIDGE_BIN=/full/path/to/polybridge` in
Terraform's environment.

**`provider "…" did not listen on $POLYBRIDGE_ADDR within 30s`**
The command started but never served. It's slow to start (raise `--start-timeout`), or it isn't a PolyBridge
provider (check the command). The error includes the provider's last lines of output.

**`provider process "…" exited before it started listening`**
The command failed. The last lines of its output are in the error, typically a Python traceback or "command not
found". Run the command yourself to see it in full. It will complain that `POLYBRIDGE_ADDR` isn't set, which is
expected, but import errors show up before that.

**`the cached package … does not match any of the checksums recorded in the dependency lock file`**
The plugin directory changed under the lock file. This happens with `--copy` installs (the default on Windows)
after a polybridge upgrade, or with installs made by older polybridge versions. Delete the provider's block from
`.terraform.lock.hcl` and run `terraform init` again.

**`did not finish read for "hello_file" within 1m (timeouts.read)`**
The operation hit its timeout. Raise it in the resource, `timeouts { read = "5m" }`, if the resource supports
that.

**See everything**

```bash
TF_LOG=DEBUG terraform plan 2>&1 | grep polybridge
```

This shows the shim's messages and every line your provider printed.
