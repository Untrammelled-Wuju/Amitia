import { describe, expect, it } from "vitest";
import {
  isHostCommandForLocal,
  normalizeHostAddress,
} from "./host-target.js";

describe("normalizeHostAddress", () => {
  it("接受 camelCase 与 snake_case，缺省为空串", () => {
    expect(normalizeHostAddress({ hostClientId: "a", hostSessionId: "b" })).toEqual({
      hostClientId: "a",
      hostSessionId: "b",
    });
    expect(normalizeHostAddress({ host_client_id: "c" })).toEqual({
      hostClientId: "c",
      hostSessionId: "",
    });
    expect(normalizeHostAddress(undefined)).toEqual({ hostClientId: "", hostSessionId: "" });
  });
});

describe("isHostCommandForLocal", () => {
  const local = { hostClientId: "electron-ui-host", hostSessionId: "" };

  it("本机 clientId 命中时执行", () => {
    expect(isHostCommandForLocal({ hostClientId: "electron-ui-host", hostSessionId: "other" }, local)).toBe(true);
  });

  it("投往其他宿主时必须拒绝", () => {
    expect(isHostCommandForLocal({ hostClientId: "mobile-1", hostSessionId: "" }, local)).toBe(false);
  });

  it("本地已知 sessionId 时校验会话绑定", () => {
    const bound = { hostClientId: "electron-ui-host", hostSessionId: "session-1" };
    expect(isHostCommandForLocal({ hostClientId: "electron-ui-host", hostSessionId: "session-1" }, bound)).toBe(true);
    expect(isHostCommandForLocal({ hostClientId: "electron-ui-host", hostSessionId: "session-2" }, bound)).toBe(false);
  });

  it("空地址不视为目标筛选", () => {
    expect(isHostCommandForLocal({ hostClientId: "", hostSessionId: "" }, local)).toBe(true);
  });
});
