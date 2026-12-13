import { spawnSync } from 'node:child_process'
import { appendFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..', '..')
export const backendRoot = resolve(repoRoot, 'backend')
export const nodeBinary = resolve(repoRoot, 'AmitiaData', 'node', 'bin', 'node')
export const goBinary = '/usr/local/go/bin/go'
export const artifactRoot = resolve(repoRoot, 'artifacts', 'rsi', 'w6a-e01-01')
export const dataRoot = resolve(artifactRoot, 'root')

export function cleanEnv(extra = {}) {
  const env = { ...process.env, PATH: `/usr/local/go/bin:${process.env.PATH ?? ''}`, GOTOOLCHAIN: 'local', ...extra }
  for (const key of Object.keys(env)) {
    if (/^GIT_CONFIG_(COUNT|KEY_\d+|VALUE_\d+)$/.test(key)) delete env[key]
  }
  return env
}

export function run(command, args = [], options = {}) {
  const result = spawnSync(command, args, {
    encoding: 'utf8',
    env: cleanEnv(options.env),
    timeout: options.timeoutMs ?? 600000,
    maxBuffer: options.maxBuffer ?? 64 * 1024 * 1024,
    ...options.spawn
  })
  return {
    command,
    args,
    status: result.status,
    signal: result.signal ?? null,
    error: result.error ? String(result.error.message) : null,
    stdout: result.stdout ?? '',
    stderr: result.stderr ?? ''
  }
}

export function runOrFail(result, label) {
  if (result.error) throw new Error(`${label} 无法执行：${result.error}`)
  if (result.status !== 0) {
    throw new Error(`${label} 退出码 ${result.status}${result.signal ? ` 信号 ${result.signal}` : ''}\nstdout:\n${result.stdout}\nstderr:\n${result.stderr}`)
  }
  return result
}

export function percentile(sorted, ratio) {
  if (sorted.length === 0) return 0
  let position = Math.ceil(sorted.length * ratio) - 1
  if (position < 0) position = 0
  if (position >= sorted.length) position = sorted.length - 1
  return sorted[position]
}

export function summarize(values) {
  if (values.length === 0) return { n: 0 }
  const sorted = [...values].sort((left, right) => left - right)
  const sum = sorted.reduce((total, value) => total + value, 0)
  return {
    n: sorted.length,
    min_ms: round3(sorted[0]),
    p50_ms: round3(percentile(sorted, 0.5)),
    p95_ms: round3(percentile(sorted, 0.95)),
    p99_ms: round3(percentile(sorted, 0.99)),
    max_ms: round3(sorted[sorted.length - 1]),
    mean_ms: round3(sum / sorted.length)
  }
}

export function round3(value) {
  return Math.round(value * 1000) / 1000
}

export function systemLoad() {
  const load = spawnSync('sysctl', ['-n', 'vm.loadavg'], { encoding: 'utf8', env: cleanEnv() }).stdout.trim()
  const cpuCount = Number.parseInt(spawnSync('sysctl', ['-n', 'hw.ncpu'], { encoding: 'utf8', env: cleanEnv() }).stdout.trim(), 10)
  const ps = run('ps', ['-Ao', 'pcpu,pid,comm'], {})
  const topCpu = ps.stdout.split('\n').slice(1).map((line) => {
    const match = line.trim().match(/^([\d.]+)\s+(\d+)\s+(.*)$/)
    return match ? { cpuPercent: Number.parseFloat(match[1]), pid: Number.parseInt(match[2], 10), command: match[3].slice(0, 80) } : null
  }).filter(Boolean).sort((left, right) => right.cpuPercent - left.cpuPercent).slice(0, 8)
  return { loadavg: load, cpuCount, topCpu, capturedAt: new Date().toISOString() }
}

export function ensureDir(path) {
  mkdirSync(path, { recursive: true })
  return path
}

export function readJsonFile(path) {
  return JSON.parse(readFileSync(path, 'utf8'))
}

export function readEndpoint(root = dataRoot) {
  return readJsonFile(resolve(root, 'run', 'endpoint.json'))
}

export function readToken(root = dataRoot) {
  const path = resolve(root, 'security', 'local-token')
  if (!existsSync(path)) throw new Error(`缺少本地凭据 ${path}`)
  return readFileSync(path, 'utf8').trim()
}

export function authHeaders(token, extra = {}) {
  return { Accept: 'application/json', Origin: 'http://127.0.0.1:5178', 'X-Amitia-Local-Token': token, ...extra }
}

export async function httpJSON(url, options = {}) {
  const started = performance.now()
  let response
  try {
    response = await fetch(url, {
      method: options.method ?? 'GET',
      headers: options.headers ?? {},
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
      signal: AbortSignal.timeout(options.timeoutMs ?? 120000)
    })
  } catch (error) {
    const cause = error?.cause?.code ?? error?.cause?.message ?? error?.message ?? String(error)
    throw new Error(`HTTP 请求失败 ${options.method ?? 'GET'} ${url}：${cause}`)
  }
  const text = await response.text()
  const elapsedMs = performance.now() - started
  let parsed = null
  try {
    parsed = JSON.parse(text)
  } catch {
    parsed = text
  }
  return { ok: response.ok, status: response.status, body: parsed, text, elapsedMs: round3(elapsedMs) }
}

export function appendJsonl(path, record) {
  mkdirSync(dirname(path), { recursive: true })
  appendFileSync(path, `${JSON.stringify(record)}\n`, 'utf8')
}

export function writeJson(path, value) {
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, `${JSON.stringify(value, null, 2)}\n`, 'utf8')
  return path
}

export function parseRows(log, prefix) {
  const marker = `${prefix} `
  return log.split('\n').filter((line) => line.includes(marker)).map((line) => line.slice(line.indexOf(marker) + marker.length).trim())
}

export function sha256File(path) {
  const result = run('shasum', ['-a', '256', path], {})
  return result.stdout.trim().split(/\s+/)[0] ?? null
}

export function emptyDir(path) {
  rmSync(path, { recursive: true, force: true })
  mkdirSync(path, { recursive: true })
  return path
}
