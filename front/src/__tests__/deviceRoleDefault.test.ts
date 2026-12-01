import { describe, expect, it } from "vitest";
import { useDeviceOwnedConversation } from "../composables/useDeviceOwnedConversation";

function setup(roles: Array<{ id: string; isDefault?: boolean }>, selectedRole = "") {
  const owned = useDeviceOwnedConversation();
  owned.roles.value = roles.map((role) => ({ name: role.id, revision: 1, ...role }));
  owned.policy.value = { coordinated: false, modeRevision: 1, providerEpoch: 1, permissionRevision: 1, selectedRole };
  return owned;
}

describe("device role default selection", () => {
  it("prefers the default role when multiple roles exist", () => {
    const owned = setup([{ id: "role-a" }, { id: "role-b", isDefault: true }]);
    expect(owned.selectInitialRole()).toBe("role-b");
  });

  it("falls back to the first role when no default is marked", () => {
    const owned = setup([{ id: "role-a" }, { id: "role-b" }]);
    expect(owned.selectInitialRole()).toBe("role-a");
  });

  it("keeps an explicit saved or policy selection over the default", () => {
    const owned = setup([{ id: "role-a" }, { id: "role-b", isDefault: true }], "role-a");
    expect(owned.selectInitialRole()).toBe("role-a");
    expect(owned.selectInitialRole("role-b")).toBe("role-b");
  });
});
