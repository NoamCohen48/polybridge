# Tiny TypeScript provider

This provider exposes one read-only data source, `greeting_hello`. It takes a name and returns
a message. [The server](provider.ts) implements three RPCs from the shared
[PolyBridge protobuf schema](../../protocol/polybridge/v1/provider.proto).

- `GetSchema` declares the `name` input and computed `message`.
- `ConfigureProvider` returns an empty response because the provider has no settings.
- `ReadDataSource` reads JSON config from the request and returns JSON state.

The build generates TypeScript bindings from the shared proto. At runtime, the Node gRPC server loads the
same proto and listens on the Unix socket supplied by PolyBridge.

## Run it

From this example directory, with Node.js, npm and `polybridge` on your `PATH`:

```bash
npm ci
npm run build
cd tf
polybridge init
terraform apply
```

The output is `message = "Hello, PolyBridge!"`. To use OpenTofu, run `polybridge init --engine tofu`
and `tofu apply`. The [Terraform configuration](tf/main.tf) shows how to call the data source.
