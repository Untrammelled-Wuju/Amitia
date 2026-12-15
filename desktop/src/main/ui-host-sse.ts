import { app, BrowserWindow, dialog, nativeTheme, shell } from "electron";
import { inspect } from "node:util";
import { IPC_CHANNELS } from "../shared/ipc";
import type { BusinessCoreClient } from "./business-core-client";
import type { OverlayHostManager, OverlaySpec } from "./desktop-host/overlay-host";
import { getMeshIdentity } from "./device-mesh/local-agent-client";
import { isHostCommandForLocal, normalizeHostAddress, type LocalHostIdentity } from "./device-mesh/host-target.js";
import { createDesktopNotification, desktopNotificationMetadata } from "./desktop-notification";
import { getBackendSessionClient } from "./backend-session-client";

interface SSEEventEnvelope {
  eventType: string;
  requestId: string;
  sessionId: string;
  extensionId: string;
  payload: Record<string, unknown>;
  expiresAt?: string;
  timestamp: string;
}

interface BusinessCoreEnvelope<T> {
  code?: number;
  msg?: string;
  data?: T;
}

interface RegisteredNotificationDevice {
  id?: string;
  deviceId?: string;
  platform?: string;
}

let notificationPermissionDialogOpen = false;

export interface UIHostSSEOptions {
  businessCore: BusinessCoreClient;
  mainWindow: () => BrowserWindow | null;
  onExtensionChange?: (eventType: string, extensionId: string) => void;
  hostSessionId?: string;
  overlayHost?: () => OverlayHostManager | null;
}

const MAX_RETRIES = 10;
const BASE_RECONNECT_MS = 2000;
const MAX_RECONNECT_MS = 30000;
const DEDUP_MAX_SIZE = 200;

const severityMap: Record<string, "info" | "error" | "warning" | "none"> = {
  info: "info",
  success: "info",
  warning: "warning",
  error: "error",
  critical: "error",
};

export class UIHostSSE {
  private readonly businessCore: BusinessCoreClient;
  private readonly mainWindow: () => BrowserWindow | null;
  private readonly onExtensionChange?: (eventType: string, extensionId: string) => void;
  private abortController: AbortController | null = null;
  private stopped = true;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private reconnectAttempts = 0;
  private readonly processedRequestIds = new Set<string>();
  private readonly hostSessionId: string;
  private readonly overlayHost?: () => OverlayHostManager | null;

  constructor(options: UIHostSSEOptions) {
    this.businessCore = options.businessCore;
    this.mainWindow = options.mainWindow;
    this.onExtensionChange = options.onExtensionChange;
    this.hostSessionId = options.hostSessionId || '';
    this.overlayHost = options.overlayHost;
  }

  private localIdentity(): LocalHostIdentity {
    return { hostClientId: 'electron-ui-host', hostSessionId: this.hostSessionId };
  }

  start(): void {
    this.stopped = false;
    void this.connect();
  }

  stop(): void {
    this.stopped = true;
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.abortController) {
      this.abortController.abort();
      this.abortController = null;
    }
  }

  private async connect(): Promise<void> {
    if (this.stopped) return;

    this.abortController = new AbortController();
    const path = "/api/proactive-sse?clientId=electron-ui-host";

    try {
      const identity = await getMeshIdentity();
      if (identity?.deviceId) {
        const metadata = desktopNotificationMetadata();
        const registered = await this.requestJSON<RegisteredNotificationDevice>('/api/notifications/devices/register', { method: 'POST', body: JSON.stringify({
          deviceId: identity.deviceId,
          platform: 'desktop',
          preferredProvider: 'desktop-sse',
          deviceName: metadata.deviceName,
          osVersion: metadata.osVersion,
          appVersion: app.getVersion(),
          locale: app.getLocale(),
          timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
          appearance: nativeTheme.shouldUseDarkColors ? 'dark' : 'light',
        }) });
        if (!registered.id || registered.deviceId !== identity.deviceId || registered.platform !== 'desktop') throw new Error('桌面通知通道保存未确认');
      }
      const response = await this.openEventStream(path, {
        method: "GET",
        headers: {
          Accept: "text/event-stream",
          "Cache-Control": "no-cache",
        },
        signal: this.abortController.signal,
      });

      if (response.status !== 200 || !response.body) {
        this.scheduleReconnect();
        return;
      }

      this.reconnectAttempts = 0;
      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";

      try {
        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const events = buffer.split("\n\n");
          buffer = events.pop() || "";
          for (const raw of events) {
            this.parseAndDispatch(raw);
          }
        }
      } finally {
        reader.releaseLock();
      }

      if (!this.stopped) {
        this.scheduleReconnect();
      }
    } catch (error) {
      if (this.stopped || this.abortController?.signal.aborted) return;
      console.warn("[UIHostSSE] 连接或通知通道初始化失败:", error);
      this.scheduleReconnect();
    }
  }

  private async requestJSON<T>(path: string, init: RequestInit): Promise<T> {
    let lastMessage = "桌面通知接口不可用";
    for (let attempt = 0; attempt < 2; attempt += 1) {
      const response = await this.businessCore.fetch(path, init);
      let body: BusinessCoreEnvelope<T> | null = null;
      try {
        body = await response.json() as BusinessCoreEnvelope<T>;
      } catch (error) {
  console.error("[original-error]", error);
}
      if (response.ok && body?.code === 200 && body.data !== undefined) return body.data;
      lastMessage = body?.msg || `桌面通知接口返回 ${response.status}`;
      if (body?.code === 401 && attempt === 0) {
        getBackendSessionClient().invalidateSession();
        continue;
      }
      throw new Error(lastMessage);
    }
    throw new Error(lastMessage);
  }

  private async openEventStream(path: string, init: RequestInit): Promise<Response> {
    let lastMessage = "桌面通知事件流不可用";
    for (let attempt = 0; attempt < 2; attempt += 1) {
      const response = await this.businessCore.fetchLocal(path, init);
      const contentType = response.headers.get("content-type")?.toLowerCase() || "";
      if (response.ok && response.body && !contentType.includes("application/json")) return response;
      let body: BusinessCoreEnvelope<unknown> | null = null;
      if (contentType.includes("application/json")) {
        try {
          body = await response.json() as BusinessCoreEnvelope<unknown>;
        } catch (error) {
  console.error("[original-error]", error);
}
      }
      lastMessage = body?.msg || `桌面通知事件流返回 ${response.status}`;
      if (body?.code === 401 && attempt === 0) {
        getBackendSessionClient().invalidateSession();
        continue;
      }
      throw new Error(lastMessage);
    }
    throw new Error(lastMessage);
  }

  private parseAndDispatch(raw: string): void {
    let eventName = "message";
    let dataStr = "";
    for (const line of raw.split("\n")) {
      const trimmed = line.trimEnd();
      if (trimmed.startsWith("event:")) {
        eventName = trimmed.slice(6).trim();
      } else if (trimmed.startsWith("data:")) {
        dataStr += trimmed.slice(5).trim();
      }
    }
    if (!dataStr) return;
    let envelope: SSEEventEnvelope;
    try {
      envelope = JSON.parse(dataStr) as SSEEventEnvelope;
    } catch (error) {
  console.error("[original-error]", error);
return;
    }
    if (!this.shouldProcess(envelope)) return;
    if (eventName.startsWith("extension_") || eventName.startsWith("ui_")) {
      this.onExtensionChange?.(eventName, envelope.extensionId);
    }
    if (eventName.startsWith("ui_") &&
      !isHostCommandForLocal(normalizeHostAddress(envelope.payload), this.localIdentity())) {
      console.warn("[UIHostSSE] 忽略投往其他宿主的 UI 指令:", eventName);
      if (eventName === "ui_navigate") {
        void this.reportNavigation(envelope, "", "ui_navigate_ignored: command targets another host");
      }
      return;
    }
    switch (eventName) {
      case "scheduled_notification":
        this.handleScheduledNotification(envelope);
        break;
      case "ui_notify":
        this.handleNotify(envelope);
        break;
      case "ui_dialog":
        this.handleDialog(envelope);
        break;
      case "ui_navigate":
        this.handleNavigate(envelope);
        break;
      case "ui_overlay":
        void this.handleOverlay(envelope);
        break;
    }
  }

  private async reportNavigation(envelope: SSEEventEnvelope, route: string, error?: string): Promise<void> {
    const payload = envelope.payload || {};
    try {
      const identity = await getMeshIdentity();
      const deviceId = identity?.deviceId || "";
      if (!deviceId) return;
      await this.businessCore.fetch(`/api/devices/${deviceId}/sessions/self/extensions/ui/navigation-response`, {
        method: "POST",
        body: JSON.stringify({
          requestId: envelope.requestId,
          hostClientId: payload.hostClientId ?? "",
          hostSessionId: payload.hostSessionId ?? "",
          route,
          revision: Number(payload.revision ?? 0),
          error: error ?? null,
          executedAt: new Date().toISOString(),
        }),
      });
    } catch (error) {
      console.error("[original-error]", error);
    }
  }

  private shouldProcess(envelope: SSEEventEnvelope): boolean {
    if (!envelope.requestId) return false;
    if (this.isExpired(envelope.expiresAt)) return false;
    if (this.processedRequestIds.has(envelope.requestId)) return false;
    this.processedRequestIds.add(envelope.requestId);
    if (this.processedRequestIds.size > DEDUP_MAX_SIZE) {
      const first = this.processedRequestIds.values().next().value;
      if (first) this.processedRequestIds.delete(first);
    }
    return true;
  }

  private isExpired(expiresAt?: string): boolean {
    if (!expiresAt) return false;
    try {
      return new Date(expiresAt).getTime() < Date.now();
    } catch (error) {
  console.error("[original-error]", error);
return false;
    }
  }

  private handleNotify(envelope: SSEEventEnvelope): void {
    if (!envelope.payload) return;
    const title = (envelope.payload.title as string) || "通知";
    const body = (envelope.payload.body as string) || "";
    try {
      const notification = createDesktopNotification({
        requestId: envelope.requestId,
        type: String(envelope.payload.type || ""),
        title,
        body,
        conversationId: String(envelope.payload.conversationId || ""),
        sound: envelope.payload.sound !== false,
      });
      if (!notification) {
        console.warn("[UIHostSSE] 当前桌面环境不支持系统通知");
        return;
      }
      notification.show();
    } catch (error) {
      console.error("[original-error]", error);
    }
  }

  private handleScheduledNotification(envelope: SSEEventEnvelope): void {
    const payload = envelope.payload;
    if (!payload) return;
    const type = String(payload.type || "");
    if (type.startsWith("run.") && payload.phase !== "waiting_approval") return;
    const acknowledge = (state: string, error?: string) => {
      if (payload.ackable !== true) return;
      const path = '/api/notifications/scheduled/' + encodeURIComponent(envelope.requestId) + '/ack';
      void this.businessCore.fetch(path, { method: 'POST', body: JSON.stringify({ state, error }) })
        .then(async (response) => {
          if (!response.ok) throw new Error(`HTTP ${response.status}: ${await response.text()}`);
        })
        .catch((cause) => console.error("[original-error]", cause));
    };
    const reportFailure = (cause: unknown) => {
      console.warn("[UIHostSSE] 系统通知展示失败:", cause);
      const error = typeof cause === "string" && cause.trim()
        ? cause
        : inspect(cause, { depth: null, maxStringLength: null, maxArrayLength: null });
      acknowledge('display_failed', error);
      if (process.platform === 'darwin' && error.includes('UNErrorDomain') && !notificationPermissionDialogOpen) {
        const win = this.mainWindow();
        if (win && !win.isDestroyed()) {
          notificationPermissionDialogOpen = true;
          void dialog.showMessageBox(win, {
            type: 'warning',
            title: '系统通知未能显示',
            message: '请检查 macOS 通知权限和应用签名。',
            detail: error,
            buttons: ['打开通知设置', '关闭'],
            defaultId: 0,
            cancelId: 1,
          }).then(async ({ response }) => {
            if (response === 0) await shell.openExternal('x-apple.systempreferences:com.apple.Notifications-Settings.extension');
          }).catch((failure) => console.error('[original-error]', failure)).finally(() => {
            notificationPermissionDialogOpen = false;
          });
        }
      }
    };
    try {
      const notification = createDesktopNotification({
        requestId: envelope.requestId,
        type: String(payload.type || ""),
        title: String(payload.title || 'Amitia'),
        body: String(payload.body || ''),
        conversationId: String(payload.conversationId || ''),
        groupTitle: String(payload.characterName || payload.groupTitle || ''),
        sound: payload.sound !== false,
      });
      if (!notification) {
        reportFailure('当前桌面环境不支持系统通知（Notification.isSupported() = false）');
        return;
      }
      notification.on('show', () => acknowledge('displayed'));
      notification.on('failed', (_event, error) => {
        reportFailure(error);
      });
      notification.on('click', () => {
        acknowledge('clicked');
        const win = this.mainWindow();
        if (!win || win.isDestroyed()) return;
        win.show();
        win.focus();
        const conversation = String(payload.conversationId || '');
        const attentionId = String(payload.attentionId || '');
        const target = conversation
          ? '/chat?conversationId=' + encodeURIComponent(conversation) + '&characterId=' + encodeURIComponent(String(payload.characterId || '')) + '&ownerId=' + encodeURIComponent(String(payload.ownerId || '')) + (attentionId ? '&attentionId=' + encodeURIComponent(attentionId) : '')
          : attentionId
            ? '/reminders?attentionId=' + encodeURIComponent(attentionId)
            : '';
        if (target) win.webContents.send(IPC_CHANNELS.uiNavigate, target);
      });
      notification.show();
    } catch (error) {
      reportFailure(error);
    }
  }

  private async handleDialog(envelope: SSEEventEnvelope): Promise<void> {
    if (!envelope.payload) return;
    const dialogId = envelope.payload.dialogId as string;
    const message = (envelope.payload.message as string) || "";
    const buttons = (envelope.payload.buttons as string[]) || ["确定"];
    const win = this.mainWindow();
    const options = {
      type: severityMap[envelope.payload.severity as string] || "info" as const,
      title: "对话框",
      message,
      buttons,
      cancelId: buttons.length - 1,
    };
    let resultIndex = 0;
    try {
      const result = win && !win.isDestroyed()
        ? await dialog.showMessageBox(win, options)
        : await dialog.showMessageBox(options);
      resultIndex = result.response;
    } catch (error) {
  console.error("[original-error]", error);
resultIndex = buttons.length - 1;
    }
    const result = buttons[resultIndex] || "closed";
    void this.sendDialogResponse(dialogId, result);
  }

  private handleNavigate(envelope: SSEEventEnvelope): void {
    const payload = envelope.payload;
    if (!payload) return;
    const target = String(payload.target || "");
    if (!target) {
      void this.reportNavigation(envelope, "", "ui_navigate_invalid: missing target");
      return;
    }
    const win = this.mainWindow();
    if (!win || win.isDestroyed()) {
      void this.reportNavigation(envelope, target, "ui_navigate_failed: main window unavailable");
      return;
    }
    try {
      win.webContents.send(IPC_CHANNELS.uiNavigate, target);
      void this.reportNavigation(envelope, target);
    } catch (error) {
      console.error("[original-error]", error);
      void this.reportNavigation(envelope, target, error instanceof Error ? error.message : String(error));
    }
  }

  private async handleOverlay(envelope: SSEEventEnvelope): Promise<void> {
    const payload = envelope.payload || {};
    const requestId = String(payload.requestId || envelope.requestId || "");
    const operation = String(payload.operation || "");
    const hostClientId = String(payload.hostClientId || this.localIdentity().hostClientId);
    const hostSessionId = String(payload.hostSessionId || this.hostSessionId || "");
    const overlayHost = this.overlayHost?.();
    if (!overlayHost) {
      await this.reportOverlayResponse(requestId, hostClientId, hostSessionId, undefined, "overlay host unavailable");
      return;
    }
    try {
      let result: unknown;
      switch (operation) {
        case "open":
          result = await overlayHost.open({
            ...(payload as unknown as OverlaySpec),
            extensionId: envelope.extensionId,
          });
          break;
        case "update":
          result = await overlayHost.update({
            ...(payload as unknown as Partial<OverlaySpec> & { overlayId: string }),
            extensionId: envelope.extensionId,
          });
          break;
        case "close":
          result = overlayHost.close(String(payload.overlayId || ""), envelope.extensionId);
          break;
        case "list":
          result = { overlays: overlayHost.list() };
          break;
        default:
          throw new Error(`unsupported overlay operation: ${operation}`);
      }
      await this.reportOverlayResponse(requestId, hostClientId, hostSessionId, result);
    } catch (error) {
      await this.reportOverlayResponse(
        requestId,
        hostClientId,
        hostSessionId,
        undefined,
        error instanceof Error ? error.message : String(error),
      );
    }
  }

  private async reportOverlayResponse(
    requestId: string,
    hostClientId: string,
    hostSessionId: string,
    data?: unknown,
    error?: string,
  ): Promise<void> {
    if (!requestId) return;
    await this.businessCore.fetch("/api/extensions/ui/overlay-response", {
      method: "POST",
      body: JSON.stringify({
        requestId,
        hostClientId,
        hostSessionId,
        data: data ?? {},
        error: error ?? "",
      }),
    }).catch((err) => {
      console.error("[original-error]", err);
    });
  }

  private async sendDialogResponse(dialogId: string, result: string): Promise<void> {
    await this.businessCore.fetch(
      "/api/extensions/ui/dialog-response",
      {
        method: "POST",
        body: JSON.stringify({ dialogId, result }),
      },
    ).catch((error) => {
  console.error("[original-error]", error);
});
  }

  private getReconnectDelay(): number {
    const delay = Math.min(
      BASE_RECONNECT_MS * Math.pow(2, this.reconnectAttempts),
      MAX_RECONNECT_MS,
    );
    return delay + Math.random() * 500;
  }

  private scheduleReconnect(): void {
    if (this.stopped) return;
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
    }
    if (this.reconnectAttempts >= MAX_RETRIES) {
      this.reconnectAttempts = 0;
      this.reconnectTimer = setTimeout(() => {
        void this.connect();
      }, MAX_RECONNECT_MS);
      return;
    }
    const delay = this.getReconnectDelay();
    this.reconnectAttempts++;
    this.reconnectTimer = setTimeout(() => {
      void this.connect();
    }, delay);
  }
}
