const STATE_KEY = "v1/world-book/rules";
const VALID_SCOPES = new Set(["global", "character"]);
const VALID_MATCH_TYPES = new Set(["keyword", "exact", "regex"]);
const VALID_MATCH_SCOPES = new Set(["full_context", "user_message", "assistant_reply"]);

const MATCH_TYPE_LABELS = new Map([
  ["keyword", "关键词包含"],
  ["exact", "精确全匹配"],
  ["regex", "正则表达式"],
]);

const MATCH_SCOPE_LABELS = new Map([
  ["full_context", "上下文全文"],
  ["user_message", "仅用户消息"],
  ["assistant_reply", "仅助手回复"],
]);

const SAMPLE_IMPORT_JSON = JSON.stringify(
  [
    {
      scope: "global",
      matchType: "keyword",
      matchPattern: "晨星",
      matchScope: "full_context",
      injectContent: "晨星是远古星图的核心坐标。",
      priority: 5,
      enabled: true,
    },
    {
      scope: "character",
      matchType: "exact",
      matchPattern: "暗号",
      matchScope: "user_message",
      injectContent: "回应特定角色在深夜酒馆约定的暗语规则。",
      priority: 8,
      enabled: true,
    },
  ],
  null,
  2,
);

function generateRuleId() {
  if (globalThis.crypto && typeof globalThis.crypto.randomUUID === "function") {
    return `wb-${globalThis.crypto.randomUUID()}`;
  }
  return `wb-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

function clampPriority(value, fallback = 5) {
  const num = Number(value);
  if (!Number.isFinite(num)) return fallback;
  return Math.min(10, Math.max(0, Math.round(num)));
}

function normalizeCharacterIds(rawIds, singleId, contextCharacterId) {
  const result = [];
  const push = (val) => {
    const trimmed = String(val || "").trim();
    if (trimmed && !result.includes(trimmed)) {
      result.push(trimmed);
    }
  };
  if (Array.isArray(rawIds)) {
    for (const item of rawIds) push(item);
  } else if (typeof rawIds === "string" && rawIds.trim()) {
    for (const item of rawIds.split(",")) push(item);
  }
  if (singleId) push(singleId);
  if (result.length === 0 && contextCharacterId) push(contextCharacterId);
  return result;
}

function normalizeSecondaryKeys(raw) {
  if (Array.isArray(raw)) {
    return raw.map((item) => String(item || "").trim()).filter(Boolean);
  }
  if (typeof raw === "string") {
    return raw
      .split(/[,，\n]/)
      .map((item) => item.trim())
      .filter(Boolean);
  }
  return [];
}

function normalizeRule(raw, options = {}) {
  const src = raw && typeof raw === "object" ? raw : {};
  const fallbackCharacterId = String(options.contextCharacterId || "").trim();
  let scope = String(src.scope || "").trim().toLowerCase();
  if (!VALID_SCOPES.has(scope)) {
    const candidateIds = normalizeCharacterIds(src.characterIds, src.characterId, "");
    scope = candidateIds.length > 0 ? "character" : "global";
  }

  let characterIds =
    scope === "character"
      ? normalizeCharacterIds(src.characterIds, src.characterId, fallbackCharacterId)
      : [];
  if (scope === "character" && characterIds.length === 0) {
    throw new Error("指定角色规则必须至少选择一个目标角色");
  }

  const matchType = VALID_MATCH_TYPES.has(String(src.matchType || "").trim())
    ? String(src.matchType).trim()
    : "keyword";
  const matchScope = VALID_MATCH_SCOPES.has(String(src.matchScope || "").trim())
    ? String(src.matchScope).trim()
    : "full_context";
  const constant = Boolean(src.constant);
  const matchPattern = String(src.matchPattern || "").trim();
  const injectContent = String(src.injectContent || "").trim();
  if (!constant && !matchPattern) {
    throw new Error("匹配触发词不能为空（常驻注入规则除外）");
  }
  if (!injectContent) {
    throw new Error("注入设定内容不能为空");
  }
  if (matchType === "regex" && matchPattern) {
    new RegExp(matchPattern);
  }

  const secondaryKeys = normalizeSecondaryKeys(src.secondaryKeys ?? src.secondaryKeysText);
  const selective = Boolean(src.selective) && secondaryKeys.length > 0;
  const caseSensitive = Boolean(src.caseSensitive);
  const enabled = src.enabled === undefined ? true : Boolean(src.enabled);
  const priority = clampPriority(src.priority, 5);
  const insertionOrderRaw = Number(src.insertionOrder ?? options.defaultOrder ?? 0);
  const insertionOrder = Number.isFinite(insertionOrderRaw) ? Math.round(insertionOrderRaw) : 0;
  const now = new Date().toISOString();

  return {
    id: String(src.id || "").trim() || generateRuleId(),
    title: String(src.title || "").trim(),
    scope,
    characterIds,
    matchType,
    matchPattern,
    secondaryKeys,
    selective,
    caseSensitive,
    constant,
    matchScope,
    injectContent,
    priority,
    insertionOrder,
    enabled,
    createdAt: String(src.createdAt || "").trim() || now,
    updatedAt: String(src.updatedAt || "").trim() || now,
  };
}

function defaultEditor(contextCharacterId = "") {
  const cid = String(contextCharacterId || "").trim();
  return {
    id: "",
    title: "",
    scope: cid ? "character" : "global",
    characterIds: cid ? [cid] : [],
    matchType: "keyword",
    matchPattern: "",
    secondaryKeysText: "",
    selective: false,
    caseSensitive: false,
    constant: false,
    matchScope: "full_context",
    injectContent: "",
    priority: 5,
    enabled: true,
  };
}

function ruleToEditor(rule) {
  return {
    id: rule.id,
    title: rule.title || "",
    scope: rule.scope,
    characterIds: [...(rule.characterIds || [])],
    matchType: rule.matchType,
    matchPattern: rule.matchPattern,
    secondaryKeysText: Array.isArray(rule.secondaryKeys) ? rule.secondaryKeys.join(", ") : "",
    selective: Boolean(rule.selective),
    caseSensitive: Boolean(rule.caseSensitive),
    constant: Boolean(rule.constant),
    matchScope: rule.matchScope,
    injectContent: rule.injectContent,
    priority: rule.priority,
    enabled: Boolean(rule.enabled),
  };
}

async function listCharacters(host) {
  const catalog = await host.call("host.character.list", { includeDisabled: true });
  if (!Array.isArray(catalog?.items)) {
    throw new Error(`读取角色列表失败: ${JSON.stringify(catalog)}`);
  }
  return catalog.items.map((item) => ({
    id: String(item?.id || "").trim(),
    name: String(item?.displayName || item?.name || item?.id || "").trim(),
  })).filter((item) => item.id);
}

async function readStore(host) {
  const row = await host.call("host.state.get", { key: STATE_KEY });
  if (typeof row?.found !== "boolean") {
    throw new Error(`读取世界书状态失败: ${JSON.stringify(row)}`);
  }
  const value = row.found && row.value && typeof row.value === "object" ? row.value : {};
  const rules = Array.isArray(value.rules) ? value.rules : [];
  return {
    version: row.version || 0,
    rules,
    updatedAt: String(value.updatedAt || ""),
  };
}

async function mutateRules(host, mutator) {
  for (let attempt = 0; attempt < 5; attempt += 1) {
    const current = await readStore(host);
    const working = current.rules.map((item) => ({
      ...item,
      characterIds: Array.isArray(item.characterIds) ? [...item.characterIds] : [],
      secondaryKeys: Array.isArray(item.secondaryKeys) ? [...item.secondaryKeys] : [],
    }));
    const mutated = await mutator(working);
    const updatedAt = new Date().toISOString();
    const res = await host.call("host.state.cas", {
      key: STATE_KEY,
      expectedVersion: current.version || 0,
      newValue: { rules: mutated.rules, updatedAt },
    });
    if (res?.swapped) {
      return { rules: mutated.rules, updatedAt, extra: mutated.extra };
    }
  }
  throw new Error("世界书保存并发冲突，请重试");
}

function buildCharacterOptions(characters, includeGlobalFilter) {
  const options = [];
  if (includeGlobalFilter) {
    options.push({ label: "全部规则（含全局与所有角色）", value: "__all__" });
    options.push({ label: "仅全局世界书", value: "__global__" });
  }
  for (const ch of characters) {
    options.push({ label: ch.name || ch.id, value: ch.id });
  }
  return options;
}

function characterNameMap(characters) {
  const map = new Map();
  for (const ch of characters) {
    map.set(ch.id, ch.name || ch.id);
  }
  return map;
}

function decorateRule(rule, nameMap) {
  const charNames = (rule.characterIds || []).map((id) => nameMap.get(id) || id);
  const scopeText =
    rule.scope === "global"
      ? "全局世界书"
      : `角色：${charNames.join("、") || "未指定"}`;
  const matchTypeLabel = rule.constant
    ? "常驻注入"
    : (MATCH_TYPE_LABELS.get(rule.matchType) || rule.matchType);
  const matchScopeLabel = MATCH_SCOPE_LABELS.get(rule.matchScope) || rule.matchScope;
  const triggerText = rule.constant
    ? "常驻生效"
    : rule.matchPattern;
  const displayTitle = rule.title ? `${rule.title} · ${triggerText}` : triggerText;
  const summary = rule.injectContent.length > 90
    ? `${rule.injectContent.slice(0, 90)}…`
    : rule.injectContent;
  return {
    ...rule,
    title: displayTitle,
    rawTitle: rule.title || "",
    summary,
    scopeText,
    scopeBadge: charNames.length > 0 ? charNames.join(" / ") : "全局",
    statusText: rule.enabled ? "已启用" : "已停用",
    toggleLabel: rule.enabled ? "停用" : "启用",
    subtitle: `${scopeText} · ${matchTypeLabel} · ${matchScopeLabel} · 优先级 ${rule.priority} · ${rule.enabled ? "已启用" : "已停用"}`,
  };
}

function filterAndSortRules(rules, filter, contextCharacterId) {
  const cidFilter = String(filter?.characterId || "").trim();
  const matchTypeFilter = String(filter?.matchType || "").trim();
  const keyword = String(filter?.keyword || "").trim().toLowerCase();

  const filtered = rules.filter((rule) => {
    if (cidFilter === "__global__") {
      if (rule.scope !== "global") return false;
    } else if (cidFilter && cidFilter !== "__all__") {
      const targetIds = Array.isArray(rule.characterIds) ? rule.characterIds : [];
      if (filter?.includeGlobalInCharacterView) {
        if (rule.scope !== "global" && !targetIds.includes(cidFilter)) return false;
      } else {
        if (rule.scope !== "character" || !targetIds.includes(cidFilter)) return false;
      }
    } else if (!cidFilter && contextCharacterId) {
      const targetIds = Array.isArray(rule.characterIds) ? rule.characterIds : [];
      if (filter?.includeGlobalInCharacterView) {
        if (rule.scope !== "global" && !targetIds.includes(contextCharacterId)) return false;
      } else {
        if (rule.scope !== "character" || !targetIds.includes(contextCharacterId)) return false;
      }
    }

    if (matchTypeFilter && matchTypeFilter !== "all" && rule.matchType !== matchTypeFilter) {
      return false;
    }

    if (keyword) {
      const hay = `${rule.title || ""}\n${rule.matchPattern || ""}\n${rule.injectContent || ""}`.toLowerCase();
      if (!hay.includes(keyword)) return false;
    }
    return true;
  });

  filtered.sort((a, b) => {
    if ((b.priority || 0) !== (a.priority || 0)) {
      return (b.priority || 0) - (a.priority || 0);
    }
    if ((a.insertionOrder || 0) !== (b.insertionOrder || 0)) {
      return (a.insertionOrder || 0) - (b.insertionOrder || 0);
    }
    return String(a.id || "").localeCompare(String(b.id || ""));
  });
  return filtered;
}

function extractSearchSource(input, matchScope) {
  const msg = String(input?.message || input?.text || "");
  const userMsg = String(input?.userMessage || input?.userText || msg);
  const assistantMsg = String(input?.assistantMessage || input?.assistantText || "");
  if (matchScope === "user_message") return userMsg;
  if (matchScope === "assistant_reply") return assistantMsg;
  if (Array.isArray(input?.history) && input.history.length > 0) {
    const joined = input.history
      .map((item) => String(item?.content || item?.text || ""))
      .filter(Boolean)
      .join("\n");
    return [joined, msg].filter(Boolean).join("\n");
  }
  return msg;
}

function matchPatternSingle(text, pattern, matchType, caseSensitive) {
  if (!pattern || !text) return null;
  if (matchType === "regex") {
    const regex = new RegExp(pattern, caseSensitive ? "" : "i");
    const found = text.match(regex);
    return found ? found[0] : null;
  }
  if (matchType === "exact") {
    const trimmed = text.trim();
    const pat = pattern.trim();
    const ok = caseSensitive
      ? trimmed === pat
      : trimmed.toLowerCase() === pat.toLowerCase();
    return ok ? trimmed : null;
  }
  const source = caseSensitive ? text : text.toLowerCase();
  const needle = caseSensitive ? pattern : pattern.toLowerCase();
  const idx = source.indexOf(needle);
  if (idx < 0) return null;
  return text.slice(idx, idx + pattern.length);
}

function ruleMatches(rule, input) {
  if (!rule.enabled) return null;
  const sourceText = extractSearchSource(input, rule.matchScope);
  if (rule.constant) {
    return { rule, hitText: "[常驻规则]" };
  }
  const primaryHit = matchPatternSingle(
    sourceText,
    rule.matchPattern,
    rule.matchType,
    rule.caseSensitive,
  );
  if (!primaryHit) return null;
  if (rule.selective && Array.isArray(rule.secondaryKeys) && rule.secondaryKeys.length > 0) {
    const hasSecondary = rule.secondaryKeys.some((key) =>
      Boolean(matchPatternSingle(sourceText, key, "keyword", rule.caseSensitive)),
    );
    if (!hasSecondary) return null;
  }
  return { rule, hitText: primaryHit };
}

function matchWorldBookRules(rules, input) {
  const characterId = String(input?.characterId || "").trim();
  const applicable = rules.filter((rule) => {
    if (!rule.enabled) return false;
    if (rule.scope === "global") return true;
    const ids = Array.isArray(rule.characterIds) ? rule.characterIds : [];
    return Boolean(characterId && ids.includes(characterId));
  });

  const hits = [];
  for (const rule of applicable) {
    const hit = ruleMatches(rule, input);
    if (hit) hits.push(hit);
  }
  hits.sort((a, b) => {
    if ((b.rule.priority || 0) !== (a.rule.priority || 0)) {
      return (b.rule.priority || 0) - (a.rule.priority || 0);
    }
    if ((a.rule.insertionOrder || 0) !== (b.rule.insertionOrder || 0)) {
      return (a.rule.insertionOrder || 0) - (b.rule.insertionOrder || 0);
    }
    return String(a.rule.id || "").localeCompare(String(b.rule.id || ""));
  });
  return hits;
}

function buildViewState({
  rules,
  characters,
  contextCharacterId,
  filter,
  editor,
  test,
  importExport,
  ui,
  statusText = "",
}) {
  const nameMap = characterNameMap(characters);
  const resolvedFilter = {
    characterId:
      filter?.characterId !== undefined
        ? String(filter.characterId)
        : contextCharacterId || "__all__",
    matchType: String(filter?.matchType || "all"),
    keyword: String(filter?.keyword || ""),
    includeGlobalInCharacterView:
      filter?.includeGlobalInCharacterView !== undefined
        ? Boolean(filter.includeGlobalInCharacterView)
        : true,
  };
  const visibleRules = filterAndSortRules(rules, resolvedFilter, contextCharacterId).map((rule) =>
    decorateRule(rule, nameMap),
  );
  const globalCount = rules.filter((r) => r.scope === "global").length;
  const charCount = rules.filter((r) => r.scope === "character").length;
  const enabledCount = rules.filter((r) => r.enabled).length;

  return {
    form_state: {
      filter: resolvedFilter,
      editor: editor || defaultEditor(contextCharacterId),
      test: test || {
        text: "",
        characterId: contextCharacterId || "",
        results: [],
        summary: "输入测试文本后点击执行测试",
      },
      importExport: importExport || {
        jsonText: "",
        exportText: "",
        resultText: "",
      },
      ui: ui || {
        activePanel: "none",
      },
      rules: visibleRules,
      stats: [
        { label: "规则总数", value: `${rules.length} 条（当前视图 ${visibleRules.length} 条）` },
        { label: "已启用", value: `${enabledCount} 条` },
        { label: "全局规则", value: `${globalCount} 条` },
        { label: "指定角色规则", value: `${charCount} 条` },
      ],
      filterCharacterOptions: buildCharacterOptions(characters, true),
      assignCharacterOptions: buildCharacterOptions(characters, false),
      statusText: statusText || `共 ${rules.length} 条规则，已显示 ${visibleRules.length} 条`,
    },
  };
}

function parseImportItems(rawText, contextCharacterId) {
  const parsed = JSON.parse(String(rawText || ""));
  if (!Array.isArray(parsed)) {
    throw new Error("导入失败：JSON 顶层必须是数组");
  }
  return parsed.map((item, idx) => {
    try {
      return normalizeRule(item, { contextCharacterId, defaultOrder: idx });
    } catch (error) {
      const msg = error instanceof Error ? error.message : String(error);
      throw new Error(`第 ${idx + 1} 条规则无效: ${msg}`);
    }
  });
}

async function command(host, input) {
  const action = String(input?.action || "load").trim();
  const contextCharacterId = String(input?.contextCharacterId || input?.characterId || "").trim();
  const characters = await listCharacters(host);
  const currentFilter = input?.filter;
  const currentUi = input?.ui;
  const currentTest = input?.test;
  const currentImportExport = input?.importExport;

  if (action === "load" || action === "filter") {
    const store = await readStore(host);
    return {
      ok: true,
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: input?.editor || defaultEditor(contextCharacterId),
        test: currentTest,
        importExport: currentImportExport,
        ui: currentUi,
      }),
    };
  }

  if (action === "openCreate") {
    const store = await readStore(host);
    return {
      ok: true,
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: defaultEditor(contextCharacterId),
        test: currentTest,
        importExport: currentImportExport,
        ui: { activePanel: "editor" },
        statusText: "正在新建世界书规则",
      }),
    };
  }

  if (action === "openEdit") {
    const store = await readStore(host);
    const id = String(input?.id || input?.ruleId || "").trim();
    const target = store.rules.find((r) => r.id === id);
    if (!target) {
      throw new Error(`未找到要编辑的世界书规则: ${id}`);
    }
    return {
      ok: true,
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: ruleToEditor(target),
        test: currentTest,
        importExport: currentImportExport,
        ui: { activePanel: "editor" },
        statusText: `正在编辑规则: ${target.title || target.matchPattern}`,
      }),
    };
  }

  if (action === "toggleTestPanel") {
    const store = await readStore(host);
    const nextPanel = currentUi?.activePanel === "test" ? "none" : "test";
    return {
      ok: true,
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: input?.editor,
        test: currentTest,
        importExport: currentImportExport,
        ui: { activePanel: nextPanel },
      }),
    };
  }

  if (action === "toggleImportPanel") {
    const store = await readStore(host);
    const nextPanel = currentUi?.activePanel === "importExport" ? "none" : "importExport";
    const visibleRules = filterAndSortRules(store.rules, currentFilter, contextCharacterId);
    const exportText = JSON.stringify(visibleRules, null, 2);
    return {
      ok: true,
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: input?.editor,
        test: currentTest,
        importExport: {
          jsonText: currentImportExport?.jsonText || "",
          exportText,
          resultText: currentImportExport?.resultText || "",
        },
        ui: { activePanel: nextPanel },
      }),
    };
  }

  if (action === "closePanel") {
    const store = await readStore(host);
    return {
      ok: true,
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: defaultEditor(contextCharacterId),
        test: currentTest,
        importExport: currentImportExport,
        ui: { activePanel: "none" },
      }),
    };
  }

  if (action === "saveRule") {
    const rawEditor = input?.editor || input?.rule;
    if (!rawEditor || typeof rawEditor !== "object") {
      throw new Error("缺少世界书规则表单内容");
    }
    const editingId = String(rawEditor.id || "").trim();
    const saved = await mutateRules(host, (rules) => {
      const existingIdx = editingId ? rules.findIndex((r) => r.id === editingId) : -1;
      const existing = existingIdx >= 0 ? rules[existingIdx] : null;
      const normalized = normalizeRule(
        {
          ...rawEditor,
          id: existing ? existing.id : undefined,
          createdAt: existing?.createdAt,
          updatedAt: new Date().toISOString(),
        },
        {
          contextCharacterId,
          defaultOrder: existing ? existing.insertionOrder : rules.length,
        },
      );
      if (existingIdx >= 0) {
        rules[existingIdx] = normalized;
      } else {
        rules.push(normalized);
      }
      return { rules, extra: normalized };
    });
    return {
      ok: true,
      message: editingId ? "世界书规则已更新" : "世界书规则已创建",
      ...buildViewState({
        rules: saved.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: defaultEditor(contextCharacterId),
        test: currentTest,
        importExport: currentImportExport,
        ui: { activePanel: "none" },
        statusText: editingId ? "规则已保存更新" : "已添加新规则",
      }),
    };
  }

  if (action === "toggleRule") {
    const id = String(input?.id || input?.ruleId || "").trim();
    if (!id) throw new Error("缺少规则 ID");
    const saved = await mutateRules(host, (rules) => {
      const idx = rules.findIndex((r) => r.id === id);
      if (idx < 0) throw new Error(`未找到规则: ${id}`);
      rules[idx] = {
        ...rules[idx],
        enabled: !rules[idx].enabled,
        updatedAt: new Date().toISOString(),
      };
      return { rules, extra: rules[idx] };
    });
    return {
      ok: true,
      message: saved.extra.enabled ? "已启用规则" : "已停用规则",
      ...buildViewState({
        rules: saved.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: input?.editor,
        test: currentTest,
        importExport: currentImportExport,
        ui: currentUi,
      }),
    };
  }

  if (action === "deleteRule") {
    const id = String(input?.id || input?.ruleId || "").trim();
    if (!id) throw new Error("缺少规则 ID");
    const saved = await mutateRules(host, (rules) => {
      const next = rules.filter((r) => r.id !== id);
      if (next.length === rules.length) {
        throw new Error(`未找到要删除的规则: ${id}`);
      }
      return { rules: next };
    });
    return {
      ok: true,
      message: "世界书规则已删除",
      ...buildViewState({
        rules: saved.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: defaultEditor(contextCharacterId),
        test: currentTest,
        importExport: currentImportExport,
        ui: { activePanel: "none" },
      }),
    };
  }

  if (action === "testMatch") {
    const store = await readStore(host);
    const text = String(input?.test?.text ?? input?.text ?? "");
    if (!text.trim()) {
      throw new Error("请输入要测试的对话文本");
    }
    const targetCharId = String(
      input?.test?.characterId || contextCharacterId || "",
    ).trim();
    const hits = matchWorldBookRules(store.rules, {
      characterId: targetCharId,
      message: text,
      userMessage: text,
      assistantMessage: text,
    });
    const nameMap = characterNameMap(characters);
    const results = hits.map((item) => ({
      ...decorateRule(item.rule, nameMap),
      hitText: item.hitText,
      subtitle: `命中片段「${item.hitText}」 · 优先级 ${item.rule.priority} · ${
        item.rule.scope === "global" ? "全局" : "角色指定"
      }`,
    }));
    const summary =
      results.length > 0
        ? `命中 ${results.length} 条世界书规则（已按优先级排序）`
        : "未命中任何已启用规则";
    return {
      ok: true,
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: input?.editor,
        test: {
          text,
          characterId: targetCharId,
          results,
          summary,
        },
        importExport: currentImportExport,
        ui: { activePanel: "test" },
        statusText: summary,
      }),
    };
  }

  if (action === "applySampleJson") {
    const store = await readStore(host);
    return {
      ok: true,
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: input?.editor,
        test: currentTest,
        importExport: {
          jsonText: SAMPLE_IMPORT_JSON,
          exportText: currentImportExport?.exportText || "",
          resultText: "已填入示例 JSON，可点击确认导入或修改后导入",
        },
        ui: { activePanel: "importExport" },
      }),
    };
  }

  if (action === "importJson") {
    const jsonText = String(input?.importExport?.jsonText ?? input?.jsonText ?? "").trim();
    if (!jsonText) {
      throw new Error("请先粘贴世界书 JSON 数组内容");
    }
    const imported = parseImportItems(jsonText, contextCharacterId);
    const saved = await mutateRules(host, (rules) => {
      const existingIds = new Set(rules.map((r) => r.id));
      for (const item of imported) {
        if (existingIds.has(item.id)) {
          const idx = rules.findIndex((r) => r.id === item.id);
          rules[idx] = item;
        } else {
          rules.push(item);
          existingIds.add(item.id);
        }
      }
      return { rules };
    });
    const exportText = JSON.stringify(
      filterAndSortRules(saved.rules, currentFilter, contextCharacterId),
      null,
      2,
    );
    return {
      ok: true,
      message: `已导入 ${imported.length} 条世界书规则`,
      ...buildViewState({
        rules: saved.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: input?.editor,
        test: currentTest,
        importExport: {
          jsonText: "",
          exportText,
          resultText: `导入完成：共写入 ${imported.length} 条规则`,
        },
        ui: { activePanel: "importExport" },
      }),
    };
  }

  if (action === "exportJson") {
    const store = await readStore(host);
    const visibleRules = filterAndSortRules(store.rules, currentFilter, contextCharacterId);
    const exportText = JSON.stringify(visibleRules, null, 2);
    return {
      ok: true,
      message: `已导出 ${visibleRules.length} 条世界书规则`,
      download: {
        filename: contextCharacterId
          ? `world-book-${contextCharacterId}.json`
          : "world-book-rules.json",
        mimeType: "application/json;charset=utf-8",
        content: exportText,
      },
      ...buildViewState({
        rules: store.rules,
        characters,
        contextCharacterId,
        filter: currentFilter,
        editor: input?.editor,
        test: currentTest,
        importExport: {
          jsonText: currentImportExport?.jsonText || "",
          exportText,
          resultText: `已准备 ${visibleRules.length} 条导出数据（桌面端已触发文件下载）`,
        },
        ui: { activePanel: "importExport" },
      }),
    };
  }

  throw new Error(`未知世界书操作: ${action}`);
}

async function context(host, input) {
  const store = await readStore(host);
  const hits = matchWorldBookRules(store.rules, input || {});
  if (hits.length === 0) {
    return { sections: [] };
  }
  const lines = ["【世界书命中设定】"];
  for (const hit of hits) {
    const scopeLabel = hit.rule.scope === "global" ? "全局" : "角色专属";
    const header = hit.rule.title
      ? `- [${scopeLabel}｜${hit.rule.title}｜触发: ${hit.hitText}] `
      : `- [${scopeLabel}｜触发: ${hit.hitText}] `;
    lines.push(`${header}${hit.rule.injectContent}`);
  }
  return {
    sections: [
      {
        id: "world-book:matched",
        priority: 235,
        content: lines.join("\n"),
      },
    ],
  };
}

const extension = {
  async activate({ host, handlers }) {
    handlers.bindTool("command", (input) => command(host, input));
    handlers.bindTool("context", (input) => context(host, input));
  },
};

if (typeof globalThis.defineExtension === "function") {
  globalThis.defineExtension(extension);
}

export {
  command,
  context,
  matchWorldBookRules,
  normalizeRule,
  parseImportItems,
};

export default extension;
