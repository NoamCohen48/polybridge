import { Server, ServerCredentials, loadPackageDefinition } from "@grpc/grpc-js";
import { loadSync } from "@grpc/proto-loader";
import { resolve } from "node:path";
import type { ProtoGrpcType } from "./gen/provider";
import type { ProviderServiceHandlers } from "./gen/polybridge/v1/ProviderService";
import { version } from "./package.json";

const address = process.env.POLYBRIDGE_ADDR;
if (!address) throw new Error("Start this provider through PolyBridge so it sets POLYBRIDGE_ADDR.");

const proto = loadSync(resolve(__dirname, "../../../protocol/polybridge/v1/provider.proto"), {
  keepCase: true,
});
const { ProviderService } = (loadPackageDefinition(proto) as unknown as ProtoGrpcType).polybridge.v1;

const handlers: Pick<ProviderServiceHandlers, "GetSchema" | "ConfigureProvider" | "ReadDataSource"> = {
  GetSchema(_call, reply) {
    reply(null, {
      protocol_version: "1.0",
      provider_name: "greeting",
      provider_version: version,
      schema: {
        provider: {},
        data_sources: {
          hello: {
            block: {
              attributes: {
                name: { type: { primitive: "PRIMITIVE_STRING" }, required: true },
                message: { type: { primitive: "PRIMITIVE_STRING" }, computed: true },
              },
            },
          },
        },
      },
    });
  },

  ConfigureProvider(_call, reply) {
    reply(null, {});
  },

  ReadDataSource({ request }, reply) {
    const { name } = JSON.parse(request.config?.toString("utf8") ?? "{}") as { name?: unknown };
    if (typeof name !== "string") {
      reply(null, { diagnostics: [{ severity: "SEVERITY_ERROR", summary: "Expected a name" }] });
      return;
    }
    reply(null, { state: Buffer.from(JSON.stringify({ name, message: `Hello, ${name}!` })) });
  },
};

const server = new Server();
server.addService(ProviderService.service, handlers);
server.bindAsync(address, ServerCredentials.createInsecure(), (error) => {
  if (error) throw error;
});
