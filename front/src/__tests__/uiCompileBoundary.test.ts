import { describe, expect, it } from "vitest";
import {
  DYNAMIC_STYLE_PATCH_KEYS,
  DYNAMIC_STYLE_RULE_FIELDS,
  PROVIDER_ENTRY_BOUNDARIES,
  SCHEMA_NODE_FIELDS,
  boundaryMatrix,
  classifyEntryType,
  classifyPath,
  isNativeBuiltinPath,
  validateBoundaryClaim,
  validateSchemaNode,
  validateStylePatchKeys,
  validateStyleRuleFields,
} from "../ui-runtime/uiCompileBoundary";

describe("Web 编译边界盘点", () => {
  it("原生路由声明与命名路由数量固定", () => {
    const matrix = boundaryMatrix();
    expect(matrix.nativeDeclarations).toBe(83);
    expect(matrix.nativeRoutes).toBe(70);
    expect(matrix.nativeRedirects).toBe(10);
  });

  it("coreSurface 路由全部可见", () => {
    expect(boundaryMatrix().coreSurfaceRoutes).toBe(21);
  });

  it("只有扩展中心允许 Provider 子路由", () => {
    expect(boundaryMatrix().openRouteRoots).toBe(1);
    expect(boundaryMatrix().coreRouteRoots).toBe(6);
  });

  it("Schema 节点类型与字段白名单固定", () => {
    expect(boundaryMatrix().schemaNodeTypes).toBe(35);
    expect(SCHEMA_NODE_FIELDS).toHaveLength(10);
  });

  it("样式补丁键与规则字段白名单固定", () => {
    expect(DYNAMIC_STYLE_PATCH_KEYS).toEqual(["palette", "typography", "layout", "icons", "components", "componentVariants"]);
    expect(DYNAMIC_STYLE_RULE_FIELDS).toHaveLength(11);
  });

  it("Provider 入口类型到边界一一映射", () => {
    expect(Object.keys(PROVIDER_ENTRY_BOUNDARIES)).toHaveLength(7);
    expect(classifyEntryType("builtin_native")).toBe("native_compiled");
    expect(classifyEntryType("schema_renderer")).toBe("schema_dynamic");
    expect(classifyEntryType("web_module")).toBe("provider_module");
    expect(classifyEntryType("unknown_entry")).toBeNull();
  });

  it("聊天与设置页是原生编译边界", () => {
    expect(classifyPath("/chat")).toBe("native_compiled");
    expect(classifyPath("/settings/system")).toBe("native_compiled");
    expect(classifyPath("/kernel/tasks")).toBe("native_compiled");
  });

  it("扩展页面与普通 Provider 路径是模块边界", () => {
    expect(classifyPath("/extension/page/emote")).toBe("provider_module");
    expect(classifyPath("/plugins/com.amitia/emote")).toBe("provider_module");
  });

  it("原生路径包含子路由与重定向", () => {
    expect(isNativeBuiltinPath("/settings/model/llm")).toBe(true);
    expect(isNativeBuiltinPath("/workshop")).toBe(false);
    expect(isNativeBuiltinPath("/unknown-surface")).toBe(false);
  });

  it("UI schema 不能替换任何原生编译页", () => {
    expect(validateBoundaryClaim({ target: "/chat", boundary: "native_compiled", mode: "schema" })).toContain(
      "native compiled route cannot be replaced by ui schema: /chat",
    );
    expect(validateBoundaryClaim({ target: "/kernel", boundary: "native_compiled", mode: "schema" }).length).toBeGreaterThan(0);
  });

  it("Provider 也不能占用原生路径与 core 根", () => {
    expect(validateBoundaryClaim({ target: "/settings", boundary: "provider_module", mode: "provider" }).length).toBeGreaterThan(0);
    expect(validateBoundaryClaim({ target: "/web-access/callback", boundary: "provider_module", mode: "provider" })).toContain(
      "core route root cannot host extension routes: /web-access/callback",
    );
  });

  it("扩展中心子路由允许 Provider 声明", () => {
    expect(validateBoundaryClaim({ target: "/extensions/tools", boundary: "provider_module", mode: "provider" })).toEqual([]);
  });

  it("原生边界只接受样式声明", () => {
    expect(validateBoundaryClaim({ target: "/chat", boundary: "native_compiled", mode: "style" })).toEqual([]);
  });

  it("Schema 节点未知字段被拒绝", () => {
    expect(validateSchemaNode({ id: "root", type: "page", children: [] })).toEqual([]);
    expect(validateSchemaNode({ id: "root", type: "page", dangerouslySetInnerHTML: "<b>x</b>" } as never)).toContain(
      "schema node field is not dynamic: dangerouslySetInnerHTML",
    );
  });

  it("Schema 节点类型越界即拒绝", () => {
    expect(validateSchemaNode({ id: "x", type: "html" })).toContain("schema node type is not allowed: html");
    expect(validateSchemaNode({ id: "", type: "page" })).toContain("schema node id is empty");
  });

  it("未知样式键与规则字段被拒绝", () => {
    expect(validateStylePatchKeys(["palette", "layout"])).toEqual([]);
    expect(validateStylePatchKeys(["palette", "rawCss"])).toEqual(["style patch key is not dynamic: rawCss"]);
    expect(validateStyleRuleFields(["target", "properties"])).toEqual([]);
    expect(validateStyleRuleFields(["selector"])).toEqual(["style rule field is not dynamic: selector"]);
  });

  it("路径归一化后仍能识别原生边界", () => {
    expect(classifyPath("/chat?tab=1")).toBe("native_compiled");
    expect(classifyPath("settings/system/")).toBe("native_compiled");
    expect(classifyPath("")).toBe("provider_module");
  });
});
