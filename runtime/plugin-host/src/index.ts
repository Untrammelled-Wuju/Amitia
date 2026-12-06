import { randomBytes } from "crypto";
import { inspect } from "util";
import { RpcConnection, JsonRpcMessage } from "./rpc";
import { bootstrap, BootstrapSpec } from "./bootstrap";
import { activeInvocation, HandlerRegistry, InvocationContext } from "./handler-registry";
import { getState, setState, shutdown, onShutdown } from "./shutdown";
import { LoadedExtension } from "./module-loader";
import { applyNetworkDisabledPolicy, applyRestrictedBuiltinPolicy } from "./network-policy";

if (process.env.AMITIA_NETWORK_DISABLED === "1") {
  applyNetworkDisabledPolicy();
}
if (process.env.AMITIA_NETWORK_DISABLED === "1" ||
    (process.env.AMITIA_HOST_FILESYSTEM_MODE !== "read" && process.env.AMITIA_HOST_FILESYSTEM_MODE !== "read_write") ||
    process.env.AMITIA_HOST_PROCESS_MODE !== "direct") {
  applyRestrictedBuiltinPolicy();
}

function log(message: string): void {
  process.stderr.write("[plugin-host] " + message + "\n");
}

interface InvocationState {
  canceled: boolean;
  cancelHandlers: Array<() => void>;
}

async function main(): Promise<void> {
  const rpc = new RpcConnection();
  const registry = new HandlerRegistry();
  const invocations = new Map<string, InvocationState>();
  const invokeQueues = new Map<string, Promise<void>>();
  let extension: LoadedExtension | null = null;

  const instanceId = process.env.AMITIA_RUNTIME_INSTANCE_ID || randomBytes(8).toString("hex");
  const nonce = process.env.AMITIA_NONCE || randomBytes(8).toString("hex");

  setState("starting");
  rpc.sendNotification("runtime.hello", { instanceId, nonce });

  rpc.on("runtime.initialize", async (message: JsonRpcMessage) => {
    if (message.id === undefined) {
      return;
    }
    try {
      const spec: BootstrapSpec = (message.params || {}) as BootstrapSpec;
      extension = await bootstrap(spec, rpc, registry);
      setState("ready");
      rpc.sendResult(message.id, { instanceId });
      rpc.sendNotification("runtime.ready", { instanceId });
    } catch (e) {
      const error = e as Error & { path?: string };
      const pathDetail = error.path ? ` path=${String(error.path)}` : "";
      const spec = (message.params || {}) as BootstrapSpec;
      const contextDetail = ` entry=${String(spec.entry || "")} cwd=${String(process.env.PWD || "")}`;
      const detail = `${error.stack || error.message || String(e) || "initialize failed"}${pathDetail}${contextDetail}`;
      rpc.sendError(message.id, -32603, detail);
      setState("failed");
      rpc.sendNotification("log.write", {
        level: "error",
        message: "initialize failed: " + detail,
      });
      log("initialize failed: " + detail);
      process.exit(1);
    }
  });

  rpc.on("runtime.invoke", async (message: JsonRpcMessage) => {
    if (message.id === undefined) {
      return;
    }
    const params = message.params || {};
    const contributionId = String(params.contributionId ?? "");

    // One invocation at a time per contribution: plugin runtimes expose shared
    // state and file handles, so overlapping calls can deadlock the host.
    const queueKey = contributionId || "__default__";
    const previous = invokeQueues.get(queueKey) ?? Promise.resolve();
    const run = previous
      .catch((error) => {
  process.stderr.write("[original-error] " + String(error) + "\n");
})
      .then(async () => {
        const input = params.input;
        const invocationId = String(message.id);
        const state: InvocationState = { canceled: false, cancelHandlers: [] };
        invocations.set(invocationId, state);

        const handler = registry.get(contributionId);
        if (!handler) {
          invocations.delete(invocationId);
          rpc.sendError(message.id as string | number, -32601, "Tool not found: " + contributionId);
          return;
        }

        const invocation: InvocationContext = {
          invocationId,
          toolCallId: String(params.toolCallId ?? ""),
          runtime: {
            scope: {
              scope: params.conversationId ? "conversation" : params.characterId ? "character" : "global",
              spaceId: typeof params.spaceId === "string" ? params.spaceId : undefined,
              characterId: typeof params.characterId === "string" ? params.characterId : undefined,
              conversationId: typeof params.conversationId === "string" ? params.conversationId : undefined,
            },
          },
          get isCanceled() {
            return state.canceled;
          },
          onCancel: (h: () => void) => {
            state.cancelHandlers.push(h);
          },
        };

        try {
          const result = await activeInvocation.run(invocation, () => handler(input, invocation));
          rpc.sendResult(message.id as string | number, result);
        } catch (e) {
          rpc.sendError(message.id as string | number, -32603, inspect(e, { showHidden: true, depth: null, maxArrayLength: null, maxStringLength: null }));
        } finally {
          invocations.delete(invocationId);
        }
      });
    invokeQueues.set(queueKey, run);
    await run;
    if (invokeQueues.get(queueKey) === run) {
      invokeQueues.delete(queueKey);
    }
  });

  rpc.on("runtime.cancel", (message: JsonRpcMessage) => {
    const params = message.params || {};
    const invocationId = String(params.invocationId ?? params.requestId ?? "");
    if (!invocationId) {
      return;
    }
    const state = invocations.get(invocationId);
    if (state) {
      state.canceled = true;
      for (const h of state.cancelHandlers) {
        try {
          h();
        } catch (error) {
  process.stderr.write("[original-error] " + String(error) + "\n");
}
      }
    }
  });

  rpc.on("runtime.shutdown", () => {
    shutdown("runtime.shutdown");
  });

  onShutdown(async () => {
    if (extension && typeof extension.deactivate === "function") {
      try {
        await extension.deactivate();
      } catch (error) {
  process.stderr.write("[original-error] " + String(error) + "\n");
}
    }
    rpc.close();
  });

  process.on("SIGTERM", () => {
    shutdown("SIGTERM");
  });
  process.on("SIGINT", () => {
    shutdown("SIGINT");
  });

  process.on("uncaughtException", (err: Error) => {
    setState("crashed");
    log("uncaughtException: " + (err.stack || err.message));
    rpc.sendNotification("log.write", {
      level: "error",
      message: "crashed: " + err.message,
    });
    process.exit(1);
  });

  process.on("unhandledRejection", (reason: any) => {
    setState("crashed");
    const msg = reason && reason.message ? reason.message : String(reason);
    log("unhandledRejection: " + msg);
    rpc.sendNotification("log.write", {
      level: "error",
      message: "unhandledRejection: " + msg,
    });
    process.exit(1);
  });
}

main().catch((err: Error) => {
  process.stderr.write("[plugin-host] fatal: " + (err.stack || err.message) + "\n");
  process.exit(1);
});
