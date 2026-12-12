import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { repoRoot } from '../toolchain-preflight.mjs'
import {
  GATES,
  INVOCATION_BRIDGE_SITES,
  INVOCATION_SYMBOLS,
  LEDGER_PACKAGE_DIR,
  LEDGER_SYMBOLS,
  READ_FALLBACK_SYMBOLS,
  EFFECT_TOKEN_SYMBOLS,
  RECONCILIATION_SYMBOLS,
  reconciliationWiringProblems,
  scanReconciliationSymbols,
  SCOPED_BREAKER_SYMBOLS,
  TRUSTED_SERVICE_PACKAGE_DIR,
  scopedBreakerWiringProblems,
  scanScopedBreakerSymbols,
  EXECUTIONJOURNAL_PACKAGE_DIR,
  FAULT_MATRIX_SYMBOLS,
  faultMatrixWiringProblems,
  scanFaultMatrixSymbols,
  E2E_INTEGRATION_PATH,
  E2E_INTEGRATION_REQUIRED_GATES,
  E2E_INTEGRATION_CASES,
  RECONCILING_STATE_SYMBOLS,
  reconcilingStateWiringProblems,
  scanReconcilingStateSymbols,
  LEDGER_IDENTITY_SYMBOLS,
  ledgerIdentityWiringProblems,
  scanLedgerIdentitySymbols,
  EFFECT_PROOF_SYMBOLS,
  effectProofWiringProblems,
  scanEffectProofSymbols,
  readIntegrationPackage,
  ledgerWiringProblems,
  effectTokenWiringProblems,
  scanEffectTokenSymbols,
  readFallbackWiringProblems,
  scanReadFallbackSymbols,
  scanLedgerSymbols,
  PRESERVED_EVIDENCE,
  TASK_FILTER_SYMBOLS,
  TASK_RANKING_SYMBOLS,
  DETAIL_BUDGET_SYMBOLS,
  DETAIL_BUDGET_ALLOWED_SITES,
  detailBudgetWiringProblems,
  DETAIL_BUDGET_CONSUMED_SYMBOLS,
  TASK_FILTER_ALLOWED_SITES,
  taskFilterWiringProblems,
  TASK_RANKING_ALLOWED_SITES,
  taskRankingWiringProblems,
  UNWIRED_ALLOWED_SITES,
  unwiredWiringProblems,
  AGENT_CONTEXT_SYMBOLS,
  scanAgentContextConsumers,
  scanAgentContextSymbols,
  scanCapabilityIndexSymbols,
  scanRecoverySymbols,
  ROUTE_CACHE_PACKAGE_DIR,
  ROUTE_E2E_PACKAGE_DIR,
  ROUTE_CONFORMANCE_PACKAGE_DIR,
  ROUTE_CACHE_ENTRY_FILE,
  ROUTE_CACHE_PRODUCTION_SYMBOLS,
  SANCTIONED_CONSUMER_PACKAGES,
  UNWIRED_SYMBOLS,
  WIRED_BY_ROUTE_CACHE,
  isSanctionedConsumer,
  computeVerdict,
  invocationBridgeProblems,
  packageSources,
  renderMarkdown,
  routeCacheWiringProblems,
  scanInvocationSymbols,
  scanUnwiredSymbols,
  scanWiredSymbols,
  sha256File,
  verifyManifest,
  CANONICAL_KERNEL_HOSTS,
  capabilityIndexWiringProblems,
  detailBudgetConsumerProblems,
  ARTIFACT_SYMBOLS,
  HARNESS_SYMBOLS,
  PUBLISH_SYMBOLS,
  CANDIDATE_SYMBOLS,
  CHAIN_SYMBOLS,
  PERMISSION_SYMBOLS,
  INTENT_SYMBOLS,
  PROVENANCE_SYMBOLS,
  CONFIRM_SYMBOLS,
  SETTING_SYMBOLS,
  INSPECT_SYMBOLS,
  UNDO_SYMBOLS,
  ECHO_SYMBOLS,
  ARTIFACT_IDENTITY_ALLOWED_SITES,
  CONTRACT_HARNESS_ALLOWED_SITES,
  RELEASE_PUBLICATION_ALLOWED_SITES,
  CANDIDATE_CATALOG_ALLOWED_SITES,
  CREATION_CHAIN_ALLOWED_SITES,
  PERMISSION_REVIEW_ALLOWED_SITES,
  INTENT_ALLOWED_SITES,
  PROVENANCE_ALLOWED_SITES,
  CONFIRM_ALLOWED_SITES,
  SETTING_ALLOWED_SITES,
  INSPECT_ALLOWED_SITES,
  UNDO_ALLOWED_SITES,
  ECHO_ALLOWED_SITES,
  scanArtifactSymbols,
  scanHarnessSymbols,
  scanPublishSymbols,
  scanCandidateSymbols,
  scanChainSymbols,
  scanPermissionSymbols,
  scanIntentSymbols,
  scanProvenanceSymbols,
  scanConfirmSymbols,
  scanSettingSymbols,
  scanInspectSymbols,
  scanUndoSymbols,
  scanEchoSymbols,
  artifactWiringProblems,
  harnessWiringProblems,
  publishWiringProblems,
  candidateWiringProblems,
  chainWiringProblems,
  permissionWiringProblems,
  intentWiringProblems,
  provenanceWiringProblems,
  confirmWiringProblems,
  settingWiringProblems,
  inspectWiringProblems,
  undoWiringProblems,
  echoWiringProblems,
  LOADER_SYMBOLS,
  LOADER_CONSUMERS,
  PREVIEW_SYMBOLS,
  PREVIEW_CONSUMERS,
  scanLoaderWiring,
  scanPreviewWiring
} from '../m02-admission.mjs'

test('sha256File 对空文件给出标准空摘要', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-sha-'))
  const path = join(dir, 'empty.txt')
  writeFileSync(path, '', 'utf8')
  assert.equal(sha256File(path), 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855')
})

test('packageSources 按路径排序且每个源文件都是 64 位摘要', () => {
  const sources = packageSources(repoRoot)
  assert.ok(sources.length >= 10, `expected at least 10 source files, got ${sources.length}`)
  const paths = sources.map((entry) => entry.path)
  assert.deepEqual(paths, [...paths].sort())
  for (const entry of sources) {
    assert.match(entry.path, /^backend\/internal\/extension\/kernel\/plugincontract\/([a-z0-9_]+\.go|testdata\/[a-z-]+\.json)$/)
    assert.match(entry.sha256, /^[0-9a-f]{64}$/)
    assert.ok(entry.bytes > 0)
  }
  assert.ok(paths.some((path) => path.endsWith('/testdata/id-stability.json')), 'golden snapshot must be hashed')
})

test('真实仓库里目录 API 仅经获批消费者接线', () => {
  const rawHits = scanUnwiredSymbols(repoRoot)
  assert.deepEqual(rawHits.map((hit) => `${hit.path}|${hit.symbol}`).sort(), [
    ...UNWIRED_ALLOWED_SITES.flatMap((site) => site.symbols.map((symbol) => `${site.path}|${symbol}`))
  ].sort())
  assert.deepEqual(unwiredWiringProblems(repoRoot), [])
})

test('包外引用能被扫描抓出而包内引用被忽略', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-scan-'))
  const inside = join(dir, 'backend', 'internal', 'extension', 'kernel', 'plugincontract')
  mkdirSync(inside, { recursive: true })
  writeFileSync(join(inside, 'self.go'), 'package plugincontract\n\nfunc use() { _ = DescriptorCatalog{} }\n', 'utf8')
  const outside = join(dir, 'backend', 'internal', 'extension', 'other')
  mkdirSync(outside, { recursive: true })
  writeFileSync(join(outside, 'consumer.go'), 'package other\n\nvar _ = plugincontract.DiffCatalogs\n', 'utf8')
  writeFileSync(join(outside, 'harmless.go'), 'package other\n\nvar _ = plugincontract\n', 'utf8')
  const hits = scanUnwiredSymbols(dir)
  assert.deepEqual(hits, [{ path: 'backend/internal/extension/other/consumer.go', symbol: 'DiffCatalogs' }])
})

test('computeVerdict 全通过时给出 READY_FOR_APPROVAL', () => {
  const result = computeVerdict([{ id: 'A', ok: true }, { id: 'B', ok: true }])
  assert.equal(result.verdict, 'READY_FOR_APPROVAL')
  assert.deepEqual(result.blockers, [])
})

test('computeVerdict 单点失败时给出 PENDING_APPROVAL 并点名阻断项', () => {
  const result = computeVerdict([{ id: 'A', ok: true }, { id: 'CATALOG_API_NOT_WIRED', ok: false }])
  assert.equal(result.verdict, 'PENDING_APPROVAL')
  assert.deepEqual(result.blockers, ['CATALOG_API_NOT_WIRED'])
})

test('verifyManifest 报告缺失文件与摘要漂移', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-verify-'))
  mkdirSync(join(dir, 'evidence'), { recursive: true })
  writeFileSync(join(dir, 'evidence', 'kept.log'), 'kept\n', 'utf8')
  writeFileSync(join(dir, 'evidence', 'drifted.log'), 'changed\n', 'utf8')
  const manifest = {
    schemaVersion: 1,
    files: [
      { path: 'evidence/kept.log', sha256: sha256File(join(dir, 'evidence', 'kept.log')) },
      { path: 'evidence/drifted.log', sha256: 'a'.repeat(64) },
      { path: 'evidence/absent.log', sha256: 'b'.repeat(64) }
    ]
  }
  writeFileSync(join(dir, 'manifest.json'), `${JSON.stringify(manifest)}\n`, 'utf8')
  const result = verifyManifest(dir, 'manifest.json')
  assert.equal(result.ok, false)
  assert.equal(result.files, 3)
  assert.equal(result.mismatches.length, 2)
  assert.ok(result.mismatches.includes('evidence/absent.log missing'))
  assert.ok(result.mismatches.some((line) => /^evidence\/drifted\.log sha [0-9a-f]{64} != a{64}$/.test(line)))
})

test('verifyManifest 在摘要全等时通过', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-verify-ok-'))
  writeFileSync(join(dir, 'gate.log'), 'exit=0\n', 'utf8')
  writeFileSync(
    join(dir, 'manifest.json'),
    `${JSON.stringify({ schemaVersion: 1, files: [{ path: 'gate.log', sha256: sha256File(join(dir, 'gate.log')) }] })}\n`,
    'utf8'
  )
  assert.deepEqual(verifyManifest(dir, 'manifest.json'), { ok: true, mismatches: [], files: 1 })
})

test('renderMarkdown 输出结论、门禁表与断言明细', () => {
  const markdown = renderMarkdown({
    stepId: 'M02-S08',
    sourceRevision: 'af1a11f8',
    verdict: 'READY_FOR_APPROVAL',
    generatedAt: '2026-11-22T00:00:00.000Z',
    gates: [{ id: 'GO_BUILD', command: 'go build -buildvcs=false ./...', exitCode: 0, logSha256: 'c'.repeat(64) }],
    checks: [{ id: 'GO_BUILD', ok: true, detail: 'exit=0' }],
    files: [{ path: 'backend/x.go', sha256: 'd'.repeat(64), bytes: 42 }],
    blockers: []
  })
  assert.match(markdown, /^# M02 独立目录功能接入包\n/)
  assert.match(markdown, /结论：`READY_FOR_APPROVAL`/)
  assert.match(markdown, /\| GO_BUILD \| `go build -buildvcs=false \.\/\.\.\.` \| 0 \| `cccccccc` \|/)
  assert.match(markdown, /- PASS GO_BUILD :: exit=0/)
  assert.match(markdown, /- `backend\/x\.go` `dddddddd` \(42 B\)/)
  assert.doesNotMatch(markdown, /## 阻断项/)
})

test('UNWIRED_SYMBOLS 覆盖 S06/S07 新增 API 且无重复', () => {
  assert.equal(new Set(UNWIRED_SYMBOLS).size, UNWIRED_SYMBOLS.length)
  for (const symbol of ['CatalogRevision', 'DiffCatalogs', 'SelectByPermission', 'HasPermission']) {
    assert.ok(UNWIRED_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
})

test('S10 的路由策略 API 仍冻结在包内且门禁已登记', () => {
  for (const symbol of ['RouteMode', 'RoutePolicy', 'RouteDecision', 'RouteSkip', 'ErrRoutePolicyInvalid', 'ErrRouteModeUnsatisfied', 'ErrRoutePinConflict', 'SelectRoute']) {
    assert.ok(UNWIRED_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'ROUTE_POLICY')
  assert.ok(gate, 'missing ROUTE_POLICY gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m03-route-policy.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm03-s10-route-policy.log')
})

test('S09 的 binding CAS 类型仍冻结在包内且门禁已登记', () => {
  for (const symbol of ['BindingVersion', 'BindingCommitConflictError', 'ErrBindingCommitConflict']) {
    assert.ok(UNWIRED_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'BINDING_CAS')
  assert.ok(gate, 'missing BINDING_CAS gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m03-binding-cas.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm03-s09-binding-cas.log')
})

test('S11 的路由可用性 API 仍冻结在包内且门禁已登记', () => {
  for (const symbol of ['RouteFailureClass', 'RouteFailureError', 'CoreImplementationIndex', 'NewCoreImplementationIndex', 'ProviderHealth', 'SelectRouteChecked', 'CheckRouteAvailability', 'ErrRouteNoBuiltin', 'ErrRouteUnavailable']) {
    assert.ok(UNWIRED_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'ROUTE_AVAILABILITY')
  assert.ok(gate, 'missing ROUTE_AVAILABILITY gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m03-route-availability.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm03-s11-route-availability.log')
})
test('S12 的安全回退真值表 API 仍冻结在包内且门禁已登记', () => {
  for (const symbol of ['RouteOperation', 'RouteOutcome', 'RouteFallbackAction', 'RouteFallbackDecision', 'RouteFallbackInvalidError', 'ErrRouteFallbackInvalid', 'DecideRouteFallback']) {
    assert.ok(UNWIRED_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'ROUTE_FALLBACK')
  assert.ok(gate, 'missing ROUTE_FALLBACK gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m03-route-fallback.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm03-s12-route-fallback.log')
})

test('S13 的跨端绑定 scope 合约仍冻结在包内且门禁已登记', () => {
  for (const symbol of ['ScopeDimension', 'ScopeClaims', 'ScopeRequirement', 'ProviderScopeContract', 'ScopeMatch', 'ScopeProviderAvailability', 'ScopeContractInvalidError', 'ScopeProviderUnavailableError', 'ScopeNoMatchError', 'ErrScopeContractInvalid', 'ErrScopeProviderUnavailable', 'ErrScopeNoMatch', 'SelectScopedProvider']) {
    assert.ok(UNWIRED_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'ROUTE_SCOPE')
  assert.ok(gate, 'missing ROUTE_SCOPE gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m03-route-scope.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm03-s13-route-scope.log')
})

test('S01 的 InvocationID 传播链只在已冻结的桥接点被引用且门禁已登记', () => {
  for (const symbol of ['InvocationTrace', 'InvocationContract', 'NewInvocationContract', 'UnknownInvocationOutcomeError', 'SideEffectClass', 'ErrInvocationOutcomeUnknown', 'ErrInvocationContractInvalid', 'ErrInvocationTransportLost', 'ClassifyInvocationOutcome', 'IsAmbiguousInvocationFailure']) {
    assert.ok(INVOCATION_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  assert.deepEqual(INVOCATION_BRIDGE_SITES, [
    'backend/internal/extension/kernel/host_api/invocation_bridge.go',
    'backend/internal/extension/kernel/capability/provider_invocation.go',
    'backend/internal/devicemesh/executionjournal/ledger.go',
    'backend/internal/devicemesh/executionjournal/ledger_test.go',
    'backend/internal/devicemesh/executionjournal/ledger_unknown_rsi_trust_test.go',
    'backend/internal/extension/kernel/plugincontract/route_read_fallback.go',
    'backend/internal/extension/kernel/plugincontract/route_read_fallback_test.go',
    'backend/internal/devicemesh/executionjournal/effect_token_test.go',
    'backend/internal/devicemesh/executionjournal/reconciliation.go',
    'backend/internal/devicemesh/executionjournal/reconciliation_test.go',
    'backend/internal/devicemesh/executionjournal/run_guard.go',
    'backend/internal/devicemesh/executionjournal/fault_matrix_test.go',
    'backend/internal/devicemesh/executionjournal/e2e_sink_test.go',
    'backend/internal/devicemesh/executionjournal/reconciling_state_test.go',
    'backend/internal/devicemesh/executionjournal/ledger_identity_test.go',
    'backend/internal/devicemesh/executionjournal/proof_test.go',
  'backend/internal/devicemesh/executionjournal/recovery_test.go'
  ])
  const gate = GATES.find((entry) => entry.id === 'INVOCATION_CONTRACT')
  assert.ok(gate, 'missing INVOCATION_CONTRACT gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-invocation-contract.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s01-invocation-contract.log')
})

test('S01 的调用链契约已真实桥接且没有越界引用', () => {
  assert.deepEqual(invocationBridgeProblems(repoRoot), [])
  const hits = scanInvocationSymbols(repoRoot)
  const sites = [...new Set(hits.map((hit) => hit.path))].sort()
  assert.deepEqual(sites, [...INVOCATION_BRIDGE_SITES].sort())
  assert.ok(hits.some((hit) => hit.path.endsWith('host_api/invocation_bridge.go') && hit.symbol === 'InvocationTrace'))
  assert.ok(hits.some((hit) => hit.path.endsWith('capability/provider_invocation.go') && hit.symbol === 'NewInvocationContract'))
})

test('S01 的结果分类只被 S02、S03、S04、S05 与 S07 消费', () => {
  const classified = scanInvocationSymbols(repoRoot, ['ClassifyInvocationOutcome', 'IsAmbiguousInvocationFailure'])
  assert.deepEqual([...new Set(classified.map((hit) => hit.path))], [
    'backend/internal/devicemesh/executionjournal/ledger.go',
    'backend/internal/devicemesh/executionjournal/reconciliation.go'
  ])
  const unknown = scanInvocationSymbols(repoRoot, ['UnknownInvocationOutcomeError', 'ErrInvocationOutcomeUnknown'])
  assert.deepEqual([...new Set(unknown.map((hit) => hit.path))].sort(), [
    'backend/internal/devicemesh/executionjournal/effect_token_test.go',
    'backend/internal/devicemesh/executionjournal/fault_matrix_test.go',
    'backend/internal/devicemesh/executionjournal/ledger_test.go',
    'backend/internal/devicemesh/executionjournal/ledger_unknown_rsi_trust_test.go',
    'backend/internal/extension/kernel/plugincontract/route_read_fallback.go',
    'backend/internal/extension/kernel/plugincontract/route_read_fallback_test.go'
  ])
})

test('S02 的幂等账本门禁已登记且作用域键面被冻结', () => {
  assert.equal(LEDGER_PACKAGE_DIR, 'backend/internal/devicemesh/executionjournal/')
  assert.equal(LEDGER_SYMBOLS.length, 16)
  for (const symbol of ['InvocationLedger', 'NewLedger', 'LedgerSchema', 'LedgerRequest', 'LedgerScope', 'EffectState', 'ErrLedgerKeyInvalid', 'ErrLedgerPayloadConflict', 'ErrLedgerBindingFrozen', 'ErrLedgerEffectUnknown']) {
    assert.ok(LEDGER_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'LEDGER_IDEMPOTENCY')
  assert.ok(gate, 'missing LEDGER_IDEMPOTENCY gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-ledger.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s02-ledger.log')
})

test('S02 的幂等账本尚未接入生产调用点', () => {
  assert.deepEqual(scanLedgerSymbols(repoRoot), [])
  assert.deepEqual(ledgerWiringProblems(repoRoot), [])
})

test('S03 的只读回退门禁已登记且契约面被冻结', () => {
  assert.equal(READ_FALLBACK_SYMBOLS.length, 13)
  for (const symbol of ['InvokeReadWithFallback', 'ReadFallbackRequest', 'ReadFallbackCandidate', 'ReadFallbackOptions', 'ReadFallbackAttempt', 'ReadFallbackResult', 'ReadFallbackPanicError', 'ReadFallbackExhaustedError', 'ErrReadFallbackMutating', 'ErrReadFallbackPermissionDenied']) {
    assert.ok(READ_FALLBACK_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'READ_FALLBACK')
  assert.ok(gate, 'missing READ_FALLBACK gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-read-fallback.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s03-read-fallback.log')
})

test('S03 的只读回退尚未接入生产调用点', () => {
  assert.deepEqual(scanReadFallbackSymbols(repoRoot), [])
  assert.deepEqual(readFallbackWiringProblems(repoRoot), [])
})

test('S04 的效果凭据门禁已登记且凭据面被冻结', () => {
  assert.equal(EFFECT_TOKEN_SYMBOLS.length, 17)
  for (const symbol of ['EffectToken', 'EffectRecord', 'EffectAuthority', 'EffectTokenSchema', 'ErrEffectTokenInvalid', 'ErrEffectRecordConflict', 'BusinessKey', 'IssueEffectToken', 'VerifyEffectToken', 'Reconcile', 'CommitWithEffect']) {
    assert.ok(EFFECT_TOKEN_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'EFFECT_TOKEN')
  assert.ok(gate, 'missing EFFECT_TOKEN gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-effect-token.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s04-effect-token.log')
})

test('S04 的效果凭据尚未接入生产调用点', () => {
  assert.deepEqual(scanEffectTokenSymbols(repoRoot), [])
  assert.deepEqual(effectTokenWiringProblems(repoRoot), [])
})

test('S05 的人工核对门禁已登记且核对面被冻结', () => {
  assert.equal(RECONCILIATION_SYMBOLS.length, 22)
  for (const symbol of [
    'ReconciliationSchema',
    'ReconciliationState',
    'ReconciliationAttempting',
    'ReconciliationNeedsCheck',
    'ReconciliationDelivered',
    'ReconciliationNotSent',
    'ReconciliationVerdict',
    'VerdictDelivered',
    'VerdictNotSent',
    'IrreversibleRequest',
    'ReconciliationCase',
    'ErrReconciliationPending',
    'ReserveIrreversible',
    'DispatchIrreversible',
    'ResolveReconciliation',
    'RecoverInterrupted',
    'OpenReconciliations'
  ]) {
    assert.ok(RECONCILIATION_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'RECONCILIATION')
  assert.ok(gate, 'missing RECONCILIATION gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-reconciliation.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s05-reconciliation.log')
})

test('S05 的人工核对尚未接入生产调用点', () => {
  assert.deepEqual(scanReconciliationSymbols(repoRoot), [])
  assert.deepEqual(reconciliationWiringProblems(repoRoot), [])
})

test('S06 的作用域熔断门禁已登记且熔断面被冻结', () => {
  assert.equal(TRUSTED_SERVICE_PACKAGE_DIR, 'backend/internal/extension/kernel/trusted_service/')
  assert.deepEqual(SCOPED_BREAKER_SYMBOLS, [
    'BreakerKey',
    'ErrBreakerKeyInvalid',
    'ErrCircuitHalfOpenExhausted',
    'ScopedBreakers',
    'NewScopedBreakers',
    'BreakerSnapshot'
  ])
  const gate = GATES.find((entry) => entry.id === 'SCOPED_BREAKER')
  assert.ok(gate, 'missing SCOPED_BREAKER gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-scoped-breaker.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s06-scoped-breaker.log')
})

test('S06 的作用域熔断器尚未接入生产调用点', () => {
  assert.deepEqual(scanScopedBreakerSymbols(repoRoot), [])
  assert.deepEqual(scopedBreakerWiringProblems(repoRoot), [])
})

test('S06 的冻结扫描只认包限定引用并且不吞掉同后缀符号', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-breaker-'))
  const supervisor = join(dir, 'backend', 'internal', 'extension', 'kernel', 'supervisor')
  mkdirSync(supervisor, { recursive: true })
  writeFileSync(join(supervisor, 'guard.go'), 'package supervisor\n\nvar _ = trusted_service.ScopedBreakers{}\nvar _ = trusted_service.NewScopedBreakers\nvar _ = ScopedBreakers{}\nvar _ = other.NewScopedBreakers{}\n', 'utf8')
  const hits = scanScopedBreakerSymbols(dir)
  assert.deepEqual(hits, [
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'NewScopedBreakers' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'ScopedBreakers' }
  ])
  assert.deepEqual(scopedBreakerWiringProblems(dir), [
    'scoped breaker reached a site before its wiring step: backend/internal/extension/kernel/supervisor/guard.go -> NewScopedBreakers',
    'scoped breaker reached a site before its wiring step: backend/internal/extension/kernel/supervisor/guard.go -> ScopedBreakers'
  ])
})

test('S07 的故障注入矩阵门禁已登记且 panic 守卫面被冻结', () => {
  assert.equal(EXECUTIONJOURNAL_PACKAGE_DIR, 'backend/internal/devicemesh/executionjournal/')
  assert.deepEqual(FAULT_MATRIX_SYMBOLS, ['RunPanicError'])
  const gate = GATES.find((entry) => entry.id === 'FAULT_MATRIX')
  assert.ok(gate, 'missing FAULT_MATRIX gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-fault-matrix.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s07-fault-matrix.log')
})

test('S07 的 panic 守卫尚未接入生产调用点', () => {
  assert.deepEqual(scanFaultMatrixSymbols(repoRoot), [])
  assert.deepEqual(faultMatrixWiringProblems(repoRoot), [])
})

test('S07 的冻结扫描只认包限定引用并且不吞掉同后缀符号', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-matrix-'))
  const supervisor = join(dir, 'backend', 'internal', 'extension', 'kernel', 'supervisor')
  mkdirSync(supervisor, { recursive: true })
  writeFileSync(join(supervisor, 'guard.go'), 'package supervisor\n\nvar _ = executionjournal.RunPanicError{}\nvar _ = RunPanicError{}\nvar _ = other.RunPanicError{}\n', 'utf8')
  const hits = scanFaultMatrixSymbols(dir)
  assert.deepEqual(hits, [{ path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'RunPanicError' }])
  assert.deepEqual(faultMatrixWiringProblems(dir), [
    'fault matrix guard reached a site before its wiring step: backend/internal/extension/kernel/supervisor/guard.go -> RunPanicError'
  ])
})

test('S08 的 E2E 矩阵门禁已登记且接入包口径钉死', () => {
  const gate = GATES.find((entry) => entry.id === 'E2E_MATRIX')
  assert.ok(gate, 'missing E2E_MATRIX gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-e2e-matrix.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s08-e2e-matrix.log')
  assert.equal(E2E_INTEGRATION_PATH, 'artifacts/rsi/m04-s08/INTEGRATION.json')
  assert.deepEqual(E2E_INTEGRATION_REQUIRED_GATES, ['LEDGER', 'EFFECT_TOKEN', 'RECONCILIATION', 'FAULT_MATRIX', 'E2E_MATRIX'])
  assert.deepEqual(E2E_INTEGRATION_CASES, ['no-duplicate', 'concurrent', 'irreversible', 'default-core', 'restart', 'cancelled'])
})

function integrationFixture(root, overrides = {}) {
  const dir = join(root, 'artifacts', 'rsi', 'm04-s08')
  mkdirSync(dir, { recursive: true })
  const manifest = {
    schemaVersion: 1,
    step: 'M04-S08',
    files: Array.from({ length: 14 }, (_, index) => ({ path: `file-${index}.go`, bytes: 1, sha256: 'a'.repeat(64) })),
    gates: E2E_INTEGRATION_REQUIRED_GATES.map((id, index) => ({ id, script: `gate-${index}.mjs`, exit: 42 + index })),
    cases: [...E2E_INTEGRATION_CASES],
    verdict: 'READY_FOR_APPROVAL',
    ...overrides
  }
  writeFileSync(join(dir, 'INTEGRATION.json'), `${JSON.stringify(manifest, null, 2)}\n`, 'utf8')
}

test('S08 的接入包校验只接受完整清单', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-e2e-'))
  assert.equal(readIntegrationPackage(dir).ok, false)
  assert.equal(readIntegrationPackage(dir).detail, `missing=${E2E_INTEGRATION_PATH}`)
  integrationFixture(dir)
  const clean = readIntegrationPackage(dir)
  assert.equal(clean.ok, true)
  assert.equal(clean.manifest.step, 'M04-S08')
  assert.match(clean.detail, /files=14 gates=5 cases=6/)
  integrationFixture(dir, { verdict: 'PENDING_APPROVAL' })
  assert.equal(readIntegrationPackage(dir).ok, false)
  integrationFixture(dir, { step: 'M04-S07' })
  assert.equal(readIntegrationPackage(dir).ok, false)
  integrationFixture(dir, { files: Array.from({ length: 13 }, (_, index) => ({ path: `file-${index}.go`, bytes: 1, sha256: 'a'.repeat(64) })) })
  assert.equal(readIntegrationPackage(dir).ok, false)
  integrationFixture(dir, { gates: E2E_INTEGRATION_REQUIRED_GATES.slice(0, 4).map((id) => ({ id })) })
  assert.match(readIntegrationPackage(dir).detail, /missingGates=E2E_MATRIX/)
  integrationFixture(dir, { cases: E2E_INTEGRATION_CASES.slice(0, 5) })
  assert.match(readIntegrationPackage(dir).detail, /missingCases=cancelled/)
  writeFileSync(join(dir, 'artifacts', 'rsi', 'm04-s08', 'INTEGRATION.json'), '{ not json', 'utf8')
  assert.match(readIntegrationPackage(dir).detail, /^unreadable=/)
})

test('S09 的补偿入口门禁已登记且只读查询面被冻结', () => {
  assert.deepEqual(RECONCILING_STATE_SYMBOLS, ['ReconcilingState', 'ReconcileSnapshot', 'ErrReconcileQueryInvalid', 'DescribeReconciliation'])
  const gate = GATES.find((entry) => entry.id === 'RECONCILING_STATE')
  assert.ok(gate, 'missing RECONCILING_STATE gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-reconciling-state.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s09-reconciling-state.log')
  assert.equal(GATES.filter((entry) => entry.id === 'RECONCILING_STATE').length, 1)
})

test('S09 的只读查询面尚未接入生产调用点', () => {
  assert.deepEqual(scanReconcilingStateSymbols(repoRoot), [])
  assert.deepEqual(reconcilingStateWiringProblems(repoRoot), [])
})

test('S09 的冻结扫描只认包限定引用并且跨符号不串味', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-reconciling-'))
  const supervisor = join(dir, 'backend', 'internal', 'extension', 'kernel', 'supervisor')
  mkdirSync(supervisor, { recursive: true })
  writeFileSync(
    join(supervisor, 'guard.go'),
    'package supervisor\n\nvar _ executionjournal.ReconcilingState\nvar _ = executionjournal.DescribeReconciliation\nvar _ = executionjournal.ErrReconcileQueryInvalid\nvar _ = ReconcilingState("")\nvar _ = other.DescribeReconciliation\nvar _ = executionjournal.ReconcilingStateSnapshot{}\n',
    'utf8'
  )
  assert.deepEqual(scanReconcilingStateSymbols(dir), [
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'DescribeReconciliation' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'ErrReconcileQueryInvalid' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'ReconcilingState' }
  ])
  assert.deepEqual(reconcilingStateWiringProblems(dir), [
    'reconciling state query reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> DescribeReconciliation',
    'reconciling state query reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> ErrReconcileQueryInvalid',
    'reconciling state query reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> ReconcilingState'
  ])
})

test('S10 的账本身份门禁已登记且判定面被冻结', () => {
  assert.deepEqual(LEDGER_IDENTITY_SYMBOLS, ['ErrLedgerInvocationMismatch', 'LedgerBinding', 'BindingVerdict', 'InspectBinding', 'IsEffectTokenImmutableError'])
  const gate = GATES.find((entry) => entry.id === 'LEDGER_IDENTITY')
  assert.ok(gate, 'missing LEDGER_IDENTITY gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-ledger-identity.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s10-ledger-identity.log')
  assert.equal(GATES.filter((entry) => entry.id === 'LEDGER_IDENTITY').length, 1)
})

test('S10 的账本身份判定尚未接入生产调用点', () => {
  assert.deepEqual(scanLedgerIdentitySymbols(repoRoot), [])
  assert.deepEqual(ledgerIdentityWiringProblems(repoRoot), [])
})

test('S10 的冻结扫描只认包限定引用并且跨符号不串味', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-ledger-identity-'))
  const supervisor = join(dir, 'backend', 'internal', 'extension', 'kernel', 'supervisor')
  mkdirSync(supervisor, { recursive: true })
  writeFileSync(
    join(supervisor, 'guard.go'),
    'package supervisor\n\nvar _ executionjournal.ErrLedgerInvocationMismatch\nvar _ = executionjournal.InspectBinding\nvar _ executionjournal.BindingVerdict\nvar _ = executionjournal.IsEffectTokenImmutableError\nvar _ = executionjournal.LedgerBinding{}\nvar _ = other.InspectBinding\nvar _ = executionjournal.LedgerBindingFrozen\nvar _ = executionjournal.InspectBindingReport\n',
    'utf8'
  )
  assert.deepEqual(scanLedgerIdentitySymbols(dir), [
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'BindingVerdict' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'ErrLedgerInvocationMismatch' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'InspectBinding' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'IsEffectTokenImmutableError' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'LedgerBinding' }
  ])
  assert.deepEqual(ledgerIdentityWiringProblems(dir), [
    'ledger identity surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> BindingVerdict',
    'ledger identity surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> ErrLedgerInvocationMismatch',
    'ledger identity surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> InspectBinding',
    'ledger identity surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> IsEffectTokenImmutableError',
    'ledger identity surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> LedgerBinding'
  ])
})

test('S11 的效果证明门禁已登记且三类效果面被冻结', () => {
  assert.deepEqual(EFFECT_PROOF_SYMBOLS, ['EffectProof', 'EffectProofKind', 'EffectProofRecord', 'RecordEffectProof', 'InspectProofs', 'ExactlyOnceClaim', 'ProofKindForCapability', 'ErrEffectProofIncomplete', 'IsEffectProofImmutableError'])
  const gate = GATES.find((entry) => entry.id === 'EFFECT_PROOF')
  assert.ok(gate, 'missing EFFECT_PROOF gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m04-s11-effect-proof.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm04-s11-effect-proof.log')
  assert.equal(GATES.filter((entry) => entry.id === 'EFFECT_PROOF').length, 1)
})

test('S11 的效果证明申报尚未接入生产调用点', () => {
  assert.deepEqual(scanEffectProofSymbols(repoRoot), [])
  assert.deepEqual(effectProofWiringProblems(repoRoot), [])
})

test('S11 的冻结扫描只认包限定引用并且跨符号不串味', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-effect-proof-'))
  const supervisor = join(dir, 'backend', 'internal', 'extension', 'kernel', 'supervisor')
  mkdirSync(supervisor, { recursive: true })
  writeFileSync(
    join(supervisor, 'guard.go'),
    'package supervisor\n\nvar _ executionjournal.ExactlyOnceClaim\nvar _ = executionjournal.RecordEffectProof\nvar _ executionjournal.EffectProofKind\nvar _ = executionjournal.ProofKindForCapability\nvar _ = executionjournal.ErrEffectProofIncomplete\nvar _ = executionjournal.IsEffectProofImmutableError\nvar _ = other.ExactlyOnceClaim\nvar _ = executionjournal.ExactlyOnceClaimReport\nvar _ = executionjournal.EffectProofs\n',
    'utf8'
  )
  assert.deepEqual(scanEffectProofSymbols(dir), [
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'EffectProofKind' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'ErrEffectProofIncomplete' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'ExactlyOnceClaim' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'IsEffectProofImmutableError' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'ProofKindForCapability' },
    { path: 'backend/internal/extension/kernel/supervisor/guard.go', symbol: 'RecordEffectProof' }
  ])
  assert.deepEqual(effectProofWiringProblems(dir), [
    'effect proof surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> EffectProofKind',
    'effect proof surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> ErrEffectProofIncomplete',
    'effect proof surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> ExactlyOnceClaim',
    'effect proof surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> IsEffectProofImmutableError',
    'effect proof surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> ProofKindForCapability',
    'effect proof surface reached a site before its consumption step: backend/internal/extension/kernel/supervisor/guard.go -> RecordEffectProof'
  ])
})

test('PRESERVED_EVIDENCE 指向 M01 守卫的两份真实证据文件', () => {
  assert.deepEqual(PRESERVED_EVIDENCE, [
    'artifacts/rsi/m01-s06-offstate-db-guard.json',
    'artifacts/rsi/m01-s06-frontend-route-guard.json'
  ])
  for (const path of PRESERVED_EVIDENCE) assert.ok(existsSync(join(repoRoot, path)), `missing ${path}`)
})

test('解冻名单与冻结名单不重叠且每个符号只登记在一处', () => {
  const frozen = new Set(UNWIRED_SYMBOLS)
  assert.equal(frozen.size, UNWIRED_SYMBOLS.length)
  assert.equal(new Set(WIRED_BY_ROUTE_CACHE).size, WIRED_BY_ROUTE_CACHE.length)
  for (const symbol of WIRED_BY_ROUTE_CACHE) {
    assert.equal(frozen.has(symbol), false, `${symbol} cannot be both frozen and wired`)
  }
  for (const symbol of ROUTE_CACHE_PRODUCTION_SYMBOLS) {
    assert.ok(WIRED_BY_ROUTE_CACHE.includes(symbol), `${symbol} must be part of the unfrozen set`)
  }
})

test('真实仓库里绑定/选择 API 只在 routecache、routee2e 与 routeconformance 内被引用', () => {
  const hits = scanWiredSymbols(repoRoot)
  assert.ok(hits.length >= WIRED_BY_ROUTE_CACHE.length, `expected references for every symbol, got ${hits.length}`)
  for (const hit of hits) {
    assert.ok(hit.inRouteCache || hit.inRouteE2E || hit.inRouteConformance, `${hit.path} -> ${hit.symbol} escaped the routing packages`)
  }
  assert.deepEqual(routeCacheWiringProblems(repoRoot), [])
  for (const symbol of ROUTE_CACHE_PRODUCTION_SYMBOLS) {
    assert.ok(hits.some((hit) => hit.path === ROUTE_CACHE_ENTRY_FILE && hit.symbol === symbol), `${symbol} not wired by route_cache.go`)
  }
})

test('绑定 API 逃出路由包会被定向断言点名', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-wired-'))
  const cache = join(dir, 'backend', 'internal', 'extension', 'kernel', 'routecache')
  mkdirSync(cache, { recursive: true })
  writeFileSync(join(cache, 'route_cache.go'), 'package routecache\n\nvar _ = plugincontract.BindingSnapshot{}\n', 'utf8')
  const stray = join(dir, 'backend', 'internal', 'extension', 'kernel', 'other')
  mkdirSync(stray, { recursive: true })
  writeFileSync(join(stray, 'consumer.go'), 'package other\n\nvar _ = plugincontract.SelectProviderCandidates\n', 'utf8')
  const problems = routeCacheWiringProblems(dir)
  assert.ok(
    problems.some((problem) => problem.includes('binding API used outside the routing packages') && problem.includes('SelectProviderCandidates')),
    problems.join('; ')
  )
})

test('routee2e 与 routeconformance 内引用绑定 API 属于允许范围', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-wired-e2e-'))
  const cache = join(dir, ROUTE_CACHE_PACKAGE_DIR)
  mkdirSync(cache, { recursive: true })
  writeFileSync(
    join(cache, 'route_cache.go'),
    'package routecache\n\nvar _ = plugincontract.BindingSnapshot{}\nvar _ = plugincontract.BindingRequest{}\nvar _ = plugincontract.BindingInvalidError{}\nvar _ = plugincontract.ProviderCandidates{}\nvar _ = plugincontract.SelectProviderCandidates\n',
    'utf8'
  )
  const e2e = join(dir, ROUTE_E2E_PACKAGE_DIR)
  mkdirSync(e2e, { recursive: true })
  writeFileSync(join(e2e, 'route_e2e.go'), 'package routee2e\n\nvar _ = plugincontract.SelectProviderCandidates\n', 'utf8')
  const conformance = join(dir, ROUTE_CONFORMANCE_PACKAGE_DIR)
  mkdirSync(conformance, { recursive: true })
  writeFileSync(join(conformance, 'contract.go'), 'package routeconformance\n\nvar _ = plugincontract.BindingRequest{}\n', 'utf8')
  assert.deepEqual(routeCacheWiringProblems(dir), [])
})

test('route_cache.go 少接一个 API 会被定向断言点名', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-wired-missing-'))
  const cache = join(dir, 'backend', 'internal', 'extension', 'kernel', 'routecache')
  mkdirSync(cache, { recursive: true })
  writeFileSync(
    join(cache, 'route_cache.go'),
    'package routecache\n\nvar _ = plugincontract.BindingSnapshot{}\nvar _ = plugincontract.BindingRequest{}\n',
    'utf8'
  )
  const problems = routeCacheWiringProblems(dir)
  for (const symbol of ['ProviderCandidates', 'SelectProviderCandidates', 'BindingInvalidError']) {
    assert.ok(problems.some((problem) => problem.includes(`does not wire plugincontract.${symbol}`)), `${symbol}: ${problems.join('; ')}`)
  }
})

test('限定引用按标识符边界匹配而不是裸子串', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-boundary-'))
  const cache = join(dir, 'backend', 'internal', 'extension', 'kernel', 'routecache')
  mkdirSync(cache, { recursive: true })
  writeFileSync(join(cache, 'route_cache_test.go'), 'package routecache\n\nvar _ = plugincontract.BindingScopeOrder\n', 'utf8')
  const hits = scanWiredSymbols(dir)
  assert.deepEqual(hits.map((hit) => hit.symbol), [])
})

test('S03 的任务域硬过滤门禁已登记且过滤面仅经获批接线点', () => {
  assert.equal(TASK_FILTER_SYMBOLS.length, 13)
  for (const symbol of ['ClassifyTask', 'TaskSelector', 'SelectionReport', 'ContractResolver', 'GrantResolver', 'ErrTaskContractInvalid']) {
    assert.ok(TASK_FILTER_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'TASK_FILTER')
  assert.ok(gate, 'missing TASK_FILTER gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m05-s03-task-filter.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm05-s03-task-filter.log')
  const rawHits = scanCapabilityIndexSymbols(repoRoot, TASK_FILTER_SYMBOLS)
  assert.deepEqual(rawHits.map((hit) => `${hit.path}|${hit.symbol}`).sort(), [
    ...TASK_FILTER_ALLOWED_SITES.flatMap((site) => site.symbols.map((symbol) => `${site.path}|${symbol}`))
  ].sort())
  assert.deepEqual(taskFilterWiringProblems(repoRoot), [])
})

test('S03 的过滤 API 一旦被包外引用就会被扫描抓出', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-task-filter-'))
  const outside = join(dir, 'backend', 'internal', 'extension', 'kernel', 'routecache')
  mkdirSync(outside, { recursive: true })
  writeFileSync(join(outside, 'cache.go'), 'package routecache\n\nvar _ = capability.ClassifyTask\n', 'utf8')
  const hits = scanCapabilityIndexSymbols(dir, TASK_FILTER_SYMBOLS)
  assert.equal(hits.length, 1)
  assert.equal(hits[0].symbol, 'ClassifyTask')
})

test('S04 的排序策略门禁已登记且排序面仅经获批接线点', () => {
  assert.equal(TASK_RANKING_SYMBOLS.length, 12)
  for (const symbol of ['RankingStrategy', 'RankingPolicy', 'HybridStrategy', 'StrategySnapshot', 'ErrRankingSnapshotDrift']) {
    assert.ok(TASK_RANKING_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'TASK_RANKING')
  assert.ok(gate, 'missing TASK_RANKING gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m05-s04-ranking.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm05-s04-ranking.log')
  const rawHits = scanCapabilityIndexSymbols(repoRoot, TASK_RANKING_SYMBOLS)
  assert.deepEqual(rawHits.map((hit) => `${hit.path}|${hit.symbol}`).sort(), [
    ...TASK_RANKING_ALLOWED_SITES.flatMap((site) => site.symbols.map((symbol) => `${site.path}|${symbol}`))
  ].sort())
  assert.deepEqual(taskRankingWiringProblems(repoRoot), [])
})

test('S04 的排序 API 一旦被包外引用就会被扫描抓出', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-task-ranking-'))
  const outside = join(dir, 'backend', 'internal', 'extension', 'kernel', 'routecache')
  mkdirSync(outside, { recursive: true })
  writeFileSync(join(outside, 'cache.go'), 'package routecache\n\nvar _ = capability.RankingPolicy\n', 'utf8')
  const hits = scanCapabilityIndexSymbols(dir, TASK_RANKING_SYMBOLS)
  assert.equal(hits.length, 1)
  assert.equal(hits[0].symbol, 'RankingPolicy')
})

test('S05 的详情预算门禁已登记且详情面仅经 ToolFacade 受控接线', () => {
  assert.equal(DETAIL_BUDGET_SYMBOLS.length, 10)
  for (const symbol of ['DetailRequest', 'DetailPage', 'TrimSchemaToBudget', 'ErrDetailBudgetExhausted', 'ErrDetailCursorInvalid']) {
    assert.ok(DETAIL_BUDGET_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'DETAIL_BUDGET')
  assert.ok(gate, 'missing DETAIL_BUDGET gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m05-s05-detail-budget.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm05-s05-detail-budget.log')
  assert.equal(DETAIL_BUDGET_ALLOWED_SITES.length, 1)
  assert.equal(DETAIL_BUDGET_ALLOWED_SITES[0].path, 'backend/internal/extension/kernel/tool_facade.go')
  const rawHits = scanCapabilityIndexSymbols(repoRoot, DETAIL_BUDGET_SYMBOLS)
  assert.deepEqual(rawHits.map((hit) => `${hit.path}|${hit.symbol}`).sort(), [
    ...DETAIL_BUDGET_ALLOWED_SITES.flatMap((site) => site.symbols.map((symbol) => `${site.path}|${symbol}`))
  ].sort())
  assert.deepEqual(detailBudgetWiringProblems(repoRoot), [])
})

test('S05 的详情预算 API 一旦被包外引用就会被扫描抓出', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-detail-budget-'))
  const outside = join(dir, 'backend', 'internal', 'extension', 'kernel', 'routecache')
  mkdirSync(outside, { recursive: true })
  writeFileSync(join(outside, 'cache.go'), 'package routecache\n\nvar _ = capability.TrimSchemaToBudget\n', 'utf8')
  const hits = scanCapabilityIndexSymbols(dir, DETAIL_BUDGET_SYMBOLS)
  assert.equal(hits.length, 1)
  assert.equal(hits[0].symbol, 'TrimSchemaToBudget')
})

test('S06 的 Agent Context 门禁已登记且构建器面仍冻结在包内', () => {
  assert.equal(AGENT_CONTEXT_SYMBOLS.length, 8)
  for (const symbol of ['AgentContextBuilder', 'NewAgentContextBuilder', 'AgentContextRequest', 'ErrAgentContextInvalid']) {
    assert.ok(AGENT_CONTEXT_SYMBOLS.includes(symbol), `missing ${symbol}`)
  }
  const gate = GATES.find((entry) => entry.id === 'AGENT_CONTEXT')
  assert.ok(gate, 'missing AGENT_CONTEXT gate')
  assert.deepEqual(gate.args, ['scripts/rsi/m05-s06-agent-context.mjs'])
  assert.equal(gate.command, 'node')
  assert.equal(gate.file, 'm05-s06-agent-context.log')
  assert.deepEqual(scanAgentContextSymbols(repoRoot, AGENT_CONTEXT_SYMBOLS), [])
})

test('S06 的构建器一旦被包外引用就会被扫描抓出', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-agent-context-'))
  const outside = join(dir, 'backend', 'internal', 'extension', 'kernel', 'routecache')
  mkdirSync(outside, { recursive: true })
  writeFileSync(join(outside, 'cache.go'), 'package routecache\n\nvar _ = agentcontext.NewAgentContextBuilder\n', 'utf8')
  const hits = scanAgentContextSymbols(dir, AGENT_CONTEXT_SYMBOLS)
  assert.equal(hits.length, 1)
  assert.equal(hits[0].symbol, 'NewAgentContextBuilder')
})

test('S06 的放行消费方只允许 agentcontext，且必须真的消费', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-detail-consumer-'))
  const base = join(dir, 'backend', 'internal', 'extension', 'kernel')
  const approved = join(base, 'agentcontext')
  const other = join(base, 'routecache')
  mkdirSync(approved, { recursive: true })
  mkdirSync(other, { recursive: true })
  writeFileSync(join(approved, 'builder.go'), 'package agentcontext\n\nvar _ = capability.DetailRequest{}\n', 'utf8')
  const hits = scanAgentContextConsumers(dir, DETAIL_BUDGET_CONSUMED_SYMBOLS)
  assert.deepEqual(hits.filter((hit) => hit.consumer).map((hit) => hit.symbol), ['DetailRequest'])
  assert.deepEqual(hits.filter((hit) => !hit.consumer), [])

  writeFileSync(join(other, 'cache.go'), 'package routecache\n\nvar _ = capability.DetailPage{}\n', 'utf8')
  const leaked = scanAgentContextConsumers(dir, DETAIL_BUDGET_CONSUMED_SYMBOLS)
  assert.deepEqual(leaked.filter((hit) => !hit.consumer).map((hit) => hit.symbol), ['DetailPage'])
})

test('冻结扫描的正则对包外引用真的命中且守住标识符边界', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-scan-regex-'))
  const capabilityOut = join(dir, 'backend', 'internal', 'extension', 'kernel', 'routecache')
  mkdirSync(capabilityOut, { recursive: true })
  writeFileSync(
    join(capabilityOut, 'cache.go'),
    'package routecache\n\nvar _ = capability.ClassifyTask\nvar _ = capability.ClassifyTaskExtra\n',
    'utf8'
  )
  const capabilityHits = scanCapabilityIndexSymbols(dir, TASK_FILTER_SYMBOLS)
  assert.deepEqual(capabilityHits.map((hit) => hit.symbol), ['ClassifyTask'])

  const recoveryOut = join(dir, 'backend', 'internal', 'devicemesh', 'runtime')
  mkdirSync(recoveryOut, { recursive: true })
  writeFileSync(join(recoveryOut, 'recover.go'), 'package runtime\n\nvar _ = executionjournal.RecoverInFlight\n', 'utf8')
  const recoveryHits = scanRecoverySymbols(dir, ['RecoverInFlight'])
  assert.deepEqual(recoveryHits.map((hit) => hit.symbol), ['RecoverInFlight'])
})

test('T 系列 24 道可信边界门禁已登记且与卡登记表一致', () => {
  const registered = GATES.filter((entry) => /^T\d\d_[A-Z0-9_]+$/.test(entry.id))
  assert.equal(registered.length, 24)
  const files = registered.map((entry) => entry.args[0])
  assert.equal(new Set(files).size, 24)
  for (const entry of registered) {
    assert.equal(entry.command, 'node')
    assert.equal(entry.cwd, '.')
    assert.match(entry.file, /^t\d\d-s\d\d-[a-z0-9-]+\.log$/)
    assert.ok(existsSync(join(repoRoot, entry.args[0])), `missing gate script ${entry.args[0]}`)
  }
  assert.deepEqual(registered.map((entry) => entry.id), [
    'T01_TRUST_IDENTITY',
    'T01_TRUST_IDENTITY_ATTACK',
    'T02_AUDIT_CHAIN',
    'T02_AUDIT_CHAIN_ATTACK',
    'T03_HOST_ISOLATION',
    'T03_HOST_ISOLATION_ATTACK',
    'T04_SERVICE_GRAPH',
    'T04_SERVICE_GRAPH_ATTACK',
    'T05_PROVIDER_CATALOG',
    'T05_PROVIDER_CATALOG_ATTACK',
    'T06_HOSTAPI_MINIMAL',
    'T06_HOSTAPI_MINIMAL_ATTACK',
    'T07_LEDGER_OWNERSHIP',
    'T07_LEDGER_OWNERSHIP_ATTACK',
    'T08_RUNTIME_HEALTH',
    'T08_RUNTIME_HEALTH_ATTACK',
    'T09_PACKAGE_TRUST',
    'T09_PACKAGE_TRUST_ATTACK',
    'T10_DEVICE_OWNERSHIP',
    'T10_DEVICE_OWNERSHIP_ATTACK',
    'T11_RELEASE_UPDATE',
    'T11_RELEASE_UPDATE_ATTACK',
    'T12_STORAGE_BOUNDARY',
    'T12_STORAGE_BOUNDARY_ATTACK'
  ])
})

test('豁免消费者只允许 providerrouter，且不放过其他包', () => {
  assert.deepEqual(SANCTIONED_CONSUMER_PACKAGES, ['backend/internal/extension/kernel/providerrouter/'])
  assert.equal(isSanctionedConsumer('backend/internal/extension/kernel/providerrouter/router.go'), true)
  assert.equal(isSanctionedConsumer('backend/internal/extension/kernel/plugincontract/service_graph.go'), false)
  assert.equal(isSanctionedConsumer('backend/internal/extension/kernel/providerrouterx/router.go'), false)
  assert.equal(isSanctionedConsumer('backend/cmd/server/router.go'), false)
})

const SURFACE_FAMILIES = [
  { id: 'ARTIFACT_UNWIRED', scan: scanArtifactSymbols, problems: artifactWiringProblems, sites: ARTIFACT_IDENTITY_ALLOWED_SITES, qualifier: 'acquisition', straySymbol: 'ArtifactIdentity' },
  { id: 'HARNESS_UNWIRED', scan: scanHarnessSymbols, problems: harnessWiringProblems, sites: CONTRACT_HARNESS_ALLOWED_SITES, qualifier: 'acquisition', straySymbol: 'ContractCase' },
  { id: 'PUBLISH_UNWIRED', scan: scanPublishSymbols, problems: publishWiringProblems, sites: RELEASE_PUBLICATION_ALLOWED_SITES, qualifier: 'acquisition', straySymbol: 'ReleaseRegistry' },
  { id: 'CANDIDATE_UNWIRED', scan: scanCandidateSymbols, problems: candidateWiringProblems, sites: CANDIDATE_CATALOG_ALLOWED_SITES, qualifier: 'acquisition', straySymbol: 'CandidateSpec' },
  { id: 'CHAIN_UNWIRED', scan: scanChainSymbols, problems: chainWiringProblems, sites: CREATION_CHAIN_ALLOWED_SITES, qualifier: 'acquisition', straySymbol: 'EvaluationReceipt' },
  { id: 'PERMISSION_UNWIRED', scan: scanPermissionSymbols, problems: permissionWiringProblems, sites: PERMISSION_REVIEW_ALLOWED_SITES, qualifier: 'acquisition', straySymbol: 'CapabilityRequest' },
  { id: 'INTENT_UNWIRED', scan: scanIntentSymbols, problems: intentWiringProblems, sites: INTENT_ALLOWED_SITES, qualifier: 'chat', straySymbol: 'SourceTrust' },
  { id: 'PROVENANCE_UNWIRED', scan: scanProvenanceSymbols, problems: provenanceWiringProblems, sites: PROVENANCE_ALLOWED_SITES, qualifier: 'chat', straySymbol: 'ProvenanceKind' },
  { id: 'CONFIRM_UNWIRED', scan: scanConfirmSymbols, problems: confirmWiringProblems, sites: CONFIRM_ALLOWED_SITES, qualifier: 'chat', straySymbol: 'AnalyzeUtterance' },
  { id: 'SETTING_UNWIRED', scan: scanSettingSymbols, problems: settingWiringProblems, sites: SETTING_ALLOWED_SITES, qualifier: 'system', straySymbol: 'SettingPlan' },
  { id: 'INSPECT_UNWIRED', scan: scanInspectSymbols, problems: inspectWiringProblems, sites: INSPECT_ALLOWED_SITES, qualifier: 'system', straySymbol: 'InspectSetting' },
  { id: 'UNDO_UNWIRED', scan: scanUndoSymbols, problems: undoWiringProblems, sites: UNDO_ALLOWED_SITES, qualifier: 'workspace', straySymbol: 'UndoEffect' },
  { id: 'ECHO_UNWIRED', scan: scanEchoSymbols, problems: echoWiringProblems, sites: ECHO_ALLOWED_SITES, qualifier: 'chat', straySymbol: 'ValidateResultEcho' }
]

test('M08/M09 表面族的真实命中与获批接线点逐条对账且无扩散', () => {
  assert.equal(SURFACE_FAMILIES.length, 13)
  for (const family of SURFACE_FAMILIES) {
    const rawHits = family.scan(repoRoot)
    assert.deepEqual(
      rawHits.map((hit) => `${hit.path}|${hit.symbol}`).sort(),
      family.sites.flatMap((site) => site.symbols.map((symbol) => `${site.path}|${symbol}`)).sort(),
      family.id
    )
    assert.deepEqual(family.problems(repoRoot), [], family.id)
  }
})

test('M08/M09 表面族越界引用与获批点丢引用都会被定向点名', () => {
  for (const family of SURFACE_FAMILIES) {
    const strayDir = mkdtempSync(join(tmpdir(), `m02-admission-${family.id}-stray-`))
    const guardDir = join(strayDir, 'backend', 'internal', 'extension', 'kernel', 'strayguard')
    mkdirSync(guardDir, { recursive: true })
    const strayPath = 'backend/internal/extension/kernel/strayguard/consumer.go'
    writeFileSync(join(guardDir, 'consumer.go'), `package strayguard\n\nvar _ = ${family.qualifier}.${family.straySymbol}\n`, 'utf8')
    const leaked = family.problems(strayDir)
    assert.ok(
      leaked.some((problem) => problem.includes('扩散到未获批接线点') && problem.includes(`${strayPath} -> ${family.straySymbol}`)),
      `${family.id}: ${leaked.join('; ')}`
    )

    const lostDir = mkdtempSync(join(tmpdir(), `m02-admission-${family.id}-lost-`))
    const emptyDir = join(lostDir, 'backend', 'internal', 'extension', 'kernel', 'strayguard')
    mkdirSync(emptyDir, { recursive: true })
    writeFileSync(join(emptyDir, 'placeholder.go'), 'package strayguard\n', 'utf8')
    const lost = family.problems(lostDir)
    const firstSite = family.sites[0]
    assert.ok(
      lost.includes(`获批接线点失去引用：${firstSite.path} -> ${firstSite.symbols[0]}`),
      `${family.id}: ${lost.join('; ')}`
    )
  }
})

test('描述符索引面把规范内核宿主视为已接线', () => {
  assert.deepEqual(capabilityIndexWiringProblems(repoRoot), [])
  const rawHits = scanCapabilityIndexSymbols(repoRoot)
  assert.ok(rawHits.length > 0)
  assert.ok(rawHits.every((hit) => CANONICAL_KERNEL_HOSTS.has(hit.path)))

  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-descriptor-'))
  const strayDir = join(dir, 'backend', 'internal', 'extension', 'kernel', 'strayguard')
  mkdirSync(strayDir, { recursive: true })
  writeFileSync(join(strayDir, 'consumer.go'), 'package strayguard\n\nvar _ = capability.DescriptorIndex{}\n', 'utf8')
  const problems = capabilityIndexWiringProblems(dir)
  assert.ok(problems.some((problem) => problem.includes('backend/internal/extension/kernel/strayguard/consumer.go -> DescriptorIndex')))
})

test('详情预算消费方只放行 agentcontext，获批 ToolFacade 接线点被豁免', () => {
  assert.deepEqual(detailBudgetConsumerProblems(repoRoot), [])

  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-detail-consumer-surface-'))
  const base = join(dir, 'backend', 'internal', 'extension', 'kernel')
  const approved = join(base, 'agentcontext')
  const cache = join(base, 'routecache')
  mkdirSync(approved, { recursive: true })
  mkdirSync(cache, { recursive: true })
  writeFileSync(join(approved, 'builder.go'), 'package agentcontext\n\nvar _ = capability.DetailRequest{}\nvar _ = capability.DetailPage{}\n', 'utf8')
  writeFileSync(join(base, 'tool_facade.go'), 'package kernel\n\nvar _ = capability.DetailRequest{}\n', 'utf8')
  assert.deepEqual(detailBudgetConsumerProblems(dir), [])

  writeFileSync(join(cache, 'cache.go'), 'package routecache\n\nvar _ = capability.DetailPage{}\n', 'utf8')
  assert.deepEqual(detailBudgetConsumerProblems(dir), [
    'detail budget symbol left the approved consumer: backend/internal/extension/kernel/routecache/cache.go -> DetailPage'
  ])
})

test('INTENT 扫描忽略行注释中的包限定符号', () => {
  const dir = mkdtempSync(join(tmpdir(), 'm02-admission-intent-comment-'))
  const interaction = join(dir, 'backend', 'internal', 'interaction')
  mkdirSync(interaction, { recursive: true })
  writeFileSync(join(interaction, 'unified_entry.go'), '// chat.SourceTrust 只在注释里\npackage interaction\n', 'utf8')
  const outside = join(dir, 'backend', 'cmd', 'server')
  mkdirSync(outside, { recursive: true })
  writeFileSync(join(outside, 'real.go'), 'package server\n\nvar _ = chat.ClassifyInteraction\n', 'utf8')
  const hits = scanIntentSymbols(dir)
  assert.deepEqual(hits.map((hit) => hit.path), ['backend/cmd/server/real.go'])
  assert.equal(intentWiringProblems(dir).some((problem) => problem.includes('unified_entry.go')), false)
})

test('懒加载面的真实消费者集合与扫描结果一致', () => {
  assert.deepEqual(LOADER_CONSUMERS, new Set([
    'front/src/ui-runtime/pluginCatalogBench.ts',
    'front/src/ui-runtime/pluginPageLifecycle.ts',
    'front/src/components/extension/ClientModulePage.vue'
  ]))
  assert.deepEqual(scanLoaderWiring(repoRoot), [])
  for (const consumer of LOADER_CONSUMERS) {
    assert.ok(existsSync(join(repoRoot, consumer)), consumer)
    assert.match(readFileSync(join(repoRoot, consumer), 'utf8'), /pageProviderLoader/)
  }
})

test('样式预览面按导出符号收紧且消费者集合一致', () => {
  assert.deepEqual(PREVIEW_SYMBOLS, ['previewStyleCommand', 'diffStyleState', 'validateStyleCommand', 'StylePreviewError'])
  assert.equal(PREVIEW_SYMBOLS.includes('stylePreview'), false)
  assert.deepEqual(PREVIEW_CONSUMERS, new Set(['front/src/ui-runtime/styleCommand.ts']))
  assert.deepEqual(scanPreviewWiring(repoRoot), [])
  const consumer = join(repoRoot, 'front/src/ui-runtime/styleCommand.ts')
  assert.ok(existsSync(consumer))
  const consumerSource = readFileSync(consumer, 'utf8')
  for (const symbol of ['previewStyleCommand', 'diffStyleState', 'validateStyleCommand']) {
    assert.match(consumerSource, new RegExp(symbol))
  }
  const dialog = join(repoRoot, 'front/src/components/OperationApprovalDialog.vue')
  const dialogSource = readFileSync(dialog, 'utf8')
  for (const symbol of PREVIEW_SYMBOLS) assert.doesNotMatch(dialogSource, new RegExp(symbol))
  assert.match(dialogSource, /stylePreview/)
})
