import { describe, expect, it } from "vitest";
import { mkdirSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { routeManifest } from "../ui-runtime/uiCompileBoundary";

function manifest() {
  return routeManifest();
}

describe("Web 路由枚举与扩展点清单", () => {
  it("全部路由声明 91 条", () => {
    expect(manifest()).toHaveLength(91);
  });

  it("路径唯一", () => {
    const paths = manifest().map((row) => row.path);
    expect(new Set(paths).size).toBe(paths.length);
  });

  it("所有枚举路由都属于原生边界", () => {
    expect(manifest().every((row) => row.boundary === "native_compiled")).toBe(true);
  });

  it("唯一动态扩展点是扩展中心根", () => {
    const entries = manifest().filter((row) => row.extensionEntry);
    expect(entries).toHaveLength(2);
    expect(entries.map((row) => row.path)).toEqual(["/extensions", "/extension/page/:pageId"]);
    expect(entries[0].allowsExtensionChildren).toBe(true);
  });

  it("27 条 coreSurface 路由被标记", () => {
    expect(manifest().filter((row) => row.coreSurface)).toHaveLength(27);
  });

  it("13 条纯重定向保留", () => {
    expect(manifest().filter((row) => row.redirectOnly)).toHaveLength(13);
  });

  it("没有路由被误标为 Provider 边界", () => {
    expect(manifest().some((row) => row.boundary === "provider_module")).toBe(false);
  });

  it("路径全部以斜杠开头且无查询串", () => {
    const rows = manifest();
    expect(rows.every((row) => row.path.startsWith("/"))).toBe(true);
    expect(rows.every((row) => !row.path.includes("?") && !row.path.includes("#"))).toBe(true);
  });

  it("重复调用结果稳定", () => {
    expect(JSON.stringify(manifest())).toBe(JSON.stringify(manifest()));
  });

  it("清单落盘为可审计工件", () => {
    const rows = manifest();
    const target = resolve(process.cwd(), "..", "artifacts", "rsi", "m10-s09");
    mkdirSync(target, { recursive: true });
    writeFileSync(
      resolve(target, "routes.json"),
      `${JSON.stringify({ schemaVersion: 1, total: rows.length, extensionEntries: rows.filter((row) => row.extensionEntry).length, rows }, null, 2)}\n`
    );
    expect(rows.filter((row) => row.coreSurface).length).toBe(27);
  });
});
