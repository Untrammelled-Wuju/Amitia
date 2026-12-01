import type { RouteRecordRaw } from "vue-router";
import { builtinBusinessRoutes } from "@/router/builtinRoutes";
import { CORE_ROUTE_ROOTS } from "@/router/coreRoutes";
import { ALLOWED_NODE_TYPES, FORBIDDEN_NODE_TYPES, type SchemaUINode } from "@/components/extension/schema-ui-utils";

export type CompileBoundary = "native_compiled" | "provider_module" | "schema_dynamic";

export interface NativeRouteFact {
  path: string;
  name: string;
  coreSurface: boolean;
  allowsExtensionChildren: boolean;
  redirectOnly: boolean;
}

export interface BoundaryClaim {
  target: string;
  boundary: CompileBoundary;
  mode: "schema" | "provider" | "style";
}

export const SCHEMA_NODE_FIELDS = [
  "id",
  "type",
  "props",
  "bindings",
  "actions",
  "visibility",
  "visibleWhen",
  "disabledWhen",
  "dataSource",
  "children",
] as const;

export const DYNAMIC_STYLE_PATCH_KEYS = [
  "palette",
  "typography",
  "layout",
  "icons",
  "components",
  "componentVariants",
] as const;

export const DYNAMIC_STYLE_RULE_FIELDS = [
  "target",
  "properties",
  "property",
  "scope",
  "platform",
  "page",
  "surface",
  "states",
  "state",
  "source",
  "transactionId",
] as const;

export const PROVIDER_ENTRY_BOUNDARIES: Readonly<Record<string, CompileBoundary>> = {
  builtin_native: "native_compiled",
  declarative: "schema_dynamic",
  schema_renderer: "schema_dynamic",
  web_module: "provider_module",
  mobile_web_runtime: "provider_module",
  client_module: "provider_module",
  external_web_ui: "provider_module",
};

export function flattenBuiltinRoutes(routes: readonly RouteRecordRaw[], parentPath = ""): NativeRouteFact[] {
  const facts: NativeRouteFact[] = [];
  for (const route of routes) {
    const rawPath = String(route.path ?? "");
    const path = rawPath.startsWith("/") ? rawPath : `${parentPath.replace(/\/+$/, "")}/${rawPath}`;
    facts.push({
      path,
      name: route.name ? String(route.name) : "",
      coreSurface: route.meta?.coreSurface === true,
      allowsExtensionChildren: route.meta?.allowsExtensionChildren === true,
      redirectOnly: route.redirect !== undefined && route.component === undefined,
    });
    if (Array.isArray(route.children)) facts.push(...flattenBuiltinRoutes(route.children, path));
  }
  return facts;
}

export const NATIVE_ROUTE_FACTS: readonly NativeRouteFact[] = flattenBuiltinRoutes(builtinBusinessRoutes);

const NATIVE_EXACT_PATHS = new Set(NATIVE_ROUTE_FACTS.map((fact) => fact.path));
const OPEN_NATIVE_ROOTS = new Set(
  NATIVE_ROUTE_FACTS.filter((fact) => fact.allowsExtensionChildren).map((fact) => `/${fact.path.split("/").filter(Boolean)[0] ?? ""}`),
);
const NATIVE_ROOTS = new Set(
  NATIVE_ROUTE_FACTS.map((fact) => `/${fact.path.split("/").filter(Boolean)[0] ?? ""}`).filter((root) => !OPEN_NATIVE_ROOTS.has(root)),
);

export function normalizeBoundaryPath(raw: string): string {
  const value = String(raw ?? "").trim();
  if (!value) return "/";
  const base = value.split(/[?#]/, 1)[0] ?? "/";
  const prefixed = base.startsWith("/") ? base : `/${base}`;
  return prefixed.length > 1 ? prefixed.replace(/\/+$/, "") : prefixed;
}

export function isCoreRoutePath(raw: string): boolean {
  const path = normalizeBoundaryPath(raw);
  const root = `/${path.split("/").filter(Boolean)[0] ?? ""}`;
  return CORE_ROUTE_ROOTS.has(root);
}

export function isNativeBuiltinPath(raw: string): boolean {
  const path = normalizeBoundaryPath(raw);
  if (NATIVE_EXACT_PATHS.has(path)) return true;
  return NATIVE_ROOTS.has(`/${path.split("/").filter(Boolean)[0] ?? ""}`);
}

export function classifyPath(raw: string): CompileBoundary {
  const path = normalizeBoundaryPath(raw);
  if (path === "/extension/page" || path.startsWith("/extension/page/")) return "provider_module";
  if (isNativeBuiltinPath(path) || isCoreRoutePath(path)) return "native_compiled";
  return "provider_module";
}

export function classifyEntryType(entryType: string): CompileBoundary | null {
  return PROVIDER_ENTRY_BOUNDARIES[entryType] ?? null;
}

export function validateSchemaNode(node: SchemaUINode): string[] {
  const problems: string[] = [];
  if (!node || typeof node !== "object") return ["schema node must be an object"];
  if (!node.type || !ALLOWED_NODE_TYPES.has(node.type)) problems.push(`schema node type is not allowed: ${String(node.type)}`);
  if (FORBIDDEN_NODE_TYPES.has(node.type)) problems.push(`schema node type is forbidden: ${String(node.type)}`);
  if (!node.id || !String(node.id).trim()) problems.push("schema node id is empty");
  for (const key of Object.keys(node)) {
    if (!(SCHEMA_NODE_FIELDS as readonly string[]).includes(key)) problems.push(`schema node field is not dynamic: ${key}`);
  }
  return problems;
}

export function validateStylePatchKeys(keys: readonly string[]): string[] {
  return keys.filter((key) => !(DYNAMIC_STYLE_PATCH_KEYS as readonly string[]).includes(key)).map((key) => `style patch key is not dynamic: ${key}`);
}

export function validateStyleRuleFields(keys: readonly string[]): string[] {
  return keys.filter((key) => !(DYNAMIC_STYLE_RULE_FIELDS as readonly string[]).includes(key)).map((key) => `style rule field is not dynamic: ${key}`);
}

export function validateBoundaryClaim(claim: BoundaryClaim): string[] {
  const target = normalizeBoundaryPath(claim.target);
  const problems: string[] = [];
  if (claim.mode === "schema" && isNativeBuiltinPath(target)) {
    problems.push(`native compiled route cannot be replaced by ui schema: ${target}`);
  }
  if (claim.mode === "provider" && isNativeBuiltinPath(target)) {
    problems.push(`native compiled route cannot be replaced by a provider: ${target}`);
  }
  if (claim.mode === "provider" && isCoreRoutePath(target)) {
    problems.push(`core route root cannot host extension routes: ${target}`);
  }
  if (claim.boundary === "native_compiled" && claim.mode !== "style") {
    problems.push(`native compiled boundary only accepts style changes: ${target}`);
  }
  return problems;
}

export interface RouteManifestRow {
  path: string;
  name: string;
  boundary: CompileBoundary;
  coreSurface: boolean;
  allowsExtensionChildren: boolean;
  extensionEntry: boolean;
  redirectOnly: boolean;
}

export function routeManifest(): RouteManifestRow[] {
  return NATIVE_ROUTE_FACTS.map((fact) => ({
    path: fact.path,
    name: fact.name,
    boundary: "native_compiled",
    coreSurface: fact.coreSurface,
    allowsExtensionChildren: fact.allowsExtensionChildren,
    extensionEntry: fact.allowsExtensionChildren || fact.path.startsWith("/extension/page"),
    redirectOnly: fact.redirectOnly
  }));
}

export function boundaryMatrix(): Record<string, number> {
  return {
    nativeRoutes: NATIVE_ROUTE_FACTS.filter((fact) => fact.name && !fact.redirectOnly).length,
    nativeRedirects: NATIVE_ROUTE_FACTS.filter((fact) => fact.redirectOnly).length,
    nativeDeclarations: NATIVE_ROUTE_FACTS.length,
    coreSurfaceRoutes: NATIVE_ROUTE_FACTS.filter((fact) => fact.coreSurface).length,
    openRouteRoots: new Set(
      NATIVE_ROUTE_FACTS.filter((fact) => fact.allowsExtensionChildren).map((fact) => `/${fact.path.split("/").filter(Boolean)[0] ?? ""}`),
    ).size,
    coreRouteRoots: CORE_ROUTE_ROOTS.size,
    schemaNodeTypes: ALLOWED_NODE_TYPES.size,
    schemaNodeFields: SCHEMA_NODE_FIELDS.length,
    stylePatchKeys: DYNAMIC_STYLE_PATCH_KEYS.length,
    styleRuleFields: DYNAMIC_STYLE_RULE_FIELDS.length,
    providerEntryTypes: Object.keys(PROVIDER_ENTRY_BOUNDARIES).length,
  };
}
