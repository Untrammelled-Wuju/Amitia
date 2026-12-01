import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  fetchUISnapshot: vi.fn(),
  fetchContributions: vi.fn(),
  fetchUIProfile: vi.fn(),
  createBridgeSession: vi.fn(),
  revokeBridgeSession: vi.fn(),
  updateUIProfile: vi.fn(),
  deleteUIProfileOverride: vi.fn(),
  resolveUIHostDeviceId: vi.fn(),
  resolveUIClientInfo: vi.fn(),
  getRuntimeConnection: vi.fn(),
  getDeploymentConfig: vi.fn(),
  loadLastKnownGoodSnapshot: vi.fn(),
  saveLastKnownGoodSnapshot: vi.fn(),
}));

vi.mock("@/api/extension", () => ({
  fetchUISnapshot: mocks.fetchUISnapshot,
  fetchContributions: mocks.fetchContributions,
  fetchUIProfile: mocks.fetchUIProfile,
  createBridgeSession: mocks.createBridgeSession,
  revokeBridgeSession: mocks.revokeBridgeSession,
  updateUIProfile: mocks.updateUIProfile,
  deleteUIProfileOverride: mocks.deleteUIProfileOverride,
}));

vi.mock("@/ui-runtime/deviceIdentity", () => ({
  resolveUIHostDeviceId: mocks.resolveUIHostDeviceId,
}));

vi.mock("@/ui-runtime/clientInfo", () => ({
  resolveUIClientInfo: mocks.resolveUIClientInfo,
}));

vi.mock("@/runtime/runtime-adapter", () => ({
  getRuntimeConnection: mocks.getRuntimeConnection,
  getDeploymentConfig: mocks.getDeploymentConfig,
}));

vi.mock("@/ui-runtime/snapshotCache", () => ({
  loadLastKnownGoodSnapshot: mocks.loadLastKnownGoodSnapshot,
  saveLastKnownGoodSnapshot: mocks.saveLastKnownGoodSnapshot,
}));

vi.mock("@/composables/useHostEnvironment", () => ({
  resolveHostEnvironment: () => ({ platform: "macos" }),
}));

import { useExtensionUIStore } from "../stores/extensionUI";

function snapshot(generated: string) {
  return {
    slots: [],
    contributions: [],
    pendingContributions: [],
    generatedAt: generated,
    version: 1,
    providers: [],
    profileLayers: [],
    resolved: {},
    providerContext: { platform: "macos" },
    providerVersion: 1,
  };
}

function profileEnvelope(scope: "space" | "device", revision: number) {
  const profile = { profileId: "default", name: "Default", selections: { "ui.theme": "fixture.theme" }, revision };
  return { profile, scopeProfile: profile, scope, layers: [], scopeExists: true, context: { platform: "macos", deviceId: "device" } };
}

describe("extension snapshot refresh queue", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setActivePinia(createPinia());
    mocks.resolveUIHostDeviceId.mockResolvedValue("device");
    mocks.resolveUIClientInfo.mockResolvedValue({ architecture: "arm64", appVersion: "test" });
    mocks.getRuntimeConnection.mockResolvedValue({ apiBaseURL: "http://127.0.0.1:1" });
    mocks.getDeploymentConfig.mockResolvedValue({ mode: "local" });
    mocks.loadLastKnownGoodSnapshot.mockReturnValue(null);
  });

  it("runs another snapshot fetch when an invalidation arrives during loading", async () => {
    let resolveFirst: ((value: ReturnType<typeof snapshot>) => void) | undefined;
    mocks.fetchUISnapshot
      .mockImplementationOnce(() => new Promise((resolve) => {
        resolveFirst = resolve;
      }))
      .mockResolvedValueOnce(snapshot("after-event"));
    const store = useExtensionUIStore();

    const firstRefresh = store.refreshSnapshot(true);
    await vi.waitFor(() => expect(mocks.fetchUISnapshot).toHaveBeenCalledTimes(1));
    const eventRefresh = store.refreshSnapshot(true);
    resolveFirst?.(snapshot("before-event"));

    await Promise.all([firstRefresh, eventRefresh]);

    expect(mocks.fetchUISnapshot).toHaveBeenCalledTimes(2);
    expect(store.snapshot?.generatedAt).toBe("after-event");
  });

  it("保存使用当前页面看到的版本，冲突后不重新取版本再提交", async () => {
    const store = useExtensionUIStore();
    const conflict = new Error("profile revision conflict");
    mocks.fetchUIProfile.mockResolvedValueOnce(profileEnvelope("space", 4)).mockResolvedValue(profileEnvelope("space", 5));
    mocks.updateUIProfile.mockRejectedValueOnce(conflict);
    await store.loadProfileScope("space");
    await expect(store.selectProvider("ui.theme", "next.theme")).rejects.toBe(conflict);
    expect(mocks.fetchUIProfile).toHaveBeenCalledTimes(1);
    expect(mocks.updateUIProfile).toHaveBeenCalledWith(expect.objectContaining({ revision: 4, selections: { "ui.theme": "next.theme" } }), expect.objectContaining({ scope: "space" }));
    await expect(store.selectProvider("ui.theme", "next.theme")).rejects.toThrow();
    expect(mocks.updateUIProfile).toHaveBeenCalledTimes(1);
  });

  it("配置层切换后，慢回执不会把页面切回旧层", async () => {
    const store = useExtensionUIStore();
    let finishSpace!: (result: ReturnType<typeof profileEnvelope>) => void;
    mocks.fetchUIProfile.mockImplementationOnce(() => new Promise(resolve => { finishSpace = resolve; })).mockResolvedValueOnce(profileEnvelope("device", 7));
    const space = store.loadProfileScope("space");
    await vi.waitFor(() => expect(mocks.fetchUIProfile).toHaveBeenCalledTimes(1));
    await store.loadProfileScope("device");
    finishSpace(profileEnvelope("space", 5));
    await space;
    expect(store.profileScope).toBe("device");
    expect(store.scopeProfile?.revision).toBe(7);
  });
});
