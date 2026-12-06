import { readFileSync } from 'node:fs'
import { homedir } from 'os'
import { resolve } from 'path'

const DEFAULT_DOC = resolve(homedir(), 'Downloads', 'Amitia_Harness_RSI_继续开发文档_20261202.md')

const STATUS_WORDS = ['已验收', '进行中', '施工中', '已实现', '已验证', '已接入', '阻塞', '待复核']

function expandCardId(raw) {
  const rangeMatch = /^P(\d{2})-(\d{2})\.\.P(\d{2})-(\d{2})$/.exec(raw)
  if (rangeMatch) {
    const [, p1, s1, p2, s2] = rangeMatch
    if (p1 !== p2) return [raw]
    const out = []
    for (let s = Number(s1); s <= Number(s2); s += 1) out.push(`P${p1}-${String(s).padStart(2, '0')}`)
    return out
  }
  return [raw]
}

function extractHeaderIds(headerText) {
  const ids = []
  const seen = new Set()
  for (const match of headerText.matchAll(/(P\d{2}-\d{2}|B\d{2}(?:-\d{2})?)(?:\.\.(P\d{2}-\d{2}))?/g)) {
    const parts = match[0].includes('..') ? expandCardId(match[0]) : [match[1]]
    for (const id of parts) {
      if (!seen.has(id)) {
        seen.add(id)
        ids.push(id)
      }
    }
  }
  return ids
}

function parseStatusLine(line) {
  const body = line.replace(/^状态：/, '').trim()
  const assignments = []

  const simple = STATUS_WORDS.find((word) => body === word || body.startsWith(`${word}。`) || body.startsWith(`${word}（`))
  if (simple) return [{ status: simple, scope: 'ALL' }]

  if (/^按用户决定跳过/.test(body)) return [{ status: '跳过', scope: 'ALL' }]

  const segments = body.split(/[；;]/).map((part) => part.trim()).filter(Boolean)
  for (const segment of segments) {
    const statusWord = STATUS_WORDS.find((word) => segment.includes(word))
    if (!statusWord) continue
    const before = segment.slice(0, segment.indexOf(statusWord))
    const idMatches = [...before.matchAll(/(P\d{2}-\d{2}|B\d{2}-\d{2})(?:\.\.(P\d{2}-\d{2}))?/g)]
    const ids = []
    for (const m of idMatches) {
      if (m[2]) ids.push(...expandCardId(m[0]))
      else ids.push(m[1])
    }
    if (ids.length > 0) assignments.push({ status: statusWord, scope: 'IDS', ids })
    else assignments.push({ status: statusWord, scope: 'ALL' })
  }
  return assignments
}

export function parseDoc(text) {
  const lines = text.split(/\r?\n/)
  const inventory = new Set()
  for (const line of lines) {
    const match = /^####\s+((?:P\d{2}-\d{2})|B\d{2})\b/.exec(line.trim())
    if (match) inventory.add(match[1])
  }

  const entries = []
  let current = null
  for (let index = 0; index < lines.length; index += 1) {
    const trimmed = lines[index].trim()
    const header = /^(?:#{1,6}\s*)?(工作卡|工作卡复核|补充核验|补充验证|补充修复)[：:](.+)$/.exec(trimmed)
    if (header) {
      if (current) entries.push(current)
      current = {
        kind: header[1],
        header: `${header[1]}：${header[2]}`,
        headerText: header[2],
        line: index + 1,
        ids: extractHeaderIds(header[2]),
        statusLines: []
      }
      continue
    }
    if (/^#{1,6}\s/.test(trimmed)) {
      if (current) entries.push(current)
      current = null
      continue
    }
    if (!current) continue
    if (/^状态：/.test(trimmed)) current.statusLines.push({ line: index + 1, text: trimmed })
  }
  if (current) entries.push(current)

  const history = new Map()
  const applyEntry = (entry) => {
    if (entry.statusLines.length === 0) return
    const assignments = entry.statusLines.flatMap((record) => parseStatusLine(record.text).map((item) => ({ ...item, line: record.line })))
    const allIds = entry.ids
    for (const item of assignments) {
      const targets = item.scope === 'IDS' && item.ids.length > 0 ? item.ids : allIds
      for (const id of targets) {
        if (!history.has(id)) history.set(id, [])
        history.get(id).push({ line: item.line ?? entry.line, header: entry.header, status: item.status, kind: entry.kind })
      }
    }
  }
  for (const entry of entries) applyEntry(entry)

  const latestByCard = new Map()
  for (const [id, records] of history) latestByCard.set(id, records[records.length - 1].status)

  const counts = new Map()
  for (const status of latestByCard.values()) counts.set(status, (counts.get(status) ?? 0) + 1)
  const unreferenced = [...inventory].filter((id) => !latestByCard.has(id)).sort()
  return { inventoryCount: inventory.size, entries, history, latestByCard, counts, unreferenced }
}

export function audit(docPath = DEFAULT_DOC) {
  return parseDoc(readFileSync(docPath, 'utf8'))
}

function main() {
  const docPath = process.argv[2] ?? DEFAULT_DOC
  const result = audit(docPath)
  const rows = [...result.history.entries()].sort(([a], [b]) => a.localeCompare(b))
  console.log(JSON.stringify({
    doc: docPath,
    inventoryCount: result.inventoryCount,
    referencedCount: result.latestByCard.size,
    counts: Object.fromEntries([...result.counts.entries()].sort()),
    unreferencedCount: result.unreferenced.length,
    unreferenced: result.unreferenced,
    rows: rows.map(([id, records]) => ({ id, latest: records[records.length - 1].status, records }))
  }, null, 2))
}

if (import.meta.url === `file://${process.argv[1]}`) main()
