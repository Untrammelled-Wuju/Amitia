import test from "node:test";
import assert from "node:assert/strict";
import {
  buildPngCardBytes,
  buildTavernPayloads,
  buildZipArchive,
  command,
  exportCardBundle,
  parseImportFilePayload,
  parsePngCardBytes,
  readZipEntries,
} from "../src/runtime/index.mjs";

function createMockHost(initialCharacters = [], modelImpl = null) {
  const state = new Map();
  let nextSeq = 1;
  const characters = initialCharacters.map((c) => ({ ...c }));
  const calls = [];

  const host = {
    calls,
    characters,
    state,
    async call(method, input = {}) {
      calls.push({ method, input });
      if (method === "host.character.list") {
        return {
          items: characters.map((c) => ({ ...c })),
        };
      }
      if (method === "host.character.create") {
        const created = {
          id: `char-${nextSeq++}`,
          displayName: input.name,
          name: input.name,
          description: input.description || "",
          identity: input.identity || "",
          personality: input.personality || "",
          speakingStyle: input.speakingStyle || "",
          relationshipStyle: input.relationshipStyle || "",
          characterBase: input.characterBase || "",
          boundaryRules: input.boundaryRules || "",
          basePrompt: input.basePrompt || "",
          isDefault: Boolean(input.isDefault),
          isActive: characters.length === 0,
        };
        if (created.isDefault) {
          for (const existing of characters) existing.isDefault = false;
        }
        characters.push(created);
        return { id: created.id, character: created };
      }
      if (method === "host.character.update") {
        const target = characters.find((c) => c.id === input.characterId);
        if (!target) throw new Error("角色不存在");
        for (const key of [
          "name",
          "description",
          "identity",
          "personality",
          "speakingStyle",
          "relationshipStyle",
          "characterBase",
          "boundaryRules",
          "basePrompt",
        ]) {
          if (typeof input[key] === "string") target[key] = input[key];
        }
        if (input.isDefault) {
          for (const existing of characters) existing.isDefault = existing.id === target.id;
        }
        target.displayName = target.name;
        return { id: target.id, character: target };
      }
      if (method === "host.character.set_active") {
        const target = characters.find((c) => c.id === input.characterId);
        if (!target) throw new Error("角色不存在");
        for (const existing of characters) existing.isActive = existing.id === target.id;
        return { id: target.id, character: target };
      }
      if (method === "host.character.delete") {
        const idx = characters.findIndex((c) => c.id === input.characterId);
        if (idx < 0) throw new Error("角色不存在");
        characters.splice(idx, 1);
        return { deleted: true };
      }
      if (method === "host.state.get") {
        const row = state.get(input.key);
        if (!row) return { found: false, version: 0 };
        return { found: true, version: row.version, value: row.value };
      }
      if (method === "host.state.cas") {
        const current = state.get(input.key);
        const currentVersion = current ? current.version : 0;
        if (Number(input.expectedVersion) !== currentVersion) {
          return { ok: false, version: currentVersion };
        }
        const nextVersion = currentVersion + 1;
        state.set(input.key, { version: nextVersion, value: input.value });
        return { ok: true, version: nextVersion };
      }
      if (method === "host.model.invoke") {
        if (modelImpl) return modelImpl(input);
        return { text: "测试模型回复" };
      }
      throw new Error(`unexpected host method: ${method}`);
    },
  };
  return host;
}

test("PNG 与 CHARX ZIP 编解码支持 UTF-8 中文字符完整往返", () => {
  const card = {
    name: "莉莉丝 · 夜莺",
    description: "喜欢在雨夜阅读天文星图的观测员",
    personality: "安静、细腻",
    characterBase: "天文台顶层的守夜人",
    creator: "测试作者",
    tags: ["天文", "夜间"],
    alternateGreetings: ["欢迎来到观测室，今晚云层很薄。"],
  };
  const { v2Payload, v3Payload } = buildTavernPayloads(card);
  const pngBytes = buildPngCardBytes(v3Payload, v2Payload);
  const parsedPng = parsePngCardBytes(pngBytes);
  assert.equal(parsedPng.format, "v3_png");
  const pngFile = parseImportFilePayload({
    name: "lilith.png",
    dataBase64: Buffer.from(pngBytes).toString("base64"),
  });
  assert.equal(pngFile.card.name, "莉莉丝 · 夜莺");
  assert.equal(pngFile.card.description, card.description);

  const charxExport = exportCardBundle(card, "v3_charx");
  assert.equal(charxExport.filename, "莉莉丝 · 夜莺.charx");
  const zipEntries = readZipEntries(Buffer.from(charxExport.contentBase64, "base64"));
  assert.equal(zipEntries.length, 1);
  assert.equal(zipEntries[0].name, "card.json");
  const charxFile = parseImportFilePayload({
    name: charxExport.filename,
    dataBase64: charxExport.contentBase64,
  });
  assert.equal(charxFile.format, "v3_charx");
  assert.equal(charxFile.card.name, "莉莉丝 · 夜莺");
  assert.deepEqual(charxFile.card.tags, ["天文", "夜间"]);
});

test("角色保存同步宿主、AI 生成填充草案、沙盒试聊与导入导出流程", async () => {
  const host = createMockHost([], async (input) => {
    if (input.purpose === "character_card_workshop_generate") {
      return {
        text: "[REPLY]已为你构建夜巡馆长设定。\n```json\n{\"name\":\"塞拉\",\"identity\":\"档案馆守夜人\",\"personality\":\"理性温和\",\"scenario\":\"深夜走廊\",\"tags\":[\"奇幻\",\"书库\"]}\n```",
      };
    }
    return { text: "请小声些，古籍刚刚完成归档。" };
  });

  const loaded = await command(host, { action: "load" });
  assert.equal(loaded.form_state.stats[0].value, "0");

  const aiResult = await command(host, {
    action: "aiGenerate",
    ai: { prompt: "创建一个夜班图书管理员" },
    editor: loaded.form_state.editor,
  });
  assert.equal(aiResult.form_state.editor.name, "塞拉");
  assert.equal(aiResult.form_state.editor.scenario, "深夜走廊");
  assert.equal(aiResult.form_state.ai.messages.length, 2);

  const saved = await command(host, {
    action: "saveCharacter",
    editor: { ...aiResult.form_state.editor, isDefault: true },
  });
  assert.equal(host.characters.length, 1);
  assert.equal(host.characters[0].name, "塞拉");
  assert.equal(host.characters[0].isDefault, true);

  const sandboxRes = await command(host, {
    action: "sandboxSend",
    editor: saved.form_state.editor,
    sandbox: { message: "今晚有新书到馆吗？", messages: [] },
  });
  assert.equal(sandboxRes.form_state.sandbox.messages.length, 2);
  assert.ok(sandboxRes.form_state.sandbox.transcript.includes("古籍刚刚完成归档"));

  const exportedPng = await command(host, {
    action: "exportCard",
    editor: saved.form_state.editor,
    exportState: { format: "v3_png" },
  });
  assert.equal(exportedPng.download.filename, "塞拉.v3.png");
  assert.equal(exportedPng.download.mimeType, "image/png");

  const importPreview = await command(host, {
    action: "parseImportFiles",
    files: [
      {
        name: exportedPng.download.filename,
        mimeType: exportedPng.download.mimeType,
        dataBase64: exportedPng.download.contentBase64,
      },
    ],
  });
  assert.equal(importPreview.form_state.importState.hasPreview, true);

  const confirmed = await command(host, {
    action: "confirmImport",
    importState: importPreview.form_state.importState,
  });
  assert.equal(host.characters.length, 2);
  assert.ok(confirmed.message.includes("塞拉"));
});

test("模型调用失败原样传播原始错误", async () => {
  const host = createMockHost([], async () => {
    throw new Error("API 返回 429: quota exceeded");
  });
  await assert.rejects(
    () =>
      command(host, {
        action: "aiGenerate",
        ai: { prompt: "生成失败测试" },
      }),
    /API 返回 429: quota exceeded/,
  );
});

test("纯 JS ZIP 空归档打包异常校验", () => {
  const bytes = buildZipArchive([{ name: "empty.txt", bytes: new Uint8Array(0) }]);
  const entries = readZipEntries(bytes);
  assert.equal(entries.length, 1);
  assert.equal(entries[0].bytes.length, 0);
});
