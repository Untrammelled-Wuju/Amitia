import { describe, expect, it } from "vitest";
import {
  cancelledRuntimeRequest,
  containPluginFailure,
  detectRuntimeProfile,
  duplicateRuntimeRequest,
  electronWindowOptions,
  validateElectronOptions,
  webviewAllowed,
} from "../ui-runtime/runtimeProfile";

describe("Web 与 Electron 运行时差异", () => {
  it("UA 命中 Electron", () => {
    expect(detectRuntimeProfile({ userAgent: "Mozilla/5.0 Electron/43.0" })).toBe("electron");
  });

  it("renderer 进程按 Electron 处理", () => {
    expect(detectRuntimeProfile({ processType: "renderer" })).toBe("electron");
  });

  it("普通浏览器按 web 处理", () => {
    expect(detectRuntimeProfile({ userAgent: "Mozilla/5.0 Chrome/130" })).toBe("web");
  });

  it("默认窗口选项保持隔离", () => {
    expect(electronWindowOptions({ processType: "renderer" })).toEqual({
      nodeIntegration: false,
      contextIsolation: true,
      sandbox: true,
      webviewTag: false,
    });
  });

  it("只有授权且启用标签才打开 webview", () => {
    expect(electronWindowOptions({ processType: "renderer", hasWebviewTag: true, permissions: ["webview"] }).webviewTag).toBe(true);
    expect(electronWindowOptions({ processType: "renderer", hasWebviewTag: true, permissions: [] }).webviewTag).toBe(false);
  });

  it("危险窗口选项被拒绝", () => {
    expect(validateElectronOptions({ nodeIntegration: true, contextIsolation: true, sandbox: true, webviewTag: false })).toContain("nodeIntegration must stay disabled");
    expect(validateElectronOptions({ nodeIntegration: false, contextIsolation: false, sandbox: true, webviewTag: false })).toContain("contextIsolation must stay enabled");
    expect(validateElectronOptions({ nodeIntegration: false, contextIsolation: true, sandbox: false, webviewTag: false })).toContain("sandbox must stay enabled");
    expect(validateElectronOptions(electronWindowOptions({ processType: "renderer" }))).toEqual([]);
  });

  it("插件异常不会带走 Electron 宿主", () => {
    const boom = new Error("plugin crashed");
    const result = containPluginFailure("electron", boom);
    expect(result).toEqual({ profile: "electron", contained: true, hostAlive: true, error: boom });
    expect(result.error).toBe(boom);
  });

  it("Web 宿主同样只隔离当前插件", () => {
    expect(containPluginFailure("web", new Error("x")).hostAlive).toBe(true);
  });

  it("webview 权限按运行时与事实共同判断", () => {
    expect(webviewAllowed({ processType: "renderer", hasWebviewTag: true, permissions: ["webview"] })).toBe(true);
    expect(webviewAllowed({ processType: "renderer", hasWebviewTag: true, permissions: [] })).toBe(false);
    expect(webviewAllowed({ userAgent: "Chrome", permissions: ["webview"] })).toBe(false);
  });

  it("重复与取消请求可判定", () => {
    const seen = new Set<string>();
    expect(duplicateRuntimeRequest(seen, "req-1")).toBe(false);
    expect(duplicateRuntimeRequest(seen, "req-1")).toBe(true);
    expect(() => duplicateRuntimeRequest(seen, " ")).toThrow(/empty/);
    expect(cancelledRuntimeRequest("req-2", ["req-2"])).toBe(true);
    expect(cancelledRuntimeRequest("req-3", ["req-2"])).toBe(false);
  });
});
