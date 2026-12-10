import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve, sep } from 'node:path'
import { spawnSync } from 'node:child_process'
import test from 'node:test'
import {
  CODE_EXTENSIONS,
  CONFIG_EXTENSIONS,
  EXCLUDED_DIR_NAMES,
  RULES,
  collectScanFiles,
  repoRoot,
  scanBaseModelInvariance
} from '../../check-base-model-invariance.mjs'

const SCRIPT_PATH = resolve(repoRoot, 'scripts', 'check-base-model-invariance.mjs')

function makeProject(files) {
  const root = mkdtempSync(join(tmpdir(), 'base-model-invariance-'))
  for (const [relativePath, content] of Object.entries(files)) {
    const target = join(root, relativePath)
    mkdirSync(dirname(target), { recursive: true })
    writeFileSync(target, content, 'utf8')
  }
  return root
}

function codesOf(report) {
  return [...new Set(report.hits.map((hit) => hit.code))]
}

const CLEAN_GO = `package main

import "fmt"

func main() {
	fmt.Println("infer only")
}
`

const CLEAN_TS = `export function greet(name: string): string {
  return \`hello \${name}\`
}
`

test('真实仓库底模不变量扫描通过且覆盖面足够', () => {
  const report = scanBaseModelInvariance(repoRoot)
  assert.equal(report.status, 'PASS', JSON.stringify(report.hits, null, 2))
  assert.equal(report.hits.length, 0)
  assert.ok(report.scannedFiles > 1000, `scannedFiles=${report.scannedFiles}`)
  assert.ok(report.scannedLines > 100000, `scannedLines=${report.scannedLines}`)
  assert.deepEqual(report.errors, [])
})

test('正常推理服务源码与配置不误报', () => {
  const root = makeProject({
    'backend/cmd/server/main.go': CLEAN_GO,
    'backend/go.mod': 'module amitia\n\ngo 1.23\n\nrequire github.com/gin-gonic/gin v1.9.0\n',
    'backend/config/config.yml': 'server:\n  port: 8080\nmodel:\n  provider: local-runtime\n',
    'front/src/app.ts': CLEAN_TS,
    'front/package.json': '{"name":"front","dependencies":{"vue":"^3.4.0"}}',
    'mobile_app/lib/main.dart': 'void main() {\n  runApp(const App());\n}\n',
    'mobile_app/pubspec.yaml': 'name: mobile_app\ndependencies:\n  flutter:\n    sdk: flutter\n',
    'desktop/electron/main.ts': 'import { app } from "electron"\napp.whenReady()\n'
  })
  try {
    const report = scanBaseModelInvariance(root)
    assert.equal(report.status, 'PASS', JSON.stringify(report.hits, null, 2))
    assert.ok(report.scannedFiles >= 8)
    assert.equal(report.fileCounts.code > 0, true)
    assert.equal(report.fileCounts.config > 0, true)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('训练循环代码被检出并给出行号', () => {
  const source = [
    'import torch',
    '',
    'def train(model, loader):',
    '    optimizer = torch.optim.Adam(model.parameters())',
    '    for batch in loader:',
    '        loss = model(batch)',
    '        loss.backward()',
    '        optimizer.step()',
    '        optimizer.zero_grad()',
    ''
  ].join('\n')
  const root = makeProject({ 'backend/internal/ml/train.py': source })
  try {
    const report = scanBaseModelInvariance(root)
    assert.equal(report.status, 'BLOCKED')
    const codes = codesOf(report)
    for (const code of ['BACKWARD_CALL', 'OPTIMIZER_STEP', 'TORCH_TRAIN', 'TRAIN_FN_DEF']) {
      assert.ok(codes.includes(code), `缺少规则 ${code}，实际 ${codes.join(',')}`)
    }
    const backward = report.hits.find((hit) => hit.code === 'BACKWARD_CALL')
    assert.equal(backward.file, join('backend', 'internal', 'ml', 'train.py'))
    assert.equal(backward.line, 7)
    assert.ok(backward.reason.length > 0)
    assert.ok(backward.text.includes('loss.backward()'))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('微调库、LoRA 配置与 OpenAI 微调 API 被检出', () => {
  const root = makeProject({
    'backend/requirements.txt': 'torch==2.4.0\npeft==0.11.0\n',
    'backend/internal/ml/finetune.py': [
      'from transformers import Trainer, TrainingArguments',
      'from peft import LoraConfig, get_peft_model',
      '',
      'config = LoraConfig(lora_r=8, lora_alpha=16, target_modules=["q_proj"])',
      ''
    ].join('\n'),
    'backend/config/train.yaml': 'num_train_epochs: 3\nlearning_rate: 2.0e-5\n',
    'front/src/finetune.ts': 'const job = await openai.fineTuning.jobs.create({ model: "gpt-x" })\n',
    'desktop/scripts/run.sh': 'torchrun --nproc_per_node=4 train_loop.py\n'
  })
  try {
    const report = scanBaseModelInvariance(root)
    assert.equal(report.status, 'BLOCKED')
    const codes = codesOf(report)
    for (const code of ['PY_TRAIN_DEP', 'HF_TRAINER', 'PEFT_USAGE', 'LORA_KEYS', 'CONFIG_TRAIN_KEY', 'JS_FINETUNE_API', 'SHELL_TRAIN_ENTRY']) {
      assert.ok(codes.includes(code), `缺少规则 ${code}，实际 ${codes.join(',')}`)
    }
    const lora = report.hits.find((hit) => hit.code === 'LORA_KEYS')
    assert.ok(lora.line > 0)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('排除 docs/artifacts/qa 证据目录与构建产物，已知假阳性词不误报', () => {
  const root = makeProject({
    'backend/docs/finetune.md': '# 设计不变量\n\n底模不进入 finetune/训练。\n',
    'backend/artifacts/train.py': 'def train():\n    loss.backward()\n    optimizer.step()\n',
    'backend/qa/evidence/training.md': 'LoRA target_modules 记录\n',
    'backend/node_modules/pkg/index.py': 'loss.backward()\noptimizer.step()\n',
    'front/dist/bundle.js': 'openai.fineTune({ model: "x" })\n',
    'mobile_app/build/generated.dart': 'Trainer(TrainingArguments())\n',
    'backend/exploration_evidence.go': [
      'package exploration',
      '',
      '// ExplorationEvidence 记录探索证据',
      'func loadFromPretrained() string {',
      '\treturn "pretrained weights"',
      '}',
      ''
    ].join('\n')
  })
  try {
    const report = scanBaseModelInvariance(root)
    assert.equal(report.status, 'PASS', JSON.stringify(report.hits, null, 2))
    assert.ok(report.matchedDirs.includes('docs'))
    assert.ok(report.matchedDirs.includes('artifacts'))
    assert.ok(report.matchedDirs.includes('qa'))
    assert.ok(report.matchedDirs.includes('node_modules'))
    assert.ok(report.matchedDirs.includes('dist'))
    assert.ok(report.matchedDirs.includes('build'))
    for (const scopeFile of ['backend/docs/finetune.md', 'backend/artifacts/train.py', 'backend/qa/evidence/training.md']) {
      assert.equal(existsSync(join(root, scopeFile)), true)
    }
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('白名单只接受源码与配置扩展名', () => {
  assert.ok(CODE_EXTENSIONS.has('.go'))
  assert.ok(CODE_EXTENSIONS.has('.dart'))
  assert.ok(CONFIG_EXTENSIONS.has('.yaml'))
  assert.ok(EXCLUDED_DIR_NAMES.has('docs'))
  assert.ok(RULES.every((rule) => rule.code.length > 0 && rule.reason.length > 0 && rule.pattern instanceof RegExp))
})

test('扫描结果确定且命中按文件行号稳定排序', () => {
  const root = makeProject({
    'backend/b_train.py': 'loss.backward()\n',
    'backend/a_train.py': 'optimizer.step()\nloss.backward()\n'
  })
  try {
    const first = scanBaseModelInvariance(root)
    const second = scanBaseModelInvariance(root)
    assert.deepEqual(first, second)
    const keys = first.hits.map((hit) => `${hit.file}:${String(hit.line).padStart(6, '0')}:${hit.code}`)
    assert.deepEqual(keys, [...keys].sort())
    assert.equal(first.hits[0].file, join('backend', 'a_train.py'))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('CLI 退出码：正常 fixture 为 0，训练 fixture 为 1', () => {
  const cleanRoot = makeProject({ 'backend/main.go': CLEAN_GO })
  const dirtyRoot = makeProject({ 'backend/train.py': 'loss.backward()\n' })
  try {
    const cleanRun = spawnSync(process.execPath, [SCRIPT_PATH, '--root', cleanRoot], { encoding: 'utf8' })
    assert.equal(cleanRun.status, 0, cleanRun.stdout + cleanRun.stderr)
    assert.ok(cleanRun.stdout.includes('[base-model-invariance] PASS'))
    assert.ok(cleanRun.stdout.includes('hits=0'))

    const dirtyRun = spawnSync(process.execPath, [SCRIPT_PATH, '--root', dirtyRoot], { encoding: 'utf8' })
    assert.equal(dirtyRun.status, 1, dirtyRun.stdout + dirtyRun.stderr)
    assert.ok(dirtyRun.stdout.includes('[base-model-invariance] BLOCKED'))
    assert.ok(dirtyRun.stdout.includes('BACKWARD_CALL'))
    assert.ok(dirtyRun.stdout.includes(`backend${sep}train.py:1`))

    const jsonRun = spawnSync(process.execPath, [SCRIPT_PATH, '--root', dirtyRoot, '--json'], { encoding: 'utf8' })
    assert.equal(jsonRun.status, 1)
    const parsed = JSON.parse(jsonRun.stdout)
    assert.equal(parsed.status, 'BLOCKED')
    assert.equal(parsed.hits[0].line, 1)
  } finally {
    rmSync(cleanRoot, { recursive: true, force: true })
    rmSync(dirtyRoot, { recursive: true, force: true })
  }
})

test('collectScanFiles 跳过锁文件、压缩产物与超限文件', () => {
  const root = makeProject({
    'backend/main.go': CLEAN_GO,
    'front/package-lock.json': '{"dependencies":{"peft":{}}}\n',
    'front/app.min.js': 'loss.backward()\n',
    'front/app.js.map': '{"sources":["train.py"]}\n'
  })
  try {
    const { files, matchedDirs } = collectScanFiles(root)
    const relatives = files.map((file) => file.slice(root.length + 1).split(sep).join('/'))
    assert.deepEqual(relatives, ['backend/main.go'])
    assert.deepEqual(matchedDirs, [])
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('缺失全部扫描根时 BLOCKED 且不伪造 PASS', () => {
  const root = mkdtempSync(join(tmpdir(), 'base-model-invariance-empty-'))
  try {
    writeFileSync(join(root, 'README.md'), 'placeholder\n', 'utf8')
    const report = scanBaseModelInvariance(root)
    assert.equal(report.status, 'BLOCKED')
    assert.equal(report.reason, 'SCOPE_MISSING')
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
