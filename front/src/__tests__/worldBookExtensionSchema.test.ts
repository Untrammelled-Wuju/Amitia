import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { validateDocument, type SchemaUIDocument } from "@/components/extension/schema-ui-utils";

describe("world-book extension contract", () => {
  it("validates desktop and mobile schema UI documents", () => {
    const paths = [
      "../../../plugins-code/world-book/ui/schema/desktop.json",
      "../../../plugins-code/world-book/ui/schema/mobile.json",
    ];
    for (const relPath of paths) {
      const doc = JSON.parse(readFileSync(resolve(__dirname, relPath), "utf8")) as SchemaUIDocument;
      const result = validateDocument(doc);
      expect(result, `${relPath}: ${result.errors.join("; ")}`).toMatchObject({
        valid: true,
        errors: [],
      });
    }
  });

  it("registers /world-book under character section and character detail tab", () => {
    const manifest = JSON.parse(
      readFileSync(resolve(__dirname, "../../../plugins-code/world-book/amitia-extension.json"), "utf8"),
    );
    expect(manifest.plugin.id).toBe("com.amitia/world-book");
    const uiModule = manifest.modules.find((m: any) => m.id === "world-book-ui");
    const contributions = uiModule.contributions;
    const routes = contributions.find((c: any) => c.id === "world-book-routes");
    expect(routes.spec.capability).toBe("route.registry");
    expect(routes.spec.metadata.routes[0].path).toBe("/world-book");
    expect(routes.spec.metadata.sectionEntries[0]).toMatchObject({
      id: "world-book",
      section: "character",
      route: "/world-book",
      label: "世界书",
    });
    const detailTabs = contributions.filter(
      (c: any) => c.spec?.slot?.slot_id === "character.detail.tab",
    );
    expect(detailTabs.length).toBe(2);
  });
});
