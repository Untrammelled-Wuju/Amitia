import { AmitiaError, TimeoutError, CancelledError, DependencyUnavailableError, RuntimeUnavailableError } from "./errors";
import type { RuntimeScope } from "./runtime";
import { createScheduledTaskClient, type ScheduledTaskClient } from "./scheduled-tasks";

export interface HostToolCallRequest {
  readonly toolId: string;
  readonly input: unknown;
  readonly timeoutMs?: number;
  readonly idempotencyKey?: string;
}

export interface HostToolCallResponse<T = unknown> {
  readonly ok: boolean;
  readonly value?: T;
  readonly error?: HostCallError;
  readonly durationMs?: number;
  readonly auditId?: string;
}

export interface HostCallError {
  readonly code: string;
  readonly message: string;
  readonly retryable: boolean;
  readonly details?: Record<string, unknown>;
}

export interface HostNetworkRequest {
  readonly url: string;
  readonly method?: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  readonly headers?: Record<string, string>;
  readonly body?: unknown;
  readonly timeoutMs?: number;
  readonly idempotencyKey?: string;
}

export interface HostNetworkResponse {
  readonly status: number;
  readonly headers: Record<string, string>;
  readonly body: unknown;
  readonly ok: boolean;
}

export interface HostMessageRef {
  readonly messageId: string;
  readonly conversationId: string;
  readonly characterId?: string;
}

export interface HostDesktopNotification {
  readonly title: string;
  readonly body: string;
  readonly icon?: string;
  readonly priority?: "low" | "normal" | "high";
  readonly actionUrl?: string;
}

export interface HostDesktopClipboardRequest {
  readonly text?: string;
  readonly image?: string;
  readonly format?: "text" | "image";
}

export interface HostOverlayBounds {
  readonly x?: number;
  readonly y?: number;
  readonly width?: number;
  readonly height?: number;
}

export interface HostOverlaySpec {
  readonly overlayId: string;
  readonly title?: string;
  readonly url?: string;
  readonly contributionId?: string;
  readonly bounds?: HostOverlayBounds;
  readonly opacity?: number;
  readonly alwaysOnTop?: boolean;
  readonly clickThrough?: boolean;
  readonly draggable?: boolean;
  readonly focusable?: boolean;
  readonly visible?: boolean;
  readonly metadata?: Record<string, unknown>;
}

export interface HostOverlayState {
  readonly overlayId: string;
  readonly extensionId?: string;
  readonly title?: string;
  readonly url?: string;
  readonly bounds?: HostOverlayBounds;
  readonly opacity?: number;
  readonly alwaysOnTop?: boolean;
  readonly clickThrough?: boolean;
  readonly visible: boolean;
  readonly hostClientId?: string;
  readonly deviceId?: string;
}

export interface HostOverlayClient {
  open(spec: HostOverlaySpec): Promise<HostOverlayState>;
  update(overlayId: string, patch: Partial<HostOverlaySpec>): Promise<HostOverlayState>;
  close(overlayId: string): Promise<{ closed: boolean }>;
  list(): Promise<{ overlays: HostOverlayState[] }>;
}

export interface HostDeviceInfo {
  readonly deviceId: string;
  readonly deviceName?: string;
  readonly platform?: string;
  readonly connectionState?: string;
  readonly online: boolean;
  readonly capabilities?: readonly string[];
}

export interface HostDevicePluginInvokeRequest {
  readonly targetDeviceId: string;
  readonly toolId: string;
  readonly input?: unknown;
  readonly timeoutMs?: number;
}

export interface HostDeviceStateRecord {
  readonly extensionId: string;
  readonly deviceId: string;
  readonly stateKey: string;
  readonly value: unknown;
  readonly revision: number;
  readonly updatedAt?: string;
}

export interface HostDeviceClient {
  list(): Promise<{ devices: HostDeviceInfo[] }>;
  invokePlugin<T = unknown>(request: HostDevicePluginInvokeRequest): Promise<T>;
  getState(stateKey: string, deviceId?: string): Promise<HostDeviceStateRecord | null>;
  setState(stateKey: string, value: unknown): Promise<HostDeviceStateRecord>;
  listStates(deviceId?: string): Promise<{ items: HostDeviceStateRecord[] }>;
}

export interface HostLeaseRecord {
  readonly spaceId: string;
  readonly extensionId: string;
  readonly leaseKey: string;
  readonly ownerDeviceId: string;
  readonly ownerSessionId?: string;
  readonly state: "active" | "paused" | "released" | "expired" | string;
  readonly metadata?: Record<string, unknown>;
  readonly revision: number;
  readonly expiresAt?: string;
  readonly updatedAt?: string;
}

export interface HostLeaseAcquireRequest {
  readonly leaseKey?: string;
  readonly deviceId?: string;
  readonly sessionId?: string;
  readonly metadata?: Record<string, unknown>;
  readonly ttlSeconds?: number;
  readonly expectedRevision?: number;
}

export interface HostLeaseReleaseRequest {
  readonly leaseKey?: string;
  readonly deviceId?: string;
  readonly expectedRevision?: number;
}

export interface HostLeaseClient {
  acquire(request?: HostLeaseAcquireRequest): Promise<HostLeaseRecord>;
  release(request?: HostLeaseReleaseRequest): Promise<HostLeaseRecord>;
  status(leaseKey?: string): Promise<{ item?: HostLeaseRecord | null; items?: HostLeaseRecord[] }>;
}

export interface HostAgentWakeRequest {
  readonly eventType: string;
  readonly payload?: unknown;
  readonly characterId?: string;
  readonly conversationId?: string;
  readonly channel?: string;
  readonly idempotencyKey?: string;
  readonly sourceDeviceId?: string;
}

export interface HostAgentWakeResult {
  readonly requestId: string;
  readonly status: string;
  readonly characterId?: string;
}

export interface HostAgentClient {
  wake(request: HostAgentWakeRequest): Promise<HostAgentWakeResult>;
}

export interface HostClient {
  readonly reminders: ScheduledTaskClient;
  readonly proactiveTasks: ScheduledTaskClient;
  readonly tools: HostToolClient;
  readonly network: HostNetworkClient;
  readonly messages: HostMessageClient;
  readonly desktop: HostDesktopClient;
  readonly plugins: HostPluginClient;
  readonly overlay: HostOverlayClient;
  readonly devices: HostDeviceClient;
  readonly leases: HostLeaseClient;
  readonly agent: HostAgentClient;
  readonly resources?: HostResourceClient;
  readonly vectors?: HostVectorClient;
}

export interface HostToolClient {
  execute<T = unknown>(request: HostToolCallRequest): Promise<HostToolCallResponse<T>>;
  list(): Promise<HostToolDescriptor[]>;
}

export interface HostToolDescriptor {
  readonly toolId: string;
  readonly title: string;
  readonly description?: string;
  readonly deprecated?: boolean;
  readonly riskLevel?: "low" | "medium" | "high" | "critical";
}

export interface HostNetworkClient {
  request(request: HostNetworkRequest): Promise<HostNetworkResponse>;
}

export interface HostPluginPrepareRequest {
  readonly extensionId: string;
  readonly version: string;
  readonly packageUri: string;
  readonly sha256: string;
  readonly fileName?: string;
  readonly source?: HostPluginSource;
}

export interface HostPluginSource {
  readonly uri?: string;
  readonly catalogId?: string;
  readonly sourceType?: string;
  readonly publisher?: string;
  readonly trustLevel?: string;
  readonly entryId?: string;
  readonly resolvedUrl?: string;
}

export interface HostPluginPreview {
  readonly sessionId: string;
  readonly extensionId: string;
  readonly name: string;
  readonly version: string;
  readonly publisher: string;
  readonly installable: boolean;
  readonly signatureStatus: string;
  readonly trustDecision: string;
  readonly source?: HostPluginSource;
  readonly securityPassed: boolean;
  readonly requiredConfirmations: readonly string[];
  readonly requiredPermissions: ReadonlyArray<{
    readonly name: string;
    readonly reason?: string;
    readonly required: boolean;
    readonly scope?: string;
  }>;
  readonly requiredScopes: ReadonlyArray<{
    readonly contributionId: string;
    readonly scopes: readonly string[];
  }>;
  readonly riskFlags: readonly string[];
  readonly issues: ReadonlyArray<{
    readonly category: string;
    readonly code: string;
    readonly message: string;
    readonly path?: string;
  }>;
  readonly expiresAt: string;
  readonly [key: string]: unknown;
}

export interface HostPluginInstallRequest {
  readonly extensionId: string;
  readonly version: string;
  readonly previewSessionId: string;
  readonly confirmations: Readonly<Record<string, boolean>>;
  readonly idempotencyKey?: string;
}

export interface HostPluginInstallResult {
  readonly extensionId: string;
  readonly version: string;
  readonly operationId: string;
  readonly installationId: string;
  readonly packageHash: string;
  readonly installedAt: string;
  readonly [key: string]: unknown;
}

export interface HostPluginClient {
  prepare(request: HostPluginPrepareRequest): Promise<HostPluginPreview>;
  install(request: HostPluginInstallRequest): Promise<HostPluginInstallResult>;
  uninstall(request: HostPluginUninstallRequest): Promise<HostPluginOperationResult>;
  list(): Promise<HostPluginInventory>;
}

export interface HostPluginUninstallRequest {
  readonly extensionId: string;
  readonly idempotencyKey?: string;
}

export interface HostPluginOperationResult {
  readonly operationId: string;
  readonly extensionId: string;
  readonly operationType: string;
  readonly [key: string]: unknown;
}

export interface HostPluginInstallation {
  readonly extensionId: string;
  readonly version: string;
  readonly installationState: string;
  readonly enabled: boolean;
  readonly systemManaged: boolean;
}

export interface HostPluginInventory {
  readonly plugins: HostPluginInstallation[];
}

export interface HostMessageClient {
  get(messageId: string): Promise<HostMessageRef | null>;
  send(conversationId: string, content: string, options?: HostMessageSendOptions): Promise<HostMessageRef>;
}

export interface HostMessageSendOptions {
  readonly characterId?: string;
  readonly idempotencyKey?: string;
  readonly forceVoice?: boolean;
  readonly metadata?: Record<string, unknown>;
  readonly parts?: HostMessagePart[];
}

export interface HostMessagePart {
  readonly type: "text" | "image" | "audio" | "video" | "file";
  readonly content?: string;
  readonly extensionType?: string;
  readonly mimeType?: string;
  readonly url?: string;
  readonly fallbackUrl?: string;
  readonly altText?: string;
  readonly width?: number;
  readonly height?: number;
  readonly isAnimated?: boolean;
  readonly metadata?: Record<string, unknown>;
}

export interface HostResourceClient {
  link(request: { scope?: "package" | "data"; path: string }): Promise<{ url: string }>;
  delete(request: { scope?: "package" | "data"; path: string }): Promise<{ deleted: boolean }>;
}

export interface HostVectorPoint {
  readonly id: string;
  readonly vector?: number[];
  readonly text?: string;
  readonly payload?: Record<string, unknown>;
}

export interface HostVectorSearchResult {
  readonly id: string;
  readonly score: number;
  readonly payload?: Record<string, unknown>;
}

export interface HostVectorClient {
  upsert(collection: string, points: HostVectorPoint[]): Promise<{ upserted: number }>;
  search(collection: string, request: { query?: string; vector?: number[]; limit?: number; filter?: Record<string, string> }): Promise<{ items: HostVectorSearchResult[] }>;
  delete(collection: string, ids: string[]): Promise<{ deleted: number }>;
}

export interface HostDesktopClient {
  readonly notifications: HostNotificationClient;
  readonly clipboard: HostClipboardClient;
}

export interface HostNotificationClient {
  show(payload: HostDesktopNotification): Promise<void>;
}

export interface HostClipboardClient {
  write(request: HostDesktopClipboardRequest): Promise<void>;
  read(): Promise<HostDesktopClipboardRequest>;
}

export interface HostBridgeLike {
	call?(method: string,input: unknown): Promise<unknown>;
  invokeTool(request: HostToolCallRequest): Promise<HostToolCallResponse>;
  listTools?(): Promise<HostToolDescriptor[]>;
  networkRequest(request: HostNetworkRequest): Promise<HostNetworkResponse>;
  getMessage(messageId: string): Promise<HostMessageRef | null>;
  sendMessage(conversationId: string, content: string, options?: HostMessageSendOptions): Promise<HostMessageRef>;
  showNotification(payload: HostDesktopNotification): Promise<void>;
  clipboardWrite(request: HostDesktopClipboardRequest): Promise<void>;
  clipboardRead(): Promise<HostDesktopClipboardRequest>;
  resourceLink?(request: { scope?: "package" | "data"; path: string }): Promise<{ url: string }>;
  resourceDelete?(request: { scope?: "package" | "data"; path: string }): Promise<{ deleted: boolean }>;
  vectorUpsert?(collection: string, points: HostVectorPoint[]): Promise<{ upserted: number }>;
  vectorSearch?(collection: string, request: { query?: string; vector?: number[]; limit?: number; filter?: Record<string, string> }): Promise<{ items: HostVectorSearchResult[] }>;
  vectorDelete?(collection: string, ids: string[]): Promise<{ deleted: number }>;
}

export class DefaultHostClient implements HostClient {
  readonly reminders: ScheduledTaskClient;
  readonly proactiveTasks: ScheduledTaskClient;
  readonly resources?: HostResourceClient;
  readonly vectors?: HostVectorClient;

  readonly tools: HostToolClient = {
    execute: async <T = unknown>(request: HostToolCallRequest): Promise<HostToolCallResponse<T>> => {
      return this.bridge.invokeTool(request) as Promise<HostToolCallResponse<T>>;
    },
    list: async (): Promise<HostToolDescriptor[]> => {
      if (this.bridge.listTools) return this.bridge.listTools();
      return [];
    },
  };

  readonly network: HostNetworkClient = {
    request: async (request: HostNetworkRequest): Promise<HostNetworkResponse> => {
      return this.bridge.networkRequest(request);
    },
  };

  readonly plugins: HostPluginClient = {
    prepare: async (request: HostPluginPrepareRequest): Promise<HostPluginPreview> => {
      if (!this.bridge.call) throw new Error("host plugin package manager is unavailable");
      return await this.bridge.call("host.plugin.preview", request) as HostPluginPreview;
    },
    install: async (request: HostPluginInstallRequest): Promise<HostPluginInstallResult> => {
      if (!this.bridge.call) throw new Error("host plugin package manager is unavailable");
      return await this.bridge.call("host.plugin.install", request) as HostPluginInstallResult;
    },
    uninstall: async (request: HostPluginUninstallRequest): Promise<HostPluginOperationResult> => {
      if (!this.bridge.call) throw new Error("host plugin package manager is unavailable");
      return await this.bridge.call("host.plugin.uninstall", request) as HostPluginOperationResult;
    },
    list: async (): Promise<HostPluginInventory> => {
      if (!this.bridge.call) throw new Error("host plugin package manager is unavailable");
      return await this.bridge.call("host.plugin.list", {}) as HostPluginInventory;
    },
  };

  readonly overlay: HostOverlayClient = {
    open: async (spec: HostOverlaySpec): Promise<HostOverlayState> => {
      if (!this.bridge.call) throw new Error("host overlay bridge is unavailable");
      return await this.bridge.call("host.overlay.open", spec) as HostOverlayState;
    },
    update: async (overlayId: string, patch: Partial<HostOverlaySpec>): Promise<HostOverlayState> => {
      if (!this.bridge.call) throw new Error("host overlay bridge is unavailable");
      return await this.bridge.call("host.overlay.update", { ...patch, overlayId }) as HostOverlayState;
    },
    close: async (overlayId: string): Promise<{ closed: boolean }> => {
      if (!this.bridge.call) throw new Error("host overlay bridge is unavailable");
      return await this.bridge.call("host.overlay.close", { overlayId }) as { closed: boolean };
    },
    list: async (): Promise<{ overlays: HostOverlayState[] }> => {
      if (!this.bridge.call) throw new Error("host overlay bridge is unavailable");
      return await this.bridge.call("host.overlay.list", {}) as { overlays: HostOverlayState[] };
    },
  };

  readonly devices: HostDeviceClient = {
    list: async (): Promise<{ devices: HostDeviceInfo[] }> => {
      if (!this.bridge.call) throw new Error("host device mesh bridge is unavailable");
      return await this.bridge.call("host.device.list", {}) as { devices: HostDeviceInfo[] };
    },
    invokePlugin: async <T = unknown>(request: HostDevicePluginInvokeRequest): Promise<T> => {
      if (!this.bridge.call) throw new Error("host device mesh bridge is unavailable");
      return await this.bridge.call("host.device.plugin.invoke", request) as T;
    },
    getState: async (stateKey: string, deviceId?: string): Promise<HostDeviceStateRecord | null> => {
      if (!this.bridge.call) throw new Error("host device state bridge is unavailable");
      return await this.bridge.call("host.device.state.get", { stateKey, deviceId }) as HostDeviceStateRecord | null;
    },
    setState: async (stateKey: string, value: unknown): Promise<HostDeviceStateRecord> => {
      if (!this.bridge.call) throw new Error("host device state bridge is unavailable");
      return await this.bridge.call("host.device.state.set", { stateKey, value }) as HostDeviceStateRecord;
    },
    listStates: async (deviceId?: string): Promise<{ items: HostDeviceStateRecord[] }> => {
      if (!this.bridge.call) throw new Error("host device state bridge is unavailable");
      return await this.bridge.call("host.device.state.list", { deviceId }) as { items: HostDeviceStateRecord[] };
    },
  };

  readonly leases: HostLeaseClient = {
    acquire: async (request: HostLeaseAcquireRequest = {}): Promise<HostLeaseRecord> => {
      if (!this.bridge.call) throw new Error("host lease bridge is unavailable");
      return await this.bridge.call("host.lease.acquire", request) as HostLeaseRecord;
    },
    release: async (request: HostLeaseReleaseRequest = {}): Promise<HostLeaseRecord> => {
      if (!this.bridge.call) throw new Error("host lease bridge is unavailable");
      return await this.bridge.call("host.lease.release", request) as HostLeaseRecord;
    },
    status: async (leaseKey?: string): Promise<{ item?: HostLeaseRecord | null; items?: HostLeaseRecord[] }> => {
      if (!this.bridge.call) throw new Error("host lease bridge is unavailable");
      return await this.bridge.call("host.lease.status", leaseKey ? { leaseKey } : {}) as { item?: HostLeaseRecord | null; items?: HostLeaseRecord[] };
    },
  };

  readonly agent: HostAgentClient = {
    wake: async (request: HostAgentWakeRequest): Promise<HostAgentWakeResult> => {
      if (!this.bridge.call) throw new Error("host agent wakeup bridge is unavailable");
      return await this.bridge.call("host.agent.wake", request) as HostAgentWakeResult;
    },
  };

  readonly messages: HostMessageClient = {
    get: async (messageId: string): Promise<HostMessageRef | null> => {
      return this.bridge.getMessage(messageId);
    },
    send: async (conversationId: string, content: string, options?: HostMessageSendOptions): Promise<HostMessageRef> => {
      return this.bridge.sendMessage(conversationId, content, options);
    },
  };

  readonly desktop: HostDesktopClient = {
    notifications: {
      show: async (payload: HostDesktopNotification): Promise<void> => {
        return this.bridge.showNotification(payload);
      },
    },
    clipboard: {
      write: async (request: HostDesktopClipboardRequest): Promise<void> => {
        return this.bridge.clipboardWrite(request);
      },
      read: async (): Promise<HostDesktopClipboardRequest> => {
        return this.bridge.clipboardRead();
      },
    },
  };

  constructor(
    private readonly bridge: HostBridgeLike,
    _scope: RuntimeScope,
    _traceId: string,
  ) {
	const transport = {call: async (method: string,input: unknown): Promise<unknown> => {
		if (!this.bridge.call) throw new Error("统一任务 Host API 传输未接通");
		return this.bridge.call(method,input);
	}};
	this.reminders = createScheduledTaskClient(transport,"reminder");
	this.proactiveTasks = createScheduledTaskClient(transport,"proactive_task");
    if (this.bridge.resourceLink) {
      this.resources = {
        link: async (request) => this.bridge.resourceLink!(request),
        delete: async (request) => {
          if (!this.bridge.resourceDelete) throw new Error("host resource delete is unavailable");
          return this.bridge.resourceDelete(request);
        },
      };
    }
    if (this.bridge.vectorUpsert && this.bridge.vectorSearch && this.bridge.vectorDelete) {
      this.vectors = {
        upsert: async (collection, points) => this.bridge.vectorUpsert!(collection, points),
        search: async (collection, request) => this.bridge.vectorSearch!(collection, request),
        delete: async (collection, ids) => this.bridge.vectorDelete!(collection, ids),
      };
    }
  }
}

export function mapHostError(cause: unknown, defaultCode = "host_call_failed"): AmitiaError {
  if (cause instanceof AmitiaError) return cause;
  const message = cause instanceof Error ? cause.message : String(cause);
  if (/timeout|deadline/i.test(message)) {
    return new TimeoutError(message);
  }
  if (/cancel|abort/i.test(message)) {
    return new CancelledError(message);
  }
  if (/unavailable|not running|offline/i.test(message)) {
    return new DependencyUnavailableError(message);
  }
  if (/runtime|crash/i.test(message)) {
    return new RuntimeUnavailableError(message);
  }
  return new AmitiaError(message, {
    code: defaultCode,
    category: "internal",
    retryable: false,
  });
}

export function unwrapHostCall<T>(response: HostToolCallResponse<T>): T {
  if (!response.ok || response.error) {
    const err = response.error ?? { code: "host_call_failed", message: "unknown error", retryable: false };
    throw new AmitiaError(err.message, {
      code: err.code,
      category: "internal",
      retryable: err.retryable,
      details: err.details,
    });
  }
  return response.value as T;
}
