import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..', '..')
export const projectNode = resolve(repoRoot, 'AmitiaData/node/bin/node')

export const METRIC_KIND = {
  measured: 'measured',
  measuredRealMetadata: 'measured-real-metadata',
  fixture: 'fixture',
  synthetic: 'synthetic',
  blocked: 'blocked'
}

export function runCapture(command, args = [], options = {}) {
  const result = spawnSync(command, args, { encoding: 'utf8', ...options })
  return {
    status: result.status,
    stdout: String(result.stdout ?? ''),
    stderr: String(result.stderr ?? ''),
    error: result.error ? String(result.error.message) : null
  }
}

function firstLine(text) {
  return String(text ?? '').split(/\r?\n/).map((line) => line.trim()).filter(Boolean)[0] ?? null
}

export function envSnapshot({ flutterBin = '/usr/local/share/flutter/bin' } = {}) {
  const node = runCapture(projectNode, ['--version'])
  const go = runCapture('go', ['version'])
  const flutter = runCapture(resolve(flutterBin, 'flutter'), ['--version'])
  const gitHead = runCapture('git', ['rev-parse', '--short', 'HEAD'], { cwd: repoRoot })
  const cpus = runCapture('sysctl', ['-n', 'hw.ncpu'])
  const model = runCapture('sysctl', ['-n', 'machdep.cpu.brand_string'])
  const osVersion = runCapture('sw_vers', ['-productVersion'])
  return {
    capturedAt: new Date().toISOString(),
    host: {
      platform: process.platform,
      arch: process.arch,
      hostname: (() => {
        const name = runCapture('scutil', ['--get', 'ComputerName'])
        return name.status === 0 ? name.stdout.trim() : 'unknown'
      })(),
      osVersion: osVersion.status === 0 ? osVersion.stdout.trim() : null,
      cpus: Number.parseInt(cpus.stdout, 10) || undefined,
      cpuModel: model.status === 0 ? model.stdout.trim() : null
    },
    toolchain: {
      node: firstLine(node.stdout),
      go: firstLine(go.stdout),
      flutter: firstLine(flutter.stdout)
    },
    gitHead: gitHead.status === 0 ? gitHead.stdout.trim() : null,
    metricKindLegend: {
      measured: '真实运行采样（本机真实执行，非恒定值）',
      'measured-real-metadata': '读取磁盘真实插件包清单后在 node  harness 中真实执行',
      fixture: '构造的规模回归样本，仅用于趋势门禁',
      synthetic: '合成常量样本，不得当作实测',
      blocked: '环境不足，未测量'
    }
  }
}

function stripVersion(name) {
  return name.replace(/-\d+(?:\.\d+)*\.amitiax$/, '')
}

export function discoverRealPackages(root = repoRoot) {
  const pluginDir = resolve(root, 'plugin')
  if (!existsSync(pluginDir)) return { source: pluginDir, packages: [], uniqueIds: [] }
  const files = []
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name)
      if (entry.isDirectory()) {
        walk(full)
        continue
      }
      if (entry.name.endsWith('.amitiax')) files.push(full)
    }
  }
  walk(pluginDir)
  const latest = new Map()
  for (const file of files) {
    const name = file.slice(pluginDir.length + 1)
    const id = stripVersion(name.split('/').pop())
    const previous = latest.get(id)
    if (!previous || file > previous.file) latest.set(id, { id, file: name, absolutePath: file })
  }
  const packages = Array.from(latest.values()).sort((left, right) => left.id.localeCompare(right.id))
  return {
    source: pluginDir,
    fileCount: files.length,
    packages,
    uniqueIds: packages.map((item) => item.id)
  }
}

export function readInstalledPlugins(root = repoRoot) {
  const db = resolve(root, 'AmitiaData/extensions-v2/kernel.db')
  if (!existsSync(db)) return { source: db, available: false, reason: 'kernel.db missing' }
  const query = 'select extension_id, enabled from extension_installations order by extension_id;'
  const result = runCapture('sqlite3', [`file:${db}?mode=ro`, query])
  if (result.status !== 0) return { source: db, available: false, reason: result.stderr.trim() }
  const rows = result.stdout.split(/\r?\n/).filter(Boolean).map((line) => {
    const [extensionId, enabled] = line.split('|')
    return { extensionId, enabled: enabled === '1' }
  })
  return {
    source: `${db}?mode=ro`,
    available: true,
    total: rows.length,
    enabled: rows.filter((row) => row.enabled).length,
    thirdParty: rows.filter((row) => !row.extensionId.startsWith('com.amitia.builtin.')),
    builtin: rows.filter((row) => row.extensionId.startsWith('com.amitia.builtin.')).length
  }
}

export function readText(path) {
  return readFileSync(path, 'utf8')
}

export function readJson(path) {
  return JSON.parse(readText(path))
}

export function writeJson(path, value) {
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, `${JSON.stringify(value, null, 2)}\n`)
  return path
}

export function parseVitestSummary(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \|\s*(\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}
