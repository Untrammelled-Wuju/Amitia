import { contextBridge, ipcRenderer, webUtils } from "electron";
import { IPC_CHANNELS } from "../shared/ipc";
import type {
  AgentSkillDirectorySelection,
  DesktopClientError,
  DeploymentModeConfig,
  DesktopEnvironment,
  ExtensionPackageSelection,
  RuntimeStatus,
  SaveConversationAttachmentRequest,
  SaveExtensionPackageRequest,
  LocalVoiceASRFinalEvent,
  DirectoryListing,
  WorkspaceDirectorySelection,
} from "../shared/types";

const api = {
  getEnvironment(): Promise<DesktopEnvironment> {
    return ipcRenderer.invoke(IPC_CHANNELS.getEnvironment);
  },
  getDeploymentConfig(): Promise<DeploymentModeConfig> {
    return ipcRenderer.invoke(IPC_CHANNELS.getDeploymentConfig);
  },
  getRuntimeEndpoint(): Promise<unknown> {
    return ipcRenderer.invoke(IPC_CHANNELS.getRuntimeEndpoint);
  },
  onRuntimeEndpointChanged(callback: () => void): () => void {
    const listener = () => callback();
    ipcRenderer.on(IPC_CHANNELS.runtimeEndpointChanged, listener);
    return () => ipcRenderer.removeListener(IPC_CHANNELS.runtimeEndpointChanged, listener);
  },
  saveDeploymentConfig(
    config: DeploymentModeConfig,
  ): Promise<DeploymentModeConfig> {
    return ipcRenderer.invoke(IPC_CHANNELS.saveDeploymentConfig, config);
  },
  getRuntimeStatus(): Promise<RuntimeStatus> {
    return ipcRenderer.invoke(IPC_CHANNELS.getRuntimeStatus);
  },
  restartRuntime(): Promise<RuntimeStatus> {
    return ipcRenderer.invoke(IPC_CHANNELS.restartRuntime);
  },
  openLogsDirectory(): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.openLogsDirectory);
  },
  selectAgentSkillDirectory(): Promise<AgentSkillDirectorySelection | null> {
    return ipcRenderer.invoke(IPC_CHANNELS.selectAgentSkillDirectory);
  },
  selectDirectory(): Promise<string | null> {
    return ipcRenderer.invoke(IPC_CHANNELS.selectDirectory);
  },
  selectMCPRoot(): Promise<{ path: string; name: string } | null> {
    return ipcRenderer.invoke(IPC_CHANNELS.selectMCPRoot);
  },
  selectWorkspaceDirectory(): Promise<WorkspaceDirectorySelection | null> {
    return ipcRenderer.invoke(IPC_CHANNELS.selectWorkspaceDirectory);
  },
  listWorkspaceDirectory(path?: string): Promise<DirectoryListing> {
    return ipcRenderer.invoke(IPC_CHANNELS.listWorkspaceDirectory, path);
  },
  createWorkspaceDirectory(path: string, name: string): Promise<string> {
    return ipcRenderer.invoke(IPC_CHANNELS.createWorkspaceDirectory, path, name);
  },
  getPathForFile(file: File): string {
    return webUtils.getPathForFile(file);
  },
  openPath(path: string): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.openPath, path);
  },
  selectExtensionPackage(): Promise<ExtensionPackageSelection | null> {
    return ipcRenderer.invoke(IPC_CHANNELS.selectExtensionPackage);
  },
  saveExtensionPackage(
    request: SaveExtensionPackageRequest,
  ): Promise<{ saved: boolean; fileName?: string }> {
    return ipcRenderer.invoke(IPC_CHANNELS.saveExtensionPackage, request);
  },
  saveConversationAttachment(
    request: SaveConversationAttachmentRequest,
  ): Promise<{ saved: boolean; fileName?: string }> {
    return ipcRenderer.invoke(IPC_CHANNELS.saveConversationAttachment, request);
  },
  minimizeWindow(): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.minimizeWindow);
  },
  toggleMaximizeWindow(): Promise<boolean> {
    return ipcRenderer.invoke(IPC_CHANNELS.toggleMaximizeWindow);
  },
  getAutoLaunch(): Promise<boolean> {
    return ipcRenderer.invoke(IPC_CHANNELS.getAutoLaunch);
  },
  setAutoLaunch(enabled: boolean): Promise<boolean> {
    return ipcRenderer.invoke(IPC_CHANNELS.setAutoLaunch, enabled);
  },
  onAutoLaunchChanged(callback: (enabled: boolean) => void): () => void {
    const listener = (_event: Electron.IpcRendererEvent, enabled: boolean) =>
      callback(enabled);
    ipcRenderer.on(IPC_CHANNELS.autoLaunchChanged, listener);
    return () =>
      ipcRenderer.removeListener(IPC_CHANNELS.autoLaunchChanged, listener);
  },
  closeWindow(): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.closeWindow);
  },
  quitApp(): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.quitApp);
  },
  zoomIn(): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.zoomIn);
  },
  zoomOut(): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.zoomOut);
  },
  zoomReset(): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.zoomReset);
  },
  getZoomFactor(): Promise<number> {
    return ipcRenderer.invoke(IPC_CHANNELS.getZoomFactor);
  },
  writeClipboardText(text: string): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.clipboardWriteText, text);
  },
  readClipboardText(): Promise<string> {
    return ipcRenderer.invoke(IPC_CHANNELS.clipboardReadText);
  },
  overlay: {
    open(spec: {
      overlayId: string;
      extensionId?: string;
      title?: string;
      url?: string;
      bounds?: { x?: number; y?: number; width?: number; height?: number };
      opacity?: number;
      alwaysOnTop?: boolean;
      clickThrough?: boolean;
      draggable?: boolean;
      focusable?: boolean;
      visible?: boolean;
    }): Promise<unknown> {
      return ipcRenderer.invoke(IPC_CHANNELS.overlayOpen, spec);
    },
    update(patch: {
      overlayId: string;
      extensionId?: string;
      title?: string;
      url?: string;
      bounds?: { x?: number; y?: number; width?: number; height?: number };
      opacity?: number;
      alwaysOnTop?: boolean;
      clickThrough?: boolean;
      draggable?: boolean;
      focusable?: boolean;
      visible?: boolean;
    }): Promise<unknown> {
      return ipcRenderer.invoke(IPC_CHANNELS.overlayUpdate, patch);
    },
    close(overlayId: string, extensionId?: string): Promise<{ closed: boolean }> {
      return ipcRenderer.invoke(IPC_CHANNELS.overlayClose, { overlayId, extensionId });
    },
    list(): Promise<{ overlays: unknown[] }> {
      return ipcRenderer.invoke(IPC_CHANNELS.overlayList);
    },
  },
  emitConversationEvent(payload: {
    eventType: string;
    phase: "listening" | "thinking" | "speaking" | "completed" | "failed";
    conversationId?: string;
    characterId?: string;
    turnId?: string;
    error?: string;
    timestamp?: string;
  }): void {
    ipcRenderer.send(IPC_CHANNELS.conversationRuntimeEvent, payload);
  },
  onConversationEvent(callback: (payload: unknown) => void): () => void {
    const listener = (_event: Electron.IpcRendererEvent, payload: unknown) => callback(payload);
    ipcRenderer.on(IPC_CHANNELS.conversationRuntimeEvent, listener);
    return () => ipcRenderer.removeListener(IPC_CHANNELS.conversationRuntimeEvent, listener);
  },
  async getBackendAuthHeaders(target: "local" | "business" = "business"): Promise<Record<string, string>> {
    try {
      return await ipcRenderer.invoke(IPC_CHANNELS.getBackendAuthHeaders, target);
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      if (
        message.includes("Amitia Core 正在启动或重启") ||
        message.includes("ECONNREFUSED") ||
        message.includes("ECONNRESET") ||
        message.includes("EPIPE")
      ) {
        throw new Error("Amitia Core 正在启动或重启，请稍后重试");
      }
      throw error;
    }
  },
  async invalidateBackendSession(): Promise<void> {
    await ipcRenderer.invoke(IPC_CHANNELS.invalidateBackendSession);
  },
  getClientDiagnostics(): Promise<DesktopClientError[]> {
    return ipcRenderer.invoke(IPC_CHANNELS.getClientDiagnostics);
  },
  clearClientDiagnostics(): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.clearClientDiagnostics);
  },
  publishLocalVoiceASRFinal(event: LocalVoiceASRFinalEvent): Promise<{ accepted: boolean; eventId: string; eventType: string }> {
    return ipcRenderer.invoke(IPC_CHANNELS.publishLocalVoiceASRFinal, event);
  },
  getMeshIdentity(): Promise<{ deviceId: string; runtimeId: string; platform: string } | null> {
    return ipcRenderer.invoke(IPC_CHANNELS.meshGetIdentity);
  },
  getMeshStatus(): Promise<{ state: string; cloudBaseUrl: string; deviceId: string; runtimeId: string; runtimeSessionId: string } | null> {
    return ipcRenderer.invoke(IPC_CHANNELS.meshGetStatus);
  },
  getMeshPairingStatus(cloudBaseUrl: string): Promise<{ spaceId: string; trustedDeviceCount: number; firstDeviceSetupRequired: boolean }> {
    return ipcRenderer.invoke(IPC_CHANNELS.meshPairingStatus, cloudBaseUrl);
  },
  createMeshPairingOffer(cloudBaseUrl: string, ttlSeconds = 600): Promise<{ offerId: string; offerToken: string; qrPayload: string; expiresAt: string }> {
    return ipcRenderer.invoke(IPC_CHANNELS.meshCreatePairingOffer, cloudBaseUrl, ttlSeconds);
  },
  provisionMesh(cloudBaseUrl: string, pairing?: { offerToken?: string; setupCode?: string }): Promise<{ ok: boolean }> {
    return ipcRenderer.invoke(IPC_CHANNELS.meshProvision, cloudBaseUrl, pairing);
  },
  deprovisionMesh(): Promise<{ ok: boolean }> {
    return ipcRenderer.invoke(IPC_CHANNELS.meshDeprovision);
  },
  onUINavigate(callback: (target: string) => void): () => void {
    const listener = (
      _event: Electron.IpcRendererEvent,
      target: string,
    ) => callback(target);
    ipcRenderer.on(IPC_CHANNELS.uiNavigate, listener);
    return () =>
      ipcRenderer.removeListener(IPC_CHANNELS.uiNavigate, listener);
  },
  onUIStyleCommand(callback: (data: string) => void): () => void {
    const listener = (
      _event: Electron.IpcRendererEvent,
      data: string,
    ) => callback(data);
    ipcRenderer.on(IPC_CHANNELS.uiStyleCommand, listener);
    return () =>
      ipcRenderer.removeListener(IPC_CHANNELS.uiStyleCommand, listener);
  },
  acquireExternalWebUI(request: unknown): Promise<unknown> {
    return ipcRenderer.invoke(IPC_CHANNELS.externalWebUIAcquire, request);
  },
  releaseExternalWebUI(lease: string): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.externalWebUIRelease, lease);
  },
  clearExternalWebUI(request: unknown): Promise<void> {
    return ipcRenderer.invoke(IPC_CHANNELS.externalWebUIClear, request);
  },
  onRuntimeStatusChanged(
    callback: (status: RuntimeStatus) => void,
  ): () => void {
    const listener = (
      _event: Electron.IpcRendererEvent,
      status: RuntimeStatus,
    ) => callback(status);
    ipcRenderer.on(IPC_CHANNELS.runtimeStatusChanged, listener);
    return () =>
      ipcRenderer.removeListener(IPC_CHANNELS.runtimeStatusChanged, listener);
  },
  getDataDir(): Promise<string> {
    return ipcRenderer.invoke("app:get-data-dir");
  },
  getVersion(): Promise<string> {
    return ipcRenderer.invoke("app:get-version");
  },
  checkUpdate(): Promise<unknown> {
    return ipcRenderer.invoke("update:check-on-startup");
  },
  checkNow(): Promise<unknown> {
    return ipcRenderer.invoke("update:check-now");
  },
  downloadUpdate(): Promise<void> {
    return ipcRenderer.invoke("update:download");
  },
  startDownload(): Promise<void> {
    return ipcRenderer.invoke("update:start-download");
  },
  skipVersion(): Promise<void> {
    return ipcRenderer.invoke("update:skip-version");
  },
  restartNow(): Promise<void> {
    return ipcRenderer.invoke("update:restart-now");
  },
  restartLater(): Promise<void> {
    return ipcRenderer.invoke("update:restart-later");
  },
  installUpdateNow(): Promise<void> {
    return ipcRenderer.invoke("update:install-now");
  },
  cancelAndEnter(): Promise<void> {
    return ipcRenderer.invoke("update:cancel-and-enter");
  },
  getCurrentVersion(): Promise<string> {
    return ipcRenderer.invoke("update:get-current-version");
  },
  getPendingUpdate(): Promise<{
    version: string;
    releaseDate?: string;
    releaseNotes?: unknown;
    updateTitle?: unknown;
    highlights?: unknown;
    size?: number;
    channel?: string;
    currentVersion: string;
  } | null> {
    return ipcRenderer.invoke("update:get-pending");
  },
  getUpdateChannel(): Promise<{ allowBetaChannel: boolean }> {
    return ipcRenderer.invoke("update:get-channel");
  },
  setUpdateChannel(
    allowBetaChannel: boolean,
  ): Promise<{ allowBetaChannel: boolean }> {
    return ipcRenderer.invoke("update:set-channel", allowBetaChannel);
  },
  openGiteeRelease(): Promise<void> {
    return ipcRenderer.invoke("update:open-gitee-release");
  },
  getReleaseNotes(): Promise<string> {
    return ipcRenderer.invoke("release-notes:get");
  },
  onUpdateChecking(callback: () => void): () => void {
    ipcRenderer.on("update:checking", callback);
    return () => ipcRenderer.removeListener("update:checking", callback);
  },
  onUpdateAvailable(
    callback: (_event: Electron.IpcRendererEvent, data: unknown) => void,
  ): () => void {
    ipcRenderer.on("update:available", callback);
    return () => ipcRenderer.removeListener("update:available", callback);
  },
  onUpdateNotAvailable(callback: () => void): () => void {
    ipcRenderer.on("update:not-available", callback);
    return () => ipcRenderer.removeListener("update:not-available", callback);
  },
  onUpdateDownloadProgress(
    callback: (_event: Electron.IpcRendererEvent, data: unknown) => void,
  ): () => void {
    ipcRenderer.on("update:download-progress", callback);
    return () =>
      ipcRenderer.removeListener("update:download-progress", callback);
  },
  onUpdateDownloaded(
    callback: (_event: Electron.IpcRendererEvent, data: unknown) => void,
  ): () => void {
    ipcRenderer.on("update:downloaded", callback);
    return () => ipcRenderer.removeListener("update:downloaded", callback);
  },
  onUpdateError(
    callback: (_event: Electron.IpcRendererEvent, data: unknown) => void,
  ): () => void {
    ipcRenderer.on("update:error", callback);
    return () => ipcRenderer.removeListener("update:error", callback);
  },
};

contextBridge.exposeInMainWorld("amitiaDesktop", api);

contextBridge.exposeInMainWorld("electronWindowApi", {
  platform: process.platform,
  getWindowState: () => ipcRenderer.invoke(IPC_CHANNELS.getWindowState),
  toggleFullscreen: () => ipcRenderer.invoke(IPC_CHANNELS.toggleFullscreen),
  syncCaptionColors: (colors: { color: string; symbolColor: string }) => ipcRenderer.invoke(IPC_CHANNELS.syncCaptionColors, colors),
  onWindowStateChanged: (callback: (state: { fullscreen: boolean; maximized: boolean }) => void) => {
    const listener = (_event: Electron.IpcRendererEvent, state: { fullscreen: boolean; maximized: boolean }) => callback(state);
    ipcRenderer.on(IPC_CHANNELS.windowStateChanged, listener);
    return () => ipcRenderer.removeListener(IPC_CHANNELS.windowStateChanged, listener);
  },
  minimize: (windowType: string = "main") => {
    if (windowType === "main") {
      return ipcRenderer.invoke("window-minimize", "main");
    }
    return ipcRenderer.invoke("window-minimize", "child");
  },
  toggleMaximize: () => ipcRenderer.invoke("window-toggle-maximize"),
  close: (windowType: string = "main") => {
    if (windowType === "main") {
      return ipcRenderer.invoke("window-close", "main");
    }
    return ipcRenderer.invoke("window-close", "child");
  },
  editCommand: (command: "undo" | "redo" | "cut" | "copy" | "paste" | "selectAll" | "delete") => {
    return ipcRenderer.invoke(IPC_CHANNELS.editCommand, command);
  },
  isMaximized: () => ipcRenderer.invoke("window-is-maximized"),
  getWindowType: () => ipcRenderer.invoke("get-window-type"),
});
