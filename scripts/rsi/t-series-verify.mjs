import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { T_SERIES_CARDS, T_SERIES_ROOT, artifactPath, testPathFor, verifyReport } from './lib/t-series.mjs'

export const EXIT_VERIFY = 251

const SCRIPT_DIR = dirname(fileURLToPath(import.meta.url))

function cleanEnv() {
  const env = { ...process.env }
  for (const key of Object.keys(env)) {
    if (key === 'GIT_CONFIG_COUNT' || key.startsWith('GIT_CONFIG_KEY_') || key.startsWith('GIT_CONFIG_VALUE_')) delete env[key]
  }
  return env
}

export function runCards(root, options = {}) {
  const results = []
  for (const card of T_SERIES_CARDS) {
    const script = resolve(root, card.script)
    const test = resolve(root, testPathFor(card))
    if (!existsSync(script) || !existsSync(test)) {
      results.push({ id: card.id, state: 'pending', exitCode: null, expected: card.exitCode, log: '' })
      continue
    }
    const run = spawnSync(process.execPath, [card.script], { cwd: root, encoding: 'utf8', env: cleanEnv() })
    const log = `${run.stdout ?? ''}${run.stderr ?? ''}`
    let reportProblems = []
    if (run.status === 0 && options.verifyReports !== false) {
      const path = artifactPath(root, card)
      if (!existsSync(path)) {
        reportProblems.push(`缺少报告产物 ${path}`)
      } else {
        try {
          reportProblems = verifyReport(JSON.parse(readFileSync(path, 'utf8')))
        } catch (error) {
          reportProblems.push(`报告无法解析：${error?.message ?? error}`)
        }
      }
    }
    results.push({
      id: card.id,
      state: run.status === 0 && reportProblems.length === 0 ? 'passed' : 'failed',
      exitCode: run.status,
      expected: card.exitCode,
      log: log.split('\n').slice(-12).join('\n'),
      reportProblems
    })
  }
  return results
}

function main() {
  const root = resolve(SCRIPT_DIR, '..', '..')
  const requireComplete = process.argv.includes('--require-complete')
  const results = runCards(root)
  const pending = results.filter((item) => item.state === 'pending')
  const failed = results.filter((item) => item.state === 'failed')
  const passed = results.filter((item) => item.state === 'passed')
  const artifact = {
    schemaVersion: 1,
    total: results.length,
    passed: passed.length,
    failed: failed.length,
    pending: pending.length,
    requireComplete,
    results,
    generatedAt: new Date().toISOString()
  }
  const path = resolve(root, T_SERIES_ROOT, 'VERIFY.json')
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, `${JSON.stringify(artifact, null, 2)}\n`, 'utf8')
  process.stdout.write(`t-series verify: passed=${passed.length} failed=${failed.length} pending=${pending.length} artifact=${path}\n`)
  for (const item of failed) {
    process.stderr.write(`${item.id} 未通过：exit=${item.exitCode} 期望=${item.expected}\n${item.log}\n`)
    for (const problem of item.reportProblems ?? []) process.stderr.write(`${item.id} 报告问题：${problem}\n`)
  }
  if (pending.length > 0 && requireComplete) {
    process.stderr.write(`T 系列仍有 ${pending.length} 张卡未施工：${pending.map((item) => item.id).join(', ')}\n`)
    process.exit(EXIT_VERIFY)
  }
  process.exit(failed.length === 0 ? 0 : EXIT_VERIFY)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}
