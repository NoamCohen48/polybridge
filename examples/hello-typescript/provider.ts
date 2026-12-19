import { Server, ServerCredentials, loadPackageDefinition } from "@grpc/grpc-js";
import { loadSync } from "@grpc/proto-loader";
import { existsSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { isAbsolute, resolve } from "node:path";
import type { ProtoGrpcType } from "./gen/provider";
import type { ProviderServiceHandlers } from "./gen/polybridge/v1/ProviderService";
import { version } from "./package.json";

const address = process.env.POLYBRIDGE_ADDR;
if (!address) throw new Error("Start this provider through PolyBridge so it sets POLYBRIDGE_ADDR.");

const proto = loadSync(resolve(__dirname, "../../../protocol/polybridge/v1/provider.proto"), {
  keepCase: true,
});
const { ProviderService } = (loadPackageDefinition(proto) as unknown as ProtoGrpcType).polybridge.v1;

const PROTOCOL_VERSION = "1.0";

type FileState = { path: string; content: string; id: string };
const json = (value: unknown) => Buffer.from(JSON.stringify(value));
const parse = <T>(bytes?: Buffer | null) => JSON.parse(bytes?.toString("utf8") || "{}") as T;
const string = { primitive: "PRIMITIVE_STRING" } as const;

type Handlers = "GetSchema" | "ConfigureProvider" | "ReadDataSource" | "CreateResource" | "ReadResource"
  | "UpdateResource" | "DeleteResource";

const handlers: Pick<ProviderServiceHandlers, Handlers> = {
  GetSchema(call, reply) {
    const shim = call.request.protocol_version ?? "";
    if (shim && shim.split(".")[0] !== PROTOCOL_VERSION.split(".")[0]) {
      reply(null, {
        diagnostics: [{
          severity: "SEVERITY_ERROR",
          summary: "Protocol version mismatch",
          detail: `The shim speaks ${shim}, this provider speaks ${PROTOCOL_VERSION}.`,
        }],
      });
      return;
    }
    reply(null, {
      protocol_version: PROTOCOL_VERSION,
      provider_name: "greeting",
      provider_version: version,
      schema: {
        provider: {},
        resources: {
          file: {
            block: {
              attributes: {
                path: { type: string, required: true, plan: { requires_replace: true } },
                content: { type: string, required: true },
                id: { type: string, computed: true, plan: { use_state_for_unknown: true } },
              },
            },
          },
        },
        data_sources: {
          hello: {
            block: {
              attributes: {
                name: { type: string, required: true },
                message: { type: string, computed: true },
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
    reply(null, { state: json({ name, message: `Hello, ${name}!` }) });
  },

  // greeting_file: a local text file. The path must be absolute, and it is also the resource ID.
  CreateResource({ request }, reply) {
    const { path, content } = parse<FileState>(request.planned);
    if (!isAbsolute(path)) {
      reply(null, { diagnostics: [{ severity: "SEVERITY_ERROR", summary: "path must be absolute" }] });
      return;
    }
    writeFileSync(path, content);
    reply(null, { state: json({ path, content, id: path }) });
  },

  ReadResource({ request }, reply) {
    const state = parse<FileState>(request.state);
    if (!existsSync(state.id)) {
      reply(null, { not_found: true });
      return;
    }
    reply(null, { state: json({ ...state, content: readFileSync(state.id, "utf8") }) });
  },

  UpdateResource({ request }, reply) {
    const { path, content } = parse<FileState>(request.planned);
    writeFileSync(path, content);
    reply(null, { state: json({ path, content, id: path }) });
  },

  DeleteResource({ request }, reply) {
    rmSync(parse<FileState>(request.prior).id, { force: true });
    reply(null, {});
  },
};

// A handler that throws (say writeFileSync on a missing directory) would reach the user as an opaque
// gRPC "Unknown error". Report it as a diagnostic instead.
type Handler = (call: unknown, reply: (error: null, response: object) => void) => void;
const guarded = Object.fromEntries(
  Object.entries(handlers).map(([name, handler]) => [
    name,
    ((call, reply) => {
      try {
        (handler as Handler)(call, reply);
      } catch (error) {
        const detail = error instanceof Error ? error.message : String(error);
        reply(null, { diagnostics: [{ severity: "SEVERITY_ERROR", summary: `${name} failed`, detail }] });
      }
    }) satisfies Handler,
  ]),
) as typeof handlers;

const server = new Server();
server.addService(ProviderService.service, guarded);
server.bindAsync(address, ServerCredentials.createInsecure(), (error) => {
  if (error) throw error;
});

// Belt and braces next to the shim's process-group kill: exit once the shim is gone.
const parent = Number(process.env.POLYBRIDGE_PARENT_PID ?? 0);
if (parent) {
  setInterval(() => {
    try {
      process.kill(parent, 0);
    } catch {
      process.exit(0); // gone, or the pid now belongs to someone else (EPERM)
    }
  }, 1000).unref();
}
