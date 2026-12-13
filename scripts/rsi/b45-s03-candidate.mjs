import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, runCard, sourceHash } from './lib/b-series.mjs'
import { PLUGIN_MANIFEST_ROOTS, pluginManifestProblems } from './lib/chat-import-retirement.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B45-S03'

export const CANDIDATE_ROOTS = ['plugins-builtin', 'plugins-code']

export const CANDIDATE_FORBIDDEN_TOKENS = ['chat.import', 'host.import.execute', 'chat-import', 'chat_import', 'ChatImport']

export const EVIDENCE_ROWS = [
  '候选层负向验收：插件市场、扩展包与 SDK 不得重新引入聊天导入能力或官方替代系统',
  'Manifest 与插件源码按禁用标识扫描，命中即失败，不把「未安装」当成「未实现」',
  '退役不新增独立导入插件、兼容插件或第二套导入系统'
]

function walkSourceFiles(directory, collected) {
  if (!existsSync(directory)) return collected
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    if (['node_modules', 'dist', 'build', '.git'].includes(entry.name)) continue
    const absolute = resolve(directory, entry.name)
    if (entry.isDirectory()) {
      walkSourceFiles(absolute, collected)
      continue
    }
    if (entry.name.includes('.')) collected.push(absolute)
  }
  return collected
}

export function candidateHits(root) {
  const hits = []
  for (const relativeRoot of CANDIDATE_ROOTS) {
    for (const absolute of walkSourceFiles(resolve(root, relativeRoot), [])) {
      const source = readFileSync(absolute, 'utf8')
      const lines = source.split('\n')
      for (const token of CANDIDATE_FORBIDDEN_TOKENS) {
        for (let index = 0; index < lines.length; index += 1) {
          if (lines[index].includes(token)) {
            hits.push({ file: absolute.slice(resolve(root).length + 1), line: index + 1, token })
          }
        }
      }
    }
  }
  return hits.sort((left, right) => (left.file === right.file ? left.line - right.line : left.file < right.file ? -1 : 1))
}

export function validateSource(root) {
  const problems = []
  const manifests = pluginManifestProblems(root)
  problems.push(...manifests.problems)
  for (const hit of candidateHits(root)) {
    problems.push(`${hit.file}:${hit.line} 候选插件仍引用 ${hit.token}`)
  }
  return problems
}

export function evaluate({ root }) {
  const problems = validateSource(root)
  const hits = candidateHits(root)
  const manifests = pluginManifestProblems(root)
  const rows = [
    ...EVIDENCE_ROWS,
    `插件源码文件扫描 ${CANDIDATE_ROOTS.join(',')}，命中 ${hits.length} 处`,
    `Manifest ${manifests.manifests.length} 份，禁用能力声明 ${manifests.problems.length} 处`
  ]
  const checks = [
    { id: 'plugin-source', ok: hits.length === 0, detail: `插件源码禁用标识命中 ${hits.length} 处` },
    { id: 'plugin-manifest', ok: manifests.problems.length === 0, detail: `Manifest ${manifests.manifests.length} 份均无导入能力` },
    { id: 'no-replacement', ok: problems.length === 0, detail: '未发现官方导入能力或替代系统重建' }
  ]
  return {
    coverage: {
      entries: CANDIDATE_ROOTS.length + manifests.manifests.length,
      scannedRoots: CANDIDATE_ROOTS.length,
      manifests: manifests.manifests.length,
      candidateHits: hits.length
    },
    entries: [],
    sourceHash: sourceHash(root, ['contracts/ui-runtime/v1/provider-route-consistency.json']),
    command: 'node scripts/rsi/b45-s03-candidate.mjs && node --test scripts/rsi/__tests__/b45-s03-candidate.test.mjs（静态候选扫描）',
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取插件源码与 Manifest；未安装、未启用任何扩展，未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
