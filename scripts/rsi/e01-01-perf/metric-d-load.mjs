import { resolve } from 'node:path'
import { writeFileSync } from 'node:fs'
import { appendJsonl, artifactRoot, dataRoot, ensureDir, httpJSON, readEndpoint, readToken, run, summarize, systemLoad, writeJson } from './lib.mjs'

export const METRIC_DIR = resolve(artifactRoot, 'metric-d')
export const CONVERSATIONS = 500
export const MESSAGES_PER_CONVERSATION = 2
export const PROBE_ROUNDS = 15
export const CHAT_PROBE_MESSAGES = 20
export const REGRESSION_LIMIT = 1.2

function parseArgs(argv) {
  const options = { base: '', token: '', roleId: '', mockPort: 0, dataRoot, artifactDir: '', conversations: CONVERSATIONS, messagesPerConversation: MESSAGES_PER_CONVERSATION, probeRounds: PROBE_ROUNDS, chatProbeMessages: CHAT_PROBE_MESSAGES }
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index]
    if (arg === '--base') options.base = argv[index + 1]
    else if (arg === '--token') options.token = argv[index + 1]
    else if (arg === '--role-id') options.roleId = argv[index + 1]
    else if (arg === '--mock-port') options.mockPort = Number.parseInt(argv[index + 1], 10)
    else if (arg === '--data-root') options.dataRoot = argv[index + 1]
    else if (arg === '--artifact-dir') options.artifactDir = argv[index + 1]
    else if (arg === '--conversations') options.conversations = Number.parseInt(argv[index + 1], 10)
    else if (arg === '--messages-per-conversation') options.messagesPerConversation = Number.parseInt(argv[index + 1], 10)
    else if (arg === '--probe-rounds') options.probeRounds = Number.parseInt(argv[index + 1], 10)
    else if (arg === '--chat-probe-messages') options.chatProbeMessages = Number.parseInt(argv[index + 1], 10)
  }
  return options
}

function headers(token, extra = {}) {
  return { Accept: 'application/json', Origin: 'http://127.0.0.1:5178', 'X-Amitia-Local-Token': token, ...extra }
}

async function ensureRole(base, token) {
  const list = await httpJSON(`${base}/api/characters`, { headers: headers(token) })
  const items = list.body?.data?.items ?? list.body?.data ?? []
  if (Array.isArray(items) && items.length > 0 && items[0]?.id) return { roleId: items[0].id, created: false }
  const created = await httpJSON(`${base}/api/characters`, {
    method: 'POST',
    headers: headers(token, { 'Content-Type': 'application/json' }),
    body: { name: 'E01-01 负载角色', isDefault: true, gender: 'neutral' }
  })
  if (!created.ok || !created.body?.data?.id) throw new Error(`创建角色失败：HTTP ${created.status} ${created.text.slice(0, 400)}`)
  return { roleId: created.body.data.id, created: true }
}

async function ensureMockModel(base, token, mockPort) {
  if (!Number.isInteger(mockPort) || mockPort <= 0) throw new Error('缺少确定性 Mock Provider 端口（--mock-port）')
  const configs = await httpJSON(`${base}/api/model/configs`, { headers: headers(token) })
  const list = Array.isArray(configs.body?.data) ? configs.body.data : []
  const baseUrl = `http://127.0.0.1:${mockPort}/v1`
  let model = list.find((item) => String(item.baseUrl ?? '') === baseUrl)
  if (!model) {
    const created = await httpJSON(`${base}/api/model/configs`, {
      method: 'POST',
      headers: headers(token, { 'Content-Type': 'application/json' }),
      body: { name: 'E01-01 Mock', apiType: 'openai', protocol: 'openai_chat', baseUrl, apiKey: 'test-key', modelName: 'mock-deterministic', temperature: 0, maxTokens: 128, contextWindow: 131072, timeoutSeconds: 30, retryCount: 1 }
    })
    if (!created.ok || !created.body?.data?.id) throw new Error(`创建模型配置失败：HTTP ${created.status} ${created.text.slice(0, 400)}`)
    model = created.body.data
  }
  if (model.isActive !== 1) {
    const activated = await httpJSON(`${base}/api/model/configs/${model.id}/active`, { method: 'POST', headers: headers(token, { 'Content-Type': 'application/json' }), body: {} })
    if (!activated.ok) throw new Error(`激活模型配置失败：HTTP ${activated.status} ${activated.text.slice(0, 400)}`)
  }
  const verify = await httpJSON(`http://127.0.0.1:${mockPort}/__stats`, { timeoutMs: 5000 })
  return { modelId: model.id, baseUrl, mockStats: verify.ok ? verify.body : null }
}

async function sendMessage(base, token, roleId, conversationId, message, index) {
  const requestId = `e0101-d-${index}-${Date.now()}`
  const payload = { requestId, characterId: roleId, message }
  if (conversationId) payload.conversationId = conversationId
  const response = await httpJSON(`${base}/api/device-mesh/v1/business/messages`, {
    method: 'POST',
    headers: headers(token, { 'Content-Type': 'application/json' }),
    body: payload,
    timeoutMs: 120000
  })
  return {
    index,
    ok: response.ok && response.status === 200,
    http_status: response.status,
    elapsed_ms: response.elapsedMs,
    conversationId: response.body?.data?.conversationId ?? null,
    reply: response.ok ? (response.body?.data?.reply ?? '').slice(0, 40) : null,
    error: response.ok ? null : `${response.text.slice(0, 300)}`
  }
}

async function probeList(base, token, rounds) {
  const samples = []
  for (let index = 0; index < rounds; index += 1) {
    const response = await httpJSON(`${base}/api/device-mesh/v1/business/conversations`, { headers: headers(token), timeoutMs: 120000 })
    const resources = response.body?.data?.snapshot?.resources
    samples.push({ index, ok: response.ok, http_status: response.status, elapsed_ms: response.elapsedMs, count: Array.isArray(resources) ? resources.length : null, error: response.ok ? null : response.text.slice(0, 200) })
  }
  return samples
}

async function probeDetail(base, token, conversationId, rounds) {
  const samples = []
  for (let index = 0; index < rounds; index += 1) {
    const response = await httpJSON(`${base}/api/device-mesh/v1/business/conversations/${encodeURIComponent(conversationId)}`, { headers: headers(token), timeoutMs: 120000 })
    const messages = response.body?.data?.messages ?? response.body?.data?.snapshot?.resources ?? []
    samples.push({ index, ok: response.ok, http_status: response.status, elapsed_ms: response.elapsedMs, messages: Array.isArray(messages) ? messages.length : null, error: response.ok ? null : response.text.slice(0, 200) })
  }
  return samples
}

async function probeChat(base, token, roleId, conversationId, rounds) {
  const samples = []
  for (let index = 0; index < rounds; index += 1) {
    try {
      samples.push(await sendMessage(base, token, roleId, conversationId, `负载探测消息 ${index}`, `chat-${index}`))
    } catch (error) {
      samples.push({ index, ok: false, http_status: 0, elapsed_ms: null, error: String(error.message ?? error) })
    }
  }
  return samples
}

function statOnly(samples) {
  return summarize(samples.filter((row) => row.elapsed_ms !== null && row.ok).map((row) => row.elapsed_ms))
}

function coreCpuPercent() {
  const ps = run('ps', ['-Ao', 'pcpu,pid,command'], {})
  for (const line of ps.stdout.split('\n').slice(1)) {
    const match = line.trim().match(/^([\d.]+)\s+(\d+)\s+(.*)$/)
    if (!match) continue
    const command = match[3]
    if (command.includes('/root/core/') || (command.includes('AmitiaCore') && command.includes('root'))) {
      return Number.parseFloat(match[1])
    }
  }
  return null
}

function loadOne() {
  const text = run('sysctl', ['-n', 'vm.loadavg'], {}).stdout.trim()
  return Number.parseFloat((text.match(/[\d.]+/) ?? [])[0] ?? 'NaN')
}

async function waitForQuiescence(timeoutMs = 90000) {
  const started = Date.now()
  let stable = 0
  let lastCpu = null
  while (Date.now() - started < timeoutMs) {
    await new Promise((done) => setTimeout(done, 2000))
    lastCpu = coreCpuPercent()
    if (lastCpu !== null && lastCpu < 25 && loadOne() < 8) stable += 1
    else stable = 0
    if (stable >= 4) break
  }
  return { waited_ms: Date.now() - started, core_cpu_percent: lastCpu, settled: stable >= 4 }
}

function compare(baseline, loaded) {
  if (baseline.n === 0 || loaded.n === 0) return { ratio: null, delta_ms: null, pass: false, reason: '样本不足' }
  const ratio = loaded.p95_ms / baseline.p95_ms
  return { ratio: Math.round(ratio * 1000) / 1000, delta_ms: Math.round((loaded.p95_ms - baseline.p95_ms) * 1000) / 1000, pass: ratio <= REGRESSION_LIMIT }
}

export async function runMetricD(input = {}) {
  const metricDir = resolve(input.artifactDir || artifactRoot, 'metric-d')
  ensureDir(metricDir)
  const options = {
    base: input.base || readEndpoint(input.dataRoot ?? dataRoot).httpBaseURL,
    token: input.token || readToken(input.dataRoot ?? dataRoot),
    roleId: input.roleId || '',
    mockPort: input.mockPort || 0,
    dataRoot: input.dataRoot ?? dataRoot,
    conversations: input.conversations ?? CONVERSATIONS,
    messagesPerConversation: input.messagesPerConversation ?? MESSAGES_PER_CONVERSATION,
    probeRounds: input.probeRounds ?? PROBE_ROUNDS,
    chatProbeMessages: input.chatProbeMessages ?? CHAT_PROBE_MESSAGES
  }
  for (const name of ['metric-d-seed-samples.jsonl', 'metric-d-conversations_list-baseline.jsonl', 'metric-d-conversations_list-immediate.jsonl', 'metric-d-conversations_list-loaded.jsonl', 'metric-d-conversation_detail-baseline.jsonl', 'metric-d-conversation_detail-immediate.jsonl', 'metric-d-conversation_detail-loaded.jsonl', 'metric-d-realtime_chat-baseline.jsonl', 'metric-d-realtime_chat-immediate.jsonl', 'metric-d-realtime_chat-loaded.jsonl']) {
    writeFileSync(resolve(metricDir, name), '', 'utf8')
  }
  const base = options.base
  const token = options.token
  const role = options.roleId ? { roleId: options.roleId, created: false } : await ensureRole(base, token)
  const model = await ensureMockModel(base, token, options.mockPort)
  const targetMessages = options.conversations * options.messagesPerConversation

  const loadBefore = systemLoad()
  const baselineList = await probeList(base, token, options.probeRounds)
  const probeConversation = await sendMessage(base, token, role.roleId, '', '负载基线会话', 'probe-conv-0')
  if (!probeConversation.ok) throw new Error(`基线会话建立失败：${probeConversation.error}`)
  const baselineDetail = await probeDetail(base, token, probeConversation.conversationId, options.probeRounds)
  const baselineChat = await probeChat(base, token, role.roleId, probeConversation.conversationId, options.chatProbeMessages)

  const seedSamples = []
  let failures = 0
  let conversationCount = 0
  let loadedConversationId = ''
  for (let conversation = 0; conversation < options.conversations; conversation += 1) {
    let conversationId = ''
    for (let message = 0; message < options.messagesPerConversation; message += 1) {
      const index = conversation * options.messagesPerConversation + message
      let sample
      try {
        sample = await sendMessage(base, token, role.roleId, conversationId, `负载消息 ${index}`, index)
      } catch (error) {
        sample = { index, ok: false, http_status: 0, elapsed_ms: null, error: String(error.message ?? error) }
      }
      if (!sample.ok) failures += 1
      if (sample.conversationId) conversationId = sample.conversationId
      if (message === 0 && sample.conversationId) conversationCount += 1
      if (sample.conversationId) loadedConversationId = sample.conversationId
      seedSamples.push(sample)
      appendJsonl(resolve(metricDir, 'metric-d-seed-samples.jsonl'), sample)
    }
  }

  const immediateList = await probeList(base, token, options.probeRounds)
  const immediateDetail = await probeDetail(base, token, loadedConversationId, options.probeRounds)
  const immediateChat = await probeChat(base, token, role.roleId, loadedConversationId, options.chatProbeMessages)
  const quiescence = await waitForQuiescence()
  const loadedList = await probeList(base, token, options.probeRounds)
  const loadedDetail = await probeDetail(base, token, loadedConversationId, options.probeRounds)
  const loadedChat = await probeChat(base, token, role.roleId, loadedConversationId, options.chatProbeMessages)
  const loadAfter = systemLoad()

  const probes = {
    conversations_list: { baseline: statOnly(baselineList), immediate: statOnly(immediateList), loaded: statOnly(loadedList), compare: compare(statOnly(baselineList), statOnly(loadedList)), baseline_samples: baselineList.length, loaded_samples: loadedList.length },
    conversation_detail: { baseline: statOnly(baselineDetail), immediate: statOnly(immediateDetail), loaded: statOnly(loadedDetail), compare: compare(statOnly(baselineDetail), statOnly(loadedDetail)), baseline_samples: baselineDetail.length, loaded_samples: loadedDetail.length },
    realtime_chat: { baseline: statOnly(baselineChat), immediate: statOnly(immediateChat), loaded: statOnly(loadedChat), compare: compare(statOnly(baselineChat), statOnly(loadedChat)), baseline_samples: baselineChat.length, loaded_samples: loadedChat.length }
  }
  const pass = Object.values(probes).every((probe) => probe.compare.pass) && failures === 0

  const summary = {
    metric: 'D',
    name: '500 会话 / 1000 条消息负载下实时聊天与 UI 接口不劣化',
    regression_limit: REGRESSION_LIMIT,
    stack: { base, data_root: options.dataRoot ?? dataRoot, role, model },
    load: { conversations: options.conversations, messages_per_conversation: options.messagesPerConversation, target_messages: targetMessages, seeded_messages: seedSamples.length, seeded_conversations: conversationCount, seed_failures: failures, seed_stats: summarize(seedSamples.filter((row) => row.elapsed_ms !== null && row.ok).map((row) => row.elapsed_ms)), quiescence },
    probes,
    pass,
    mock_provider: { port: options.mockPort, stats: model.mockStats },
    files: {
      seed_samples: resolve(metricDir, 'metric-d-seed-samples.jsonl'),
      summary: resolve(metricDir, 'metric-d-summary.json')
    },
    load_before: loadBefore,
    load_after: loadAfter,
    captured_at: new Date().toISOString()
  }
  const phaseRows = {
    baseline: { conversations_list: baselineList, conversation_detail: baselineDetail, realtime_chat: baselineChat },
    immediate: { conversations_list: immediateList, conversation_detail: immediateDetail, realtime_chat: immediateChat },
    loaded: { conversations_list: loadedList, conversation_detail: loadedDetail, realtime_chat: loadedChat }
  }
  for (const [name] of Object.entries(probes)) {
    for (const phase of ['baseline', 'immediate', 'loaded']) {
      for (const row of phaseRows[phase][name]) {
        appendJsonl(resolve(metricDir, `metric-d-${name}-${phase}.jsonl`), { probe: name, phase, ...row })
      }
    }
  }
  writeJson(resolve(metricDir, 'metric-d-summary.json'), summary)
  return summary
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  const options = parseArgs(process.argv.slice(2))
  runMetricD(options).then((summary) => {
    process.stdout.write(`${JSON.stringify(summary, null, 2)}\n`)
    process.exit(summary.pass ? 0 : 9)
  }).catch((error) => {
    process.stderr.write(`指标 D 失败：${error.message}\n${error.stack ?? ''}\n`)
    process.exit(7)
  })
}
