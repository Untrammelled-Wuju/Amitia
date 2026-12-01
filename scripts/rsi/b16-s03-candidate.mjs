import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B16-S03'

export const PIPELINE_FILE = 'backend/internal/extension/kernel/execution/pipeline.go'
export const PERMISSION_GATE_FILE = 'backend/internal/extension/kernel/execution/permission_gate.go'
export const SCOPE_GATE_FILE = 'backend/internal/extension/kernel/execution/scope_gate.go'
export const AVAILABILITY_GATE_FILE = 'backend/internal/extension/kernel/execution/availability_gate.go'
export const INVOCATION_VALIDATOR_FILE = 'backend/internal/extension/kernel/execution/invocation_validator.go'
export const INPUT_VALIDATOR_FILE = 'backend/internal/extension/kernel/execution/input_validator.go'
export const ADAPTER_REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const BUILTIN_ADAPTER_FILE = 'backend/internal/extension/kernel/plugincontract/builtin_adapters.go'
export const EXECUTOR_FILE = 'backend/internal/extension/kernel/capability/executor.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/execution'
export const PROBE_TAG = 'rsi_b16'
export const PROBE_RUN = 'TestB16CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b16_candidate_probe_test.go'

export const EXPECTED_GATES = [
  { gate: 'invocation', detail: 'invocation_id is required' },
  { gate: 'availability', detail: 'tool not executable' },
  { gate: 'scope', detail: 'scope denied: scope manager not configured' },
  { gate: 'permission', detail: 'permission denied: subject=/' }
]

export const EXPECTED_APPROVAL = 'approval required but approval gate not configured'
export const EXPECTED_CONTROL_CODE = 'internal_error'
export const EXPECTED_CONTROL_MESSAGE = 'no dispatcher configured'

export const EXPECTED_ADAPTER_ERRORS = {
  trust: 'plugincontract: adapter trust insufficient: got verified, need official',
  version: 'plugincontract: invalid adapter: contract version must be positive',
  external: 'plugincontract: external adapter registration disabled: com.example.dsh/tool-executor/external',
  builtinTrust: 'plugincontract: adapter trust insufficient: got untrusted, need user_trusted'
}

export const ADAPTER_GATE_COUNT = 3

export const SOURCE_GUARDS = [
  {
    file: PIPELINE_FILE,
    patterns: [
      'if p.InvocationValidator != nil {',
      'if p.AvailabilityGate != nil {',
      'Message: "tool not executable",',
      'if p.ScopeGate != nil {',
      'if p.PermissionGate != nil {',
      'Message:  permissionEvaluationMessage(evaluation),',
      'Message:  "approval required but approval gate not configured",'
    ],
    why: '执行面四道闸与审批闸必须由 pipeline 依序调用，缺一闸即候选可越权执行'
  },
  {
    file: PERMISSION_GATE_FILE,
    patterns: ['func (g *PermissionGate) EvaluateDetailed(', 'if g.OnEvaluate != nil {', 'if g.Broker == nil {', 'return PermissionGateEvaluation{Decision: PermissionDeny}'],
    why: '权限闸的求值入口、外置判定与 fail-closed 缺省必须同时存在'
  },
  {
    file: SCOPE_GATE_FILE,
    patterns: ['return fmt.Errorf("scope denied: scope manager not configured")', 'return fmt.Errorf("scope denied: %v", decision.Reasons)'],
    why: 'Scope 闸的拒绝文案是逐字断言对象，不得包装或改写'
  },
  {
    file: AVAILABILITY_GATE_FILE,
    patterns: ['func (g *AvailabilityGate) Evaluate(', 'return g.evaluator.Evaluate(ctx, tool, inv)'],
    why: '可用性闸必须委派给 capability 的求值器，不得自行放行'
  },
  {
    file: INVOCATION_VALIDATOR_FILE,
    patterns: ['return fmt.Errorf("invocation_id is required")', 'return fmt.Errorf("space_id is required")', 'return fmt.Errorf("invocation trace_id is required")'],
    why: '调用校验闸的拒绝文案是逐字断言对象，不得压成固定文案'
  },
  {
    file: INPUT_VALIDATOR_FILE,
    patterns: ['func (v *InputValidator) Validate(ctx context.Context, tool capability.ToolDefinition, input json.RawMessage) error', 'Kind:   "invalid_json"', 'Kind:   "instance_mismatch"'],
    why: '输入闸必须区分非法 JSON 与实例不匹配，才可对候选输入做逐字拒绝'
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
  },
  {
    file: EXECUTOR_FILE,
    patterns: ['type ToolExecutor interface {', '"tool is not executable"', '"no adapter registry configured"'],
    why: '执行器侧的可用性拒绝与无适配器拒绝文案必须仍在盘，执行面才没有第二条放行口'
  }
]

export const ABSENT_GUARDS = [
  {
    file: PIPELINE_FILE,
    patterns: ['p.PermissionGate == nil {', 'decision := PermissionAllow'],
    why: '执行面不得出现「权限闸缺失即放行」的写法，也不得硬编码放行决策'
  },
  {
    file: PERMISSION_GATE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '权限闸只做判定，不得落盘或起外部进程'
  },
  {
    file: SCOPE_GATE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: 'Scope 闸不得落盘、起进程或直连存储，判定必须只依赖 ScopeManager'
  },
  {
    file: BUILTIN_ADAPTER_FILE,
    patterns: ['TrustUntrusted', 'AllowExternal:   true', 'AllowExternal:true'],
    why: '内置适配器不得把信任下限放到 untrusted，也不得默认放开外部注册'
  }
]

export const EVIDENCE_ROWS = [
  '调用校验闸逐字拒绝空请求「invocation_id is required」，非空但缺 space_id 时拒绝「space_id is required」',
  '可用性闸拒绝不可执行的候选，pipeline 侧逐字拒绝「tool not executable」',
  'Scope 闸无 ScopeManager 时逐字拒绝「scope denied: scope manager not configured」，不缺省放行',
  '权限闸无 Broker 且无外置判定时 fail-closed 为 deny，pipeline 侧逐字拒绝「permission denied: subject=/」',
  '需要审批而无审批闸时逐字拒绝「approval required but approval gate not configured」，不得降级执行',
  '四道闸的拒绝原因逐字保留，未包装、未截断、未改写成固定文案',
  '对照组：放行时 pipeline 继续走到派发并因未配置派发器报「no dispatcher configured」，证明前述拒绝由闸门产生而非管线失效',
  'Adapter 注册面三闸逐字拒绝：信任不足、契约版本非正、外部适配器注册被关闭',
  '默认策略要求 official 信任，内置注册表下限为 user_trusted，verified 候选在两种策略下行为不同且均逐字可证',
  '候选未安装：全部为探针内存对象，未写入生产注册表、未改默认路由'
]

const PROBE_SOURCE = `//go:build rsi_b16

package execution_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

type b16Availability struct {
	executable bool
}

func (e b16Availability) Evaluate(ctx context.Context, tool capability.ToolDefinition, invocation capability.ToolInvocationContext) capability.AvailabilityResult {
	if !e.executable {
		return capability.AvailabilityResult{
			Visible:    true,
			Executable: false,
			Reasons:    []capability.AvailabilityReason{capability.ReasonPermissionMissing},
		}
	}
	return capability.AvailabilityResult{Visible: true, Executable: true}
}

func b16Tool() capability.ToolDefinition {
	return capability.ToolDefinition{
		ID:          "tool.invoke",
		ModelName:   "tool_invoke",
		Name:        "tool_invoke",
		Enabled:     true,
		InputSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		TimeoutMS:   2000,
	}
}

func b16Invocation() capability.ToolInvocationContext {
	return capability.ToolInvocationContext{
		InvocationID: "inv-b16-gate",
		SpaceID:      "space-b16",
		Source:       capability.InvocationSourceModel,
	}
}

func b16Request() execution.ToolExecutionRequest {
	return execution.ToolExecutionRequest{
		ToolID:     capability.CapabilityID("tool.invoke"),
		Input:      json.RawMessage("{}"),
		Invocation: b16Invocation(),
	}
}

func b16Pipeline(t *testing.T, executable bool, decide func() execution.PermissionDecision) *execution.ExecutionPipeline {
	t.Helper()
	tool := b16Tool()
	gate := execution.NewPermissionGate()
	if decide != nil {
		gate.OnEvaluate = func(ctx context.Context, definition capability.ToolDefinition, inv capability.ToolInvocationContext) execution.PermissionDecision {
			return decide()
		}
	}
	return &execution.ExecutionPipeline{
		InvocationValidator: execution.NewInvocationValidator(),
		InputValidator:      execution.NewInputValidator(),
		AvailabilityGate:    execution.NewAvailabilityGate(b16Availability{executable: executable}),
		PermissionGate:      gate,
		TimeoutCtrl:         execution.NewTimeoutController(5 * time.Second),
		ToolResolver: func(ctx context.Context, toolID string) (capability.ToolDefinition, error) {
			return tool, nil
		},
	}
}

func b16ResultRow(result capability.UnifiedToolResult) (string, string) {
	if result.Error == nil {
		return "", ""
	}
	return result.Error.Code, result.Error.Message
}

func b16Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"tool"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}

func TestB16CandidateProbe(t *testing.T) {
	ctx := context.Background()
	tool := b16Tool()
	inv := b16Invocation()

	validator := execution.NewInvocationValidator()
	fmt.Printf("b16-s03 gate=invocation detail=%s\\n", validator.Validate(ctx, execution.ToolExecutionRequest{}).Error())
	fmt.Printf("b16-s03 gate=invocation-space detail=%s\\n", validator.Validate(ctx, execution.ToolExecutionRequest{
		ToolID:     capability.CapabilityID("tool.invoke"),
		Input:      json.RawMessage("{}"),
		Invocation: capability.ToolInvocationContext{InvocationID: "inv-b16-space", Source: capability.InvocationSourceModel},
	}).Error())

	availabilityGate := execution.NewAvailabilityGate(b16Availability{executable: false})
	gateResult := availabilityGate.Evaluate(ctx, tool, inv)
	availabilityResult := b16Pipeline(t, false, nil).Execute(ctx, b16Request())
	availabilityCode, availabilityMessage := b16ResultRow(availabilityResult)
	fmt.Printf("b16-s03 gate=availability detail=%s gateExecutable=%t code=%s\\n", availabilityMessage, gateResult.Executable, availabilityCode)

	scopeGate := execution.NewScopeGate()
	fmt.Printf("b16-s03 gate=scope detail=%s\\n", scopeGate.Evaluate(ctx, tool, inv).Error())

	permission := b16Pipeline(t, true, func() execution.PermissionDecision { return execution.PermissionDeny }).Execute(ctx, b16Request())
	permissionCode, permissionMessage := b16ResultRow(permission)
	fmt.Printf("b16-s03 gate=permission detail=%s code=%s\\n", permissionMessage, permissionCode)

	approval := b16Pipeline(t, true, func() execution.PermissionDecision { return execution.PermissionRequireApproval }).Execute(ctx, b16Request())
	approvalCode, approvalMessage := b16ResultRow(approval)
	fmt.Printf("b16-s03 gate=approval detail=%s code=%s\\n", approvalMessage, approvalCode)

	control := b16Pipeline(t, true, func() execution.PermissionDecision { return execution.PermissionAllow }).Execute(ctx, b16Request())
	controlCode, controlMessage := b16ResultRow(control)
	fmt.Printf("b16-s03 control status=%s code=%s message=%s\\n", control.Status, controlCode, controlMessage)

	strict := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := strict.Register(b16Adapter("com.example.dsh/tool-executor/adapter", 1, plugincontract.TrustVerified, false))
	versionErr := strict.Register(b16Adapter("com.example.dsh/tool-executor/adapter", 0, plugincontract.TrustOfficial, false))
	externalErr := strict.Register(b16Adapter("com.example.dsh/tool-executor/external", 1, plugincontract.TrustOfficial, true))
	if trustErr == nil || versionErr == nil || externalErr == nil {
		t.Fatalf("b16-s03 error=adapter-guard 原因为空")
	}
	fmt.Printf("b16-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b16-s03 adapter version=%s\\n", versionErr.Error())
	fmt.Printf("b16-s03 adapter external=%s\\n", externalErr.Error())

	builtinPolicy := plugincontract.NewAdapterRegistry(plugincontract.AdapterRegistrationPolicy{MinTrust: plugincontract.TrustUserTrusted, AllowExternal: false})
	builtinTrustErr := builtinPolicy.Register(b16Adapter("com.example.dsh/tool-executor/adapter", 1, plugincontract.TrustUntrusted, false))
	if builtinTrustErr == nil {
		t.Fatalf("b16-s03 error=builtin-trust-guard 原因为空")
	}
	fmt.Printf("b16-s03 adapter builtinTrust=%s\\n", builtinTrustErr.Error())
	verifiedAccepted := builtinPolicy.Register(b16Adapter("com.example.dsh/tool-executor/adapter", 1, plugincontract.TrustVerified, false))
	snapshot := builtinPolicy.Snapshot()
	fmt.Printf("b16-s03 adapter verifiedAccepted=%t generation=%d adapters=%d\\n", verifiedAccepted == nil, snapshot.Generation, len(snapshot.Adapters))

	defaults, err := plugincontract.NewBuiltinAdapterRegistry()
	if err != nil {
		t.Fatalf("b16-s03 error=builtin-registry 原因=%v", err)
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
	fmt.Printf("b16-s03 builtin adapters=%d toolAdapters=%d toolTrust=%s generation=%d installedIntoProduction=false\\n",
		len(builtinSnapshot.Adapters), toolAdapters, toolTrust, builtinSnapshot.Generation)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b16-s03 ') {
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
    const match = /^gate=(\S+) detail=(.*?)(?: gateExecutable=(\S+))?(?: code=(\S+))?$/.exec(row)
    if (!match) continue
    gates[match[1]] = { detail: match[2], extra: match[3] ?? '', code: match[4] ?? '' }
  }
  return gates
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

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b16-s03-'))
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
  for (const expected of EXPECTED_GATES) {
    const actual = gates[expected.gate]
    if (!actual) {
      problems.push(`缺失 ${expected.gate} 闸的拒绝记录`)
      continue
    }
    if (actual.detail !== expected.detail) {
      problems.push(`${expected.gate} 闸拒绝原因未逐字保留：期望「${expected.detail}」，实际「${actual.detail}」`)
    }
  }
  if (gates.availability?.extra !== 'false') problems.push(`可用性闸的求值结果必须为不可执行，实际 ${gates.availability?.extra ?? '缺失'}`)
  if (gates['invocation-space']?.detail !== 'space_id is required') {
    problems.push(`调用校验闸缺 space_id 时拒绝文案不符：实际「${gates['invocation-space']?.detail ?? '缺失'}」`)
  }
  if (gates.permission?.code !== 'permission_denied') problems.push(`权限闸拒绝码期望 permission_denied，实际 ${gates.permission?.code ?? '缺失'}`)
  if (gates.approval?.detail !== EXPECTED_APPROVAL) {
    problems.push(`审批闸拒绝文案不符：期望「${EXPECTED_APPROVAL}」，实际「${gates.approval?.detail ?? '缺失'}」`)
  }
  if (gates.approval?.code !== 'permission_denied') problems.push(`审批闸拒绝码期望 permission_denied，实际 ${gates.approval?.code ?? '缺失'}`)
  const control = parseFlatRow(probe.rows.find((row) => row.startsWith('control ')))
  if (control.status !== 'failed') problems.push(`对照组必须失败于派发缺失，实际 status=${control.status ?? '缺失'}`)
  if (control.code !== EXPECTED_CONTROL_CODE) problems.push(`对照组拒绝码期望 ${EXPECTED_CONTROL_CODE}，实际 ${control.code ?? '缺失'}`)
  const controlMessage = probe.rows.find((row) => row.startsWith('control '))?.split(' message=')[1] ?? ''
  if (controlMessage !== EXPECTED_CONTROL_MESSAGE) {
    problems.push(`对照组拒绝文案期望「${EXPECTED_CONTROL_MESSAGE}」，实际「${controlMessage || '缺失'}」`)
  }
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_ERRORS)) {
    if (adapterRows[key] !== expected) problems.push(`Adapter 注册面 ${key} 文案不符：期望「${expected}」，实际「${adapterRows[key] ?? ''}」`)
  }
  const verifiedRow = parseFlatRow(probe.rows.find((row) => row.startsWith('adapter verifiedAccepted=')))
  if (verifiedRow.verifiedAccepted !== 'true') problems.push(`内置下限 user_trusted 下 verified 候选应可注册，实际 ${verifiedRow.verifiedAccepted ?? '缺失'}`)
  if (verifiedRow.adapters !== '1') problems.push(`内置下限注册表应只含 1 条候选，实际 ${verifiedRow.adapters ?? '缺失'}`)
  const builtin = parseFlatRow(probe.rows.find((row) => row.startsWith('builtin ')))
  if (builtin.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  if (builtin.toolAdapters !== '1') problems.push(`内置适配器必须恰有 1 个工具类，实际 ${builtin.toolAdapters ?? '缺失'}`)
  if (builtin.toolTrust !== 'system') problems.push(`工具类适配器信任等级期望 system，实际 ${builtin.toolTrust ?? '缺失'}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    `逐字断言 gate=approval detail=${EXPECTED_APPROVAL}`,
    `逐字断言 gate=invocation-space detail=space_id is required`,
    `对照组 control status=${control.status} code=${control.code} message=${controlMessage || '缺失'}`,
    `Adapter 注册面 trust=${adapterRows.trust ?? '缺失'}；builtinTrust=${adapterRows.builtinTrust ?? '缺失'}；external=${adapterRows.external ?? '缺失'}；version=${adapterRows.version ?? '缺失'}`,
    `内置适配器 adapters=${builtin.adapters ?? '缺失'} toolAdapters=${builtin.toolAdapters} toolTrust=${builtin.toolTrust} generation=${builtin.generation} installedIntoProduction=${builtin.installedIntoProduction}`
  ]
  const checks = [
    { id: 'invocation-gate', ok: gates.invocation?.detail === EXPECTED_GATES[0].detail, detail: `调用校验闸：${gates.invocation?.detail ?? '缺失'}` },
    {
      id: 'availability-gate',
      ok: gates.availability?.detail === EXPECTED_GATES[1].detail && gates.availability?.extra === 'false',
      detail: `可用性闸：${gates.availability?.detail ?? '缺失'}（gateExecutable=${gates.availability?.extra ?? '缺失'}）`
    },
    { id: 'scope-gate', ok: gates.scope?.detail === EXPECTED_GATES[2].detail, detail: `Scope 闸：${gates.scope?.detail ?? '缺失'}` },
    {
      id: 'permission-gate',
      ok: gates.permission?.detail === EXPECTED_GATES[3].detail && gates.permission?.code === 'permission_denied',
      detail: `权限闸：${gates.permission?.detail ?? '缺失'}`
    },
    {
      id: 'approval-gate',
      ok: gates.approval?.detail === EXPECTED_APPROVAL && gates.approval?.code === 'permission_denied',
      detail: `审批闸：${gates.approval?.detail ?? '缺失'}`
    },
    {
      id: 'control-gate',
      ok: control.status === 'failed' && control.code === EXPECTED_CONTROL_CODE && controlMessage === EXPECTED_CONTROL_MESSAGE,
      detail: `放行后继续到派发：code=${control.code ?? '缺失'}，管线未失效`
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
      detail: `Adapter 版本闸与外部注册闸逐字命中`
    },
    {
      id: 'no-install',
      ok: builtin.installedIntoProduction === 'false' && builtin.toolAdapters === '1' && builtin.toolTrust === 'system',
      detail: `内置适配器工具类 1 个、信任等级 ${builtin.toolTrust ?? '缺失'}，候选未安装`
    },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      gates: EXPECTED_GATES.length + 1,
      adapterGates: ADAPTER_GATE_COUNT,
      installed: 0,
      builtinAdapters: Number(builtin.adapters ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [
      PIPELINE_FILE,
      PERMISSION_GATE_FILE,
      SCOPE_GATE_FILE,
      AVAILABILITY_GATE_FILE,
      INVOCATION_VALIDATOR_FILE,
      INPUT_VALIDATOR_FILE,
      ADAPTER_REGISTRY_FILE,
      BUILTIN_ADAPTER_FILE,
      EXECUTOR_FILE
    ]),
    command: `node scripts/rsi/b16-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（闸门与候选对象在探针内存中构造，不安装插件）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '执行管线、四道闸与 Adapter 描述符均为探针内存对象；未安装插件、未改默认路由、未启动 Core、未写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
