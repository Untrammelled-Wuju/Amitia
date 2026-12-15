import assert from "node:assert/strict";
import test from "node:test";

let registered = null;
globalThis.defineExtension = (entry) => {
  registered = entry;
};
const { DEFAULT_EXPECTED_GAP_SECONDS, DEFAULT_SETTINGS, command, context } = await import("../src/runtime/index.mjs");
delete globalThis.defineExtension;

function createMockHost(roles = [{ id: "char-1", displayName: "测试角色" }]) {
  const store = new Map();
  return {
    async call(method, input) {
      if (method === "host.character.list") {
        return { items: roles };
      }
      if (method === "host.state.get") {
        const entry = store.get(input.key);
        return entry ? { found: true, value: entry.value, version: entry.version } : { found: false, version: 0 };
      }
      if (method === "host.state.cas") {
        const current = store.get(input.key);
        const curVersion = current ? current.version : 0;
        if (curVersion !== (input.expectedVersion || 0)) {
          return { swapped: false };
        }
        store.set(input.key, { value: structuredClone(input.newValue), version: curVersion + 1 });
        return { swapped: true };
      }
      throw new Error(`unexpected host call: ${method}`);
    },
  };
}

test("registers command and context tools on activation", async () => {
  const bound = new Map();
  await registered.activate({
    host: createMockHost(),
    handlers: {
      bindTool(name, fn) {
        bound.set(name, fn);
      },
    },
  });
  assert.equal(bound.has("command"), true);
  assert.equal(bound.has("context"), true);
});

test("only committed turns update interaction state, aborted turns are ignored", async () => {
  const host = createMockHost();
  const initial = await command(host, { action: "load", characterId: "char-1" });
  assert.equal(initial.form_state.config.enabled, DEFAULT_SETTINGS.enabled);
  assert.equal(initial.view.statusSummary["连续性"], "100%");
  assert.equal(initial.view.statusSummary["关系持续"], "0 天");

  const aborted = await context(host, {
    characterId: "char-1",
    spaceId: "space-1",
    phase: "commit",
    abort: true,
    turnId: "turn-abort",
    at: "2026-12-01T10:00:00Z",
  });
  assert.equal(aborted.aborted, true);

  const afterAbort = await command(host, { action: "load", characterId: "char-1", spaceId: "space-1" });
  assert.equal(afterAbort.view.statusSummary["首次互动"], "暂无成功互动");

  const committed = await context(host, {
    characterId: "char-1",
    spaceId: "space-1",
    phase: "commit",
    turnId: "turn-1",
    at: "2026-12-01T10:00:00Z",
  });
  assert.equal(committed.interactionCount, 1);

  const dupCommit = await context(host, {
    characterId: "char-1",
    spaceId: "space-1",
    phase: "commit",
    turnId: "turn-1",
    at: "2026-12-01T10:05:00Z",
  });
  assert.equal(dupCommit.interactionCount, 1);

  const afterCommit = await command(host, { action: "load", characterId: "char-1", spaceId: "space-1" });
  assert.notEqual(afterCommit.view.statusSummary["首次互动"], "暂无成功互动");
  assert.equal(afterCommit.view.statusSummary["期望互动间隔"], "1 天 21 小时");

  const reunionRead = await context(host, {
    characterId: "char-1",
    spaceId: "space-1",
    phase: "read",
    at: new Date(Date.parse("2026-12-01T10:00:00Z") + DEFAULT_EXPECTED_GAP_SECONDS * 5 * 1000).toISOString(),
  });
  assert.equal(reunionRead.sections.length, 1);
  assert.match(reunionRead.sections[0].content, /触发久别重逢规则/);
});

test("disabling relationship-time suppresses realtime prompt injection", async () => {
  const host = createMockHost();
  await command(host, {
    action: "save",
    characterId: "char-1",
    config: { ...DEFAULT_SETTINGS, enabled: false },
  });
  const res = await context(host, { characterId: "char-1", phase: "read" });
  assert.deepEqual(res.sections, []);
});
