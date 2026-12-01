import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { T_SERIES_CARDS, T_SERIES_ROOT, testPathFor } from './lib/t-series.mjs'

export const EXIT_EXIT_CODES = 250

export const EXIT_RANGE = { first: 216, last: 239 }

const SCRIPT_DIR = dirname(fileURLToPath(import.meta.url))

export function structuralProblems() {
  const problems = []
  if (T_SERIES_CARDS.length !== 24) problems.push(`T 系列必须登记 24 张卡，实际 ${T_SERIES_CARDS.length}`)
  const codes = T_SERIES_CARDS.map((card) => card.exitCode)
  if (new Set(codes).size !== codes.length) problems.push('退出码存在重复')
  const sorted = [...codes].sort((a, b) => a - b)
  for (let index = 0; index < sorted.length; index += 1) {
    const expected = EXIT_RANGE.first + index
    if (sorted[index] !== expected) problems.push(`退出码必须从 ${EXIT_RANGE.first} 连续分配，第 ${index} 位期望 ${expected}，实际 ${sorted[index]}`)
  }
  const ids = T_SERIES_CARDS.map((card) => card.id)
  if (new Set(ids).size !== ids.length) problems.push('卡号存在重复')
  return problems
}

export function collisionProblems() {
  const problems = []
  const owned = new Set(T_SERIES_CARDS.map((card) => card.exitCode))
  const files = readdirSync(SCRIPT_DIR).filter((name) => name.endsWith('.mjs') && !/^t\d\d-/.test(name))
  for (const name of files) {
    const text = readFileSync(resolve(SCRIPT_DIR, name), 'utf8')
    for (const match of text.matchAll(/EXIT_[A-Z0-9_]+ = ([0-9]{1,3})/g)) {
      const code = Number(match[1])
      if (owned.has(code)) problems.push(`${name} 已占用退出码 ${code}`)
    }
  }
  return problems
}

export function pendingCards(root) {
  return T_SERIES_CARDS.filter((card) => !existsSync(resolve(root, card.script)) || !existsSync(resolve(root, testPathFor(card)))).map(
    (card) => card.id
  )
}

export function buildArtifact(root) {
  return {
    schemaVersion: 1,
    range: EXIT_RANGE,
    cards: T_SERIES_CARDS.map((card) => ({
      id: card.id,
      exitCode: card.exitCode,
      worker: card.worker,
      action: card.action,
      negative: card.negative,
      mode: card.mode,
      script: card.script,
      test: testPathFor(card),
      goTestTag: card.goTestTag,
      goPackages: card.goPackages
    })),
    pending: pendingCards(root),
    generatedAt: new Date().toISOString()
  }
}

function main() {
  const root = resolve(SCRIPT_DIR, '..', '..')
  const strict = process.argv.includes('--strict')
  const problems = [...structuralProblems(), ...collisionProblems()]
  const artifact = buildArtifact(root)
  const path = resolve(root, T_SERIES_ROOT, 'EXIT_CODES.json')
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, `${JSON.stringify(artifact, null, 2)}\n`, 'utf8')
  process.stdout.write(`t-series exit codes: cards=${artifact.cards.length} pending=${artifact.pending.length} artifact=${path}\n`)
  if (strict && artifact.pending.length > 0) problems.push(`仍有 ${artifact.pending.length} 张卡缺少脚本或自测：${artifact.pending.join(', ')}`)
  for (const problem of problems) process.stderr.write(`t-series exit codes 未通过：${problem}\n`)
  process.exit(problems.length === 0 ? 0 : EXIT_EXIT_CODES)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}
