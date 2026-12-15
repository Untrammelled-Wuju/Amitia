import assert from "node:assert/strict";
import test from "node:test";

let registered = null;
globalThis.defineExtension = (entry) => {
  registered = entry;
};
const { DEFAULT_CONFIG, command, context, normalizeConfig } = await import("../src/runtime/index.mjs");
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

test("loads defaults, saves per-character settings, and resets cleanly", async () => {
  const host = createMockHost();
  const initial = await command(host, { action: "load", characterId: "char-1" });
  assert.equal(initial.form_state.config.gender, "UNSPECIFIED");
  assert.equal(initial.form_state.config.familiarity, DEFAULT_CONFIG.familiarity);
  assert.equal(initial.form_state.config.intimacyBoundary, 90);

  const saved = await command(host, {
    action: "save",
    characterId: "char-1",
    config: {
      ...initial.form_state.config,
      gender: "FEMALE",
      genderExpression: 75,
      userAddressingStyle: "亲近一点",
      warmth: 85,
      humor: 15,
    },
  });
  assert.equal(saved.form_state.config.pronoun, "她");
  assert.equal(saved.form_state.config.genderExpression, 75);
  assert.equal(saved.form_state.config.warmth, 85);

  const promptCtx = await context(host, { characterId: "char-1", phase: "read" });
  assert.equal(promptCtx.sections.length, 2);
  assert.match(promptCtx.sections[0].content, /女生/);
  assert.match(promptCtx.sections[0].content, /引用代词：她/);
  assert.match(promptCtx.sections[0].content, /亲近一点/);
  assert.match(promptCtx.sections[1].content, /温暖与亲近/);
  assert.match(promptCtx.sections[1].content, /严肃与认真/);

  const resetResult = await command(host, { action: "reset", characterId: "char-1" });
  assert.equal(resetResult.form_state.config.gender, "UNSPECIFIED");
  assert.equal(resetResult.form_state.config.warmth, 58);
});

test("normalizes custom addressing style and gender label", () => {
  const config = normalizeConfig({
    gender: "CUSTOM",
    genderLabel: "机械生命",
    userAddressingStyle: "阿星",
  });
  assert.equal(config.gender, "CUSTOM");
  assert.equal(config.genderLabel, "机械生命");
  assert.equal(config.userAddressingStyle, "自定义");
  assert.equal(config.customUserAddressingStyle, "阿星");
});
