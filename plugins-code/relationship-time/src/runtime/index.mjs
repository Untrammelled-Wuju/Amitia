const DEFAULT_EXPECTED_GAP_SECONDS = 45 * 3600;
const MIN_EXPECTED_GAP_SECONDS = 3600;
const MAX_EXPECTED_GAP_SECONDS = 14 * 86400;
const MAX_GAP_SAMPLES = 30;
const MAX_COMMIT_IDS = 128;

const VALID_SENSITIVITIES = new Set(["conservative", "balanced", "expressive"]);

const DEFAULT_SETTINGS = {
  enabled: true,
  reunionEnabled: true,
  sensitivity: "balanced",
  maxMentionSentences: 1,
  allowMemoryRecall: true,
  allowRelationshipAge: true,
  allowProactiveReference: false,
  allowReunionMention: true,
};

function defaultState() {
  return {
    firstInteractionAt: "",
    lastSuccessfulExchangeAt: "",
    lastAssistantContactAt: "",
    expectedGapSeconds: DEFAULT_EXPECTED_GAP_SECONDS,
    gapSamples: [],
    interactionCount: 0,
    continuityScore: 100,
    reacclimationTurnsLeft: 0,
    pendingReunion: null,
    recentCommits: [],
  };
}

function clampInt(value, fallback, min, max) {
  const num = Number(value);
  if (!Number.isFinite(num)) return fallback;
  return Math.min(max, Math.max(min, Math.round(num)));
}

function normalizeSettings(raw, existing) {
  const src = raw && typeof raw === "object" ? raw : {};
  const base = existing || DEFAULT_SETTINGS;
  const sensitivityRaw = String(src.sensitivity ?? base.sensitivity ?? "balanced").trim().toLowerCase();
  const sensitivity = VALID_SENSITIVITIES.has(sensitivityRaw) ? sensitivityRaw : "balanced";
  return {
    enabled: typeof src.enabled === "boolean" ? src.enabled : Boolean(base.enabled),
    reunionEnabled: typeof src.reunionEnabled === "boolean" ? src.reunionEnabled : Boolean(base.reunionEnabled),
    sensitivity,
    maxMentionSentences: clampInt(src.maxMentionSentences ?? base.maxMentionSentences, 1, 0, 5),
    allowMemoryRecall: typeof src.allowMemoryRecall === "boolean" ? src.allowMemoryRecall : Boolean(base.allowMemoryRecall),
    allowRelationshipAge: typeof src.allowRelationshipAge === "boolean" ? src.allowRelationshipAge : Boolean(base.allowRelationshipAge),
    allowProactiveReference: typeof src.allowProactiveReference === "boolean" ? src.allowProactiveReference : Boolean(base.allowProactiveReference),
    allowReunionMention: typeof src.allowReunionMention === "boolean" ? src.allowReunionMention : Boolean(base.allowReunionMention),
  };
}

function normalizeState(raw) {
  const base = defaultState();
  if (!raw || typeof raw !== "object") return base;
  return {
    firstInteractionAt: String(raw.firstInteractionAt || ""),
    lastSuccessfulExchangeAt: String(raw.lastSuccessfulExchangeAt || ""),
    lastAssistantContactAt: String(raw.lastAssistantContactAt || ""),
    expectedGapSeconds: clampInt(raw.expectedGapSeconds, DEFAULT_EXPECTED_GAP_SECONDS, MIN_EXPECTED_GAP_SECONDS, MAX_EXPECTED_GAP_SECONDS),
    gapSamples: Array.isArray(raw.gapSamples)
      ? raw.gapSamples.map((v) => Number(v)).filter((v) => Number.isFinite(v) && v >= 60).slice(-MAX_GAP_SAMPLES)
      : [],
    interactionCount: Math.max(0, Math.round(Number(raw.interactionCount || 0))),
    continuityScore: clampInt(raw.continuityScore, 100, 0, 100),
    reacclimationTurnsLeft: Math.max(0, Math.round(Number(raw.reacclimationTurnsLeft || 0))),
    pendingReunion: raw.pendingReunion && typeof raw.pendingReunion === "object" ? raw.pendingReunion : null,
    recentCommits: Array.isArray(raw.recentCommits) ? raw.recentCommits.map(String).filter(Boolean).slice(-MAX_COMMIT_IDS) : [],
  };
}

function resolveSpaceId(input) {
  return String(input?.spaceId || input?.payload?.spaceId || input?.payload?.scope?.spaceId || "default").trim() || "default";
}

function resolveCharacterId(input) {
  return String(
    input?.characterId ||
      input?.payload?.characterId ||
      input?.payload?.scope?.characterId ||
      input?.scope?.characterId ||
      "",
  ).trim();
}

function settingsKey(characterId) {
  return `v1/settings/${encodeURIComponent(characterId)}`;
}

function stateKey(spaceId, characterId) {
  return `v1/state/${encodeURIComponent(spaceId)}/${encodeURIComponent(characterId)}`;
}

async function resolveCharacter(host, characterId) {
  const catalog = await host.call("host.character.list", { includeDisabled: true });
  if (!Array.isArray(catalog?.items)) {
    throw new Error(`无法读取角色列表: ${JSON.stringify(catalog)}`);
  }
  const targetId = String(characterId || "").trim();
  if (!targetId) {
    throw new Error("缺少角色 ID");
  }
  const found = catalog.items.find((item) => String(item?.id || "") === targetId);
  if (!found) {
    throw new Error(`角色不属于当前空间: ${targetId}`);
  }
  return found;
}

async function getStateEntry(host, key, normalizer) {
  const row = await host.call("host.state.get", { key });
  if (typeof row?.found !== "boolean") {
    throw new Error(`读取插件状态失败: ${JSON.stringify(row)}`);
  }
  return {
    found: row.found,
    version: row.version || 0,
    value: normalizer(row.found ? row.value : null),
  };
}

async function updateWithCas(host, key, normalizer, mutator) {
  for (let attempt = 0; attempt < 4; attempt += 1) {
    const current = await getStateEntry(host, key, normalizer);
    const next = mutator(current.value);
    const res = await host.call("host.state.cas", {
      key,
      expectedVersion: current.version,
      newValue: next,
    });
    if (res?.swapped) {
      return next;
    }
  }
  throw new Error(`关系时间状态并发写入冲突: ${key}`);
}

function median(values) {
  if (!values.length) return DEFAULT_EXPECTED_GAP_SECONDS;
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  if (sorted.length % 2 === 1) return sorted[mid];
  return Math.round((sorted[mid - 1] + sorted[mid]) / 2);
}

function parseInstant(raw, fallbackMs = Date.now()) {
  if (!raw) return fallbackMs;
  const ms = Date.parse(String(raw));
  return Number.isFinite(ms) ? ms : fallbackMs;
}

function formatDateTime(iso) {
  if (!iso) return "暂无成功互动";
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "暂无成功互动";
  const d = new Date(ms);
  const year = d.getFullYear();
  if (year <= 1) return "暂无成功互动";
  const month = d.getMonth() + 1;
  const day = d.getDate();
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${year}年${month}月${day}日 ${hh}:${mm}`;
}

function formatDuration(seconds) {
  const total = Math.max(0, Math.round(Number(seconds || 0)));
  if (total <= 0) return "0 分钟";
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const parts = [];
  if (days > 0) parts.push(`${days} 天`);
  if (hours > 0) parts.push(`${hours} 小时`);
  if (minutes > 0 && days === 0) parts.push(`${minutes} 分钟`);
  return parts.length ? parts.join(" ") : `${total} 秒`;
}

function sensitivityThresholds(sensitivity) {
  if (sensitivity === "conservative") {
    return { noticeable: 3.0, long: 5.5, extended: 10.0, minSeconds: 18 * 3600 };
  }
  if (sensitivity === "expressive") {
    return { noticeable: 1.8, long: 3.2, extended: 6.5, minSeconds: 8 * 3600 };
  }
  return { noticeable: 2.2, long: 4.0, extended: 8.0, minSeconds: 12 * 3600 };
}

function evaluateReunion(state, settings, nowMs) {
  if (!state.lastSuccessfulExchangeAt) {
    return { level: "none", normalizedGap: 0, gapSeconds: 0, ageDays: 0, continuityScore: 100, reacclimationTurnsLeft: 0 };
  }
  const firstMs = parseInstant(state.firstInteractionAt, nowMs);
  const lastMs = parseInstant(state.lastSuccessfulExchangeAt, nowMs);
  const ageDays = Math.max(0, Math.floor((nowMs - firstMs) / 86400000));
  const gapSeconds = Math.max(0, Math.floor((nowMs - lastMs) / 1000));
  const expected = Math.max(MIN_EXPECTED_GAP_SECONDS, state.expectedGapSeconds || DEFAULT_EXPECTED_GAP_SECONDS);
  const normalizedGap = gapSeconds / expected;
  const thresholds = sensitivityThresholds(settings.sensitivity);

  let level = "none";
  if (gapSeconds >= thresholds.minSeconds) {
    if (normalizedGap >= thresholds.extended) level = "extended";
    else if (normalizedGap >= thresholds.long) level = "long";
    else if (normalizedGap >= thresholds.noticeable) level = "noticeable";
  }

  let continuityScore = state.continuityScore;
  let reacclimationTurnsLeft = state.reacclimationTurnsLeft;
  if (level === "extended") {
    continuityScore = Math.max(60, Math.min(continuityScore, 75));
    reacclimationTurnsLeft = Math.max(reacclimationTurnsLeft, 2);
  } else if (level === "long") {
    continuityScore = Math.max(72, Math.min(continuityScore, 85));
    reacclimationTurnsLeft = Math.max(reacclimationTurnsLeft, 1);
  } else if (level === "noticeable") {
    continuityScore = Math.max(85, Math.min(continuityScore, 92));
  }

  return { level, normalizedGap, gapSeconds, ageDays, continuityScore, reacclimationTurnsLeft };
}

function buildStatusView(characterId, characterName, state, nowMs) {
  const firstMs = state.firstInteractionAt ? parseInstant(state.firstInteractionAt, nowMs) : 0;
  const ageDays = firstMs > 0 ? Math.max(0, Math.floor((nowMs - firstMs) / 86400000)) : 0;
  return {
    characterId,
    characterName,
    serviceStatus: "服务可用",
    statusSummary: {
      "首次互动": formatDateTime(state.firstInteractionAt),
      "关系持续": `${ageDays} 天`,
      "最近成功互动": formatDateTime(state.lastSuccessfulExchangeAt),
      "期望互动间隔": formatDuration(state.expectedGapSeconds),
      "连续性": `${state.continuityScore}%`,
      "重新适应剩余回合": String(state.reacclimationTurnsLeft),
    },
  };
}

function buildPromptSection(settings, state, evaluation, input) {
  if (!settings.enabled) return "";
  const lines = ["【关系时间上下文】"];
  if (!state.firstInteractionAt || state.interactionCount === 0) {
    lines.push("- 当前为首次互动起点，请自然展开交流，不必提及关系时长或重逢。");
    return lines.join("\n");
  }
  if (settings.allowRelationshipAge) {
    lines.push(`- 双方已相识 ${evaluation.ageDays} 天，累计成功互动 ${state.interactionCount} 次，期望互动间隔约 ${formatDuration(state.expectedGapSeconds)}。`);
  }
  if (evaluation.gapSeconds > 0) {
    lines.push(`- 距离上次成功互动过去了 ${formatDuration(evaluation.gapSeconds)}，当前连续性为 ${evaluation.continuityScore}%。`);
  }
  if (evaluation.reacclimationTurnsLeft > 0) {
    lines.push(`- 当前仍处于恢复熟络阶段（剩余约 ${evaluation.reacclimationTurnsLeft} 回合），语气请自然过渡，不突兀也不过分生疏。`);
  }
  if (settings.reunionEnabled && evaluation.level !== "none") {
    const levelLabel = evaluation.level === "extended" ? "较长时间未见" : evaluation.level === "long" ? "明显隔了一段时间" : "稍隔了一阵";
    if (!settings.allowReunionMention || settings.maxMentionSentences <= 0) {
      lines.push(`- 已识别重逢状态（${levelLabel}），但设置禁止或限制显式提及（最多 ${settings.maxMentionSentences} 句），请仅在语气中自然保持连续性。`);
    } else {
      lines.push(`- 触发久别重逢规则（${levelLabel}）：若贴合当前话题，最多用 ${settings.maxMentionSentences} 句自然带出久别问候，禁止因自然离线表达指责或降低好感。`);
    }
  }
  if (settings.allowMemoryRecall) {
    lines.push("- 允许结合当前关系阶段与历史共同经历回忆相关记忆。");
  }
  if (input?.isInternal && !settings.allowProactiveReference) {
    lines.push("- 当前为内部/主动上下文：禁止引用相识时长或关系节奏。");
  } else if (settings.allowProactiveReference && input?.isInternal) {
    lines.push("- 主动任务在符合规则时允许自然引用相识时长或互动节奏。");
  }
  return lines.join("\n");
}

async function command(host, input) {
  const action = String(input?.action || "load").trim();
  const characterId = resolveCharacterId(input);
  const spaceId = resolveSpaceId(input);
  const role = await resolveCharacter(host, characterId);
  const characterName = String(role.displayName || role.name || characterId);

  if (action === "load") {
    const settingsEntry = await getStateEntry(host, settingsKey(characterId), (v) => normalizeSettings(v, DEFAULT_SETTINGS));
    const stateEntry = await getStateEntry(host, stateKey(spaceId, characterId), normalizeState);
    const view = buildStatusView(characterId, characterName, stateEntry.value, Date.now());
    return {
      ok: true,
      form_state: { config: settingsEntry.value },
      view,
    };
  }

  if (action === "save") {
    const rawConfig = input?.config || input?.payload?.config || input?.form_state?.config;
    if (!rawConfig || typeof rawConfig !== "object") {
      throw new Error("缺少要保存的关系时间配置");
    }
    const saved = await updateWithCas(host, settingsKey(characterId), (v) => normalizeSettings(v, DEFAULT_SETTINGS), (prev) => normalizeSettings(rawConfig, prev));
    const stateEntry = await getStateEntry(host, stateKey(spaceId, characterId), normalizeState);
    const view = buildStatusView(characterId, characterName, stateEntry.value, Date.now());
    return {
      ok: true,
      form_state: { config: saved },
      view,
      message: "关系时间设置已保存",
    };
  }

  if (action === "reset") {
    const saved = await updateWithCas(host, settingsKey(characterId), (v) => normalizeSettings(v, DEFAULT_SETTINGS), () => ({ ...DEFAULT_SETTINGS }));
    const stateEntry = await getStateEntry(host, stateKey(spaceId, characterId), normalizeState);
    const view = buildStatusView(characterId, characterName, stateEntry.value, Date.now());
    return {
      ok: true,
      form_state: { config: saved },
      view,
      message: "已重置为默认关系时间设置",
    };
  }

  throw new Error(`未知操作: ${action}`);
}

async function commitTurn(host, input) {
  const characterId = resolveCharacterId(input);
  const spaceId = resolveSpaceId(input);
  if (!characterId) {
    throw new Error("缺少角色 ID");
  }
  const commitId = String(input?.turnId || input?.requestId || input?.messageId || "").trim();
  const key = stateKey(spaceId, characterId);
  const nowMs = parseInstant(input?.at, Date.now());
  const nowIso = new Date(nowMs).toISOString();
  const settingsEntry = await getStateEntry(host, settingsKey(characterId), (v) => normalizeSettings(v, DEFAULT_SETTINGS));

  if (input?.abort === true) {
    await updateWithCas(host, key, normalizeState, (state) => {
      if (state.pendingReunion && commitId && state.pendingReunion.claimedTurnId === commitId) {
        return { ...state, pendingReunion: null };
      }
      return state;
    });
    return { ok: true, aborted: true };
  }

  const nextState = await updateWithCas(host, key, normalizeState, (state) => {
    if (commitId && state.recentCommits.includes(commitId)) {
      return state;
    }
    const prevLastMs = state.lastSuccessfulExchangeAt ? parseInstant(state.lastSuccessfulExchangeAt, nowMs) : 0;
    const gapSeconds = prevLastMs > 0 ? Math.max(0, Math.round((nowMs - prevLastMs) / 1000)) : 0;
    const gapSamples = gapSeconds >= 60 ? [...state.gapSamples, gapSeconds].slice(-MAX_GAP_SAMPLES) : state.gapSamples;
    const expectedGapSeconds = gapSamples.length > 0
      ? clampInt(median(gapSamples), DEFAULT_EXPECTED_GAP_SECONDS, MIN_EXPECTED_GAP_SECONDS, MAX_EXPECTED_GAP_SECONDS)
      : state.expectedGapSeconds;

    const evaluation = evaluateReunion(state, settingsEntry.value, nowMs);
    const reacclimationTurnsLeft = evaluation.reacclimationTurnsLeft > 0
      ? Math.max(0, evaluation.reacclimationTurnsLeft - 1)
      : 0;
    const continuityScore = reacclimationTurnsLeft === 0
      ? Math.min(100, Math.max(evaluation.continuityScore, state.continuityScore + 8))
      : evaluation.continuityScore;

    return {
      firstInteractionAt: state.firstInteractionAt || nowIso,
      lastSuccessfulExchangeAt: nowIso,
      lastAssistantContactAt: input?.assistantInitiated ? nowIso : state.lastAssistantContactAt,
      expectedGapSeconds,
      gapSamples,
      interactionCount: state.interactionCount + 1,
      continuityScore,
      reacclimationTurnsLeft,
      pendingReunion: null,
      recentCommits: commitId ? [...state.recentCommits, commitId].slice(-MAX_COMMIT_IDS) : state.recentCommits,
    };
  });

  return {
    ok: true,
    interactionCount: nextState.interactionCount,
    continuityScore: nextState.continuityScore,
  };
}

async function context(host, input) {
  if (input?.abort === true || input?.phase === "commit") {
    return commitTurn(host, input);
  }
  const characterId = resolveCharacterId(input);
  const spaceId = resolveSpaceId(input);
  if (!characterId) {
    throw new Error("缺少角色 ID");
  }
  const nowMs = parseInstant(input?.at, Date.now());
  const settingsEntry = await getStateEntry(host, settingsKey(characterId), (v) => normalizeSettings(v, DEFAULT_SETTINGS));
  if (!settingsEntry.value.enabled) {
    return { sections: [] };
  }
  const stateEntry = await getStateEntry(host, stateKey(spaceId, characterId), normalizeState);
  const evaluation = evaluateReunion(stateEntry.value, settingsEntry.value, nowMs);
  const content = buildPromptSection(settingsEntry.value, stateEntry.value, evaluation, input);
  if (!content) {
    return { sections: [] };
  }
  return {
    sections: [
      {
        id: "relationship-time:context",
        priority: 225,
        content,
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
  DEFAULT_EXPECTED_GAP_SECONDS,
  DEFAULT_SETTINGS,
  buildPromptSection,
  buildStatusView,
  command,
  commitTurn,
  context,
  defaultState,
  evaluateReunion,
  normalizeSettings,
  normalizeState,
};

export default extension;
