import { existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { validateDocument, type SchemaUIDocument } from "@/components/extension/schema-ui-utils";

const root = resolve(__dirname, "../../..");

describe("角色卡工坊插件 Schema 与清单契约", () => {
  it("桌面与移动端 Schema UI 文档合法", () => {
    for (const rel of [
      "plugins-code/character-card-workshop/ui/schema/desktop.json",
      "plugins-code/character-card-workshop/ui/schema/mobile.json",
    ]) {
      const doc = JSON.parse(readFileSync(resolve(root, rel), "utf8")) as SchemaUIDocument;
      const result = validateDocument(doc);
      expect(result.valid, `${rel}: ${result.errors.join("; ")}`).toBe(true);
    }
  });

  it("插件注册到扩展中心且不预装为内置插件", () => {
    const manifest = JSON.parse(
      readFileSync(resolve(root, "plugins-code/character-card-workshop/amitia-extension.json"), "utf8"),
    ) as {
      plugin: { id: string };
      modules: Array<{
        contributions?: Array<{
          kind?: string;
          spec?: {
            capability?: string;
            metadata?: {
              routes?: Array<{ path?: string }>;
              sectionEntries?: Array<{ section?: string; route?: string; label?: string }>;
              navigationItems?: Array<{ route?: string; label?: string }>;
            };
          };
        }>;
      }>;
    };
    expect(manifest.plugin.id).toBe("com.amitia/character-card-workshop");
    const routeRegistry = manifest.modules
      .flatMap((m) => m.contributions ?? [])
      .find((c) => c.kind === "ui_provider" && c.spec?.capability === "route.registry");
    expect(routeRegistry?.spec?.metadata?.routes?.map((r) => r.path)).toEqual(["/character-cards"]);
    expect(routeRegistry?.spec?.metadata?.sectionEntries).toEqual([
      {
        id: "character-card-workshop",
        section: "extensions",
        route: "/character-cards",
        label: "角色卡工坊",
        order: 200,
      },
    ]);
    expect(routeRegistry?.spec?.metadata?.navigationItems?.[0]?.route).toBe("/character-cards");
    expect(existsSync(resolve(root, "plugins-builtin/character-card-workshop"))).toBe(false);
  });
});
