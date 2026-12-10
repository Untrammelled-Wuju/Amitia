import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv } from '../toolchain-preflight.mjs'

function walkGoFiles(root) {
  const out = []
  const pending = [resolve(root)]
  while (pending.length > 0) {
    const current = pending.pop()
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const absolute = resolve(current, entry.name)
      if (entry.isDirectory()) {
        if (entry.name === 'node_modules' || entry.name.startsWith('.')) continue
        pending.push(absolute)
        continue
      }
      if (entry.name.endsWith('.go')) out.push(absolute)
    }
  }
  return out.sort()
}

export function verifyRetiredGate(root, spec) {
  const problems = []
  const rows = []
  for (const relative of spec.absent ?? []) {
    const absolute = resolve(root, 'backend', relative)
    if (existsSync(absolute)) problems.push(`已退役实现仍存在：${relative}`)
    else rows.push(`absent ${relative}=true`)
  }
  for (const symbol of spec.orphanSymbols ?? []) {
    const hits = []
    const pattern = new RegExp(`\\b${symbol}\\b`)
    for (const file of walkGoFiles(resolve(root, 'backend'))) {
      if (file.endsWith('_test.go')) continue
      if (!pattern.test(readFileSync(file, 'utf8'))) continue
      hits.push(file.slice(resolve(root, 'backend').length + 1))
    }
    if (hits.length > 0) problems.push(`已退役符号仍有生产引用：${symbol} -> ${hits.join(',')}`)
    else rows.push(`orphan ${symbol}=none`)
  }
  for (const successor of spec.successors ?? []) {
    const absolute = resolve(root, 'backend', successor.file)
    if (!existsSync(absolute)) {
      problems.push(`后继锚点缺失：${successor.file}`)
      continue
    }
    rows.push(`successor ${successor.file}=present`)
    if (!successor.symbol) continue
    if (!readFileSync(absolute, 'utf8').includes(successor.symbol)) {
      problems.push(`后继锚点缺少符号：${successor.file} -> ${successor.symbol}`)
    } else {
      rows.push(`successor_symbol ${successor.file}:${successor.symbol}=present`)
    }
  }
  let tests = null
  if (spec.successorTests) {
    const { packagePath, runPattern, tags } = spec.successorTests
    const args = ['test']
    if (Array.isArray(tags)) args.push('-tags', tags.join(','))
    args.push('-count=1', '-timeout', '900s', '-run', runPattern, '-v', packagePath)
    const result = spawnSync('go', args, {
      cwd: resolve(root, 'backend'),
      env: cleanEnv(),
      encoding: 'utf8',
      timeout: 1200000
    })
    const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
    const passed = (log.match(/--- PASS: /g) ?? []).length
    const failed = (log.match(/--- FAIL: /g) ?? []).length
    tests = { exit: result.status === null ? 1 : result.status, passed, failed, log }
    if (tests.exit !== 0) problems.push(`后继测试未通过：${packagePath} -run ${runPattern} exit=${tests.exit}`)
    if (failed !== 0) problems.push(`后继测试存在失败：${packagePath} failed=${failed}`)
    if (spec.successorTests.minPassed && passed < spec.successorTests.minPassed) {
      problems.push(`后继测试通过数不足：passed=${passed} want >=${spec.successorTests.minPassed}`)
    }
    rows.push(`successor_tests ${packagePath} -run ${runPattern} exit=${tests.exit} passed=${passed} failed=${failed}`)
  }
  return { problems, rows, tests }
}

export function renderRetiredEvidence(prefix, spec, evidence) {
  const lines = [
    `invocation=${prefix} retired=true reason=${spec.reason}`,
    `ledger=${spec.ledger.join(',')}`
  ]
  for (const row of evidence.rows) lines.push(`${prefix} ${row}`)
  return lines.join('\n') + '\n'
}
