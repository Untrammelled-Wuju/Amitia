import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { B_SERIES_CARDS, B_SERIES_ROOT, EXIT_FACES, artifactPath, testPathFor, verifyReport } from './lib/b-series.mjs'

export const EXIT_VERIFY = EXIT_FACES.AGGREGATE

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
  for (const card of B_SERIES_CARDS) {
    const script = resolve(root, card.script)
    const test = resolve(root, testPathFor(card))
    if (!existsSync(script) || !existsSync(test)) {
      results.push({ id: card.id, face: card.face, state: 'pending', exitCode: null, expected: card.exitCode, log: '' })
      continue
    }
    const run = spawnSync(process.execPath, [card.script], { cwd: root, encoding: 'utf8', env: cleanEnv(), timeout: options.timeout ?? 600000 })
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
      face: card.face,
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
  const path = resolve(root, B_SERIES_ROOT, 'VERIFY.json')
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, `${JSON.stringify(artifact, null, 2)}\n`, 'utf8')
  process.stdout.write(`b-series verify: passed=${passed.length} failed=${failed.length} pending=${pending.length} artifact=${path}\n`)
  for (const item of failed) {
    process.stderr.write(`${item.id} 未通过：exit=${item.exitCode} 失败面=${item.face} 期望=${item.expected}\n${item.log}\n`)
    for (const problem of item.reportProblems ?? []) process.stderr.write(`${item.id} 报告问题：${problem}\n`)
  }
  if (pending.length > 0 && requireComplete) {
    process.stderr.write(`B 系列仍有 ${pending.length} 张卡未施工：${pending.slice(0, 20).map((item) => item.id).join(', ')}${pending.length > 20 ? ' …' : ''}\n`)
    process.exit(EXIT_VERIFY)
  }
  process.exit(failed.length === 0 ? 0 : EXIT_VERIFY)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}
