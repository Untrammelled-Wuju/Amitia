import test from "node:test";
import assert from "node:assert/strict";
import { command, context } from "../src/runtime/index.mjs";

function createFakeHost() {
  const store = new Map();
  let version = 0;
  const characters = [
    { id: "char-alice", name: "Alice", displayName: "爱丽丝" },
    { id: "char-bob", name: "Bob", displayName: "鲍勃" },
  ];
  return {
    async call(method, payload) {
      if (method === "host.character.list") {
        return { items: characters };
      }
      if (method === "host.state.get") {
        const entry = store.get(payload.key);
        return entry
          ? { found: true, version: entry.version, value: entry.value }
          : { found: false, version: 0, value: null };
      }
      if (method === "host.state.cas") {
        const current = store.get(payload.key);
        const currentVer = current ? current.version : 0;
        if (currentVer !== payload.expectedVersion) {
          return { swapped: false };
        }
        version += 1;
        store.set(payload.key, { version, value: payload.newValue });
        return { swapped: true, version };
      }
      throw new Error(`unexpected host call: ${method}`);
    },
  };
}

test("saves global and character-specific rules and injects matching context per character", async () => {
  const host = createFakeHost();

  await command(host, {
    action: "saveRule",
    editor: {
      title: "星图",
      scope: "global",
      matchType: "keyword",
      matchPattern: "晨星",
      matchScope: "full_context",
      injectContent: "晨星指代古星图起点。",
      priority: 6,
      enabled: true,
    },
  });

  await command(host, {
    action: "saveRule",
    editor: {
      title: "茶会暗语",
      scope: "character",
      characterIds: ["char-alice"],
      matchType: "exact",
      matchPattern: "红茶",
      matchScope: "user_message",
      injectContent: "爱丽丝在红茶时间会打开怀表暗格。",
      priority: 9,
      enabled: true,
    },
  });

  const aliceCtx = await context(host, {
    characterId: "char-alice",
    message: "红茶",
    userMessage: "红茶",
  });
  assert.equal(aliceCtx.sections.length, 1);
  assert.match(aliceCtx.sections[0].content, /爱丽丝在红茶时间会打开怀表暗格/);

  const bobCtx = await context(host, {
    characterId: "char-bob",
    message: "红茶与晨星",
    userMessage: "红茶与晨星",
  });
  assert.equal(bobCtx.sections.length, 1);
  assert.match(bobCtx.sections[0].content, /晨星指代古星图起点/);
  assert.doesNotMatch(bobCtx.sections[0].content, /爱丽丝在红茶时间会打开怀表暗格/);
});

test("supports selective secondary keys, constant rules, toggling, testMatch, importJson and exportJson", async () => {
  const host = createFakeHost();

  const imported = await command(host, {
    action: "importJson",
    contextCharacterId: "char-alice",
    importExport: {
      jsonText: JSON.stringify([
        {
          title: "常驻背景",
          scope: "character",
          characterIds: ["char-alice"],
          constant: true,
          injectContent: "爱丽丝随身携带银质怀表。",
          priority: 4,
        },
        {
          title: "机关",
          scope: "global",
          matchType: "regex",
          matchPattern: "北塔.*暗门",
          secondaryKeysText: "钥匙, 怀表",
          selective: true,
          matchScope: "full_context",
          injectContent: "北塔暗门只对银质怀表产生共鸣。",
          priority: 8,
        },
      ]),
    },
  });
  assert.equal(imported.form_state.rules.length, 2);

  const missedSelective = await command(host, {
    action: "testMatch",
    test: { characterId: "char-alice", text: "我在北塔发现了暗门" },
  });
  assert.equal(missedSelective.form_state.test.results.length, 1);
  assert.equal(missedSelective.form_state.test.results[0].rawTitle, "常驻背景");

  const matchedBoth = await command(host, {
    action: "testMatch",
    test: { characterId: "char-alice", text: "我在北塔发现了暗门，拿出了怀表" },
  });
  assert.equal(matchedBoth.form_state.test.results.length, 2);
  assert.equal(matchedBoth.form_state.test.results[0].rawTitle, "机关");

  const secondId = matchedBoth.form_state.rules[0].id;
  const toggled = await command(host, { action: "toggleRule", id: secondId });
  assert.equal(toggled.form_state.rules.find((r) => r.id === secondId).enabled, false);

  const exported = await command(host, { action: "exportJson" });
  assert.equal(exported.download.filename, "world-book-rules.json");
  assert.equal(JSON.parse(exported.download.content).length, 2);

  const deleted = await command(host, { action: "deleteRule", id: secondId });
  assert.equal(deleted.form_state.rules.length, 1);
});

test("rejects invalid character scope or non-array json import without swallowing errors", async () => {
  const host = createFakeHost();

  await assert.rejects(
    () =>
      command(host, {
        action: "saveRule",
        editor: {
          scope: "character",
          characterIds: [],
          matchPattern: "密钥",
          injectContent: "内容",
        },
      }),
    /指定角色规则必须至少选择一个目标角色/,
  );

  await assert.rejects(
    () =>
      command(host, {
        action: "importJson",
        importExport: { jsonText: "{}" },
      }),
    /顶层必须是数组/,
  );
});
