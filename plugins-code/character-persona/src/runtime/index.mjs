const VALID_GENDERS = new Set(["UNSPECIFIED", "MALE", "FEMALE", "NON_BINARY", "CUSTOM"]);
const VALID_PRONOUNS = new Set(["TA", "他", "她"]);
const GENDER_LABELS = new Map([
  ["UNSPECIFIED", "不强调性别"],
  ["MALE", "男生"],
  ["FEMALE", "女生"],
  ["NON_BINARY", "非二元"],
  ["CUSTOM", "自定义"],
]);
const GENDER_DEFAULT_PRONOUN = new Map([
  ["UNSPECIFIED", "TA"],
  ["MALE", "他"],
  ["FEMALE", "她"],
  ["NON_BINARY", "TA"],
  ["CUSTOM", "TA"],
]);

const DEFAULT_SLIDERS = {
  familiarity: 78,
  formality: 22,
  warmth: 58,
  directness: 75,
  rationality: 50,
  humor: 40,
  verbosity: 32,
  shortSentence: 85,
  toneWords: 45,
  initiative: 50,
  teasing: 30,
  customerServiceAvoidance: 92,
  companionship: 55,
  comfortLevel: 55,
  patience: 60,
  preachingAvoidance: 88,
  boundary: 85,
  dependencyAvoidance: 85,
  execution: 75,
  explanationDepth: 55,
  structureLevel: 40,
  judgment: 75,
  clarification: 35,
  intimacyExpression: 25,
  flirtiness: 0,
  romanticTone: 0,
  suggestivenessAvoidance: 100,
  intimacyBoundary: 90,
};

const DEFAULT_CONFIG = {
  gender: "UNSPECIFIED",
  genderLabel: "",
  pronoun: "TA",
  userAddressingStyle: "自然称呼",
  customUserAddressingStyle: "",
  genderExpression: 30,
  ...DEFAULT_SLIDERS,
};

const BEHAVIOR_PAIRS = [
  ["warmth", "冷淡与疏离", "温暖与亲近"],
  ["directness", "委婉与含蓄", "直接与坦率"],
  ["humor", "严肃与认真", "幽默与轻松"],
  ["rationality", "感性直觉", "理性分析"],
  ["familiarity", "礼貌距离", "熟络随意"],
  ["initiative", "被动回应", "主动发起"],
  ["customerServiceAvoidance", "客服式服务", "平等非服务"],
  ["teasing", "不捉弄", "适当调侃吐槽"],
  ["companionship", "保持独立", "陪伴倾向"],
  ["comfortLevel", "中立客观", "柔和安抚"],
  ["patience", "直接推进", "耐心包容"],
  ["preachingAvoidance", "允许建议提醒", "避免说教"],
  ["boundary", "边界放松", "边界清晰"],
  ["dependencyAvoidance", "允许依恋互动", "避免诱导依赖"],
  ["execution", "倾听为主", "积极给方案"],
  ["explanationDepth", "简洁说明", "深入解释"],
  ["structureLevel", "随性发散", "条理结构化"],
  ["judgment", "谨慎观望", "果断明确"],
  ["clarification", "直接推断", "适度追问确认"],
  ["intimacyExpression", "回避亲密", "表达亲密"],
  ["flirtiness", "不调情", "轻度调情"],
  ["romanticTone", "克制日常", "浪漫语气"],
  ["suggestivenessAvoidance", "轻度留白", "坚决拒绝暧昧暗示"],
  ["intimacyBoundary", "亲密宽松", "亲密有严谨边界"],
];

const EXPRESSION_PAIRS = [
  ["verbosity", "简洁少言", "详细充分"],
  ["formality", "随意口语", "正式书面"],
  ["shortSentence", "长句段落叙述", "短句轻快分段"],
  ["toneWords", "克制少用语气词", "自然多用语气词"],
];

function clampInt(value, fallback, min = 0, max = 100) {
  const num = Number(value);
  if (!Number.isFinite(num)) return fallback;
  return Math.min(max, Math.max(min, Math.round(num)));
}

function normalizeConfig(raw, existing) {
  const src = raw && typeof raw === "object" ? raw : {};
  const genderRaw = String(src.gender ?? existing?.gender ?? DEFAULT_CONFIG.gender).trim().toUpperCase();
  const gender = VALID_GENDERS.has(genderRaw) ? genderRaw : DEFAULT_CONFIG.gender;
  const genderLabel = gender === "CUSTOM"
    ? String(src.genderLabel ?? existing?.genderLabel ?? "").trim().slice(0, 32)
    : "";

  const prevGender = String(existing?.gender ?? "").trim().toUpperCase();
  const prevPronoun = String(existing?.pronoun ?? "").trim();
  const rawPronoun = String(src.pronoun ?? "").trim();
  let pronoun;
  if (rawPronoun && VALID_PRONOUNS.has(rawPronoun)) {
    const prevAuto = GENDER_DEFAULT_PRONOUN.get(prevGender);
    if (prevGender && prevGender !== gender && (!prevAuto || rawPronoun === prevAuto || rawPronoun === prevPronoun)) {
      pronoun = GENDER_DEFAULT_PRONOUN.get(gender) || "TA";
    } else {
      pronoun = rawPronoun;
    }
  } else {
    pronoun = GENDER_DEFAULT_PRONOUN.get(gender) || "TA";
  }

  let userAddressingStyle = String(src.userAddressingStyle ?? existing?.userAddressingStyle ?? DEFAULT_CONFIG.userAddressingStyle).trim();
  let customUserAddressingStyle = String(src.customUserAddressingStyle ?? existing?.customUserAddressingStyle ?? "").trim().slice(0, 32);
  if (userAddressingStyle === "自定义") {
  } else if (["自然称呼", "亲近一点", "礼貌一点"].includes(userAddressingStyle)) {
    customUserAddressingStyle = "";
  } else if (userAddressingStyle) {
    customUserAddressingStyle = userAddressingStyle.slice(0, 32);
    userAddressingStyle = "自定义";
  } else {
    userAddressingStyle = "自然称呼";
    customUserAddressingStyle = "";
  }

  const next = {
    gender,
    genderLabel,
    pronoun,
    userAddressingStyle,
    customUserAddressingStyle,
    genderExpression: clampInt(src.genderExpression ?? existing?.genderExpression, DEFAULT_CONFIG.genderExpression),
  };

  for (const [key, def] of Object.entries(DEFAULT_SLIDERS)) {
    next[key] = clampInt(src[key] ?? existing?.[key], def);
  }
  return next;
}

function stateKey(characterId) {
  return `v1/characters/${encodeURIComponent(characterId)}/config`;
}

async function resolveCharacter(host, characterId) {
  const catalog = await host.call("host.character.list", { includeDisabled: true });
  if (!Array.isArray(catalog?.items)) {
    throw new Error(`无法读取角色列表: ${JSON.stringify(catalog)}`);
  }
  const items = catalog.items;
  const targetId = String(characterId || "").trim();
  if (!targetId) {
    throw new Error("缺少角色 ID");
  }
  const found = items.find((item) => String(item?.id || "") === targetId);
  if (!found) {
    throw new Error(`角色不属于当前空间: ${targetId}`);
  }
  return found;
}

async function readRecord(host, characterId) {
  const key = stateKey(characterId);
  const row = await host.call("host.state.get", { key });
  if (typeof row?.found !== "boolean") {
    throw new Error(`读取插件状态失败: ${JSON.stringify(row)}`);
  }
  const value = row.found && row.value && typeof row.value === "object" ? row.value : {};
  const config = normalizeConfig(value.config || value, null);
  return {
    key,
    version: row.version || 0,
    found: row.found,
    config,
    updatedAt: String(value.updatedAt || ""),
  };
}

async function writeRecord(host, characterId, config, updatedAt) {
  const key = stateKey(characterId);
  for (let attempt = 0; attempt < 4; attempt += 1) {
    const current = await host.call("host.state.get", { key });
    if (typeof current?.found !== "boolean") {
      throw new Error(`读取插件状态失败: ${JSON.stringify(current)}`);
    }
    const payload = { config, updatedAt };
    const res = await host.call("host.state.cas", {
      key,
      expectedVersion: current.version || 0,
      newValue: payload,
    });
    if (res?.swapped) {
      return payload;
    }
  }
  throw new Error(`保存角色人设与性格配置并发冲突: ${characterId}`);
}

function resolveInputCharacterId(input) {
  return String(
    input?.characterId ||
      input?.payload?.characterId ||
      input?.payload?.scope?.characterId ||
      input?.scope?.characterId ||
      "",
  ).trim();
}

function buildGenderDirective(config) {
  const genderDesc = config.gender === "CUSTOM" && config.genderLabel
    ? config.genderLabel
    : (GENDER_LABELS.get(config.gender) || "不强调性别");
  const effectiveAddressing = config.userAddressingStyle === "自定义" && config.customUserAddressingStyle
    ? `自定义（${config.customUserAddressingStyle}）`
    : config.userAddressingStyle;
  const strength = config.genderExpression;
  let exprNote = "自然流露少量性别特征，不刻意标签化";
  if (strength <= 15) {
    exprNote = "保持高度中性表达，不突出性别特征";
  } else if (strength >= 70) {
    exprNote = "较明显地在语气、生活偏好与视角中体现设定的性别气质，同时保持自然真实";
  }
  return [
    `角色性别画像：${genderDesc}（引用代词：${config.pronoun}）`,
    `用户称呼风格：${effectiveAddressing}`,
    `性别表达强度（${strength}/100）：${exprNote}`,
  ].join("\n");
}

function formatBiasLine(value, lowLabel, highLabel) {
  if (value <= 20) return `- 明显偏向「${lowLabel}」（${value}/100）`;
  if (value <= 40) return `- 略微偏向「${lowLabel}」（${value}/100）`;
  if (value >= 80) return `- 明显偏向「${highLabel}」（${value}/100）`;
  if (value >= 60) return `- 略微偏向「${highLabel}」（${value}/100）`;
  return `- 「${lowLabel}」与「${highLabel}」保持平衡（${value}/100）`;
}

function buildPersonalityDirective(config) {
  const lines = ["【行为倾向】"];
  for (const [key, lowLabel, highLabel] of BEHAVIOR_PAIRS) {
    lines.push(formatBiasLine(config[key], lowLabel, highLabel));
  }
  lines.push("");
  lines.push("【表达风格】");
  for (const [key, lowLabel, highLabel] of EXPRESSION_PAIRS) {
    lines.push(formatBiasLine(config[key], lowLabel, highLabel));
  }
  return lines.join("\n");
}

async function command(host, input) {
  const action = String(input?.action || "load").trim();
  const characterId = resolveInputCharacterId(input);
  const role = await resolveCharacter(host, characterId);
  const characterName = String(role.displayName || role.name || characterId);

  if (action === "load") {
    const rec = await readRecord(host, characterId);
    return {
      ok: true,
      form_state: { config: rec.config },
      view: {
        characterId,
        characterName,
        updatedAt: rec.updatedAt || "未保存（使用默认值）",
      },
    };
  }

  if (action === "save") {
    const existing = await readRecord(host, characterId);
    const rawConfig = input?.config || input?.payload?.config || input?.form_state?.config;
    if (!rawConfig || typeof rawConfig !== "object") {
      throw new Error("缺少要保存的人设与性格配置");
    }
    const normalized = normalizeConfig(rawConfig, existing.config);
    const updatedAt = new Date().toISOString();
    await writeRecord(host, characterId, normalized, updatedAt);
    return {
      ok: true,
      form_state: { config: normalized },
      view: { characterId, characterName, updatedAt },
      message: "人设与性格设置已保存",
    };
  }

  if (action === "reset") {
    const defaults = normalizeConfig(DEFAULT_CONFIG, null);
    const updatedAt = new Date().toISOString();
    await writeRecord(host, characterId, defaults, updatedAt);
    return {
      ok: true,
      form_state: { config: defaults },
      view: { characterId, characterName, updatedAt },
      message: "已重置为默认人设与性格",
    };
  }

  throw new Error(`未知操作: ${action}`);
}

async function context(host, input) {
  const characterId = resolveInputCharacterId(input);
  if (!characterId) {
    throw new Error("缺少角色 ID");
  }
  const rec = await readRecord(host, characterId);
  return {
    sections: [
      {
        id: "character-persona:gender",
        priority: 245,
        content: buildGenderDirective(rec.config),
      },
      {
        id: "character-persona:personality",
        priority: 240,
        content: buildPersonalityDirective(rec.config),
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
  DEFAULT_CONFIG,
  DEFAULT_SLIDERS,
  buildGenderDirective,
  buildPersonalityDirective,
  command,
  context,
  normalizeConfig,
};

export default extension;
