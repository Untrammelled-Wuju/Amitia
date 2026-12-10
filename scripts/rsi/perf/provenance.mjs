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

// 用码点比较而非 localeCompare：后者在部分 ICU locale 下不满足传递性，会让档位前缀顺序随环境漂移。
function compareIds(left, right) {
  return left < right ? -1 : left > right ? 1 : 0
}

export function readManifestJson(absolutePath) {
  const result = runCapture('unzip', ['-p', absolutePath, 'manifest.json'], { maxBuffer: 64 << 20 })
  if (result.status !== 0) return null
  try {
    return JSON.parse(result.stdout)
  } catch {
    return null
  }
}

// manifest 缺失 plugin.id 时兼容旧版 extension.id；两者都是清单内的权威扩展 id。
export function manifestPluginId(manifest) {
  for (const key of ['plugin', 'extension']) {
    const section = manifest?.[key]
    if (!section || typeof section !== 'object') continue
    const id = section.id
    if (typeof id === 'string' && id) return id
  }
  return null
}

// 统一真实包命名空间：优先 manifest.plugin.id（兼容旧版 extension.id），文件名仅在 manifest 无 id 时兜底。
export function packageIdOf(manifest, fileName) {
  return manifestPluginId(manifest) ?? stripVersion(fileName)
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
    const manifest = readManifestJson(file)
    const id = packageIdOf(manifest, name.split('/').pop())
    const previous = latest.get(id)
    if (!previous || file > previous.absolutePath) latest.set(id, { id, file: name, absolutePath: file, manifest })
  }
  const packages = Array.from(latest.values()).sort((left, right) => compareIds(left.id, right.id))
  return {
    source: pluginDir,
    fileCount: files.length,
    packages,
    uniqueIds: packages.map((item) => item.id)
  }
}

// 官方真实包 fixture：源自 artifacts/qa-20261112-fifth/isolated/bundled-plugins/agent-identities/，
// 用于在 plugin/ 缓存不足 10 个唯一包时把 Web §6 的 0/1/3/5/10 五档变成常态可达。
export const FIXTURE_PACKAGE_DIR = 'scripts/rsi/perf/fixtures/agent-identity'

// fixture 包与 plugin/ 缓存共用同一命名空间：manifest.plugin.id（兼容旧版 extension.id）优先，文件名兜底。
export function discoverFixturePackages(root = repoRoot) {
  const dir = resolve(root, FIXTURE_PACKAGE_DIR)
  if (!existsSync(dir)) return { source: dir, fileCount: 0, packages: [], uniqueIds: [] }
  const files = []
  const walk = (current) => {
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const full = join(current, entry.name)
      if (entry.isDirectory()) {
        walk(full)
        continue
      }
      if (entry.name.endsWith('.amitiax')) files.push(full)
    }
  }
  walk(dir)
  const latest = new Map()
  for (const file of files) {
    const fileName = file.slice(dir.length + 1)
    const manifest = readManifestJson(file)
    const id = packageIdOf(manifest, fileName.split('/').pop())
    const previous = latest.get(id)
    if (!previous || file > previous.file) latest.set(id, { id, file: fileName, absolutePath: file, manifest })
  }
  const packages = Array.from(latest.values()).sort((left, right) => compareIds(left.id, right.id))
  return {
    source: dir,
    fileCount: files.length,
    packages,
    uniqueIds: packages.map((item) => item.id)
  }
}

// 合并多个来源的真实包发现结果，按 manifest id 去重；先传入的来源优先（plugin/ 行为保持不变，fixture 只补缺），
// 返回顺序为来源插入序（每个来源内部按 id 码点排序），不再做全局重排。
export function mergePackageDiscoveries(...discoveries) {
  const merged = new Map()
  let fileCount = 0
  for (const discovery of discoveries) {
    fileCount += discovery.fileCount ?? 0
    for (const pkg of discovery.packages ?? []) {
      if (!merged.has(pkg.id)) merged.set(pkg.id, pkg)
    }
  }
  const packages = Array.from(merged.values())
  return {
    sources: discoveries.map((discovery) => discovery.source),
    fileCount,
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
