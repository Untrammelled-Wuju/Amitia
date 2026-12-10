import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, join, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
export const repoRoot = resolve(here, '..')

export const SCOPE_ROOTS = ['backend', 'mobile_app', 'front', 'desktop']

export const CODE_EXTENSIONS = new Set([
  '.go', '.dart', '.ts', '.tsx', '.js', '.jsx', '.mjs', '.cjs', '.vue',
  '.py', '.rb', '.java', '.kt', '.kts', '.rs', '.sh', '.bash', '.zsh',
  '.ps1', '.bat', '.cmd'
])

export const CONFIG_EXTENSIONS = new Set([
  '.json', '.yaml', '.yml', '.toml', '.ini', '.cfg', '.conf',
  '.mod', '.sum', '.gradle', '.xml', '.properties', '.env'
])

export const EXCLUDED_DIR_NAMES = new Set([
  'node_modules', 'dist', 'dist-types', 'build', 'out', '.dart_tool', '.git',
  '.svn', '.hg', 'target', 'coverage', '.venv', 'venv', 'env', '__pycache__',
  'third_party', 'vendor', 'testdata', 'artifacts', 'docs', 'doc', 'qa',
  '.rsi_tmp_evidence', '.rsi_round_reports', 'logs', 'log', '.cache', '.vite',
  '.gradle', '.idea', '.vscode'
])

export const EXCLUDED_FILE_NAMES = new Set([
  'package-lock.json', 'pnpm-lock.yaml', 'yarn.lock', 'pubspec.lock',
  'composer.lock', 'poetry.lock', 'Pipfile.lock'
])

export const EXCLUDED_FILE_SUFFIXES = [
  '.min.js', '.map', '.d.ts', '.freezed.dart', '.g.dart', '.gr.dart'
]

export const MANIFEST_FILE_NAMES = new Set([
  'requirements.txt', 'requirements-dev.txt', 'requirements_train.txt',
  'pyproject.toml', 'setup.py', 'setup.cfg', 'Pipfile', 'environment.yml',
  'environment.yaml', 'conda.yaml', 'manifest.txt'
])

export const MAX_FILE_BYTES = 2 * 1024 * 1024

export const RULES = [
  {
    code: 'FINE_TUNE_WORD',
    family: 'fine-tune-entry',
    reason: '出现 fine-tune/finetune 训练入口字样',
    pattern: /\bfine[-_ ]?tun(?:e|es|ed|ing|er|ers|ation)\b/i
  },
  {
    code: 'HF_TRAINER',
    family: 'fine-tune-entry',
    reason: 'HuggingFace Trainer/训练参数对象',
    pattern: /\b(?:SFTTrainer|DPOTrainer|KTOTrainer|ORPOTrainer|PPOTrainer|GRPOTrainer|RewardTrainer|Trainer|TrainingArguments|Seq2SeqTrainingArguments)\b/
  },
  {
    code: 'PEFT_USAGE',
    family: 'fine-tune-entry',
    reason: 'PEFT/LoRA 微调库调用',
    pattern: /\bLoraConfig\s*\(|\bget_peft_model\s*\(|\bfrom\s+peft\s+import\b|\bimport\s+peft\b|\brequire\(\s*['"]peft['"]\s*\)/
  },
  {
    code: 'LORA_KEYS',
    family: 'fine-tune-config',
    reason: 'LoRA 超参配置键',
    pattern: /\b(?:lora_r|lora_alpha|lora_dropout|lora_bias|target_modules)\s*[:=]/
  },
  {
    code: 'RLHF_ALGO',
    family: 'fine-tune-entry',
    reason: '对齐/偏好训练算法标识',
    pattern: /\b(?:RLHF|SFT|DPO|KTO|ORPO|GRPO|reward_model|preference_dataset)\b/
  },
  {
    code: 'SAVE_PRETRAINED',
    family: 'fine-tune-entry',
    reason: '写出可训练权重工件（save_pretrained/push_to_hub）',
    pattern: /\bsave_pretrained\s*\(|\bpush_to_hub\s*\(|\bmodel\.save_pretrained\b/
  },
  {
    code: 'BACKWARD_CALL',
    family: 'training-loop',
    reason: '反向传播调用',
    pattern: /\.(?:backward|backpropagate)\s*\(/
  },
  {
    code: 'OPTIMIZER_STEP',
    family: 'training-loop',
    reason: '优化器参数更新步',
    pattern: /\b(?:optimizer|optim|opt|solver)\s*\.\s*(?:step|zero_grad|apply_gradients|minimize)\s*\(/
  },
  {
    code: 'ZERO_GRAD',
    family: 'training-loop',
    reason: '梯度清零调用',
    pattern: /\b(?:zero_grad|zeroGrad|zeroGradients|clear_grad)\s*\(/
  },
  {
    code: 'GRADIENT_TAPE',
    family: 'training-loop',
    reason: 'TensorFlow 梯度带',
    pattern: /\b(?:tf\.)?GradientTape\b/
  },
  {
    code: 'FIT_CALL',
    family: 'training-loop',
    reason: '模型拟合入口调用',
    pattern: /\.(?:fit|fit_generator|partial_fit|train_on_batch)\s*\(/
  },
  {
    code: 'TRAINABLE_TRUE',
    family: 'training-loop',
    reason: '开启可训练标志',
    pattern: /\.\s*trainable\s*=\s*true\b/
  },
  {
    code: 'TRAIN_STEP_SYMBOL',
    family: 'training-loop',
    reason: '训练步/训练循环符号',
    pattern: /\b(?:training_step|train_step|train_loop|training_loop|train_epoch|run_training)\s*\(/
  },
  {
    code: 'TRAIN_FN_DEF',
    family: 'training-loop',
    reason: '定义 train 系列函数',
    pattern: /\b(?:def|func|fn)\s+train(?:ing|_loop|_step)?\s*\(|\b(?:void|Future<[^>]*>)\s+train(?:ing|_loop|_step)?\s*\(/
  },
  {
    code: 'DATASET_TRAIN',
    family: 'training-data',
    reason: '训练数据集句柄',
    pattern: /\b(?:train_dataset|eval_dataset|training_dataset|finetune_dataset|train_split|training_data)\b/
  },
  {
    code: 'TORCH_TRAIN',
    family: 'training-framework',
    reason: 'PyTorch 训练组件',
    pattern: /\b(?:torch\.optim|clip_grad_norm_|torch\.autograd|torch\.nn\.functional\.cross_entropy)\b/
  },
  {
    code: 'TF_TRAIN',
    family: 'training-framework',
    reason: 'TensorFlow/Keras 训练组件',
    pattern: /\btf\.train\.(?:Optimizer|Checkpoint|CheckpointManager)\b|\bkeras\.optimizers\.\w+\s*\(/
  },
  {
    code: 'PY_TRAIN_DEP',
    family: 'dependency-manifest',
    reason: 'Python 依赖声明含微调专用库',
    pattern: /^\s*['"]?(?:peft|trl|deepspeed|bitsandbytes|unsloth|axolotl|llamafactory|llama-factory)['"]?\s*(?:[=<>!~;\[]|$)/
  },
  {
    code: 'GO_TRAIN_DEP',
    family: 'dependency-manifest',
    reason: 'Go 依赖声明含训练框架',
    pattern: /^\s*(?:gorgonia\.org\/gorgonia|github\.com\/nlpodyssey\/spago|github\.com\/sjwhitworth\/golearn)\s+v[0-9]/
  },
  {
    code: 'JS_FINETUNE_API',
    family: 'fine-tune-entry',
    reason: 'OpenAI fine-tuning API 调用',
    pattern: /\bfineTuning\b|\bfine_tuning\b|\.fineTune\s*\(|\.createFineTune\s*\(|fineTuning\.jobs/
  },
  {
    code: 'SHELL_TRAIN_ENTRY',
    family: 'training-entrypoint',
    reason: '训练启动命令',
    pattern: /\b(?:torchrun|deepspeed|accelerate\s+launch|llamafactory-cli\s+train|mlx\.lm\.train)\b|\b(?:python3?|uv\s+run\s+python|pipenv\s+run\s+python)\s+[^\n|;&]*\btrain(?:ing|_loop)?\.py\b/
  },
  {
    code: 'CONFIG_TRAIN_KEY',
    family: 'fine-tune-config',
    reason: '训练超参配置键',
    pattern: /^\s*['"]?(?:num_train_epochs|per_device_train_batch_size|per_device_eval_batch_size|gradient_accumulation_steps|learning_rate|lr_scheduler_type|warmup_steps|max_steps|weight_decay|adam_beta1|adam_beta2|adam_epsilon|train_batch_size|eval_batch_size|logging_steps|save_strategy|report_to|finetune|fine_tune|lora_r|lora_alpha|lora_dropout)['"]?\s*[:=]/
  }
]

const BENIGN_LINE_PATTERNS = [
  /\bExplorationEvidence\b/,
  /\bexploratory\b/i,
  /\bfrom_pretrained\b/,
  /\bpre[-_ ]?trained\b/i
]

function isExcludedDir(name) {
  return EXCLUDED_DIR_NAMES.has(name)
}

function isScannableFile(name) {
  if (EXCLUDED_FILE_NAMES.has(name)) return false
  if (EXCLUDED_FILE_SUFFIXES.some((suffix) => name.endsWith(suffix))) return false
  return fileKind(name) !== null
}

function fileKind(name) {
  if (MANIFEST_FILE_NAMES.has(name)) return 'config'
  const dot = name.lastIndexOf('.')
  if (dot < 0) return null
  const ext = name.slice(dot).toLowerCase()
  if (CODE_EXTENSIONS.has(ext)) return 'code'
  if (CONFIG_EXTENSIONS.has(ext)) return 'config'
  return null
}

export function collectScanFiles(root = repoRoot) {
  const files = []
  const matchedDirs = new Set()
  for (const scopeRoot of SCOPE_ROOTS) {
    const abs = resolve(root, scopeRoot)
    if (!existsSync(abs)) continue
    const walk = (dir) => {
      let entries
      try {
        entries = readdirSync(dir, { withFileTypes: true })
      } catch (error) {
        throw new Error(`无法读取目录 ${dir}: ${error.message}`, { cause: error })
      }
      for (const entry of entries) {
        const child = join(dir, entry.name)
        if (entry.isDirectory()) {
          if (isExcludedDir(entry.name)) {
            matchedDirs.add(entry.name)
            continue
          }
          walk(child)
          continue
        }
        if (!entry.isFile()) continue
        if (!isScannableFile(entry.name)) continue
        if (!fileKind(entry.name)) continue
        let size = 0
        try {
          size = statSync(child).size
        } catch (error) {
          throw new Error(`无法读取文件元数据 ${child}: ${error.message}`, { cause: error })
        }
        if (size > MAX_FILE_BYTES) continue
        files.push(child)
      }
    }
    walk(abs)
  }
  return { files: files.sort(), matchedDirs: [...matchedDirs].sort() }
}

function lineMatches(line, pattern) {
  pattern.lastIndex = 0
  return pattern.test(line)
}

function benign(line) {
  return BENIGN_LINE_PATTERNS.some((pattern) => lineMatches(line, pattern))
}

export function scanBaseModelInvariance(root = repoRoot) {
  const scopePaths = SCOPE_ROOTS.map((name) => resolve(root, name))
  const presentRoots = scopePaths.filter((path) => existsSync(path))
  if (presentRoots.length === 0) {
    return {
      status: 'BLOCKED',
      root: resolve(root),
      reason: 'SCOPE_MISSING',
      detail: `未找到任何扫描根目录：${SCOPE_ROOTS.join(', ')}`,
      hits: [],
      errors: [],
      scannedFiles: 0,
      scannedLines: 0,
      rules: RULES.length,
      matchedDirs: []
    }
  }

  const { files, matchedDirs } = collectScanFiles(root)
  const hits = []
  const errors = []
  let scannedLines = 0
  const counts = { code: 0, config: 0 }

  for (const file of files) {
    const kind = fileKind(file.split(sep).pop())
    counts[kind] += 1
    let text
    try {
      text = readFileSync(file, 'utf8')
    } catch (error) {
      errors.push({ file: relative(resolve(root), file), message: error.message, cause: String(error.cause ?? '') })
      continue
    }
    const lines = text.split('\n')
    scannedLines += lines.length
    for (let index = 0; index < lines.length; index += 1) {
      const line = lines[index]
      if (benign(line)) continue
      for (const rule of RULES) {
        if (!lineMatches(line, rule.pattern)) continue
        hits.push({
          code: rule.code,
          family: rule.family,
          reason: rule.reason,
          file: relative(resolve(root), file),
          line: index + 1,
          text: line.trim().slice(0, 160)
        })
      }
    }
  }

  hits.sort((left, right) => {
    const byFile = left.file.localeCompare(right.file)
    if (byFile !== 0) return byFile
    if (left.line !== right.line) return left.line - right.line
    return left.code.localeCompare(right.code)
  })

  return {
    status: hits.length === 0 && errors.length === 0 ? 'PASS' : 'BLOCKED',
    root: resolve(root),
    scopeRoots: SCOPE_ROOTS,
    presentScopeRoots: presentRoots.map((path) => relative(resolve(root), path)),
    scannedFiles: files.length,
    scannedLines,
    fileCounts: counts,
    rules: RULES.length,
    hits,
    errors,
    matchedDirs
  }
}

function renderText(report) {
  const lines = []
  const scope = report.scopeRoots ?? SCOPE_ROOTS
  if (report.status === 'PASS') {
    lines.push('[base-model-invariance] PASS')
    lines.push(`root=${report.root}`)
    lines.push(`scope=${scope.join(',')}`)
    lines.push(`scannedFiles=${report.scannedFiles} scannedLines=${report.scannedLines} rules=${report.rules} hits=0`)
    lines.push(`fileCounts=${JSON.stringify(report.fileCounts)}`)
    lines.push(`excludedDirsMatched=${report.matchedDirs.join(',') || '(none)'}`)
    return lines.join('\n')
  }
  lines.push('[base-model-invariance] BLOCKED')
  lines.push(`root=${report.root}`)
  lines.push(`scope=${scope.join(',')}`)
  if (report.reason) lines.push(`reason=${report.reason} detail=${report.detail}`)
  lines.push(`scannedFiles=${report.scannedFiles} scannedLines=${report.scannedLines} rules=${report.rules}`)
  lines.push(`hits=${report.hits.length}`)
  for (const hit of report.hits) {
    lines.push(`  ${hit.code} ${hit.file}:${hit.line} ${hit.reason}`)
    lines.push(`    | ${hit.text}`)
  }
  if (report.errors.length > 0) {
    lines.push(`readErrors=${report.errors.length}`)
    for (const item of report.errors) {
      lines.push(`  READ_ERROR ${item.file} ${item.message} cause=${item.cause}`)
    }
  }
  return lines.join('\n')
}

function parseArgs(argv) {
  const options = { root: repoRoot, json: false, help: false }
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index]
    if (arg === '--help' || arg === '-h') {
      options.help = true
      continue
    }
    if (arg === '--json') {
      options.json = true
      continue
    }
    if (arg === '--root') {
      const value = argv[index + 1]
      if (!value) throw new Error('--root 缺少取值')
      options.root = value
      index += 1
      continue
    }
    if (arg.startsWith('--root=')) {
      options.root = arg.slice('--root='.length)
      continue
    }
    throw new Error(`未知参数：${arg}`)
  }
  return options
}

export function main(argv = process.argv.slice(2)) {
  let options
  try {
    options = parseArgs(argv)
  } catch (error) {
    process.stderr.write(`${error.message}\n`)
    return 2
  }
  if (options.help) {
    process.stdout.write('用法: node scripts/check-base-model-invariance.mjs [--root <repo>] [--json]\n')
    return 0
  }
  const root = resolve(options.root)
  if (!existsSync(root)) {
    process.stderr.write(`扫描根不存在：${root}\n`)
    return 2
  }
  const report = scanBaseModelInvariance(root)
  if (options.json) {
    process.stdout.write(`${JSON.stringify(report, null, 2)}\n`)
  } else {
    process.stdout.write(`${renderText(report)}\n`)
  }
  return report.status === 'PASS' ? 0 : 1
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  process.exit(main())
}
