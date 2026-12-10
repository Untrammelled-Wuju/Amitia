import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { B_SERIES_MODULES, B_SERIES_ROOT, EXIT_FACES, anchorProblems, artifactPath } from './lib/b-series.mjs'

export { EXIT_FACES }

export const EXIT_MATRIX_TOOL = EXIT_FACES.REGISTRY

const SCRIPT_DIR = dirname(fileURLToPath(import.meta.url))

export function anchorInventory(root, module) {
  return module.anchors.map((anchor) => {
    const absolute = resolve(root, anchor)
    const record = { anchor, kind: anchor.endsWith('/') ? 'dir' : 'file', files: 0, goFiles: 0, empty: false }
    if (!statSync(absolute, { throwIfNoEntry: false })) return { ...record, missing: true }
    if (record.kind === 'dir') {
      const entries = readdirSync(absolute, { withFileTypes: true })
      record.files = entries.length
      record.goFiles = entries.filter((entry) => entry.isFile() && entry.name.endsWith('.go')).length
      record.empty = entries.length === 0
    } else {
      record.files = 1
      record.goFiles = anchor.endsWith('.go') ? 1 : 0
    }
    return record
  })
}

// builtinDeclaration 是「该域是否声明了内置 Provider / CoreCapabilitySpec」的事实，由各卡 S01（矩阵盘点）与
// S02（契约面核对）的 coverage.builtinDeclaration 共同给出；两者一致时取该值，不一致时记 Partial，
// 尚无卡件时为 Pending。不再由锚点空满推断（空锚点只反映文件缺失，与内置声明无关）。
export function builtinDeclarationEvidence(root, module) {
  const evidence = []
  for (const step of ['S01', 'S02']) {
    const path = artifactPath(root, { id: `${module.id}-${step}`, worker: module.worker })
    if (!existsSync(path)) continue
    try {
      const report = JSON.parse(readFileSync(path, 'utf8'))
      const value = report?.coverage?.builtinDeclaration
      if (typeof value === 'string' && value) evidence.push({ step, value })
    } catch {
      // 卡件损坏时忽略该步，由 Pending/Partial 与 verifyMatrix 暴露
    }
  }
  return evidence
}

export function builtinDeclarationOf(evidence) {
  const values = [...new Set(evidence.map((item) => item.value))]
  if (values.length === 0) return 'Pending'
  if (values.length === 1) return values[0]
  return 'Partial'
}

export function buildMatrix(root) {
  const modules = B_SERIES_MODULES.map((module) => {
    const inventory = anchorInventory(root, module)
    const emptyAnchors = inventory.filter((item) => item.empty || item.missing).map((item) => item.anchor)
    const declarationEvidence = builtinDeclarationEvidence(root, module)
    return {
      module: module.id,
      title: module.title,
      worker: module.worker,
      uiSurface: module.uiSurface,
      anchors: inventory,
      emptyAnchors,
      builtinDeclaration: builtinDeclarationOf(declarationEvidence),
      builtinDeclarationEvidence: declarationEvidence,
      coverage: { entries: 0, unmapped: 0, unmappedReasons: [] }
    }
  })
  const declarationTotals = { Builtin: 0, NoBuiltin: 0, Partial: 0, Pending: 0 }
  for (const module of modules) {
    declarationTotals[module.builtinDeclaration] = (declarationTotals[module.builtinDeclaration] ?? 0) + 1
  }
  return {
    schemaVersion: 1,
    generatedAt: new Date().toISOString(),
    modules,
    totals: {
      modules: modules.length,
      anchors: modules.reduce((sum, item) => sum + item.anchors.length, 0),
      emptyAnchors: modules.reduce((sum, item) => sum + item.emptyAnchors.length, 0),
      builtinDeclaration: declarationTotals,
      noBuiltin: declarationTotals.NoBuiltin
    }
  }
}

export function verifyMatrix(root, matrixPath) {
  const problems = []
  const matrix = JSON.parse(readFileSync(matrixPath, 'utf8'))
  if (matrix.schemaVersion !== 1) problems.push('MATRIX schemaVersion 必须为 1')
  const known = new Set(B_SERIES_MODULES.map((module) => module.id))
  const seen = new Set()
  for (const entry of matrix.modules ?? []) {
    if (!known.has(entry.module)) problems.push(`矩阵出现未登记模块：${entry.module}`)
    if (seen.has(entry.module)) problems.push(`矩阵模块重复：${entry.module}`)
    seen.add(entry.module)
    for (const anchor of entry.anchors ?? []) {
      const absolute = resolve(root, anchor.anchor)
      if (!statSync(absolute, { throwIfNoEntry: false })) problems.push(`${entry.module} 锚点已消失：${anchor.anchor}`)
    }
    if (entry.emptyAnchors.length > 0 && entry.builtinDeclaration === 'Pending') {
      problems.push(`${entry.module} 存在空锚点但未给出 NoBuiltin/Partial 声明：${entry.emptyAnchors.join(', ')}`)
    }
    const module = B_SERIES_MODULES.find((item) => item.id === entry.module)
    if (module) {
      const expected = builtinDeclarationOf(builtinDeclarationEvidence(root, module))
      if (entry.builtinDeclaration !== expected) {
        problems.push(`${entry.module} builtinDeclaration 与 S01/S02 卡件事实不一致：${entry.builtinDeclaration} != ${expected}`)
      }
    }
  }
  for (const module of B_SERIES_MODULES) {
    if (!seen.has(module.id)) problems.push(`矩阵缺少模块：${module.id}`)
  }
  return problems
}

function main() {
  const root = resolve(SCRIPT_DIR, '..', '..')
  const matrix = buildMatrix(root)
  const path = resolve(root, B_SERIES_ROOT, 'MATRIX.json')
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, `${JSON.stringify(matrix, null, 2)}\n`, 'utf8')
  const problems = []
  for (const module of B_SERIES_MODULES) {
    problems.push(...anchorProblems(root, module))
  }
  process.stdout.write(
    `b-series matrix: modules=${matrix.totals.modules} anchors=${matrix.totals.anchors} empty=${matrix.totals.emptyAnchors} builtin=${JSON.stringify(matrix.totals.builtinDeclaration)} noBuiltin=${matrix.totals.noBuiltin} path=${path}\n`
  )
  for (const problem of problems) process.stderr.write(`b-series matrix 未通过：${problem}\n`)
  process.exit(problems.length === 0 ? 0 : EXIT_MATRIX_TOOL)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}
