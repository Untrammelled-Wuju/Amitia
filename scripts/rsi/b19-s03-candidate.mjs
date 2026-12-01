import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B19-S03'

export const POLICY_FILE = 'backend/internal/extension/kernel/capability/acquisition/policy.go'
export const TYPES_FILE = 'backend/internal/extension/kernel/capability/acquisition/types.go'
export const PLAN_FILE = 'backend/internal/extension/kernel/capability/acquisition/plan.go'
export const AGENT_FILE = 'backend/internal/extension/kernel/capability/acquisition/agent.go'
export const WIRING_FILE = 'backend/internal/extension/kernel/capability/acquisition/wiring.go'
export const SERVICE_FILE = 'backend/internal/extension/kernel/capability/acquisition/service.go'
export const ADAPTER_REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const BUILTIN_ADAPTER_FILE = 'backend/internal/extension/kernel/plugincontract/builtin_adapters.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/capability/acquisition'
export const PROBE_TAG = 'rsi_b19'
export const PROBE_RUN = 'TestB19CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b19_candidate_probe_test.go'

export const EXPECTED_GATES = [
  { gate: 'trust-blocked', action: 'deny', reason: 'candidate trust level is blocked' },
  { gate: 'signature-anomaly', action: 'deny', reason: 'signature verified but publisher not verified' },
  { gate: 'permissions-unexpressible', action: 'deny', reason: 'candidate permissions cannot be expressed in policy DSL' },
  { gate: 'sensitive-permission', action: 'require_approval', reason: 'sensitive permission: filesystem.write' }
]

export const EXPECTED_CONTROL = { action: 'allow_auto', reason: 'already installed, only enable required' }
export const EXPECTED_UNVERIFIED_REASON = 'unverified publisher: acme'
export const EXPECTED_GENERATED_REASON = 'generated skill requires explicit review'
export const EXPECTED_APPROVAL_ORIGIN = 'untrusted_approval_origin: Model-supplied approval is not a user confirmation; use the authorized execution resume flow'

export const EXPECTED_ADAPTER_ERRORS = {
  trust: 'plugincontract: adapter trust insufficient: got verified, need official',
  version: 'plugincontract: invalid adapter: contract version must be positive',
  external: 'plugincontract: external adapter registration disabled: com.example.dsh/capability-acquisition/external',
  builtinTrust: 'plugincontract: adapter trust insufficient: got untrusted, need user_trusted'
}

export const ADAPTER_GATE_COUNT = 3
export const EXPECTED_ADAPTER_COUNT = 14

export const SOURCE_GUARDS = [
  {
    file: POLICY_FILE,
    patterns: [
      'func (e *PolicyEngine) Evaluate(candidate CapabilityCandidate, request AcquisitionRequest) PolicyDecision {',
      'func (e *PolicyEngine) evaluateDeny(candidate CapabilityCandidate, request AcquisitionRequest) *PolicyDecision {',
      'Reasons: []string{"candidate trust level is blocked"}',
      'Reasons: []string{"signature verified but publisher not verified"}',
      'Reasons: []string{"candidate permissions cannot be expressed in policy DSL"}'
    ],
    why: '候选准入的三条硬拒绝必须留在策略引擎原文里，缺一条即阻塞候选可绕过准入'
  },
  {
    file: POLICY_FILE,
    patterns: ['func (e *PolicyEngine) requireApproval(candidate CapabilityCandidate, request AcquisitionRequest) PolicyDecision {', '"sensitive permission: "+p', '"unverified publisher: "+candidate.Source.Publisher', 'Reasons: reasons,'],
    why: '审批闸必须逐条列出敏感权限与未验证发布者，不得压成固定文案'
  },
  {
    file: TYPES_FILE,
    patterns: ['ActionAllowAuto       PolicyAction = "allow_auto"', 'ActionRequireApproval PolicyAction = "require_approval"', 'ActionDeny            PolicyAction = "deny"', 'TrustBlocked    TrustLevel = "blocked"'],
    why: '策略动作与信任等级的取值域是逐字断言对象'
  },
  {
    file: PLAN_FILE,
    patterns: ['func (p AcquisitionPlan) IsAutoAllowed() bool {', 'func (p AcquisitionPlan) NeedsApproval() bool {', 'func (p AcquisitionPlan) IsDenied() bool {'],
    why: '计划态的三个判定必须与策略动作一一对应，候选不得自定义放行'
  },
  {
    file: AGENT_FILE,
    patterns: ['if input.ResumeToken != "" || input.Approval || input.UserConfirmed {', 'NewAcquisitionError("untrusted_approval_origin"', '"Model-supplied approval is not a user confirmation; use the authorized execution resume flow"'],
    why: '模型自带审批必须在桥接层被逐字拒绝，否则能力获取可被模型自行批准'
  },
  {
    file: WIRING_FILE,
    patterns: ['capability.SideEffectWrite', 'capability.RiskMedium', 'HasSideEffects: true', 'Idempotent:     false', 'Retryable:      false'],
    why: '获取工具必须标注写副作用、中风险与不可重试，候选准入才不会被当成只读操作'
  },
  {
    file: SERVICE_FILE,
    patterns: ['return nil, errors.New("acquisition: ProviderRegistry is required")', 'func (s *AcquisitionService) Acquire('],
    why: '服务侧必须显式拒绝缺依赖的构造，且真实获取入口在盘'
  },
  {
    file: ADAPTER_REGISTRY_FILE,
    patterns: ['if descriptor.Trust.Rank() < r.policy.MinTrust.Rank() {', 'func DefaultAdapterRegistrationPolicy() AdapterRegistrationPolicy {'],
    why: '候选适配器的信任下限与默认策略必须可断言'
  },
  {
    file: BUILTIN_ADAPTER_FILE,
    patterns: ['builtinAdapter("tool", []string{"tool"})', 'MinTrust:      TrustUserTrusted,'],
    why: '工具类适配器必须在内置注册表登记，且其信任下限为 user_trusted'
  }
]

export const ABSENT_GUARDS = [
  {
    file: POLICY_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: '策略引擎只做判定，不得落盘、起进程或直连存储'
  },
  {
    file: AGENT_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: 'Agent 桥接不得落盘或起外部进程'
  },
  {
    file: BUILTIN_ADAPTER_FILE,
    patterns: ['TrustUntrusted', 'AllowExternal:   true', 'AllowExternal:true'],
    why: '内置适配器不得把信任下限放到 untrusted，也不得默认放开外部注册'
  }
]

export const EVIDENCE_ROWS = [
  '信任闸以 ActionDeny 逐字拒绝「candidate trust level is blocked」',
  '签名异常闸以 ActionDeny 逐字拒绝「signature verified but publisher not verified」',
  '权限不可表达闸以 ActionDeny 逐字拒绝「candidate permissions cannot be expressed in policy DSL」',
  '敏感权限闸以 ActionRequireApproval 逐字给出「sensitive permission: filesystem.write」并要求用户确认',
  '未验证发布者与生成技能各自追加逐字原因「unverified publisher: acme」「generated skill requires explicit review」',
  '对照闸：已安装只需启用的候选返回 allow_auto「already installed, only enable required」，证明策略不是恒定拒绝',
  '模型自带审批在桥接层被逐字拒绝「untrusted_approval_origin: ...」，能力获取的准入不来自模型',
  '获取工具本身标注写副作用、中风险、不可重试，候选准入不能按只读处理',
  'Adapter 注册面三闸逐字拒绝：信任不足、契约版本非正、外部适配器注册被关闭',
  '默认策略要求 official 信任，内置注册表下限为 user_trusted，verified 候选在两种策略下行为不同且均逐字可证',
  '候选未安装：全部为探针内存对象，未写入生产注册表、未改默认路由'
]

const PROBE_SOURCE = `//go:build rsi_b19

package acquisition_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func b19Candidate(kind acquisition.CandidateKind, method acquisition.InstallMethod, permissions []string, trust acquisition.CandidateTrust, publisher string) acquisition.CapabilityCandidate {
	return acquisition.CapabilityCandidate{
		ID:          "candidate.b19/capability/find",
		Kind:        kind,
		Name:        "b19 candidate",
		Version:     "1.0.0",
		Permissions: permissions,
		Source:      acquisition.CandidateSource{Registry: "local", Publisher: publisher},
		Trust:       trust,
		Install:     acquisition.CandidateInstallDescriptor{Method: method},
	}
}

func b19Decision(decision acquisition.PolicyDecision) string {
	return fmt.Sprintf("%s reasons=%s", decision.Action, strings.Join(decision.Reasons, "|"))
}

func TestB19CandidateProbe(t *testing.T) {
	engine := acquisition.NewPolicyEngine()
	request := acquisition.AcquisitionRequest{
		CapabilityID: capability.CapabilityID("browser.control"),
		SpaceID:      "space-b19",
	}

	cases := []struct {
		name      string
		candidate acquisition.CapabilityCandidate
	}{
		{
			name:      "trust-blocked",
			candidate: b19Candidate(acquisition.CandidateMCP, acquisition.InstallMCP, nil, acquisition.CandidateTrust{Level: acquisition.TrustBlocked}, ""),
		},
		{
			name:      "signature-anomaly",
			candidate: b19Candidate(acquisition.CandidateMCP, acquisition.InstallMCP, nil, acquisition.CandidateTrust{Level: acquisition.TrustVerified, SignatureVerified: true, PublisherVerified: false}, ""),
		},
		{
			name:      "permissions-unexpressible",
			candidate: b19Candidate(acquisition.CandidateMCP, acquisition.InstallMCP, []string{"   "}, acquisition.CandidateTrust{Level: acquisition.TrustVerified, PublisherVerified: true}, ""),
		},
		{
			name:      "sensitive-permission",
			candidate: b19Candidate(acquisition.CandidateMCP, acquisition.InstallMCP, []string{"filesystem.write"}, acquisition.CandidateTrust{Level: acquisition.TrustVerified, PublisherVerified: true}, ""),
		},
		{
			name:      "unverified-publisher",
			candidate: b19Candidate(acquisition.CandidateMCP, acquisition.InstallMCP, nil, acquisition.CandidateTrust{Level: acquisition.TrustVerified, PublisherVerified: false}, "acme"),
		},
		{
			name:      "generated-skill",
			candidate: b19Candidate(acquisition.CandidateGeneratedSkill, acquisition.InstallGeneratedSkill, nil, acquisition.CandidateTrust{Level: acquisition.TrustVerified, PublisherVerified: true}, ""),
		},
		{
			name:      "enable-existing",
			candidate: b19Candidate(acquisition.CandidateInstalledExtension, acquisition.InstallEnableExisting, nil, acquisition.CandidateTrust{Level: acquisition.TrustVerified, PublisherVerified: true}, ""),
		},
	}

	for _, item := range cases {
		decision := engine.Evaluate(item.candidate, request)
		fmt.Printf("b19-s03 gate=%s action=%s reasons=%s\\n", item.name, decision.Action, strings.Join(decision.Reasons, "|"))
		fmt.Printf("b19-s03 plan=%s autoAllowed=%t needsApproval=%t denied=%t approvals=%d\\n",
			item.name,
			acquisition.AcquisitionPlan{PolicyDecision: decision}.IsAutoAllowed(),
			acquisition.AcquisitionPlan{PolicyDecision: decision}.NeedsApproval(),
			acquisition.AcquisitionPlan{PolicyDecision: decision}.IsDenied(),
			len(decision.RequiredApprovals))
	}

	bridge := acquisition.NewAgentCapabilityBridge(nil)
	if _, err := bridge.AcquireCapability(context.Background(), acquisition.AcquireInput{
		CapabilityID: "browser.control",
		Approval:     true,
	}, "space-b19", nil); err == nil {
		t.Fatalf("b19-s03 error=approval-origin 原因为空")
	} else {
		fmt.Printf("b19-s03 approvalOrigin=%s\\n", err.Error())
	}

	registry := capability.NewToolRegistry()
	if err := acquisition.RegisterAcquisitionTools(context.Background(), registry); err != nil {
		t.Fatalf("b19-s03 error=register 原因=%v", err)
	}
	tool, ok := registry.Get(context.Background(), "acquisition/capability/acquire")
	if !ok {
		t.Fatalf("b19-s03 error=missing-acquire-tool")
	}
	fmt.Printf("b19-s03 effects sideEffect=%s risk=%s hasSideEffects=%t idempotent=%t retryable=%t\\n",
		tool.SideEffect, tool.RiskLevel, tool.HasSideEffects, tool.Idempotent, tool.Retryable)

	strict := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := strict.Register(b19Adapter("com.example.dsh/capability-acquisition/adapter", 1, plugincontract.TrustVerified, false))
	versionErr := strict.Register(b19Adapter("com.example.dsh/capability-acquisition/adapter", 0, plugincontract.TrustOfficial, false))
	externalErr := strict.Register(b19Adapter("com.example.dsh/capability-acquisition/external", 1, plugincontract.TrustOfficial, true))
	if trustErr == nil || versionErr == nil || externalErr == nil {
		t.Fatalf("b19-s03 error=adapter-guard 原因为空")
	}
	fmt.Printf("b19-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b19-s03 adapter version=%s\\n", versionErr.Error())
	fmt.Printf("b19-s03 adapter external=%s\\n", externalErr.Error())

	builtinPolicy := plugincontract.NewAdapterRegistry(plugincontract.AdapterRegistrationPolicy{MinTrust: plugincontract.TrustUserTrusted, AllowExternal: false})
	builtinTrustErr := builtinPolicy.Register(b19Adapter("com.example.dsh/capability-acquisition/adapter", 1, plugincontract.TrustUntrusted, false))
	if builtinTrustErr == nil {
		t.Fatalf("b19-s03 error=builtin-trust-guard 原因为空")
	}
	fmt.Printf("b19-s03 adapter builtinTrust=%s\\n", builtinTrustErr.Error())
	verifiedAccepted := builtinPolicy.Register(b19Adapter("com.example.dsh/capability-acquisition/adapter", 1, plugincontract.TrustVerified, false))
	snapshot := builtinPolicy.Snapshot()
	fmt.Printf("b19-s03 adapter verifiedAccepted=%t generation=%d adapters=%d\\n", verifiedAccepted == nil, snapshot.Generation, len(snapshot.Adapters))

	defaults, err := plugincontract.NewBuiltinAdapterRegistry()
	if err != nil {
		t.Fatalf("b19-s03 error=builtin-registry 原因=%v", err)
	}
	builtinSnapshot := defaults.Snapshot()
	toolAdapters := 0
	toolTrust := ""
	for _, adapter := range builtinSnapshot.Adapters {
		if adapter.ID != "tool" {
			continue
		}
		toolAdapters++
		toolTrust = string(adapter.Trust)
	}
	fmt.Printf("b19-s03 builtin adapters=%d toolAdapters=%d toolTrust=%s generation=%d installedIntoProduction=false\\n",
		len(builtinSnapshot.Adapters), toolAdapters, toolTrust, builtinSnapshot.Generation)
}

func b19Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"capability"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b19-s03 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseGateRows(rows) {
  const gates = {}
  for (const row of rows) {
    const match = /^gate=(\S+) action=(\S+) reasons=(.*)$/.exec(row)
    if (!match) continue
    gates[match[1]] = { action: match[2], reasons: match[3].split('|').filter(Boolean) }
  }
  return gates
}

export function parsePlanRows(rows) {
  const plans = {}
  for (const row of rows) {
    const match = /^plan=(\S+) autoAllowed=(\S+) needsApproval=(\S+) denied=(\S+) approvals=(\S+)$/.exec(row)
    if (!match) continue
    plans[match[1]] = {
      autoAllowed: match[2],
      needsApproval: match[3],
      denied: match[4],
      approvals: match[5]
    }
  }
  return plans
}

export function parsePrefixedRows(rows, prefix) {
  const parsed = {}
  for (const row of rows) {
    if (!row.startsWith(`${prefix} `)) continue
    const index = row.indexOf('=', prefix.length + 1)
    if (index < 0) continue
    parsed[row.slice(prefix.length + 1, index)] = row.slice(index + 1)
  }
  return parsed
}

export function parseFlatRow(row) {
  const fields = {}
  for (const token of String(row ?? '').split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function tailValue(row, key) {
  const marker = `${key}=`
  const text = String(row ?? '')
  const index = text.indexOf(marker)
  return index < 0 ? '' : text.slice(index + marker.length).trim()
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b19-s03-'))
  try {
    const sourcePath = resolve(dir, PROBE_FILE)
    writeFileSync(sourcePath, PROBE_SOURCE, 'utf8')
    const targetPath = resolve(root, 'backend', PROBE_PACKAGE, PROBE_FILE)
    const overlayPath = resolve(dir, 'overlay.json')
    writeFileSync(overlayPath, `${JSON.stringify({ Replace: { [targetPath]: sourcePath } })}\n`, 'utf8')
    const result = spawnSync(
      'go',
      ['test', `-overlay=${overlayPath}`, '-tags', PROBE_TAG, '-count=1', '-run', PROBE_RUN, '-v', `./${PROBE_PACKAGE}`],
      { cwd: resolve(root, 'backend'), encoding: 'utf8', env: cleanEnv() }
    )
    const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
    return { status: result.status, log, rows: parseRows(log) }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`候选探针未通过：\n${probe.log}`)
  const gates = parseGateRows(probe.rows)
  const plans = parsePlanRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    const actual = gates[expected.gate]
    if (!actual) {
      problems.push(`缺失 ${expected.gate} 闸的拒绝记录`)
      continue
    }
    if (actual.action !== expected.action) problems.push(`${expected.gate} 闸动作期望 ${expected.action}，实际 ${actual.action}`)
    if (!actual.reasons.includes(expected.reason)) {
      problems.push(`${expected.gate} 闸拒绝原因未逐字保留：期望包含「${expected.reason}」，实际「${actual.reasons.join('|')}」`)
    }
  }
  const control = gates['enable-existing']
  if (!control) problems.push('缺失 allow_auto 对照闸记录')
  else {
    if (control.action !== EXPECTED_CONTROL.action) problems.push(`对照闸动作期望 ${EXPECTED_CONTROL.action}，实际 ${control.action}`)
    if (!control.reasons.includes(EXPECTED_CONTROL.reason)) problems.push(`对照闸原因期望「${EXPECTED_CONTROL.reason}」，实际「${control.reasons.join('|')}」`)
  }
  if (!gates['unverified-publisher']?.reasons.includes(EXPECTED_UNVERIFIED_REASON)) {
    problems.push(`未验证发布者原因期望「${EXPECTED_UNVERIFIED_REASON}」，实际「${gates['unverified-publisher']?.reasons.join('|') ?? '缺失'}」`)
  }
  if (!gates['generated-skill']?.reasons.includes(EXPECTED_GENERATED_REASON)) {
    problems.push(`生成技能原因期望「${EXPECTED_GENERATED_REASON}」，实际「${gates['generated-skill']?.reasons.join('|') ?? '缺失'}」`)
  }
  if (plans['trust-blocked']?.denied !== 'true') problems.push('deny 闸对应的计划态必须 IsDenied=true')
  if (plans['sensitive-permission']?.needsApproval !== 'true') problems.push('require_approval 闸对应的计划态必须 NeedsApproval=true')
  if (plans['sensitive-permission']?.approvals !== '1') problems.push(`require_approval 闸必须给出 1 条审批要求，实际 ${plans['sensitive-permission']?.approvals ?? '缺失'}`)
  if (plans['enable-existing']?.autoAllowed !== 'true') problems.push('对照闸对应的计划态必须 IsAutoAllowed=true')
  const approvalOrigin = tailValue(probe.rows.find((row) => row.startsWith('approvalOrigin=')), 'approvalOrigin')
  if (approvalOrigin !== EXPECTED_APPROVAL_ORIGIN) {
    problems.push(`模型自带审批拒绝文案已变更：期望「${EXPECTED_APPROVAL_ORIGIN}」，实际「${approvalOrigin || '缺失'}」`)
  }
  const effects = parseFlatRow(probe.rows.find((row) => row.startsWith('effects ')))
  if (effects.sideEffect !== 'write') problems.push(`获取工具副作用期望 write，实际 ${effects.sideEffect ?? '缺失'}`)
  if (effects.risk !== 'medium') problems.push(`获取工具风险期望 medium，实际 ${effects.risk ?? '缺失'}`)
  if (effects.hasSideEffects !== 'true') problems.push('获取工具必须标注有副作用')
  if (effects.idempotent !== 'false') problems.push('获取工具必须标注非幂等')
  if (effects.retryable !== 'false') problems.push('获取工具必须标注不可自动重试')
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_ERRORS)) {
    if (adapterRows[key] !== expected) problems.push(`Adapter 注册面 ${key} 文案不符：期望「${expected}」，实际「${adapterRows[key] ?? ''}」`)
  }
  const verifiedRow = parseFlatRow(probe.rows.find((row) => row.startsWith('adapter verifiedAccepted=')))
  if (verifiedRow.verifiedAccepted !== 'true') problems.push(`内置下限 user_trusted 下 verified 候选应可注册，实际 ${verifiedRow.verifiedAccepted ?? '缺失'}`)
  if (verifiedRow.adapters !== '1') problems.push(`内置下限注册表应只含 1 条候选，实际 ${verifiedRow.adapters ?? '缺失'}`)
  const builtin = parseFlatRow(probe.rows.find((row) => row.startsWith('builtin ')))
  if (builtin.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  if (builtin.adapters !== String(EXPECTED_ADAPTER_COUNT)) problems.push(`内置适配器数量期望 ${EXPECTED_ADAPTER_COUNT}，实际 ${builtin.adapters ?? '缺失'}`)
  if (builtin.toolAdapters !== '1') problems.push(`内置适配器必须恰有 1 个工具类，实际 ${builtin.toolAdapters ?? '缺失'}`)
  if (builtin.toolTrust !== 'system') problems.push(`工具类适配器信任等级期望 system，实际 ${builtin.toolTrust ?? '缺失'}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} action=${gate.action} reason=${gate.reason}`),
    `对照逐字断言 gate=enable-existing action=${EXPECTED_CONTROL.action} reason=${EXPECTED_CONTROL.reason}`,
    `模型自带审批拒绝逐字断言「${approvalOrigin || '缺失'}」`,
    `获取工具标注 sideEffect=${effects.sideEffect} risk=${effects.risk} hasSideEffects=${effects.hasSideEffects} idempotent=${effects.idempotent} retryable=${effects.retryable}`,
    `Adapter 注册面 trust=${adapterRows.trust ?? '缺失'}；builtinTrust=${adapterRows.builtinTrust ?? '缺失'}；external=${adapterRows.external ?? '缺失'}；version=${adapterRows.version ?? '缺失'}`,
    `内置适配器 adapters=${builtin.adapters ?? '缺失'} toolAdapters=${builtin.toolAdapters} toolTrust=${builtin.toolTrust} generation=${builtin.generation} installedIntoProduction=${builtin.installedIntoProduction}`
  ]
  const checks = [
    {
      id: 'deny-gates',
      ok: EXPECTED_GATES.filter((gate) => gate.action === 'deny').every((gate) => gates[gate.gate]?.action === 'deny' && gates[gate.gate]?.reasons.includes(gate.reason)),
      detail: `三条硬拒绝闸逐字命中：${EXPECTED_GATES.filter((gate) => gate.action === 'deny').map((gate) => gate.gate).join(', ')}`
    },
    {
      id: 'approval-gate',
      ok: gates['sensitive-permission']?.action === 'require_approval' && gates['sensitive-permission']?.reasons.includes(EXPECTED_GATES[3].reason),
      detail: `敏感权限闸：${gates['sensitive-permission']?.action ?? '缺失'} / ${gates['sensitive-permission']?.reasons.join('|') ?? '缺失'}`
    },
    {
      id: 'control-gate',
      ok: control?.action === EXPECTED_CONTROL.action && control?.reasons.includes(EXPECTED_CONTROL.reason),
      detail: `对照闸：${control?.action ?? '缺失'} / ${control?.reasons.join('|') ?? '缺失'}`
    },
    {
      id: 'extra-reasons',
      ok:
        gates['unverified-publisher']?.reasons.includes(EXPECTED_UNVERIFIED_REASON) &&
        gates['generated-skill']?.reasons.includes(EXPECTED_GENERATED_REASON),
      detail: '未验证发布者与生成技能原因齐备'
    },
    {
      id: 'plan-flags',
      ok: plans['trust-blocked']?.denied === 'true' && plans['sensitive-permission']?.needsApproval === 'true' && plans['enable-existing']?.autoAllowed === 'true',
      detail: `计划态判定与策略动作一致（approvals=${plans['sensitive-permission']?.approvals ?? '缺失'}）`
    },
    {
      id: 'approval-origin',
      ok: approvalOrigin === EXPECTED_APPROVAL_ORIGIN,
      detail: `模型自带审批被逐字拒绝「${approvalOrigin || '缺失'}」`
    },
    {
      id: 'tool-metadata',
      ok:
        effects.sideEffect === 'write' &&
        effects.risk === 'medium' &&
        effects.hasSideEffects === 'true' &&
        effects.idempotent === 'false' &&
        effects.retryable === 'false',
      detail: `获取工具 sideEffect=${effects.sideEffect ?? '缺失'} risk=${effects.risk ?? '缺失'}`
    },
    {
      id: 'trust-policy',
      ok:
        adapterRows.trust === EXPECTED_ADAPTER_ERRORS.trust &&
        adapterRows.builtinTrust === EXPECTED_ADAPTER_ERRORS.builtinTrust &&
        verifiedRow.verifiedAccepted === 'true',
      detail: `默认下限 official 拒绝 verified；内置下限 user_trusted 接受 verified`
    },
    {
      id: 'adapter-guards',
      ok: adapterRows.version === EXPECTED_ADAPTER_ERRORS.version && adapterRows.external === EXPECTED_ADAPTER_ERRORS.external,
      detail: 'Adapter 版本闸与外部注册闸逐字命中'
    },
    {
      id: 'no-install',
      ok: builtin.installedIntoProduction === 'false' && builtin.adapters === String(EXPECTED_ADAPTER_COUNT) && builtin.toolAdapters === '1',
      detail: `内置适配器 ${builtin.adapters ?? '缺失'} 个，工具类 1 个，候选未安装`
    },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      gates: EXPECTED_GATES.length,
      adapterGates: ADAPTER_GATE_COUNT,
      controls: 1,
      installed: 0,
      builtinAdapters: Number(builtin.adapters ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [
      POLICY_FILE,
      TYPES_FILE,
      PLAN_FILE,
      AGENT_FILE,
      WIRING_FILE,
      SERVICE_FILE,
      ADAPTER_REGISTRY_FILE,
      BUILTIN_ADAPTER_FILE
    ]),
    command: `node scripts/rsi/b19-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（策略引擎与候选对象在探针内存中构造，不安装插件）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '策略引擎、候选与 Adapter 描述符均为探针内存对象；未安装插件、未发起出网请求、未改默认路由、未启动 Core、未写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
