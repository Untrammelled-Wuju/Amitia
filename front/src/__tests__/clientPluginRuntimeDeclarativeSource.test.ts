import { describe, expect, it } from "vitest";

import { browserClientPluginRuntime } from "@/ui-runtime/clientPluginRuntime";

function declarativePackage(overrides: Record<string, unknown> = {}) {
  return {
    id: `com.example.declarative-source-${Math.random().toString(36).slice(2)}`,
    version: "1.0.0",
    contributions: [
      {
        slotId: "extension.page.main",
        key: "panel",
        sourceExtensionId: "com.example.source",
        sourceContributionId: "published-panel",
        ...overrides,
      },
    ],
  };
}

describe("browserClientPluginRuntime.defineDeclarativePackage schema source guard", () => {
  it("accepts a contribution with a complete published schema source pair", () => {
    const dispose = browserClientPluginRuntime.defineDeclarativePackage(
      declarativePackage() as never,
    );
    expect(typeof dispose).toBe("function");
    dispose();
  });

  it("rejects a contribution without any schema source before the pairing check", () => {
    expect(() =>
      browserClientPluginRuntime.defineDeclarativePackage(
        declarativePackage({ sourceExtensionId: undefined, sourceContributionId: undefined }) as never,
      ),
    ).toThrow("requires a published schema source");
  });

  it("rejects half of the schema source pair with the explicit pairing reason", () => {
    expect(() =>
      browserClientPluginRuntime.defineDeclarativePackage(
        declarativePackage({ sourceContributionId: undefined, sourceExtensionId: "com.example.source" }) as never,
      ),
    ).toThrow("requires both sourceExtensionId and sourceContributionId");

    expect(() =>
      browserClientPluginRuntime.defineDeclarativePackage(
        declarativePackage({ sourceExtensionId: undefined, sourceContributionId: "published-panel" }) as never,
      ),
    ).toThrow("requires both sourceExtensionId and sourceContributionId");
  });
});
