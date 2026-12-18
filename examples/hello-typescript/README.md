# Tiny TypeScript provider

This provider implements the shared [PolyBridge protobuf schema](../../protocol/polybridge/v1/provider.proto)
directly, with no SDK. [The server](provider.ts) exposes:

- `greeting_hello`, a data source that takes a name and returns a message.
- `greeting_file`, a managed resource that writes a local text file. `path` must be absolute. Changing it
  replaces the file, and changing `content` updates the file in place.

It implements seven RPCs:

- `GetSchema` declares both types. Plan hints mark `path` as replace-on-change and keep `id` stable.
- `ConfigureProvider` returns an empty response because the provider has no settings.
- `ReadDataSource` reads JSON config from the request and returns JSON state.
- `CreateResource`, `ReadResource`, `UpdateResource` and `DeleteResource` manage the file. `ReadResource` returns
  the file's current content, so Terraform detects edits made outside it, and returns `not_found` when the file
  is gone, so Terraform plans to recreate it.

PolyBridge plans the resource with its default planner, so the provider needs no `PlanResource`. The build
generates TypeScript bindings from the shared proto. At runtime, the Node gRPC server loads the same proto and
listens on the Unix socket supplied by PolyBridge.

## Run it

From this example directory, with Node.js, npm and `polybridge` on your `PATH`:

```bash
npm ci
npm run build
cd tf
polybridge init
terraform apply
```

The output is `message = "Hello, PolyBridge!"`, and `note.txt` appears in `tf/`. To use OpenTofu, run `polybridge init --engine tofu`
and `tofu apply`. The [Terraform configuration](tf/main.tf) shows how to call the data source.
