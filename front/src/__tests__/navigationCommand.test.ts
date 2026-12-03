import { describe, expect, it } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import { navigateAndConfirm } from "../ui-runtime/navigationCommand";

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", component: {} },
      { path: "/chat", component: {} },
      { path: "/redirect", redirect: "/chat" },
      { path: "/:pathMatch(.*)*", name: "notFound", component: {} },
    ],
  });
}

describe("navigation receipt", () => {
  it("confirms the current route only after navigation", async () => {
    const router = makeRouter();
    await router.push("/");
    expect(await navigateAndConfirm(router, "/chat")).toBe("/chat");
    expect(router.currentRoute.value.fullPath).toBe("/chat");
    expect(await navigateAndConfirm(router, "/chat")).toBe("/chat");
  });

  it("rejects missing routes and redirects without claiming success", async () => {
    const router = makeRouter();
    await router.push("/");
    await expect(navigateAndConfirm(router, "/unknown")).rejects.toThrow("invalid or unavailable");
    await expect(navigateAndConfirm(router, "/redirect")).rejects.toThrow("resolved to /chat");
  });
});
