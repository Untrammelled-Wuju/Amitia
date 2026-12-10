import { describe, expect, it } from "vitest";
import { createMemoryHistory, createRouter, type Router } from "vue-router";
import {
  DEFAULT_NAVIGATION_ROUTE,
  isHostCommandForLocal,
  normalizeHostAddress,
  performTargetedNavigation,
  UINavigationJournal,
} from "../ui-runtime/navigationSession";

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", component: {} },
      { path: "/chat", component: {} },
      { path: "/memory", component: {} },
      { path: "/partial", component: {} },
      { path: "/:pathMatch(.*)*", name: "notFound", component: {} },
    ],
  });
}

const localHost = { hostClientId: "ui-host-a", hostSessionId: "session-a" };

describe("UI host 导航目标绑定", () => {
  it("归一化信封中的宿主标识", () => {
    expect(normalizeHostAddress({ hostClientId: " a ", hostSessionId: " b " })).toEqual({ hostClientId: "a", hostSessionId: "b" });
    expect(normalizeHostAddress({})).toEqual({ hostClientId: "", hostSessionId: "" });
    expect(normalizeHostAddress(undefined)).toEqual({ hostClientId: "", hostSessionId: "" });
  });

  it("只接受发往本设备的导航命令", () => {
    expect(isHostCommandForLocal({ hostClientId: "ui-host-a", hostSessionId: "session-a" }, localHost)).toBe(true);
    expect(isHostCommandForLocal({ hostClientId: "", hostSessionId: "" }, localHost)).toBe(true);
    expect(isHostCommandForLocal({ hostClientId: "ui-host-b", hostSessionId: "session-a" }, localHost)).toBe(false);
    expect(isHostCommandForLocal({ hostClientId: "ui-host-a", hostSessionId: "session-b" }, localHost)).toBe(false);
    expect(isHostCommandForLocal({ hostClientId: "ui-host-b", hostSessionId: "" }, { hostClientId: "", hostSessionId: "" })).toBe(false);
  });
});

describe("定向导航执行与回执", () => {
  it("导航成功后回执包含真实路由与客户端 revision", async () => {
    const router = makeRouter();
    await router.push("/chat");
    const journal = new UINavigationJournal(router);
    const result = await performTargetedNavigation(router, {
      requestId: "req-1",
      target: "/memory",
      address: { ...localHost },
      localHost,
      revision: 7,
    }, journal);
    expect(result.status).toBe("navigated");
    expect(result.route).toBe("/memory");
    expect(result.revision).toBe(7);
    expect(router.currentRoute.value.fullPath).toBe("/memory");
    expect(journal.last()).toMatchObject({ requestId: "req-1", target: "/memory", route: "/memory", fromRoute: "/chat" });
  });

  it("目标已是当前路由时直接确认且不重复记账", async () => {
    const router = makeRouter();
    await router.push("/memory");
    const result = await performTargetedNavigation(router, {
      requestId: "req-2",
      target: "/memory",
      address: { ...localHost },
      localHost,
      revision: 3,
    });
    expect(result).toMatchObject({ status: "navigated", route: "/memory", revision: 3 });
  });

  it("导航失败时恢复原路由并保留原始错误", async () => {
    const router = makeRouter();
    await router.push("/chat");
    const result = await performTargetedNavigation(router, {
      requestId: "req-3",
      target: "/missing-page",
      address: { ...localHost },
      localHost,
      revision: 4,
    });
    expect(result.status).toBe("failed");
    if (result.status !== "failed") throw new Error("expected failed navigation");
    expect(result.error).toContain("invalid or unavailable");
    expect(result.restoredRoute).toBe("/chat");
    expect(router.currentRoute.value.fullPath).toBe("/chat");
  });

  it("导航中途失败也回滚到默认页", async () => {
    const router = makeRouter();
    await router.push("/chat");
    const result = await performTargetedNavigation(
      router,
      {
        requestId: "req-4",
        target: "/memory",
        address: { ...localHost },
        localHost,
        revision: 5,
      },
      new UINavigationJournal(router),
      async (targetRouter: Router) => {
        await targetRouter.push("/partial");
        throw new Error("navigation aborted by guard");
      },
    );
    expect(result.status).toBe("failed");
    if (result.status !== "failed") throw new Error("expected failed navigation");
    expect(result.error).toContain("navigation aborted by guard");
    expect(result.restoredRoute).toBe("/chat");
    expect(router.currentRoute.value.fullPath).toBe("/chat");
  });

  it("其他设备的导航命令被忽略且本机路由不变", async () => {
    const router = makeRouter();
    await router.push("/chat");
    const journal = new UINavigationJournal(router);
    const result = await performTargetedNavigation(router, {
      requestId: "req-5",
      target: "/memory",
      address: { hostClientId: "ui-host-b", hostSessionId: "session-b" },
      localHost,
      revision: 6,
    }, journal);
    expect(result.status).toBe("ignored");
    if (result.status !== "ignored") throw new Error("expected ignored navigation");
    expect(result.reason).toBe("other_host");
    expect(router.currentRoute.value.fullPath).toBe("/chat");
    expect(journal.entries()).toHaveLength(0);
  });

  it("会话标识不匹配同样不执行", async () => {
    const router = makeRouter();
    await router.push("/chat");
    const result = await performTargetedNavigation(router, {
      requestId: "req-6",
      target: "/memory",
      address: { hostClientId: "ui-host-a", hostSessionId: "session-other" },
      localHost,
      revision: 6,
    });
    expect(result.status).toBe("ignored");
    expect(router.currentRoute.value.fullPath).toBe("/chat");
  });
});

describe("导航日志默认页回退", () => {
  it("缺少来源路由时回滚到默认导航页", async () => {
    const fakeRouter = {
      currentRoute: { value: { fullPath: "" } },
      push: async () => undefined,
    } as unknown as Router;
    const journal = new UINavigationJournal(fakeRouter);
    const entry = journal.begin("req-7", "/memory");
    const restored = await journal.rollback(entry, 2);
    expect(restored).toBe(DEFAULT_NAVIGATION_ROUTE);
    expect(entry.restoredRoute).toBe("/chat");
  });
});
