import { spawnSync } from 'node:child_process'
import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, goTestCommand, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_PROVIDER_CATALOG = 224

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T05"/, /Domain:\s+TrustDomainCapability/, /TrustedRoot:\s+true/],
    why: '契约矩阵 T05 行必须标记 TRUSTED_ROOT'
  },
  {
    file: 'backend/internal/extension/kernel/capability/provider_registry.go',
    patterns: [
      'func (r *ProviderRegistry) RegisterDefinition(def CapabilityProviderDefinition) error',
      'func (r *ProviderRegistry) LookupByCapability(capabilityID CapabilityID, placement FilterPlacement, platform runtimeidentity.Platform) []*CapabilityProviderDefinition',
      'func sortDefs(defs []*CapabilityProviderDefinition)'
    ],
    why: 'Provider 注册与按 capability 查找必须收敛在目录本体'
  },
  {
    file: 'backend/internal/extension/kernel/capability/resolver.go',
    patterns: [
      'func (r *Resolver) applyHardFilter(defs []CapabilityProviderDefinition, request CapabilityResolutionRequest) ([]CapabilityProviderDefinition, []CandidateRejection)',
      'func (r *Resolver) classifyRejection(rejections []CandidateRejection) RoutingDecision',
      'func (r *Resolver) Resolve(request CapabilityResolutionRequest) (CapabilityResolution, error)'
    ],
    why: '解析器的硬过滤是唯一裁决点，拒绝原因由 classifyRejection 单点归类'
  },
  {
    file: 'backend/internal/extension/kernel/capability/definition.go',
    patterns: [/Priority\s+int\s+`json:"priority"`/],
    why: '模型暴露优先级只以声明字段表达，不得运行期改写'
  },
  {
    file: 'backend/internal/extension/kernel/capability/provider.go',
    patterns: ['Priority int `json:"priority,omitempty"`', 'func (d CapabilityProviderDefinition) Validate() error'],
    why: 'Provider 定义优先级字段唯一，校验入口唯一'
  },
  {
    file: 'backend/internal/extension/kernel/capability/manifest_provider_adapter.go',
    patterns: [
      'func runtimeBindingFromManifestModule(mod domain.ModuleDefinition) RuntimeBinding',
      '"providerRuntimeType"',
      '"providerHandlerName"',
      'priority = providerMeta.Priority'
    ],
    why: 'manifest 对运行时与优先级的覆盖点必须被显式锚定，作为既成事实登记'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/capability/resolver.go',
    patterns: ['TrustLevel'],
    why: '信任等级不得在解析器内判定，解析器只做能力/放置/平台硬过滤'
  },
  {
    file: 'backend/internal/extension/kernel/capability/provider_registry.go',
    patterns: ['TrustLevel'],
    why: 'Provider 目录不承载信任判定，避免目录成为第二裁决点'
  }
]

export const EVIDENCE_ROWS = [
  'T05 契约矩阵行存在且 TrustedRoot=true',
  'ProviderRegistry.RegisterDefinition 是 Provider 定义唯一注册入口',
  'LookupByCapability 是目录内按能力取候选的唯一查询入口',
  'Resolver.Resolve 编排候选获取与硬过滤，applyHardFilter 是唯一硬过滤实现',
  'classifyRejection 单点归因，放置/平台/运行时/离线/健康顺序确定',
  'CapabilityProviderDefinition 的 Priority 字段来自 manifest 的 providerMeta.Priority',
  'manifest 可覆盖 providerRuntimeType 与 providerHandlerName，覆盖点已在适配器内锚定',
  '解析器与注册表均不出现 TrustLevel，信任判定不在此层',
  '排序一致性：sortDefs 与 LookupByCapability 均以 Priority 降序为首要键'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countPattern(root, file, pattern) {
  const text = readFileSync(resolve(root, file), 'utf8')
  return [...text.matchAll(pattern)].length
}

export function countHardFilters(root) {
  const dir = resolve(root, 'backend/internal/extension/kernel/capability')
  let count = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    const text = readFileSync(resolve(dir, name), 'utf8')
    for (const _ of text.matchAll(/func \(r \*Resolver\) applyHardFilter\(/g)) count += 1
  }
  return count
}

export function manifestOverrideSites(root) {
  const text = readFileSync(resolve(root, 'backend/internal/extension/kernel/capability/manifest_provider_adapter.go'), 'utf8')
  return {
    runtimeType: text.includes('mod.Metadata["providerRuntimeType"]'),
    handlerName: text.includes('mod.Metadata["providerHandlerName"]'),
    priority: text.includes('priority = providerMeta.Priority')
  }
}

export function runHardFilterTests(root) {
  const run = spawnSync('go', ['test', './internal/extension/kernel/capability', '-run', 'TestRankingSelectorKeepsHardFilter', '-count=1'], {
    cwd: resolve(root, 'backend'),
    encoding: 'utf8'
  })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const hardFilters = countHardFilters(root)
  if (hardFilters !== 1) problems.push(`capability 包内 applyHardFilter 声明数必须为 1，实际 ${hardFilters}`)
  const registerCount = countPattern(root, 'backend/internal/extension/kernel/capability/provider_registry.go', /func \(r \*ProviderRegistry\) RegisterDefinition\(/g)
  if (registerCount !== 1) problems.push(`ProviderRegistry.RegisterDefinition 声明数必须为 1，实际 ${registerCount}`)
  const overrideSites = manifestOverrideSites(root)
  if (!overrideSites.runtimeType || !overrideSites.handlerName || !overrideSites.priority) {
    problems.push(`manifest 覆盖点锚定失败：runtimeType=${overrideSites.runtimeType} handlerName=${overrideSites.handlerName} priority=${overrideSites.priority}`)
  }
  const go = runHardFilterTests(root)
  if (go.status !== 0) problems.push(`go test ./internal/extension/kernel/capability -run TestRankingSelectorKeepsHardFilter 失败：\n${go.output}`)
  const checks = [
    { id: 'matrix-row', ok: !problems.some((item) => item.includes('trusted_root.go')), detail: 'T05 契约矩阵行标记 TRUSTED_ROOT' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'single-hard-filter', ok: hardFilters === 1, detail: `applyHardFilter 声明数=${hardFilters}` },
    { id: 'single-register', ok: registerCount === 1, detail: `ProviderRegistry.RegisterDefinition 声明数=${registerCount}` },
    {
      id: 'manifest-override-sites',
      ok: overrideSites.runtimeType && overrideSites.handlerName && overrideSites.priority,
      detail: `manifest 覆盖点：providerRuntimeType=${overrideSites.runtimeType} providerHandlerName=${overrideSites.handlerName} priority=${overrideSites.priority}`
    },
    { id: 'go-hard-filter-test', ok: go.status === 0, detail: go.status === 0 ? 'TestRankingSelectorKeepsHardFilter 全过' : go.output.trim() }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/capability/provider_registry.go',
      'backend/internal/extension/kernel/capability/resolver.go',
      'backend/internal/extension/kernel/capability/definition.go',
      'backend/internal/extension/kernel/capability/provider.go',
      'backend/internal/extension/kernel/capability/manifest_provider_adapter.go'
    ]),
    command: `node scripts/rsi/t05-s01-provider-catalog.mjs && ${goTestCommand({ goPackages: ['internal/extension/kernel/capability'], goTestTag: '' })} -run TestRankingSelectorKeepsHardFilter`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T05-S01', evaluate)
}
