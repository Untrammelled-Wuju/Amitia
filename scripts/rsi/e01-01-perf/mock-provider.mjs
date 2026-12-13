import { createServer } from 'node:http'
import { appendFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'

function parseArgs(argv) {
  const options = { port: 0, log: '' }
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index]
    if (arg === '--port') options.port = Number.parseInt(argv[index + 1], 10)
    else if (arg === '--log') options.log = argv[index + 1]
  }
  return options
}

const options = parseArgs(process.argv.slice(2))
const stats = { chat: 0, embeddings: 0, models: 0, other: 0, startedAt: new Date().toISOString() }

function embeddingVector(seed) {
  return new Array(1536).fill(0).map((_, index) => (((index + seed) * 37) % 251) / 251)
}

function chatCompletion(prompt) {
  return {
    id: 'chatcmpl-e01-01',
    object: 'chat.completion',
    created: Math.floor(Date.now() / 1000),
    model: 'mock-deterministic',
    choices: [{ index: 0, message: { role: 'assistant', content: `确定性回复：${prompt.slice(0, 40)}` }, finish_reason: 'stop' }],
    usage: { prompt_tokens: 10, completion_tokens: 5, total_tokens: 15 }
  }
}

const server = createServer((req, res) => {
  const chunks = []
  req.on('data', (chunk) => chunks.push(chunk))
  req.on('end', () => {
    const raw = Buffer.concat(chunks).toString('utf8')
    let prompt = ''
    try {
      const parsed = JSON.parse(raw)
      prompt = Array.isArray(parsed.messages) ? parsed.messages.map((item) => item.content || '').join(' ') : String(parsed.input || '')
    } catch {}
    if (options.log) {
      appendFileSync(resolve(options.log), `${JSON.stringify({ at: new Date().toISOString(), method: req.method, url: req.url, bytes: raw.length, promptHead: prompt.slice(0, 80) })}\n`, 'utf8')
    }
    if (req.url.includes('/chat/completions')) {
      stats.chat += 1
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify(chatCompletion(prompt)))
      return
    }
    if (req.url.includes('/responses')) {
      stats.chat += 1
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({
        id: 'resp_e01_01',
        object: 'response',
        model: 'mock-deterministic',
        output: [{ type: 'message', role: 'assistant', content: [{ type: 'output_text', text: `确定性回复：${prompt.slice(0, 40)}` }] }],
        usage: { input_tokens: 10, output_tokens: 5, total_tokens: 15 }
      }))
      return
    }
    if (req.url.includes('/embeddings')) {
      stats.embeddings += 1
      const count = Number.parseInt(new URL(req.url, 'http://127.0.0.1').searchParams.get('count') ?? '1', 10)
      const data = Array.from({ length: Number.isFinite(count) && count > 0 ? count : 1 }, (_, index) => ({
        object: 'embedding', index, embedding: embeddingVector(index + 1)
      }))
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({ object: 'list', data, model: 'mock-embedding', usage: { prompt_tokens: 1, total_tokens: 1 } }))
      return
    }
    if (req.url.includes('/models')) {
      stats.models += 1
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({ object: 'list', data: [{ id: 'mock-deterministic', object: 'model' }] }))
      return
    }
    if (req.url.includes('/__stats')) {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify(stats))
      return
    }
    stats.other += 1
    res.writeHead(404, { 'Content-Type': 'application/json' })
    res.end(JSON.stringify({ error: { message: `no route ${req.url}` } }))
  })
})

server.listen(options.port, '127.0.0.1', () => {
  const endpoint = { port: server.address().port, stats }
  process.stdout.write(`${JSON.stringify(endpoint)}\n`)
  if (options.log) writeFileSync(`${resolve(options.log)}.endpoint.json`, `${JSON.stringify(endpoint, null, 2)}\n`, 'utf8')
})
