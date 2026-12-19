---
title: How it works
description: What happens when Terraform runs a PolyBridge provider.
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
   │  runs it with the adapter:  exec -- uvx hello-provider==0.1.0   (POLYBRIDGE_ADDR=unix:///tmp/pb-…/s.sock)
   ▼
your provider                           serves polybridge.v1 over gRPC on that socket
```

1. **Install** (`polybridge add`). A launcher goes into `~/.terraform.d/plugins/…`, which Terraform and OpenTofu
   search on their own. The runtime (adapter and its settings) goes into `~/.config/polybridge/…`. The launcher is identical for every
   provider, so the hash Terraform records in `.terraform.lock.hcl` is the same on every machine and platform, and
   for every runtime and polybridge version.
2. **`terraform init`** finds the launcher and records its hash.
3. **Each Terraform command** starts the plugin. The shim reads the provider's address from the path it was
   started from, loads the matching runtime, and asks its [adapter](../cli/#adapters) (`exec`, `uv` or `docker`) for the
   command to run. It starts your provider in Terraform's working directory, in its own process group.
4. **Start-up check.** The shim calls `GetSchema`, refuses to continue if the name or version differs from the
   install, and builds the Terraform schema from the answer.
5. **Every operation** (validate, plan, apply, refresh, import) goes to your provider as one RPC. Along the way the
   shim does the Terraform-specific work:
   - plan rules: computed values, `requires_replace`, `use_state_for_unknown`, defaults;
   - declarative validators;
   - timeouts;
   - checking that your answers match the schema, and naming the attribute when they don't.
6. **When Terraform is done,** it stops the shim, and the shim stops your provider: it closes the provider's stdin,
   sends SIGTERM, then SIGKILL, and the docker adapter removes the container. If the shim is killed outright, the
   kernel closes the provider's stdin and (on Linux) kills it; a container sees the end of file through
   `docker run -i` and exits. The next run cleans up anything left behind.

Terraform starts plugins several times in one command (validate, plan and apply are separate processes), so a
provider starts more than once per `terraform apply`. Keep start-up fast: import heavy modules lazily and connect
to APIs in `configure`, not at import.

If something goes wrong, see [Troubleshooting](../troubleshooting/).
