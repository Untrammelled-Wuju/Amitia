import { BrowserWindow, screen } from "electron";

export interface OverlayBounds {
  x?: number;
  y?: number;
  width?: number;
  height?: number;
}

export interface OverlaySpec {
  overlayId: string;
  extensionId?: string;
  title?: string;
  url?: string;
  bounds?: OverlayBounds;
  opacity?: number;
  alwaysOnTop?: boolean;
  clickThrough?: boolean;
  draggable?: boolean;
  focusable?: boolean;
  visible?: boolean;
}

export interface OverlayState {
  overlayId: string;
  extensionId?: string;
  title?: string;
  url?: string;
  bounds: Required<OverlayBounds>;
  opacity: number;
  alwaysOnTop: boolean;
  clickThrough: boolean;
  visible: boolean;
}

interface OverlayEntry {
  spec: OverlaySpec;
  window: BrowserWindow;
  bounds: Required<OverlayBounds>;
  opacity: number;
  alwaysOnTop: boolean;
  clickThrough: boolean;
}

const DEFAULT_WIDTH = 360;
const DEFAULT_HEIGHT = 420;
const MIN_WIDTH = 120;
const MIN_HEIGHT = 120;

export class OverlayHostManager {
  private readonly overlays = new Map<string, OverlayEntry>();
  private readonly mainWindow: BrowserWindow;

  constructor(mainWindow: BrowserWindow) {
    this.mainWindow = mainWindow;
  }

  private overlayKey(overlayId: string, extensionId?: string): string {
    const id = overlayId.trim();
    const ext = (extensionId || "").trim();
    return ext ? `${ext}:${id}` : id;
  }

  private validateOverlayUrl(rawUrl?: string): string {
    if (!rawUrl || !rawUrl.trim()) {
      return "";
    }
    let parsed: URL;
    try {
      parsed = new URL(rawUrl);
    } catch (error) {
      throw new Error(`invalid overlay URL: ${error instanceof Error ? error.message : String(error)}`);
    }
    const allowedProtocol =
      parsed.protocol === "http:" ||
      parsed.protocol === "https:" ||
      parsed.protocol === "app:";
    if (!allowedProtocol) {
      throw new Error(`unsupported overlay URL protocol: ${parsed.protocol}`);
    }
    if (
      (parsed.protocol === "http:" || parsed.protocol === "https:") &&
      parsed.hostname !== "127.0.0.1" &&
      parsed.hostname !== "localhost"
    ) {
      throw new Error(`overlay URL host must be loopback: ${parsed.hostname}`);
    }
    return parsed.toString();
  }

  private resolveInitialBounds(bounds?: OverlayBounds): Required<OverlayBounds> {
    const workArea = screen.getPrimaryDisplay().workArea;
    const width = Math.max(MIN_WIDTH, Math.round(bounds?.width ?? DEFAULT_WIDTH));
    const height = Math.max(MIN_HEIGHT, Math.round(bounds?.height ?? DEFAULT_HEIGHT));
    const x =
      typeof bounds?.x === "number"
        ? Math.round(bounds.x)
        : workArea.x + workArea.width - width - 24;
    const y =
      typeof bounds?.y === "number"
        ? Math.round(bounds.y)
        : workArea.y + workArea.height - height - 24;
    return { x, y, width, height };
  }

  private toState(entry: OverlayEntry): OverlayState {
    const actualBounds = entry.window.isDestroyed() ? entry.bounds : entry.window.getBounds();
    return {
      overlayId: entry.spec.overlayId,
      extensionId: entry.spec.extensionId,
      title: entry.spec.title,
      url: entry.spec.url,
      bounds: {
        x: actualBounds.x,
        y: actualBounds.y,
        width: actualBounds.width,
        height: actualBounds.height,
      },
      opacity: entry.opacity,
      alwaysOnTop: entry.alwaysOnTop,
      clickThrough: entry.clickThrough,
      visible: !entry.window.isDestroyed() && entry.window.isVisible(),
    };
  }

  async open(spec: OverlaySpec): Promise<OverlayState> {
    if (!spec || typeof spec.overlayId !== "string" || !spec.overlayId.trim()) {
      throw new Error("overlayId is required");
    }
    const key = this.overlayKey(spec.overlayId, spec.extensionId);
    const existing = this.overlays.get(key);
    if (existing && !existing.window.isDestroyed()) {
      return this.update(spec);
    }

    const safeUrl = this.validateOverlayUrl(spec.url);
    const bounds = this.resolveInitialBounds(spec.bounds);
    const alwaysOnTop = spec.alwaysOnTop !== false;
    const opacity = typeof spec.opacity === "number" ? Math.min(1, Math.max(0.05, spec.opacity)) : 1;
    const clickThrough = Boolean(spec.clickThrough);

    const win = new BrowserWindow({
      x: bounds.x,
      y: bounds.y,
      width: bounds.width,
      height: bounds.height,
      transparent: true,
      frame: false,
      resizable: true,
      hasShadow: false,
      skipTaskbar: true,
      alwaysOnTop,
      focusable: spec.focusable !== false,
      show: spec.visible !== false,
      title: spec.title || spec.overlayId,
      webPreferences: {
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: true,
        backgroundThrottling: false,
      },
    });
    win.setOpacity(opacity);
    if (clickThrough) {
      win.setIgnoreMouseEvents(true, { forward: true });
    }
    const entry: OverlayEntry = {
      spec: { ...spec, url: safeUrl },
      window: win,
      bounds,
      opacity,
      alwaysOnTop,
      clickThrough,
    };
    this.overlays.set(key, entry);
    win.on("closed", () => {
      if (this.overlays.get(key)?.window === win) {
        this.overlays.delete(key);
      }
    });
    if (safeUrl) {
      await win.loadURL(safeUrl);
    }
    return this.toState(entry);
  }

  async update(patch: Partial<OverlaySpec> & { overlayId: string }): Promise<OverlayState> {
    if (!patch || typeof patch.overlayId !== "string" || !patch.overlayId.trim()) {
      throw new Error("overlayId is required");
    }
    const key = this.overlayKey(patch.overlayId, patch.extensionId);
    const entry = this.overlays.get(key) ?? this.findEntryByOverlayId(patch.overlayId);
    if (!entry || entry.window.isDestroyed()) {
      throw new Error(`overlay ${patch.overlayId} not found`);
    }
    if (patch.bounds) {
      const current = entry.window.getBounds();
      const next = {
        x: typeof patch.bounds.x === "number" ? Math.round(patch.bounds.x) : current.x,
        y: typeof patch.bounds.y === "number" ? Math.round(patch.bounds.y) : current.y,
        width: typeof patch.bounds.width === "number" ? Math.max(MIN_WIDTH, Math.round(patch.bounds.width)) : current.width,
        height: typeof patch.bounds.height === "number" ? Math.max(MIN_HEIGHT, Math.round(patch.bounds.height)) : current.height,
      };
      entry.window.setBounds(next);
      entry.bounds = next;
    }
    if (typeof patch.opacity === "number") {
      entry.opacity = Math.min(1, Math.max(0.05, patch.opacity));
      entry.window.setOpacity(entry.opacity);
    }
    if (typeof patch.alwaysOnTop === "boolean") {
      entry.alwaysOnTop = patch.alwaysOnTop;
      entry.window.setAlwaysOnTop(entry.alwaysOnTop);
    }
    if (typeof patch.clickThrough === "boolean") {
      entry.clickThrough = patch.clickThrough;
      entry.window.setIgnoreMouseEvents(entry.clickThrough, { forward: entry.clickThrough });
    }
    if (typeof patch.focusable === "boolean") {
      entry.window.setFocusable(patch.focusable);
    }
    if (typeof patch.visible === "boolean") {
      if (patch.visible) {
        entry.window.showInactive();
      } else {
        entry.window.hide();
      }
    }
    if (patch.title) {
      entry.window.setTitle(patch.title);
      entry.spec = { ...entry.spec, title: patch.title };
    }
    if (patch.url && patch.url !== entry.spec.url) {
      const safeUrl = this.validateOverlayUrl(patch.url);
      entry.spec = { ...entry.spec, url: safeUrl };
      if (safeUrl) {
        await entry.window.loadURL(safeUrl);
      }
    }
    return this.toState(entry);
  }

  private findEntryByOverlayId(overlayId: string): OverlayEntry | undefined {
    for (const entry of this.overlays.values()) {
      if (entry.spec.overlayId === overlayId) {
        return entry;
      }
    }
    return undefined;
  }

  close(overlayId: string, extensionId?: string): { closed: boolean } {
    const key = this.overlayKey(overlayId, extensionId);
    let entry = this.overlays.get(key);
    let resolvedKey = key;
    if (!entry) {
      for (const [candidateKey, candidate] of this.overlays.entries()) {
        if (candidate.spec.overlayId === overlayId) {
          entry = candidate;
          resolvedKey = candidateKey;
          break;
        }
      }
    }
    if (!entry) {
      return { closed: false };
    }
    this.overlays.delete(resolvedKey);
    if (!entry.window.isDestroyed()) {
      entry.window.close();
    }
    return { closed: true };
  }

  list(): OverlayState[] {
    const states: OverlayState[] = [];
    for (const [key, entry] of this.overlays.entries()) {
      if (entry.window.isDestroyed()) {
        this.overlays.delete(key);
        continue;
      }
      states.push(this.toState(entry));
    }
    return states;
  }

  broadcastConversationEvent(payload: unknown): void {
    const targets: BrowserWindow[] = [];
    if (!this.mainWindow.isDestroyed()) {
      targets.push(this.mainWindow);
    }
    for (const entry of this.overlays.values()) {
      if (!entry.window.isDestroyed()) {
        targets.push(entry.window);
      }
    }
    for (const target of targets) {
      target.webContents.send("amitia:conversation:runtime-event", payload);
    }
  }

  cleanup(): void {
    for (const entry of this.overlays.values()) {
      if (!entry.window.isDestroyed()) {
        entry.window.destroy();
      }
    }
    this.overlays.clear();
  }
}
