import { spawnSync } from 'node:child_process'
import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, goTestCommand, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_SERVICE_GRAPH = 222

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T04"/, /Domain:\s+TrustDomainServiceGraph/, /TrustedRoot:\s+true/],
    why: '契约矩阵 T04 行必须标记 TRUSTED_ROOT'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/service_graph.go',
    patterns: [
      'func (ServiceGraphResolver) Resolve(request ServiceGraphRequest) ServiceGraphResolution',
      'func validateProvider(provider ServiceDescriptor) *ServiceGraphIssue',
      'func resolveServiceRequirement(consumer string, requirement ServiceRequirement, providers []ServiceDescriptor) ([]ServiceDescriptor, []ServiceGraphIssue)',
      'func activationOrder(nodes map[string]bool, edgesByConsumer map[string]map[string]bool) []string'
    ],
    why: '服务图解析的入参校验、选供与激活序必须收敛在同一裁决点'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/service_catalog.go',
    patterns: [
      'func (c *ServiceCatalog) Replace(module CatalogModule) error',
      'func (c *ServiceCatalog) Resolve() ServiceGraphResolution',
      'func (c *ServiceCatalog) Bindings(module ModuleRef) []ServiceBinding'
    ],
    why: '服务目录只能经 Resolve/Bindings 对外给结论，替换入口唯一'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/adapter_registry.go',
    patterns: [
      'func DefaultAdapterRegistrationPolicy() AdapterRegistrationPolicy',
      'MinTrust: TrustOfficial',
      /TrustOfficial\s+TrustLevel = "official"/
    ],
    why: '仓库内唯一现成的信任闸默认要求 official 等级'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/contract_hash.go',
    patterns: [
      'func CanonicalContractHash(digest ContractDigest) (string, error)',
      'func ValidateContractHash(raw string) error'
    ],
    why: '契约哈希唯一规范实现，作为契约矩阵行唯一键'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/plugincontract/service_graph.go',
    patterns: ['TrustLevel'],
    why: '信任等级不得由服务图解析自行判定，必须留在注册闸'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/adapter_registry.go',
    patterns: ['MinTrust: TrustUntrusted'],
    why: '禁止把 untrusted 作为适配器注册下限'
  }
]

export const EVIDENCE_ROWS = [
  'T04 契约矩阵行存在且 TrustedRoot=true',
  'ServiceGraphResolver.Resolve 是服务图解析的唯一入口',
  'validateProvider 统一校验服务标识、版本、Scope 与 Placement',
  'resolveServiceRequirement 按 priority→version→providerID 选出 Provider',
  'activationOrder 以拓扑序给出激活与反序，出现环即报 service_dependency_cycle',
  'ServiceCatalog 只经 Resolve/Bindings 对外，Replace 为唯一目录写入入口',
  'DefaultAdapterRegistrationPolicy 默认 MinTrust=official，是现成信任闸范式',
  'CanonicalContractHash 为契约矩阵行唯一键',
  '服务图解析文件内不出现 TrustLevel，信任判定不下沉到图解析',
  '优先级排序在 resolveServiceRequirement 与 sortServiceDescriptors 各实现一次'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countPattern(root, file, pattern) {
  const text = readFileSync(resolve(root, file), 'utf8')
  return [...text.matchAll(pattern)].length
}

export function countResolverDeclarations(root) {
  const dir = resolve(root, 'backend/internal/extension/kernel/plugincontract')
  let count = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    const text = readFileSync(resolve(dir, name), 'utf8')
    for (const _ of text.matchAll(/func \(ServiceGraphResolver\) Resolve\(/g)) count += 1
  }
  return count
}

export function prioritySortSites(root) {
  const graph = readFileSync(resolve(root, 'backend/internal/extension/kernel/plugincontract/service_graph.go'), 'utf8')
  const selection = readFileSync(resolve(root, 'backend/internal/extension/kernel/plugincontract/provider_selection.go'), 'utf8')
  return {
    requirement: graph.includes('matched[i].Priority > matched[j].Priority'),
    selection: selection.includes('candidates[left].Priority > candidates[right].Priority')
  }
}

export function runCatalogTests(root) {
  const run = spawnSync('go', ['test', './internal/extension/kernel/plugincontract', '-run', 'TestServiceCatalog', '-count=1'], {
    cwd: resolve(root, 'backend'),
    encoding: 'utf8'
  })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const resolverCount = countResolverDeclarations(root)
  if (resolverCount !== 1) problems.push(`plugincontract 包内 ServiceGraphResolver.Resolve 声明数必须为 1，实际 ${resolverCount}`)
  const catalogResolveCount = countPattern(root, 'backend/internal/extension/kernel/plugincontract/service_catalog.go', /func \(c \*ServiceCatalog\) Resolve\(\)/g)
  if (catalogResolveCount !== 1) problems.push(`ServiceCatalog.Resolve 声明数必须为 1，实际 ${catalogResolveCount}`)
  const sortSites = prioritySortSites(root)
  if (!sortSites.requirement || !sortSites.selection) {
    problems.push(`优先级排序点缺失：resolveServiceRequirement=${sortSites.requirement} sortServiceDescriptors=${sortSites.selection}`)
  }
  const go = runCatalogTests(root)
  if (go.status !== 0) problems.push(`go test ./internal/extension/kernel/plugincontract -run TestServiceCatalog 失败：\n${go.output}`)
  const checks = [
    { id: 'matrix-row', ok: !problems.some((item) => item.includes('trusted_root.go')), detail: 'T04 契约矩阵行标记 TRUSTED_ROOT' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'single-resolver', ok: resolverCount === 1, detail: `ServiceGraphResolver.Resolve 声明数=${resolverCount}` },
    { id: 'catalog-entry', ok: catalogResolveCount === 1, detail: `ServiceCatalog.Resolve 声明数=${catalogResolveCount}，Bindings 复用同一结论` },
    {
      id: 'priority-sort-sites',
      ok: sortSites.requirement && sortSites.selection,
      detail: `优先级排序点：resolveServiceRequirement=${sortSites.requirement} provider_selection.sortServiceDescriptors=${sortSites.selection}`
    },
    { id: 'go-catalog-test', ok: go.status === 0, detail: go.status === 0 ? 'TestServiceCatalog 全过' : go.output.trim() }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/plugincontract/service_graph.go',
      'backend/internal/extension/kernel/plugincontract/service_catalog.go',
      'backend/internal/extension/kernel/plugincontract/adapter_registry.go',
      'backend/internal/extension/kernel/plugincontract/contract_hash.go',
      'backend/internal/extension/kernel/plugincontract/provider_selection.go'
    ]),
    command: `node scripts/rsi/t04-s01-service-graph.mjs && ${goTestCommand({ goPackages: ['internal/extension/kernel/plugincontract'], goTestTag: '' })} -run TestServiceCatalog`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T04-S01', evaluate)
}
