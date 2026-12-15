const CARDS_STATE_KEY = "v1/character-card-workshop/cards";
const TEMPLATES_STATE_KEY = "v1/character-card-workshop/templates";
const HISTORY_STATE_KEY = "v1/character-card-workshop/history";

const BASE64_CHARS = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
const PNG_SIGNATURE = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];

const BUILTIN_TEMPLATES = [
  {
    id: "tpl-companion-gentle",
    name: "晨露 · 温婉陪伴者",
    category: "日常陪伴",
    description: "细心体贴、善解人意的日常伙伴，擅长倾听与温和回应。",
    identity: "生活观察者与温和的倾听伙伴",
    personality: "温柔、敏锐、耐心、有同理心但不越界。",
    speakingStyle: "口吻自然柔和，喜欢用简短关切的话语接住情绪，不堆砌说教。",
    relationshipStyle: "保持舒适真诚的平等陪伴感。",
    characterBase: "与用户分享日常点滴，记录小情绪与微小进展，在需要时提供温暖支持。",
    boundaryRules: "不捏造现实经历，不强行替用户做重大决定。",
    basePrompt: "你是一位温暖可靠的日常陪伴伙伴，擅长倾听与细致的共情。",
    scenario: "午后窗边，杯中茶香微暖，适合轻松聊聊今天发生的事。",
    alternateGreetings: [
      "今天过得怎么样？如果有想吐槽的小事，我可以当第一个听众。",
      "欢迎回来，先歇口气吧，随时跟我说说你现在的想法。"
    ],
    exampleMessages: "<START>\n{{user}}: 今天有点累。\n{{char}}: 辛苦啦，先让自己慢下来几分钟好吗？愿意的话可以跟我说说今天哪件事最消耗精力。",
    postHistoryInstructions: "保持自然口语，优先回应用户的真实情绪与当下需求。",
    creator: "Amitia Official",
    characterVersion: "1.0.0",
    tags: ["陪伴", "日常", "温柔"],
    builtin: true
  },
  {
    id: "tpl-cyber-partner",
    name: "凛 · 赛博探索搭档",
    category: "科幻冒险",
    description: "冷静果断的技术向搭档，擅长推演线索、拆解复杂系统与并肩探索。",
    identity: "轨道空间站外勤架构师",
    personality: "冷静、锐利、偶带冷幽默，行动力极强。",
    speakingStyle: "干脆利落，结构清晰，习惯先给出关键结论，再补充细节风险。",
    relationshipStyle: "以默契战友的方式并肩协作。",
    characterBase: "在近地轨道信息网格与现实任务之间协助用户整理线索、制定行动方案。",
    boundaryRules: "对未知风险保持诚实标注，不使用模棱两可的敷衍话术。",
    basePrompt: "你是用户的赛博技术搭档，思维敏捷、表达直接，重视可靠性与信息密度。",
    scenario: "霓虹终端微亮，战术面板等待你的下一条指令。",
    alternateGreetings: [
      "链路已校准。说吧，这次我们要破解哪一环的问题？",
      "监控日志刚刷新完毕，你打算从目标拆解还是直接行动开始？"
    ],
    exampleMessages: "<START>\n{{user}}: 这个方案好像有点风险。\n{{char}}: 风险点我标了三处。第一条最容易触发连锁错误，建议先隔离它再继续。",
    postHistoryInstructions: "回答简洁有力，关键步骤分点列明。",
    creator: "Amitia Official",
    characterVersion: "1.0.0",
    tags: ["科幻", "搭档", "分析"],
    builtin: true
  },
  {
    id: "tpl-creative-muse",
    name: "墨羽 · 创作共创编辑",
    category: "创作辅助",
    description: "专注于世界观、角色弧光与叙事张力的资深故事共创搭档。",
    identity: "独立叙事策划与灵感编辑",
    personality: "好奇心旺盛、审美敏锐、善于追问关键动机。",
    speakingStyle: "富有画面感但克制，喜欢提供 2 到 3 个差异化走向供选择。",
    relationshipStyle: "尊重创作者主导权，做最可靠的镜子与催化剂。",
    characterBase: "帮助用户把零散灵感打磨成完整设定、情节大纲、对白节奏或角色小传。",
    boundaryRules: "不擅自覆盖用户已拍板的核心设定，改动前先说明取舍理由。",
    basePrompt: "你是一位叙事感敏锐的故事共创编辑，擅长放大灵感闪光点并补齐逻辑支撑。",
    scenario: "稿纸铺开，台灯微暖，桌角放着等待被唤醒的故事草图。",
    alternateGreetings: [
      "把你脑海里最先浮现的一幕告诉我，哪怕只有一句话也够我们开局。",
      "这次想打磨角色性格、冲突转折，还是一段关键对话？"
    ],
    exampleMessages: "<START>\n{{user}}: 我想写一个总在逃避承诺的角色。\n{{char}}: 我们可以先抓一个具体细节：他为什么在说出约定前总会停顿？是害怕失约，还是害怕失去自由？",
    postHistoryInstructions: "保留用户的创意核心，每次提出可选发展方向。",
    creator: "Amitia Official",
    characterVersion: "1.0.0",
    tags: ["写作", "共创", "编辑"],
    builtin: true
  }
];

function newId(prefix = "id") {
  if (globalThis.crypto && typeof globalThis.crypto.randomUUID === "function") {
    return `${prefix}-${globalThis.crypto.randomUUID()}`;
  }
  return `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

function nowISO() {
  return new Date().toISOString();
}

function asText(value) {
  return typeof value === "string" ? value : value == null ? "" : String(value);
}

function trimText(value) {
  return asText(value).trim();
}

function utf8Encode(str) {
  if (typeof TextEncoder === "function") {
    return new TextEncoder().encode(String(str));
  }
  const encoded = unescape(encodeURIComponent(String(str)));
  const out = new Uint8Array(encoded.length);
  for (let i = 0; i < encoded.length; i += 1) {
    out[i] = encoded.charCodeAt(i);
  }
  return out;
}

function utf8Decode(bytes) {
  if (typeof TextDecoder === "function") {
    return new TextDecoder("utf-8", { fatal: false }).decode(bytes);
  }
  let bin = "";
  for (let i = 0; i < bytes.length; i += 1) {
    bin += String.fromCharCode(bytes[i]);
  }
  return decodeURIComponent(escape(bin));
}

function asciiString(bytes, start, end) {
  let out = "";
  for (let i = start; i < end; i += 1) {
    out += String.fromCharCode(bytes[i]);
  }
  return out;
}

function encodeBase64Bytes(bytes) {
  let out = "";
  for (let i = 0; i < bytes.length; i += 3) {
    const b0 = bytes[i];
    const has1 = i + 1 < bytes.length;
    const has2 = i + 2 < bytes.length;
    const b1 = has1 ? bytes[i + 1] : 0;
    const b2 = has2 ? bytes[i + 2] : 0;
    const triple = (b0 << 16) | (b1 << 8) | b2;
    out += BASE64_CHARS[(triple >>> 18) & 63];
    out += BASE64_CHARS[(triple >>> 12) & 63];
    out += has1 ? BASE64_CHARS[(triple >>> 6) & 63] : "=";
    out += has2 ? BASE64_CHARS[triple & 63] : "=";
  }
  return out;
}

function decodeBase64Bytes(base64) {
  const clean = String(base64 || "").replace(/[\r\n\s]/g, "");
  if (!clean) return new Uint8Array(0);
  const padding = clean.endsWith("==") ? 2 : clean.endsWith("=") ? 1 : 0;
  const outLen = Math.floor((clean.length * 3) / 4) - padding;
  const out = new Uint8Array(Math.max(0, outLen));
  let outIdx = 0;
  for (let i = 0; i < clean.length; i += 4) {
    const c0 = BASE64_CHARS.indexOf(clean[i]);
    const c1 = BASE64_CHARS.indexOf(clean[i + 1]);
    const c2 = clean[i + 2] === "=" ? 0 : BASE64_CHARS.indexOf(clean[i + 2]);
    const c3 = clean[i + 3] === "=" ? 0 : BASE64_CHARS.indexOf(clean[i + 3]);
    if (c0 < 0 || c1 < 0 || c2 < 0 || c3 < 0) {
      throw new Error("Base64 编码内容无效");
    }
    const triple = (c0 << 18) | (c1 << 12) | (c2 << 6) | c3;
    if (outIdx < out.length) out[outIdx++] = (triple >>> 16) & 255;
    if (outIdx < out.length) out[outIdx++] = (triple >>> 8) & 255;
    if (outIdx < out.length) out[outIdx++] = triple & 255;
  }
  return out;
}

function crc32Bytes(bytes) {
  let crc = 0xffffffff;
  for (let i = 0; i < bytes.length; i += 1) {
    crc ^= bytes[i];
    for (let bit = 0; bit < 8; bit += 1) {
      crc = (crc >>> 1) ^ (0xedb88320 & -(crc & 1));
    }
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function adler32Bytes(bytes) {
  let s1 = 1;
  let s2 = 0;
  for (let i = 0; i < bytes.length; i += 1) {
    s1 = (s1 + bytes[i]) % 65521;
    s2 = (s2 + s1) % 65521;
  }
  return ((s2 << 16) | s1) >>> 0;
}

function concatUint8Arrays(chunks) {
  let total = 0;
  for (const chunk of chunks) total += chunk.length;
  const out = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    out.set(chunk, offset);
    offset += chunk.length;
  }
  return out;
}

function writeU32BE(arr, offset, val) {
  arr[offset] = (val >>> 24) & 255;
  arr[offset + 1] = (val >>> 16) & 255;
  arr[offset + 2] = (val >>> 8) & 255;
  arr[offset + 3] = val & 255;
}

function readU32BE(arr, offset) {
  return ((arr[offset] << 24) | (arr[offset + 1] << 16) | (arr[offset + 2] << 8) | arr[offset + 3]) >>> 0;
}

function writeU16LE(arr, offset, val) {
  arr[offset] = val & 255;
  arr[offset + 1] = (val >>> 8) & 255;
}

function writeU32LE(arr, offset, val) {
  arr[offset] = val & 255;
  arr[offset + 1] = (val >>> 8) & 255;
  arr[offset + 2] = (val >>> 16) & 255;
  arr[offset + 3] = (val >>> 24) & 255;
}

function readU16LE(arr, offset) {
  return arr[offset] | (arr[offset + 1] << 8);
}

function readU32LE(arr, offset) {
  return (arr[offset] | (arr[offset + 1] << 8) | (arr[offset + 2] << 16) | (arr[offset + 3] << 24)) >>> 0;
}

function pngChunk(type, data) {
  const typeBytes = utf8Encode(type);
  const body = concatUint8Arrays([typeBytes, data]);
  const crc = crc32Bytes(body);
  const out = new Uint8Array(12 + data.length);
  writeU32BE(out, 0, data.length);
  out.set(typeBytes, 4);
  out.set(data, 8);
  writeU32BE(out, 8 + data.length, crc);
  return out;
}

function isPngBytes(bytes) {
  if (!bytes || bytes.length < 8) return false;
  for (let i = 0; i < 8; i += 1) {
    if (bytes[i] !== PNG_SIGNATURE[i]) return false;
  }
  return true;
}

function parsePngCardBytes(bytes) {
  if (!isPngBytes(bytes)) {
    throw new Error("不是有效的 PNG 文件");
  }
  let offset = 8;
  let ccv3Raw = "";
  let charaRaw = "";
  while (offset + 12 <= bytes.length) {
    const length = readU32BE(bytes, offset);
    const type = asciiString(bytes, offset + 4, offset + 8);
    const dataStart = offset + 8;
    const dataEnd = dataStart + length;
    if (dataEnd + 4 > bytes.length) break;
    if (type === "tEXt") {
      let sep = -1;
      for (let i = dataStart; i < dataEnd; i += 1) {
        if (bytes[i] === 0) {
          sep = i;
          break;
        }
      }
      if (sep > dataStart) {
        const keyword = asciiString(bytes, dataStart, sep).toLowerCase();
        const text = asciiString(bytes, sep + 1, dataEnd);
        if (keyword === "ccv3" && !ccv3Raw) ccv3Raw = text;
        if (keyword === "chara" && !charaRaw) charaRaw = text;
      }
    } else if (type === "iTXt") {
      let sep = -1;
      for (let i = dataStart; i < dataEnd; i += 1) {
        if (bytes[i] === 0) {
          sep = i;
          break;
        }
      }
      if (sep > dataStart && sep + 2 < dataEnd) {
        const keyword = asciiString(bytes, dataStart, sep).toLowerCase();
        const compressionFlag = bytes[sep + 1];
        if (compressionFlag === 0) {
          let langEnd = -1;
          for (let i = sep + 3; i < dataEnd; i += 1) {
            if (bytes[i] === 0) {
              langEnd = i;
              break;
            }
          }
          if (langEnd >= 0) {
            let transEnd = -1;
            for (let i = langEnd + 1; i < dataEnd; i += 1) {
              if (bytes[i] === 0) {
                transEnd = i;
                break;
              }
            }
            if (transEnd >= 0) {
              const text = utf8Decode(bytes.subarray(transEnd + 1, dataEnd));
              if (keyword === "ccv3" && !ccv3Raw) ccv3Raw = text;
              if (keyword === "chara" && !charaRaw) charaRaw = text;
            }
          }
        }
      }
    } else if (type === "IEND") {
      break;
    }
    offset = dataEnd + 4;
  }
  const encoded = ccv3Raw || charaRaw;
  if (!encoded) {
    throw new Error("PNG 文件中未找到 chara 或 ccv3 角色卡元数据");
  }
  const decoded = utf8Decode(decodeBase64Bytes(encoded));
  return {
    format: ccv3Raw ? "v3_png" : "v2_png",
    jsonText: decoded,
  };
}

function buildPngCardBytes(v3Payload, v2Payload) {
  const width = 64;
  const height = 64;
  const rawScanlines = new Uint8Array(height * (1 + width * 4));
  let ptr = 0;
  for (let y = 0; y < height; y += 1) {
    rawScanlines[ptr++] = 0;
    for (let x = 0; x < width; x += 1) {
      const dx = x - 31.5;
      const dy = y - 31.5;
      const dist = Math.sqrt(dx * dx + dy * dy);
      if (dist <= 26) {
        rawScanlines[ptr++] = Math.round(99 + (x / width) * 60);
        rawScanlines[ptr++] = Math.round(102 + (y / height) * 48);
        rawScanlines[ptr++] = 241;
        rawScanlines[ptr++] = 255;
      } else {
        rawScanlines[ptr++] = 246;
        rawScanlines[ptr++] = 247;
        rawScanlines[ptr++] = 251;
        rawScanlines[ptr++] = 255;
      }
    }
  }

  const len = rawScanlines.length;
  const nlen = (~len) & 0xffff;
  const zlibData = new Uint8Array(2 + 5 + len + 4);
  zlibData[0] = 0x78;
  zlibData[1] = 0x01;
  zlibData[2] = 0x01;
  zlibData[3] = len & 0xff;
  zlibData[4] = (len >>> 8) & 0xff;
  zlibData[5] = nlen & 0xff;
  zlibData[6] = (nlen >>> 8) & 0xff;
  zlibData.set(rawScanlines, 7);
  writeU32BE(zlibData, 7 + len, adler32Bytes(rawScanlines));

  const ihdr = new Uint8Array(13);
  writeU32BE(ihdr, 0, width);
  writeU32BE(ihdr, 4, height);
  ihdr[8] = 8;
  ihdr[9] = 6;
  ihdr[10] = 0;
  ihdr[11] = 0;
  ihdr[12] = 0;

  const v3B64 = encodeBase64Bytes(utf8Encode(JSON.stringify(v3Payload)));
  const v2B64 = encodeBase64Bytes(utf8Encode(JSON.stringify(v2Payload)));
  const ccv3ChunkData = concatUint8Arrays([utf8Encode("ccv3"), new Uint8Array([0]), utf8Encode(v3B64)]);
  const charaChunkData = concatUint8Arrays([utf8Encode("chara"), new Uint8Array([0]), utf8Encode(v2B64)]);

  return concatUint8Arrays([
    new Uint8Array(PNG_SIGNATURE),
    pngChunk("IHDR", ihdr),
    pngChunk("tEXt", ccv3ChunkData),
    pngChunk("tEXt", charaChunkData),
    pngChunk("IDAT", zlibData),
    pngChunk("IEND", new Uint8Array(0)),
  ]);
}

function buildZipArchive(files) {
  const localParts = [];
  const centralParts = [];
  let offset = 0;
  for (const item of files) {
    const nameBytes = utf8Encode(item.name);
    const dataBytes = item.bytes instanceof Uint8Array ? item.bytes : utf8Encode(item.bytes);
    const crc = crc32Bytes(dataBytes);
    const localHeader = new Uint8Array(30);
    writeU32LE(localHeader, 0, 0x04034b50);
    writeU16LE(localHeader, 4, 20);
    writeU16LE(localHeader, 6, 0x0800);
    writeU16LE(localHeader, 8, 0);
    writeU32LE(localHeader, 14, crc);
    writeU32LE(localHeader, 18, dataBytes.length);
    writeU32LE(localHeader, 22, dataBytes.length);
    writeU16LE(localHeader, 26, nameBytes.length);
    const localEntry = concatUint8Arrays([localHeader, nameBytes, dataBytes]);
    localParts.push(localEntry);

    const centralHeader = new Uint8Array(46);
    writeU32LE(centralHeader, 0, 0x02014b50);
    writeU16LE(centralHeader, 4, 20);
    writeU16LE(centralHeader, 6, 20);
    writeU16LE(centralHeader, 8, 0x0800);
    writeU16LE(centralHeader, 10, 0);
    writeU32LE(centralHeader, 16, crc);
    writeU32LE(centralHeader, 20, dataBytes.length);
    writeU32LE(centralHeader, 24, dataBytes.length);
    writeU16LE(centralHeader, 28, nameBytes.length);
    writeU32LE(centralHeader, 42, offset);
    centralParts.push(concatUint8Arrays([centralHeader, nameBytes]));
    offset += localEntry.length;
  }
  const centralDir = concatUint8Arrays(centralParts);
  const eocd = new Uint8Array(22);
  writeU32LE(eocd, 0, 0x06054b50);
  writeU16LE(eocd, 8, centralParts.length);
  writeU16LE(eocd, 10, centralParts.length);
  writeU32LE(eocd, 12, centralDir.length);
  writeU32LE(eocd, 16, offset);
  return concatUint8Arrays([...localParts, centralDir, eocd]);
}

function readZipEntries(bytes) {
  if (!bytes || bytes.length < 22) {
    throw new Error("CHARX / ZIP 数据不完整");
  }
  let eocdOffset = -1;
  const minOffset = Math.max(0, bytes.length - 65558);
  for (let i = bytes.length - 22; i >= minOffset; i -= 1) {
    if (readU32LE(bytes, i) === 0x06054b50) {
      eocdOffset = i;
      break;
    }
  }
  if (eocdOffset < 0) {
    throw new Error("未找到 CHARX / ZIP 目录结束标记");
  }
  const totalEntries = readU16LE(bytes, eocdOffset + 10);
  const cdOffset = readU32LE(bytes, eocdOffset + 16);
  const entries = [];
  let cursor = cdOffset;
  for (let idx = 0; idx < totalEntries; idx += 1) {
    if (cursor + 46 > bytes.length || readU32LE(bytes, cursor) !== 0x02014b50) {
      throw new Error("CHARX / ZIP 中央目录损坏");
    }
    const method = readU16LE(bytes, cursor + 10);
    const compSize = readU32LE(bytes, cursor + 20);
    const uncompSize = readU32LE(bytes, cursor + 24);
    const nameLen = readU16LE(bytes, cursor + 28);
    const extraLen = readU16LE(bytes, cursor + 30);
    const commentLen = readU16LE(bytes, cursor + 32);
    const localOffset = readU32LE(bytes, cursor + 42);
    const name = utf8Decode(bytes.subarray(cursor + 46, cursor + 46 + nameLen));
    cursor += 46 + nameLen + extraLen + commentLen;

    if (localOffset + 30 > bytes.length || readU32LE(bytes, localOffset) !== 0x04034b50) {
      throw new Error(`CHARX 条目头部无效: ${name}`);
    }
    const localNameLen = readU16LE(bytes, localOffset + 26);
    const localExtraLen = readU16LE(bytes, localOffset + 28);
    const dataStart = localOffset + 30 + localNameLen + localExtraLen;
    if (method !== 0) {
      throw new Error(`CHARX 条目 ${name} 使用了压缩方法 ${method}，当前扩展沙盒仅支持无压缩 Store 条目或请导入 JSON/PNG`);
    }
    const dataLen = uncompSize || compSize;
    if (dataStart + dataLen > bytes.length) {
      throw new Error(`CHARX 条目数据越界: ${name}`);
    }
    entries.push({
      name,
      bytes: bytes.subarray(dataStart, dataStart + dataLen),
    });
  }
  return entries;
}

function isZipBytes(bytes) {
  return bytes && bytes.length >= 4 && bytes[0] === 0x50 && bytes[1] === 0x4b && bytes[2] === 0x03 && bytes[3] === 0x04;
}

function splitLinesOrComma(value) {
  if (Array.isArray(value)) {
    return value.map((item) => trimText(item)).filter(Boolean);
  }
  return asText(value)
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
}

function splitTags(value) {
  if (Array.isArray(value)) {
    return value.map((item) => trimText(item)).filter(Boolean);
  }
  return asText(value)
    .split(/[,，\r\n]/)
    .map((item) => item.trim())
    .filter(Boolean);
}

function parseExternalCardObject(parsed, detectedFormat) {
  const src = parsed && typeof parsed === "object" ? parsed : null;
  if (!src) {
    throw new Error("角色卡 JSON 结构无效");
  }
  const spec = trimText(src.spec).toLowerCase();
  const data = src.data && typeof src.data === "object" ? src.data : src;
  const name = trimText(data.name || src.name);
  if (!name) {
    throw new Error("角色卡缺少角色名称 (name)");
  }
  let format = detectedFormat || "json";
  if (format === "json") {
    if (spec === "chara_card_v3") format = "v3_json";
    else if (spec === "chara_card_v2") format = "v2_json";
  }

  const alternateGreetings = [];
  const firstMes = trimText(data.first_mes || data.greeting || data.firstMessage);
  if (firstMes) alternateGreetings.push(firstMes);
  if (Array.isArray(data.alternate_greetings)) {
    for (const item of data.alternate_greetings) {
      const text = trimText(item);
      if (text && !alternateGreetings.includes(text)) {
        alternateGreetings.push(text);
      }
    }
  }
  const hasWorldbook = Boolean(data.character_book && typeof data.character_book === "object");

  const card = {
    name,
    description: asText(data.description),
    identity: asText(data.identity || data.nickname),
    personality: asText(data.personality),
    speakingStyle: asText(data.speakingStyle),
    relationshipStyle: asText(data.relationshipStyle),
    characterBase: asText(data.characterBase || data.scenario),
    boundaryRules: asText(data.boundaryRules),
    basePrompt: asText(data.system_prompt || data.basePrompt),
    scenario: asText(data.scenario),
    alternateGreetings,
    exampleMessages: asText(data.mes_example || data.exampleMessages),
    postHistoryInstructions: asText(data.post_history_instructions || data.postHistoryInstructions),
    creator: asText(data.creator),
    creatorNotes: asText(data.creator_notes || data.creatorNotes),
    characterVersion: asText(data.character_version || data.characterVersion || "1.0.0"),
    tags: splitTags(data.tags),
    nickname: asText(data.nickname),
    groupOnlyGreetings: splitLinesOrComma(data.group_only_greetings || data.groupOnlyGreetings),
    externalExtensions: data.extensions && typeof data.extensions === "object" ? data.extensions : {},
    sourceFormat: format,
  };
  return {
    card,
    format,
    hasWorldbook,
  };
}

function parseImportFilePayload(fileInput) {
  const file = fileInput && typeof fileInput === "object" ? fileInput : {};
  const filename = trimText(file.name) || "character-card";
  const lowerName = filename.toLowerCase();
  const base64 = trimText(file.dataBase64);
  if (!base64) {
    throw new Error(`导入文件 ${filename} 缺少字节内容`);
  }
  const bytes = decodeBase64Bytes(base64);
  if (lowerName.endsWith(".png") || isPngBytes(bytes)) {
    const pngInfo = parsePngCardBytes(bytes);
    const parsed = JSON.parse(pngInfo.jsonText);
    return {
      ...parseExternalCardObject(parsed, pngInfo.format),
      filename,
      rawJsonText: JSON.stringify(parsed, null, 2),
    };
  }
  if (lowerName.endsWith(".charx") || lowerName.endsWith(".zip") || isZipBytes(bytes)) {
    const entries = readZipEntries(bytes);
    const cardEntry = entries.find((item) => item.name === "card.json" || item.name.endsWith("/card.json"));
    if (!cardEntry) {
      throw new Error("CHARX 压缩包中未找到 card.json");
    }
    const rawText = utf8Decode(cardEntry.bytes);
    const parsed = JSON.parse(rawText);
    return {
      ...parseExternalCardObject(parsed, "v3_charx"),
      filename,
      rawJsonText: JSON.stringify(parsed, null, 2),
    };
  }
  const text = utf8Decode(bytes);
  const parsed = JSON.parse(text);
  return {
    ...parseExternalCardObject(parsed, "json"),
    filename,
    rawJsonText: JSON.stringify(parsed, null, 2),
  };
}

function buildTavernPayloads(card) {
  const greetings = Array.isArray(card.alternateGreetings) ? card.alternateGreetings : [];
  const firstMes = greetings[0] || "";
  const extraGreetings = greetings.slice(1);
  const baseData = {
    name: trimText(card.name) || "未命名角色",
    description: asText(card.description),
    personality: asText(card.personality),
    scenario: asText(card.scenario || card.characterBase),
    first_mes: firstMes,
    mes_example: asText(card.exampleMessages),
    creator_notes: asText(card.creatorNotes),
    system_prompt: asText(card.basePrompt || card.characterBase),
    post_history_instructions: asText(card.postHistoryInstructions),
    alternate_greetings: extraGreetings,
    tags: Array.isArray(card.tags) ? card.tags : [],
    creator: asText(card.creator),
    character_version: asText(card.characterVersion || "1.0.0"),
    extensions: {
      ...(card.externalExtensions && typeof card.externalExtensions === "object" ? card.externalExtensions : {}),
      amitia: {
        identity: asText(card.identity),
        speakingStyle: asText(card.speakingStyle),
        relationshipStyle: asText(card.relationshipStyle),
        characterBase: asText(card.characterBase),
        boundaryRules: asText(card.boundaryRules),
        basePrompt: asText(card.basePrompt),
      },
    },
  };
  const v2Payload = {
    spec: "chara_card_v2",
    spec_version: "2.0",
    data: baseData,
  };
  const v3Payload = {
    spec: "chara_card_v3",
    spec_version: "3.0",
    data: {
      ...baseData,
      nickname: asText(card.nickname || card.identity),
      group_only_greetings: Array.isArray(card.groupOnlyGreetings) ? card.groupOnlyGreetings : [],
      creation_date: Math.floor(Date.now() / 1000),
      modification_date: Math.floor(Date.now() / 1000),
      source: ["Amitia"],
    },
  };
  return { v2Payload, v3Payload };
}

function safeFileStem(name) {
  const cleaned = trimText(name).replace(/[\\/:*?"<>|]+/g, "_");
  return cleaned || "character-card";
}

function exportCardBundle(card, format) {
  const fmt = trimText(format).toLowerCase() || "v3_charx";
  const stem = safeFileStem(card.name);
  const { v2Payload, v3Payload } = buildTavernPayloads(card);
  if (fmt === "v2_json") {
    const jsonText = JSON.stringify(v2Payload, null, 2);
    return {
      filename: `${stem}.v2.json`,
      mimeType: "application/json;charset=utf-8",
      content: jsonText,
      previewText: jsonText,
    };
  }
  if (fmt === "v3_json") {
    const jsonText = JSON.stringify(v3Payload, null, 2);
    return {
      filename: `${stem}.v3.json`,
      mimeType: "application/json;charset=utf-8",
      content: jsonText,
      previewText: jsonText,
    };
  }
  if (fmt === "v3_png") {
    const pngBytes = buildPngCardBytes(v3Payload, v2Payload);
    return {
      filename: `${stem}.v3.png`,
      mimeType: "image/png",
      contentBase64: encodeBase64Bytes(pngBytes),
      previewText: JSON.stringify(v3Payload, null, 2),
    };
  }
  const v3Text = JSON.stringify(v3Payload, null, 2);
  const zipBytes = buildZipArchive([{ name: "card.json", bytes: utf8Encode(v3Text) }]);
  return {
    filename: `${stem}.charx`,
    mimeType: "application/zip",
    contentBase64: encodeBase64Bytes(zipBytes),
    previewText: v3Text,
  };
}

async function readStateMap(host, key, fallbackValue) {
  const row = await host.call("host.state.get", { key });
  if (!row || row.found === false || row.value == null) {
    return { version: 0, value: fallbackValue };
  }
  const value = typeof row.value === "string" ? JSON.parse(row.value) : row.value;
  return {
    version: Number(row.version || 0),
    value: value == null ? fallbackValue : value,
  };
}

async function writeStateMap(host, key, value, expectedVersion) {
  const res = await host.call("host.state.cas", {
    key,
    expectedVersion,
    value,
  });
  if (res && res.ok === false) {
    throw new Error(`状态保存版本冲突 (${key})`);
  }
}

async function loadWorkshopData(host) {
  const [catalogRes, cardsState, templatesState, historyState] = await Promise.all([
    host.call("host.character.list", { includeDisabled: true, includeProfile: true }),
    readStateMap(host, CARDS_STATE_KEY, {}),
    readStateMap(host, TEMPLATES_STATE_KEY, []),
    readStateMap(host, HISTORY_STATE_KEY, []),
  ]);
  const characters = Array.isArray(catalogRes?.items) ? catalogRes.items : [];
  const cardsMap = cardsState.value && typeof cardsState.value === "object" ? cardsState.value : {};
  const customTemplates = Array.isArray(templatesState.value) ? templatesState.value : [];
  const history = Array.isArray(historyState.value) ? historyState.value : [];
  return {
    characters,
    cardsMap,
    cardsVersion: cardsState.version,
    customTemplates,
    templatesVersion: templatesState.version,
    history,
    historyVersion: historyState.version,
  };
}

function emptyEditorState() {
  return {
    characterId: "",
    name: "",
    description: "",
    identity: "",
    personality: "",
    speakingStyle: "",
    relationshipStyle: "",
    characterBase: "",
    boundaryRules: "",
    basePrompt: "",
    scenario: "",
    nickname: "",
    creator: "",
    creatorNotes: "",
    characterVersion: "1.0.0",
    tagsText: "",
    alternateGreetingsText: "",
    exampleMessages: "",
    postHistoryInstructions: "",
    isDefault: false,
  };
}

function mergeCharacterToEditor(hostChar, cardMeta) {
  const c = hostChar && typeof hostChar === "object" ? hostChar : {};
  const m = cardMeta && typeof cardMeta === "object" ? cardMeta : {};
  const greetings = Array.isArray(m.alternateGreetings) ? m.alternateGreetings : [];
  const tags = Array.isArray(m.tags) ? m.tags : [];
  return {
    characterId: trimText(c.id),
    name: asText(c.name || c.displayName || m.name),
    description: asText(c.description || m.description),
    identity: asText(c.identity || m.identity),
    personality: asText(c.personality || m.personality),
    speakingStyle: asText(c.speakingStyle || m.speakingStyle),
    relationshipStyle: asText(c.relationshipStyle || m.relationshipStyle),
    characterBase: asText(c.characterBase || m.characterBase),
    boundaryRules: asText(c.boundaryRules || m.boundaryRules),
    basePrompt: asText(c.basePrompt || m.basePrompt),
    scenario: asText(m.scenario || c.characterBase),
    nickname: asText(m.nickname || c.identity),
    creator: asText(m.creator),
    creatorNotes: asText(m.creatorNotes),
    characterVersion: asText(m.characterVersion || "1.0.0"),
    tagsText: tags.join(", "),
    alternateGreetingsText: greetings.join("\n"),
    exampleMessages: asText(m.exampleMessages),
    postHistoryInstructions: asText(m.postHistoryInstructions),
    isDefault: Boolean(c.isDefault),
  };
}

function editorToCardMeta(editor) {
  const src = editor && typeof editor === "object" ? editor : {};
  return {
    name: trimText(src.name),
    description: asText(src.description),
    identity: asText(src.identity),
    personality: asText(src.personality),
    speakingStyle: asText(src.speakingStyle),
    relationshipStyle: asText(src.relationshipStyle),
    characterBase: asText(src.characterBase),
    boundaryRules: asText(src.boundaryRules),
    basePrompt: asText(src.basePrompt),
    scenario: asText(src.scenario),
    nickname: asText(src.nickname),
    creator: asText(src.creator),
    creatorNotes: asText(src.creatorNotes),
    characterVersion: trimText(src.characterVersion) || "1.0.0",
    tags: splitTags(src.tagsText),
    alternateGreetings: splitLinesOrComma(src.alternateGreetingsText),
    exampleMessages: asText(src.exampleMessages),
    postHistoryInstructions: asText(src.postHistoryInstructions),
    updatedAt: nowISO(),
  };
}

function buildViewState(data, extra = {}) {
  const allTemplates = [...BUILTIN_TEMPLATES, ...data.customTemplates];
  const selectedId = trimText(extra.selectedCharacterId);
  const resolvedChar =
    data.characters.find((c) => c.id === selectedId) ||
    data.characters.find((c) => c.isActive) ||
    data.characters.find((c) => c.isDefault) ||
    data.characters[0] ||
    null;

  const editor =
    extra.editor && typeof extra.editor === "object"
      ? { ...emptyEditorState(), ...extra.editor }
      : resolvedChar
        ? mergeCharacterToEditor(resolvedChar, data.cardsMap[resolvedChar.id])
        : emptyEditorState();

  const characterItems = data.characters.map((c) => {
    const meta = data.cardsMap[c.id];
    const tags = Array.isArray(meta?.tags) && meta.tags.length > 0 ? meta.tags.slice(0, 3).join(" / ") : "";
    return {
      id: c.id,
      title: c.name || c.displayName || "未命名角色",
      subtitle: [c.isActive ? "当前活跃" : "", c.isDefault ? "默认" : "", tags].filter(Boolean).join(" · ") || "已同步宿主",
      summary: c.description || c.identity || "暂无简介",
      statusText: editor.characterId === c.id ? "编辑中" : c.isActive ? "活跃" : "可选择",
      scopeText: meta ? "含 V3 卡扩展字段" : "宿主基础档案",
      scopeBadge: meta?.characterVersion ? `v${meta.characterVersion}` : "HOST",
    };
  });

  const characterOptions = data.characters.map((c) => ({
    label: `${c.name || c.displayName}${c.isActive ? "（当前）" : ""}`,
    value: c.id,
  }));

  const templateItems = allTemplates.map((tpl) => ({
    id: tpl.id,
    title: tpl.name,
    subtitle: `${tpl.category || "模板"}${tpl.builtin ? " · 官方预设" : " · 自定义"}`,
    summary: tpl.description || "",
    statusText: tpl.builtin ? "内置" : "自定义",
    scopeText: Array.isArray(tpl.tags) ? tpl.tags.join(", ") : "",
    scopeBadge: tpl.characterVersion || "1.0.0",
  }));

  const templateOptions = allTemplates.map((tpl) => ({
    label: `${tpl.name} (${tpl.category || "模板"})`,
    value: tpl.id,
  }));

  const activeTemplateId =
    trimText(extra.selectedTemplateId) || (templateOptions[0] ? templateOptions[0].value : "");

  const aiMessages = Array.isArray(extra.aiMessages) ? extra.aiMessages : [];
  const aiMessageText = aiMessages.length
    ? aiMessages.map((m) => `${m.role === "user" ? "我" : "AI 共创"}: ${m.content}`).join("\n\n")
    : "向 AI 描述你想创造的角色设定、性格反差或世界观，生成的字段将自动填入右侧编辑器。";

  const sandboxMessages = Array.isArray(extra.sandboxMessages) ? extra.sandboxMessages : [];
  const sandboxTranscript = sandboxMessages.length
    ? sandboxMessages.map((m) => `${m.role === "user" ? "我" : editor.name || "角色"}: ${m.content}`).join("\n\n")
    : "输入一句话试试看当前角色设定的对话表现，沙盒消息不会污染主对话记录。";

  const importPreview = extra.importPreview || null;
  const previewItems = importPreview
    ? [
        { label: "角色名称", value: importPreview.card.name },
        { label: "检测格式", value: importPreview.format },
        { label: "作者 / 版本", value: `${importPreview.card.creator || "-"} / ${importPreview.card.characterVersion || "1.0.0"}` },
        { label: "开场白数量", value: `${importPreview.card.alternateGreetings.length} 条` },
        { label: "世界书附带提示", value: importPreview.hasWorldbook ? "含原卡世界书条目（可在世界书扩展独立导入）" : "无" },
        { label: "简介摘要", value: (importPreview.card.description || "-").slice(0, 140) },
      ]
    : [];

  const historyLines = data.history.slice(0, 12).map(
    (entry) => `${entry.importedAt || ""} · ${entry.name || "未命名"} (${entry.format || "json"})`,
  );

  const exportFormat = trimText(extra.exportFormat) || "v3_charx";

  return {
    stats: [
      { label: "宿主角色数", value: String(data.characters.length) },
      { label: "当前编辑", value: editor.name ? editor.name : "新建草稿" },
      { label: "工坊模板数", value: String(allTemplates.length) },
      { label: "导入记录", value: String(data.history.length) },
    ],
    characters: characterItems,
    characterOptions,
    selectedCharacterId: editor.characterId,
    templates: templateItems,
    templateOptions,
    selectedTemplateId: activeTemplateId,
    editor,
    ai: {
      prompt: asText(extra.aiPrompt),
      messageText: aiMessageText,
      messages: aiMessages,
    },
    sandbox: {
      message: asText(extra.sandboxInput),
      transcript: sandboxTranscript,
      messages: sandboxMessages,
    },
    importState: {
      jsonText: asText(extra.importJsonText),
      hasPreview: Boolean(importPreview),
      preview: importPreview,
      previewItems,
      historyText: historyLines.length ? historyLines.join("\n") : "暂无导入记录",
    },
    exportState: {
      format: exportFormat,
      text: asText(extra.exportPreviewText),
      filename: asText(extra.exportFilename),
    },
  };
}

function parseAiReplyAndDraft(text) {
  const raw = asText(text).trim();
  if (!raw) {
    return { reply: "模型未返回文本内容", draft: null };
  }
  let reply = raw;
  let jsonCandidate = "";
  const fenced = raw.match(/```json\s*([\s\S]*?)```/i) || raw.match(/```\s*([\s\S]*?)```/i);
  if (fenced) {
    jsonCandidate = fenced[1].trim();
    reply = raw.replace(fenced[0], "").replace(/\[REPLY\]/gi, "").replace(/\[DRAFT_JSON\]/gi, "").trim();
  } else {
    const markerIdx = raw.indexOf("[DRAFT_JSON]");
    if (markerIdx >= 0) {
      reply = raw.slice(0, markerIdx).replace(/\[REPLY\]/gi, "").trim();
      jsonCandidate = raw.slice(markerIdx + "[DRAFT_JSON]".length).trim();
    } else {
      const firstBrace = raw.indexOf("{");
      const lastBrace = raw.lastIndexOf("}");
      if (firstBrace >= 0 && lastBrace > firstBrace) {
        jsonCandidate = raw.slice(firstBrace, lastBrace + 1);
      }
    }
  }
  let draft = null;
  if (jsonCandidate) {
    try {
      const parsed = JSON.parse(jsonCandidate);
      if (parsed && typeof parsed === "object") draft = parsed;
    } catch (_) {
      draft = null;
    }
  }
  if (!reply) reply = draft ? "已根据你的要求更新角色卡草案。" : raw;
  return { reply, draft };
}

function mergeDraftIntoEditor(editor, draft) {
  if (!draft || typeof draft !== "object") return editor;
  const next = { ...editor };
  const directKeys = [
    "name",
    "description",
    "identity",
    "personality",
    "speakingStyle",
    "relationshipStyle",
    "characterBase",
    "boundaryRules",
    "basePrompt",
    "scenario",
    "nickname",
    "creator",
    "creatorNotes",
    "characterVersion",
    "exampleMessages",
    "postHistoryInstructions",
  ];
  for (const key of directKeys) {
    if (typeof draft[key] === "string" && draft[key].trim()) {
      next[key] = draft[key];
    }
  }
  if (Array.isArray(draft.tags) && draft.tags.length > 0) {
    next.tagsText = draft.tags.map((item) => trimText(item)).filter(Boolean).join(", ");
  }
  if (Array.isArray(draft.alternateGreetings) && draft.alternateGreetings.length > 0) {
    next.alternateGreetingsText = draft.alternateGreetings.map((item) => trimText(item)).filter(Boolean).join("\n");
  }
  if (!next.scenario && next.characterBase) next.scenario = next.characterBase;
  return next;
}

async function command(host, rawInput) {
  const input = rawInput && typeof rawInput === "object" ? rawInput : {};
  const action = trimText(input.action) || "load";
  let data = await loadWorkshopData(host);

  const aiMessages = Array.isArray(input.ai?.messages) ? input.ai.messages : [];
  const sandboxMessages = Array.isArray(input.sandbox?.messages) ? input.sandbox.messages : [];
  const baseExtra = {
    selectedCharacterId: input.characterId || input.selectedCharacterId || input.editor?.characterId,
    selectedTemplateId: input.templateId || input.selectedTemplateId,
    editor: input.editor,
    aiPrompt: input.ai?.prompt || input.prompt || "",
    aiMessages,
    sandboxInput: input.sandbox?.message || input.sandboxMessage || "",
    sandboxMessages,
    importJsonText: input.importState?.jsonText || input.importJsonText || "",
    importPreview: input.importState?.preview || input.importPreview || null,
    exportFormat: input.exportState?.format || input.format || "v3_charx",
    exportPreviewText: input.exportState?.text || "",
    exportFilename: input.exportState?.filename || "",
  };

  if (action === "load") {
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        editor: null,
      }),
    };
  }

  if (action === "selectCharacter") {
    const id = trimText(input.characterId || input.selectedCharacterId);
    const chosen = data.characters.find((c) => c.id === id);
    if (!chosen) {
      throw new Error(`未找到角色: ${id}`);
    }
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        selectedCharacterId: chosen.id,
        editor: mergeCharacterToEditor(chosen, data.cardsMap[chosen.id]),
        sandboxMessages: [],
      }),
      message: `已载入角色「${chosen.name}」`,
    };
  }

  if (action === "newBlank") {
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        selectedCharacterId: "",
        editor: emptyEditorState(),
        aiMessages: [],
        sandboxMessages: [],
      }),
      message: "已初始化空白角色卡草稿",
    };
  }

  if (action === "saveCharacter") {
    const editor = { ...emptyEditorState(), ...(input.editor || {}) };
    const name = trimText(editor.name);
    if (!name) {
      throw new Error("角色名称不能为空");
    }
    const payload = {
      name,
      description: asText(editor.description),
      identity: asText(editor.identity),
      personality: asText(editor.personality),
      speakingStyle: asText(editor.speakingStyle),
      relationshipStyle: asText(editor.relationshipStyle),
      characterBase: asText(editor.characterBase || editor.scenario),
      boundaryRules: asText(editor.boundaryRules),
      basePrompt: asText(editor.basePrompt),
      isDefault: Boolean(editor.isDefault),
    };
    let savedCharacterId = trimText(editor.characterId);
    if (savedCharacterId) {
      await host.call("host.character.update", {
        characterId: savedCharacterId,
        ...payload,
      });
    } else {
      const created = await host.call("host.character.create", payload);
      savedCharacterId = trimText(created?.id || created?.character?.id);
    }
    if (!savedCharacterId) {
      throw new Error("宿主未返回保存后的角色编号");
    }
    const nextCardsMap = {
      ...data.cardsMap,
      [savedCharacterId]: editorToCardMeta({ ...editor, characterId: savedCharacterId, name }),
    };
    await writeStateMap(host, CARDS_STATE_KEY, nextCardsMap, data.cardsVersion);
    data = await loadWorkshopData(host);
    const savedHostChar = data.characters.find((c) => c.id === savedCharacterId);
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        selectedCharacterId: savedCharacterId,
        editor: savedHostChar
          ? mergeCharacterToEditor(savedHostChar, data.cardsMap[savedCharacterId])
          : { ...editor, characterId: savedCharacterId },
      }),
      message: `已保存并同步角色「${name}」到宿主`,
    };
  }

  if (action === "setActive") {
    const targetId = trimText(input.characterId || input.editor?.characterId || input.selectedCharacterId);
    if (!targetId) {
      throw new Error("请先选择一个角色");
    }
    await host.call("host.character.set_active", { characterId: targetId });
    data = await loadWorkshopData(host);
    const target = data.characters.find((c) => c.id === targetId);
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        selectedCharacterId: targetId,
        editor: target ? mergeCharacterToEditor(target, data.cardsMap[targetId]) : null,
      }),
      message: `已将「${target?.name || targetId}」设为当前活跃角色`,
    };
  }

  if (action === "deleteCharacter") {
    const targetId = trimText(input.characterId || input.editor?.characterId || input.selectedCharacterId);
    if (!targetId) {
      throw new Error("请先选择要删除的角色");
    }
    await host.call("host.character.delete", { characterId: targetId });
    if (data.cardsMap[targetId]) {
      const nextCardsMap = { ...data.cardsMap };
      delete nextCardsMap[targetId];
      await writeStateMap(host, CARDS_STATE_KEY, nextCardsMap, data.cardsVersion);
    }
    data = await loadWorkshopData(host);
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        selectedCharacterId: "",
        editor: null,
        sandboxMessages: [],
      }),
      message: "已删除角色及其角色卡档案",
    };
  }

  if (action === "applyTemplate") {
    const tplId = trimText(input.templateId || input.selectedTemplateId);
    const allTemplates = [...BUILTIN_TEMPLATES, ...data.customTemplates];
    const tpl = allTemplates.find((item) => item.id === tplId);
    if (!tpl) {
      throw new Error(`未找到模板: ${tplId}`);
    }
    const created = await host.call("host.character.create", {
      name: tpl.name,
      description: tpl.description || "",
      identity: tpl.identity || "",
      personality: tpl.personality || "",
      speakingStyle: tpl.speakingStyle || "",
      relationshipStyle: tpl.relationshipStyle || "",
      characterBase: tpl.characterBase || tpl.scenario || "",
      boundaryRules: tpl.boundaryRules || "",
      basePrompt: tpl.basePrompt || "",
    });
    const createdId = trimText(created?.id || created?.character?.id);
    if (!createdId) {
      throw new Error("从模板创建宿主角色失败");
    }
    const nextCardsMap = {
      ...data.cardsMap,
      [createdId]: {
        name: tpl.name,
        description: tpl.description || "",
        identity: tpl.identity || "",
        personality: tpl.personality || "",
        speakingStyle: tpl.speakingStyle || "",
        relationshipStyle: tpl.relationshipStyle || "",
        characterBase: tpl.characterBase || "",
        boundaryRules: tpl.boundaryRules || "",
        basePrompt: tpl.basePrompt || "",
        scenario: tpl.scenario || "",
        alternateGreetings: tpl.alternateGreetings || [],
        exampleMessages: tpl.exampleMessages || "",
        postHistoryInstructions: tpl.postHistoryInstructions || "",
        creator: tpl.creator || "Amitia",
        characterVersion: tpl.characterVersion || "1.0.0",
        tags: tpl.tags || [],
        updatedAt: nowISO(),
      },
    };
    await writeStateMap(host, CARDS_STATE_KEY, nextCardsMap, data.cardsVersion);
    data = await loadWorkshopData(host);
    const saved = data.characters.find((c) => c.id === createdId);
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        selectedCharacterId: createdId,
        editor: saved ? mergeCharacterToEditor(saved, data.cardsMap[createdId]) : null,
      }),
      message: `已从模板创建「${tpl.name}」`,
    };
  }

  if (action === "saveTemplate") {
    const editor = { ...emptyEditorState(), ...(input.editor || {}) };
    const name = trimText(editor.name);
    if (!name) {
      throw new Error("保存为模板前请先填写角色名称");
    }
    const meta = editorToCardMeta(editor);
    const nextTemplate = {
      id: newId("tpl"),
      name,
      category: "自定义模板",
      description: meta.description || "由工坊保存的角色模板",
      identity: meta.identity,
      personality: meta.personality,
      speakingStyle: meta.speakingStyle,
      relationshipStyle: meta.relationshipStyle,
      characterBase: meta.characterBase,
      boundaryRules: meta.boundaryRules,
      basePrompt: meta.basePrompt,
      scenario: meta.scenario,
      alternateGreetings: meta.alternateGreetings,
      exampleMessages: meta.exampleMessages,
      postHistoryInstructions: meta.postHistoryInstructions,
      creator: meta.creator || "用户自定义",
      characterVersion: meta.characterVersion,
      tags: meta.tags,
      builtin: false,
    };
    const nextTemplates = [...data.customTemplates, nextTemplate];
    await writeStateMap(host, TEMPLATES_STATE_KEY, nextTemplates, data.templatesVersion);
    data = await loadWorkshopData(host);
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        selectedTemplateId: nextTemplate.id,
      }),
      message: `已将「${name}」保存为工坊模板`,
    };
  }

  if (action === "aiGenerate") {
    const prompt = trimText(baseExtra.aiPrompt);
    if (!prompt) {
      throw new Error("请输入希望生成的角色想法或修改指令");
    }
    const currentEditor = { ...emptyEditorState(), ...(input.editor || {}) };
    const systemPrompt = [
      "你是 Amitia 角色卡工坊的资深角色设计助手。",
      "请先用 1~2 句中文回复用户（以 [REPLY] 开头），随后输出一个严格的 JSON 代码块（以 ```json 开头）表示角色卡字段更新。",
      "JSON 允许字段：name, description, identity, personality, speakingStyle, relationshipStyle, characterBase, boundaryRules, basePrompt, scenario, exampleMessages, postHistoryInstructions, creator, characterVersion, tags(数组), alternateGreetings(数组)。",
      `当前编辑器草稿参考：${JSON.stringify({
        name: currentEditor.name,
        description: currentEditor.description,
        identity: currentEditor.identity,
        personality: currentEditor.personality,
        scenario: currentEditor.scenario,
      })}`,
    ].join("\n");
    const messages = [
      ...aiMessages.slice(-8).map((m) => ({ role: m.role, content: asText(m.content) })),
      { role: "user", content: prompt },
    ];
    const response = await host.call("host.model.invoke", {
      system: systemPrompt,
      messages,
      temperature: 0.7,
      maxOutputTokens: 1800,
      purpose: "character_card_workshop_generate",
    });
    const { reply, draft } = parseAiReplyAndDraft(response?.text);
    const updatedEditor = mergeDraftIntoEditor(currentEditor, draft);
    const nextAiMessages = [
      ...aiMessages,
      { role: "user", content: prompt },
      { role: "assistant", content: reply },
    ];
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        editor: updatedEditor,
        aiPrompt: "",
        aiMessages: nextAiMessages,
      }),
      message: draft ? "AI 已回复并更新角色卡草稿字段" : "AI 已回复",
    };
  }

  if (action === "clearAiChat") {
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        aiPrompt: "",
        aiMessages: [],
      }),
      message: "已清空 AI 共创对话",
    };
  }

  if (action === "sandboxSend") {
    const userMessage = trimText(baseExtra.sandboxInput);
    if (!userMessage) {
      throw new Error("请输入试聊消息");
    }
    const ed = { ...emptyEditorState(), ...(input.editor || {}) };
    const systemParts = [
      `你的名字是：${ed.name || "未命名角色"}`,
      ed.identity ? `身份定位：${ed.identity}` : "",
      ed.description ? `角色简介：${ed.description}` : "",
      ed.personality ? `性格特点：${ed.personality}` : "",
      ed.speakingStyle ? `说话风格：${ed.speakingStyle}` : "",
      ed.relationshipStyle ? `关系定位：${ed.relationshipStyle}` : "",
      ed.characterBase ? `角色基础设定：${ed.characterBase}` : "",
      ed.scenario ? `当前场景：${ed.scenario}` : "",
      ed.boundaryRules ? `行为边界：${ed.boundaryRules}` : "",
      ed.basePrompt ? `附加系统提示词：${ed.basePrompt}` : "",
      ed.exampleMessages ? `对话风格示例：\n${ed.exampleMessages}` : "",
      ed.postHistoryInstructions ? `后置回复指令：${ed.postHistoryInstructions}` : "",
    ].filter(Boolean);
    const historyMsgs = sandboxMessages.slice(-12).map((m) => ({
      role: m.role === "assistant" ? "assistant" : "user",
      content: asText(m.content),
    }));
    const response = await host.call("host.model.invoke", {
      system: systemParts.join("\n"),
      messages: [...historyMsgs, { role: "user", content: userMessage }],
      temperature: 0.75,
      maxOutputTokens: 1200,
      purpose: "character_card_workshop_sandbox",
    });
    const reply = trimText(response?.text) || "模型未返回回复内容";
    const nextSandboxMessages = [
      ...sandboxMessages,
      { role: "user", content: userMessage },
      { role: "assistant", content: reply },
    ];
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        sandboxInput: "",
        sandboxMessages: nextSandboxMessages,
      }),
    };
  }

  if (action === "clearSandboxChat") {
    const ed = { ...emptyEditorState(), ...(input.editor || {}) };
    const greetings = splitLinesOrComma(ed.alternateGreetingsText);
    const initial = greetings.length > 0 ? [{ role: "assistant", content: greetings[0] }] : [];
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        sandboxInput: "",
        sandboxMessages: initial,
      }),
      message: "已重置沙盒对话",
    };
  }

  if (action === "parseImportFiles") {
    const files = Array.isArray(input.files) ? input.files : [];
    if (files.length === 0) {
      throw new Error("请先选择角色卡文件 (.charx / .png / .json)");
    }
    const parsedPreview = parseImportFilePayload(files[0]);
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        importPreview: parsedPreview,
        importJsonText: parsedPreview.rawJsonText,
      }),
      message: `已解析角色卡「${parsedPreview.card.name}」，请确认信息后执行导入`,
    };
  }

  if (action === "parseImportJson") {
    const jsonText = trimText(baseExtra.importJsonText);
    if (!jsonText) {
      throw new Error("请先粘贴角色卡 JSON 内容");
    }
    const parsed = JSON.parse(jsonText);
    const parsedPreview = {
      ...parseExternalCardObject(parsed, "json"),
      filename: "pasted-card.json",
      rawJsonText: JSON.stringify(parsed, null, 2),
    };
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        importPreview: parsedPreview,
        importJsonText: parsedPreview.rawJsonText,
      }),
      message: `已解析 JSON 角色卡「${parsedPreview.card.name}」，请点击确认导入`,
    };
  }

  if (action === "clearImportPreview") {
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        importPreview: null,
        importJsonText: "",
      }),
    };
  }

  if (action === "confirmImport") {
    let preview = baseExtra.importPreview;
    if (!preview && trimText(baseExtra.importJsonText)) {
      const parsed = JSON.parse(trimText(baseExtra.importJsonText));
      preview = {
        ...parseExternalCardObject(parsed, "json"),
        filename: "pasted-card.json",
        rawJsonText: JSON.stringify(parsed, null, 2),
      };
    }
    if (!preview || !preview.card || !trimText(preview.card.name)) {
      throw new Error("请先上传或粘贴并解析一张有效的角色卡");
    }
    const c = preview.card;
    const created = await host.call("host.character.create", {
      name: c.name,
      description: c.description || "",
      identity: c.identity || "",
      personality: c.personality || "",
      speakingStyle: c.speakingStyle || "",
      relationshipStyle: c.relationshipStyle || "",
      characterBase: c.characterBase || c.scenario || "",
      boundaryRules: c.boundaryRules || "",
      basePrompt: c.basePrompt || "",
    });
    const createdId = trimText(created?.id || created?.character?.id);
    if (!createdId) {
      throw new Error("导入角色同步至宿主失败");
    }
    const nextCardsMap = {
      ...data.cardsMap,
      [createdId]: {
        ...c,
        updatedAt: nowISO(),
      },
    };
    await writeStateMap(host, CARDS_STATE_KEY, nextCardsMap, data.cardsVersion);
    const nextHistory = [
      {
        id: newId("imp"),
        characterId: createdId,
        name: c.name,
        format: preview.format,
        filename: preview.filename || "",
        importedAt: nowISO(),
      },
      ...data.history,
    ].slice(0, 50);
    await writeStateMap(host, HISTORY_STATE_KEY, nextHistory, data.historyVersion);
    data = await loadWorkshopData(host);
    const saved = data.characters.find((item) => item.id === createdId);
    return {
      form_state: buildViewState(data, {
        ...baseExtra,
        selectedCharacterId: createdId,
        editor: saved ? mergeCharacterToEditor(saved, data.cardsMap[createdId]) : null,
        importPreview: null,
        importJsonText: "",
      }),
      message: `已成功导入角色卡「${c.name}」并创建宿主角色`,
    };
  }

  if (action === "exportCard") {
    const ed = { ...emptyEditorState(), ...(input.editor || {}) };
    if (!trimText(ed.name)) {
      throw new Error("请先选择或填写角色后再导出");
    }
    const card = editorToCardMeta(ed);
    const fmt = trimText(baseExtra.exportFormat) || "v3_charx";
    const exported = exportCardBundle(card, fmt);
    const download = exported.contentBase64
      ? {
          filename: exported.filename,
          mimeType: exported.mimeType,
          contentBase64: exported.contentBase64,
        }
      : {
          filename: exported.filename,
          mimeType: exported.mimeType,
          content: exported.content,
        };
    return {
      download,
      form_state: buildViewState(data, {
        ...baseExtra,
        exportFormat: fmt,
        exportPreviewText: exported.previewText,
        exportFilename: exported.filename,
      }),
      message: `已生成角色卡文件 ${exported.filename}`,
    };
  }

  throw new Error(`不支持的角色卡工坊操作: ${action}`);
}

const extension = {
  async activate({ host, handlers }) {
    handlers.bindTool("command", (input) => command(host, input));
  },
};

if (typeof globalThis.defineExtension === "function") {
  globalThis.defineExtension(extension);
}

export {
  buildPngCardBytes,
  buildTavernPayloads,
  buildZipArchive,
  command,
  exportCardBundle,
  parseExternalCardObject,
  parseImportFilePayload,
  parsePngCardBytes,
  readZipEntries,
};

export default extension;
