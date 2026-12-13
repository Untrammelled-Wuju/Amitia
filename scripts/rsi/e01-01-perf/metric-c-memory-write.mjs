import { randomUUID } from 'node:crypto'
import { readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { appendJsonl, artifactRoot, dataRoot, ensureDir, httpJSON, percentile, readEndpoint, readToken, round3, run, sha256File, summarize, systemLoad, writeJson } from './lib.mjs'

export const METRIC_DIR = resolve(artifactRoot, 'metric-c')
export const SAMPLES = 100

function parseArgs(argv) {
  const options = { base: '', token: '', roleId: '', dataRoot, samples: SAMPLES }
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index]
    if (arg === '--base') options.base = argv[index + 1]
    else if (arg === '--token') options.token = argv[index + 1]
    else if (arg === '--role-id') options.roleId = argv[index + 1]
    else if (arg === '--data-root') options.dataRoot = argv[index + 1]
    else if (arg === '--samples') options.samples = Number.parseInt(argv[index + 1], 10)
  }
  return options
}

function storeCredentials(root) {
  const configPath = resolve(root, 'config', 'config.yml')
  const text = readFileSync(configPath, 'utf8')
  const password = (text.match(/password:\s*"?([^"\n]+)"?/) ?? [])[1]?.trim() ?? ''
  const namespace = (text.match(/namespace:\s*"?([^"\n]+)"?/) ?? [])[1]?.trim() ?? 'uai'
  const database = (text.match(/database:\s*"?([^"\n]+)"?/) ?? [])[1]?.trim() ?? 'memory_graph'
  return { password, namespace, database }
}

async function ensureRole(base, token) {
  const headers = { Accept: 'application/json', Origin: 'http://127.0.0.1:5178', 'X-Amitia-Local-Token': token }
  const list = await httpJSON(`${base}/api/characters`, { headers })
  const items = list.body?.data?.items ?? list.body?.data ?? []
  if (Array.isArray(items) && items.length > 0 && items[0]?.id) {
    return { roleId: items[0].id, created: false, name: items[0].name }
  }
  const created = await httpJSON(`${base}/api/characters`, {
    method: 'POST',
    headers: { ...headers, 'Content-Type': 'application/json' },
    body: { name: 'E01-01 基准角色', isDefault: true, gender: 'neutral' }
  })
  if (!created.ok || !created.body?.data?.id) {
    throw new Error(`创建角色失败：HTTP ${created.status} ${created.text.slice(0, 400)}`)
  }
  return { roleId: created.body.data.id, created: true, name: created.body.data.name }
}

async function fetchMemoryScope(base, token, roleId) {
  const response = await httpJSON(`${base}/api/device-mesh/v1/business/memories?characterId=${encodeURIComponent(roleId)}&limit=1`, {
    headers: { Accept: 'application/json', Origin: 'http://127.0.0.1:5178', 'X-Amitia-Local-Token': token }
  })
  const scope = response.body?.data?.executionScope
  if (!scope) throw new Error(`无法取得记忆执行范围：HTTP ${response.status} ${response.text.slice(0, 400)}`)
  return scope
}

async function writeMemoryOnce(base, token, roleId, scope, index) {
  const requestId = randomUUID()
  const payload = {
    requestId,
    characterId: roleId,
    expectedExecutionScope: scope,
    action: 'create',
    key: `e0101-c-key-${index}`,
    value: `基准记忆样本 ${index}：用于 E01-01 记忆写入吞吐复测的确定性内容。`.repeat(2),
    memoryType: 'fact',
    retentionLevel: 3,
    importance: 5
  }
  const response = await httpJSON(`${base}/api/device-mesh/v1/business/memories/manage`, {
    method: 'POST',
    headers: { Accept: 'application/json', Origin: 'http://127.0.0.1:5178', 'X-Amitia-Local-Token': token, 'Content-Type': 'application/json' },
    body: payload,
    timeoutMs: 60000
  })
  const resource = Array.isArray(response.body?.data?.resources) ? response.body.data.resources.find((item) => item.kind === 'memory') : null
  return {
    index,
    ok: response.ok && response.status === 200,
    http_status: response.status,
    elapsed_ms: response.elapsedMs,
    request_id: requestId,
    resource_id: resource?.id ?? null,
    revision: resource?.revision ?? null,
    error: response.ok ? null : `${response.text.slice(0, 300)}`
  }
}

async function surrealInsertOnce(httpBase, authHeader, namespace, database, index) {
  const statement = `CREATE e0101_bench_${index} CONTENT { kind: 'bench', key: 'e0101-surreal-${index}', value: '基准写入样本 ${index}', createdAt: time::now() };`
  const started = performance.now()
  const response = await fetch(`${httpBase}/sql`, {
    method: 'POST',
    headers: { Authorization: `Basic ${authHeader}`, 'Surreal-NS': namespace, 'Surreal-DB': database, Accept: 'application/json', 'Content-Type': 'text/plain' },
    body: statement,
    signal: AbortSignal.timeout(60000)
  })
  const text = await response.text()
  const elapsedMs = performance.now() - started
  let status = 'ERR'
  try {
    const parsed = JSON.parse(text)
    const first = Array.isArray(parsed) ? parsed[0] : parsed
    status = first?.status ?? 'UNKNOWN'
  } catch {}
  return { index, ok: response.ok && status === 'OK', http_status: response.status, surreal_status: status, elapsed_ms: round3(elapsedMs), error: response.ok && status === 'OK' ? null : text.slice(0, 300) }
}

async function qdrantUpsertOnce(httpBase, index) {
  const point = {
    id: randomUUID(),
    vector: new Array(1536).fill(0).map((_, position) => ((position * 37 + index) % 251) / 251),
    payload: { kind: 'bench', key: `e0101-qdrant-${index}`, text: `基准写入样本 ${index}` }
  }
  const started = performance.now()
  const response = await fetch(`${httpBase}/collections/memory_embeddings/points?wait=true`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ points: [point] }),
    signal: AbortSignal.timeout(60000)
  })
  const text = await response.text()
  const elapsedMs = performance.now() - started
  let result = null
  try {
    result = JSON.parse(text)?.result ?? null
  } catch {}
  return { index, ok: response.ok && (result?.status === 'ok' || result?.status === 'completed'), http_status: response.status, qdrant_status: result?.status ?? null, elapsed_ms: round3(elapsedMs), error: response.ok && (result?.status === 'ok' || result?.status === 'completed') ? null : text.slice(0, 300) }
}

async function surrealCount(httpBase, authHeader, namespace, database) {
  const response = await fetch(`${httpBase}/sql`, {
    method: 'POST',
    headers: { Authorization: `Basic ${authHeader}`, 'Surreal-NS': namespace, 'Surreal-DB': database, Accept: 'application/json', 'Content-Type': 'text/plain' },
    body: "SELECT count() FROM amitia_owned_graph_v1 GROUP ALL;"
  })
  return await response.text()
}

async function qdrantInfo(httpBase) {
  const response = await fetch(`${httpBase}/collections/memory_embeddings`)
  return await response.text()
}

export async function runMetricC(options = {}) {
  ensureDir(METRIC_DIR)
  const base = options.base || readEndpoint(options.dataRoot ?? dataRoot).httpBaseURL
  const token = options.token || readToken(options.dataRoot ?? dataRoot)
  const samples = options.samples ?? SAMPLES
  const role = options.roleId ? { roleId: options.roleId, created: false } : await ensureRole(base, token)
  const scope = await fetchMemoryScope(base, token, role.roleId)
  const endpoint = readEndpoint(options.dataRoot ?? dataRoot)
  const surreal = endpoint.services.surrealdb
  const qdrant = endpoint.services.qdrant
  const credentials = storeCredentials(options.dataRoot ?? dataRoot)
  const authHeader = Buffer.from(`root:${credentials.password}`).toString('base64')
  for (const name of ['metric-c-business-samples.jsonl', 'metric-c-surrealdb-samples.jsonl', 'metric-c-qdrant-samples.jsonl']) {
    writeFileSync(resolve(METRIC_DIR, name), '', 'utf8')
  }

  const loadBefore = systemLoad()
  const businessSamples = []
  for (let index = 0; index < samples; index += 1) {
    try {
      businessSamples.push(await writeMemoryOnce(base, token, role.roleId, scope, index))
    } catch (error) {
      businessSamples.push({ index, ok: false, http_status: 0, elapsed_ms: null, error: String(error.message ?? error) })
    }
    appendJsonl(resolve(METRIC_DIR, 'metric-c-business-samples.jsonl'), businessSamples[businessSamples.length - 1])
  }

  const surrealSamples = []
  for (let index = 0; index < samples; index += 1) {
    try {
      surrealSamples.push(await surrealInsertOnce(surreal.httpBaseURL, authHeader, credentials.namespace, credentials.database, index))
    } catch (error) {
      surrealSamples.push({ index, ok: false, http_status: 0, surreal_status: 'EXC', elapsed_ms: null, error: String(error.message ?? error) })
    }
    appendJsonl(resolve(METRIC_DIR, 'metric-c-surrealdb-samples.jsonl'), surrealSamples[surrealSamples.length - 1])
  }

  const qdrantSamples = []
  for (let index = 0; index < samples; index += 1) {
    try {
      qdrantSamples.push(await qdrantUpsertOnce(qdrant.httpBaseURL, index))
    } catch (error) {
      qdrantSamples.push({ index, ok: false, http_status: 0, qdrant_status: 'EXC', elapsed_ms: null, error: String(error.message ?? error) })
    }
    appendJsonl(resolve(METRIC_DIR, 'metric-c-qdrant-samples.jsonl'), qdrantSamples[qdrantSamples.length - 1])
  }
  const loadAfter = systemLoad()

  const businessStats = summarize(businessSamples.filter((row) => row.ok && row.elapsed_ms !== null).map((row) => row.elapsed_ms))
  const surrealStats = summarize(surrealSamples.filter((row) => row.ok && row.elapsed_ms !== null).map((row) => row.elapsed_ms))
  const qdrantStats = summarize(qdrantSamples.filter((row) => row.ok && row.elapsed_ms !== null).map((row) => row.elapsed_ms))

  const verify = {
    memories_read: await httpJSON(`${base}/api/device-mesh/v1/business/memories?characterId=${encodeURIComponent(role.roleId)}&limit=1`, {
      headers: { Accept: 'application/json', Origin: 'http://127.0.0.1:5178', 'X-Amitia-Local-Token': token }
    }).then((response) => response.body?.data?.total ?? null).catch(() => null),
    surreal_count: safeText(await surrealCount(surreal.httpBaseURL, authHeader, credentials.namespace, credentials.database)),
    qdrant_info: safeText(await qdrantInfo(qdrant.httpBaseURL))
  }

  const summary = {
    metric: 'C',
    name: '记忆写入 p95',
    target_ms: 150,
    stack: { base, data_root: options.dataRoot ?? dataRoot, role },
    probes: {
      business: { name: 'POST /api/device-mesh/v1/business/memories/manage（Core→SurrealDB）', samples: businessSamples.length, stats: businessStats, pass: businessStats.n > 0 && businessStats.p95_ms <= 150, file: resolve(METRIC_DIR, 'metric-c-business-samples.jsonl') },
      surrealdb: { name: 'SurrealDB HTTP /sql CREATE（直连存储）', samples: surrealSamples.length, stats: surrealStats, pass: surrealStats.n > 0 && surrealStats.p95_ms <= 150, file: resolve(METRIC_DIR, 'metric-c-surrealdb-samples.jsonl') },
      qdrant: { name: 'Qdrant HTTP /collections/memory_embeddings/points?wait=true（直连存储）', samples: qdrantSamples.length, stats: qdrantStats, pass: qdrantStats.n > 0 && qdrantStats.p95_ms <= 150, file: resolve(METRIC_DIR, 'metric-c-qdrant-samples.jsonl') }
    },
    verify,
    errors: {
      business: businessSamples.filter((row) => !row.ok).length,
      surrealdb: surrealSamples.filter((row) => !row.ok).length,
      qdrant: qdrantSamples.filter((row) => !row.ok).length
    },
    pass: businessStats.n > 0 && businessStats.p95_ms <= 150,
    primary_note: '业务写入链路以 Core 业务记忆管理为准；SurrealDB/Qdrant 直连探测为同一隔离栈真实存储组件。',
    load_before: loadBefore,
    load_after: loadAfter,
    captured_at: new Date().toISOString()
  }
  writeJson(resolve(METRIC_DIR, 'metric-c-summary.json'), summary)
  return summary
}

function safeText(text) {
  return typeof text === 'string' ? text.slice(0, 1200) : text
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  const options = parseArgs(process.argv.slice(2))
  runMetricC(options).then((summary) => {
    process.stdout.write(`${JSON.stringify(summary, null, 2)}\n`)
    process.exit(summary.pass ? 0 : 9)
  }).catch((error) => {
    process.stderr.write(`指标 C 失败：${error.message}\n${error.stack ?? ''}\n`)
    process.exit(7)
  })
}
