import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B19-S04'

export const PLANNER_FILE = 'backend/internal/extension/kernel/capability/acquisition/planner.go'
export const PLAN_FILE = 'backend/internal/extension/kernel/capability/acquisition/plan.go'
export const DEPLOYMENT_FILE = 'backend/internal/extension/kernel/capability/acquisition/deployment.go'
export const POLICY_FILE = 'backend/internal/extension/kernel/capability/acquisition/policy.go'
export const RANKING_FILE = 'backend/internal/extension/kernel/capability/acquisition/ranking.go'
export const AGENT_FILE = 'backend/internal/extension/kernel/capability/acquisition/agent.go'
export const WIRING_FILE = 'backend/internal/extension/kernel/capability/acquisition/wiring.go'
export const SERVICE_FILE = 'backend/internal/extension/kernel/capability/acquisition/service.go'
export const CONTAINER_FILE = 'backend/internal/extension/kernel/container_builder.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/capability/acquisition'
export const PROBE_TAG = 'rsi_b19'
export const PROBE_RUN = 'TestB19AcquisitionPlanProbe'
export const PROBE_FILE = 'zz_rsi_b19_plan_probe_test.go'

export const EXPECTED_CAPABILITY = 'browser.control'
export const EXPECTED_APPROVAL_STEPS = 'await_approval>install>enable>reconcile'
export const EXPECTED_AUTO_STEPS = 'install>reconcile'
export const EXPECTED_DENY_WARNING = 'all candidates denied by policy'
export const EXPECTED_NO_CANDIDATE_CODE = 'no_candidate'
export const EXPECTED_NO_COMPATIBLE_CODE = 'no_compatible_candidate'
export const EXPECTED_TOOL_IDS = ['acquisition/capability/find', 'acquisition/capability/acquire']

export const SOURCE_GUARDS = [
  {
    file: PLANNER_FILE,
    patterns: [
      'func NewPlanner(search CandidateSearcher, policy *PolicyEngine, deployment *DeploymentPlanner) *Planner {',
      'func (p *Planner) Plan(ctx context.Context, request AcquisitionRequest) (*AcquisitionPlan, error) {',
      'candidates = deduplicateCandidates(candidates)',
      'candidates = filterCandidatesByCapability(candidates, request.CapabilityID)',
      'ranked := p.rankedCandidates(request, candidates)',
      'plan := p.buildPlan(ctx, request, ranked)'
    ],
    why: '能力获取计划链必须是搜索→去重→能力过滤→排序→计划五段，缺一段即候选可绕过过滤直达计划'
  },
  {
    file: PLANNER_FILE,
    patterns: ['errors.Join(ErrNoCandidate, &AcquisitionError{', 'Message: "no candidate sources found for capability",', 'Message: "no candidate provides capability: " + string(request.CapabilityID),'],
    why: '无候选与无兼容候选必须分别携带 AcquisitionError 代码，调用方可按码处置'
  },
  {
    file: PLANNER_FILE,
    patterns: ['Warnings:       []string{"all candidates denied by policy"},', 'if decision.Action == ActionDeny {', 'Action:      "await_approval",'],
    why: '全部被拒与需审批的步骤必须由计划链显式产出，不得静默返回空计划'
  },
  {
    file: PLAN_FILE,
    patterns: ['func (p AcquisitionPlan) IsAutoAllowed() bool {', 'func (p AcquisitionPlan) NeedsApproval() bool {', 'func (p AcquisitionPlan) IsDenied() bool {'],
    why: '计划态三个判定必须与策略动作一一对应'
  },
  {
    file: DEPLOYMENT_FILE,
    patterns: ['func (p *DeploymentPlanner) PlanTarget(', 'target.Placement = capability.ProviderPlacementCore', 'func deviceFromRuntimeID(runtimeID runtimeidentity.RuntimeID) string {'],
    why: '落地位规划必须有确定的回退语义，计划的目标才可复现'
  },
  {
    file: POLICY_FILE,
    patterns: ['func (e *PolicyEngine) Evaluate(candidate CapabilityCandidate, request AcquisitionRequest) PolicyDecision {'],
    why: '计划链必须调用真实策略引擎，不得内联放行'
  },
  {
    file: RANKING_FILE,
    patterns: ['func RankCandidates('],
    why: '排序入口必须在盘，计划选中的候选才可解释'
  },
  {
    file: AGENT_FILE,
    patterns: ['"untrusted_approval_origin"', 'func (b *AgentCapabilityBridge) AcquireCapability('],
    why: '真实业务入口必须拒绝模型自带审批'
  },
  {
    file: WIRING_FILE,
    patterns: ['func RegisterAcquisitionTools(ctx context.Context, registry *capability.ToolRegistry) error {', 'capability.BuildToolID(capability.ToolSourceAcquisition, "capability", "find")'],
    why: '第二条进程内路径是工具注册面，必须有可枚举的两个工具身份'
  },
  {
    file: SERVICE_FILE,
    patterns: ['func (s *AcquisitionService) FindCapabilities(', 'func (s *AcquisitionService) Acquire('],
    why: '能力获取的两个真实业务方法必须在盘'
  },
  {
    // C01-02 装配拆分后，能力获取构造与工具注册迁入 container_build_acquisition.go。
    file: 'backend/internal/extension/kernel/container_build_acquisition.go',
    patterns: ['acquisition.NewAcquisitionService(acquisition.AcquisitionDependencies{', 'acquisition.RegisterAcquisitionTools(initCtx, toolRegistry)'],
    why: '计划链与工具面必须由容器真实接线，端到端结论才对应生产路径'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '能力获取域无内置 spec，端到端以计划链与工具面作为该域的生产语义'
  }
]

export const ABSENT_GUARDS = [
  {
    file: PLANNER_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: '计划链只做规划，不得落盘、起进程或直连存储'
  },
  {
    file: DEPLOYMENT_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '落地位规划不得落盘或起外部进程'
  },
  {
    file: SPEC_FILE,
    patterns: ['capability.find', 'capability.acquire'],
    why: '能力获取域不得被塞入内置 spec 冒充 Builtin'
  }
]

export const EVIDENCE_ROWS = [
  '第一条进程内路径：Provider 搜索 → 去重 → 能力过滤 → 排序 → 策略 → 计划，全链在测试进程内完成',
  '敏感权限候选产出 4 步计划 await_approval>install>enable>reconcile，IsAutoAllowed=false、NeedsApproval=true',
  '已安装只需启用的候选产出 2 步计划 install>reconcile，IsAutoAllowed=true、NeedsApproval=false',
  '全部候选被策略拒绝时计划态 IsDenied=true、步骤为空、Warnings 逐字为「all candidates denied by policy」',
  '同 ID 候选在去重后只保留首个，计划据此产出 2 步而不是 install/install/enable 的重复步骤',
  '指定 RequestedCandidateID 时计划锁定该候选，不被排序结果改写',
  '无可候选时错误可用 ErrNoCandidate 判定且携带 code=no_candidate，不静默返回空计划',
  '无兼容候选时错误携带 code=no_compatible_candidate，与无候选区分',
  '第二条进程内路径：工具注册面恰好两个工具，身份逐字为 acquisition/capability/find 与 acquire',
  '全程内存实现：未安装插件、未发起出网请求、未启动 Core、未写 backend 目录、未监听任何端口'
]

const PROBE_SOURCE = `//go:build rsi_b19

package acquisition_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
)

type b19Searcher struct {
	candidates []acquisition.CapabilityCandidate
	err        error
}

func (s b19Searcher) Search(ctx context.Context, request acquisition.AcquisitionRequest) ([]acquisition.CapabilityCandidate, error) {
	return s.candidates, s.err
}

func b19PlanCandidate(id string, method acquisition.InstallMethod, permissions []string, trust acquisition.CandidateTrust, caps []capability.CapabilityID) acquisition.CapabilityCandidate {
	return acquisition.CapabilityCandidate{
		ID:           id,
		Kind:         acquisition.CandidateMCP,
		Name:         id,
		Version:      "1.0.0",
		Capabilities: caps,
		Permissions:  permissions,
		Source:       acquisition.CandidateSource{Registry: "local"},
		Trust:        trust,
		Install:      acquisition.CandidateInstallDescriptor{Method: method},
	}
}

func b19PlanRequest() acquisition.AcquisitionRequest {
	return acquisition.AcquisitionRequest{
		CapabilityID: capability.CapabilityID("browser.control"),
		SpaceID:      "space-b19",
	}
}

func b19Planner(candidates []acquisition.CapabilityCandidate) *acquisition.Planner {
	return acquisition.NewPlanner(b19Searcher{candidates: candidates}, acquisition.NewPolicyEngine(), acquisition.NewDeploymentPlanner())
}

func b19Trusted() acquisition.CandidateTrust {
	return acquisition.CandidateTrust{Level: acquisition.TrustVerified, PublisherVerified: true}
}

func b19StepActions(plan *acquisition.AcquisitionPlan) string {
	actions := make([]string, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		actions = append(actions, step.Action)
	}
	return strings.Join(actions, ">")
}

func TestB19AcquisitionPlanProbe(t *testing.T) {
	ctx := context.Background()
	caps := []capability.CapabilityID{capability.CapabilityID("browser.control")}

	approvalPlanner := b19Planner([]acquisition.CapabilityCandidate{
		b19PlanCandidate("candidate.b19/mcp/approve", acquisition.InstallMCP, []string{"filesystem.write"}, b19Trusted(), caps),
	})
	approvalPlan, err := approvalPlanner.Plan(ctx, b19PlanRequest())
	if err != nil {
		t.Fatalf("b19-s04 error=plan-approval 原因=%v", err)
	}
	fmt.Printf("b19-s04 case=plan-approval candidate=%s action=%s steps=%d actions=%s autoAllowed=%t needsApproval=%t denied=%t requiredPermissions=%s\\n",
		approvalPlan.Candidate.ID, approvalPlan.PolicyDecision.Action, len(approvalPlan.Steps), b19StepActions(approvalPlan),
		approvalPlan.IsAutoAllowed(), approvalPlan.NeedsApproval(), approvalPlan.IsDenied(), strings.Join(approvalPlan.RequiredPermissions, ","))

	autoPlanner := b19Planner([]acquisition.CapabilityCandidate{
		b19PlanCandidate("candidate.b19/enable/existing", acquisition.InstallEnableExisting, nil, b19Trusted(), caps),
	})
	autoPlan, err := autoPlanner.Plan(ctx, b19PlanRequest())
	if err != nil {
		t.Fatalf("b19-s04 error=plan-auto 原因=%v", err)
	}
	fmt.Printf("b19-s04 case=plan-auto candidate=%s action=%s steps=%d actions=%s autoAllowed=%t needsApproval=%t denied=%t\\n",
		autoPlan.Candidate.ID, autoPlan.PolicyDecision.Action, len(autoPlan.Steps), b19StepActions(autoPlan),
		autoPlan.IsAutoAllowed(), autoPlan.NeedsApproval(), autoPlan.IsDenied())

	denyPlanner := b19Planner([]acquisition.CapabilityCandidate{
		b19PlanCandidate("candidate.b19/mcp/blocked", acquisition.InstallMCP, nil, acquisition.CandidateTrust{Level: acquisition.TrustBlocked}, caps),
	})
	denyPlan, err := denyPlanner.Plan(ctx, b19PlanRequest())
	if err != nil {
		t.Fatalf("b19-s04 error=plan-deny 原因=%v", err)
	}
	fmt.Printf("b19-s04 case=plan-deny action=%s steps=%d denied=%t warnings=%s\\n",
		denyPlan.PolicyDecision.Action, len(denyPlan.Steps), denyPlan.IsDenied(), strings.Join(denyPlan.Warnings, "|"))

	dedupePlanner := b19Planner([]acquisition.CapabilityCandidate{
		b19PlanCandidate("candidate.b19/dup", acquisition.InstallEnableExisting, nil, b19Trusted(), caps),
		b19PlanCandidate("candidate.b19/dup", acquisition.InstallMCP, nil, b19Trusted(), caps),
	})
	dedupePlan, err := dedupePlanner.Plan(ctx, b19PlanRequest())
	if err != nil {
		t.Fatalf("b19-s04 error=plan-dedupe 原因=%v", err)
	}
	fmt.Printf("b19-s04 case=plan-dedupe candidate=%s steps=%d actions=%s action=%s\\n",
		dedupePlan.Candidate.ID, len(dedupePlan.Steps), b19StepActions(dedupePlan), dedupePlan.PolicyDecision.Action)

	requested := b19PlanRequest()
	requested.RequestedCandidateID = "candidate.b19/enable/second"
	requestedPlanner := b19Planner([]acquisition.CapabilityCandidate{
		b19PlanCandidate("candidate.b19/mcp/first", acquisition.InstallMCP, nil, b19Trusted(), caps),
		b19PlanCandidate("candidate.b19/enable/second", acquisition.InstallEnableExisting, nil, b19Trusted(), caps),
	})
	requestedPlan, err := requestedPlanner.Plan(ctx, requested)
	if err != nil {
		t.Fatalf("b19-s04 error=plan-requested 原因=%v", err)
	}
	fmt.Printf("b19-s04 case=plan-requested candidate=%s steps=%d actions=%s\\n",
		requestedPlan.Candidate.ID, len(requestedPlan.Steps), b19StepActions(requestedPlan))

	emptyPlanner := b19Planner(nil)
	_, emptyErr := emptyPlanner.Plan(ctx, b19PlanRequest())
	emptyCode := ""
	var acquisitionErr *acquisition.AcquisitionError
	if errors.As(emptyErr, &acquisitionErr) {
		emptyCode = acquisitionErr.Code
	}
	fmt.Printf("b19-s04 case=no-candidate sentinel=%t code=%s\\n", errors.Is(emptyErr, acquisition.ErrNoCandidate), emptyCode)

	incompatiblePlanner := b19Planner([]acquisition.CapabilityCandidate{
		b19PlanCandidate("candidate.b19/mcp/other", acquisition.InstallMCP, nil, b19Trusted(), []capability.CapabilityID{capability.CapabilityID("other.capability")}),
	})
	_, incompatibleErr := incompatiblePlanner.Plan(ctx, b19PlanRequest())
	incompatibleCode := ""
	if errors.As(incompatibleErr, &acquisitionErr) {
		incompatibleCode = acquisitionErr.Code
	}
	fmt.Printf("b19-s04 case=no-compatible sentinel=%t code=%s\\n", errors.Is(incompatibleErr, acquisition.ErrNoCompatibleCandidate), incompatibleCode)

	registry := capability.NewToolRegistry()
	if err := acquisition.RegisterAcquisitionTools(ctx, registry); err != nil {
		t.Fatalf("b19-s04 error=register 原因=%v", err)
	}
	ids := make([]string, 0, 2)
	for _, id := range []string{"acquisition/capability/find", "acquisition/capability/acquire"} {
		if _, ok := registry.Get(ctx, id); ok {
			ids = append(ids, id)
		}
	}
	fmt.Printf("b19-s04 case=tools count=%d ids=%s\\n", len(ids), strings.Join(ids, ","))
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b19-s04 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseCaseFields(text) {
  const fields = {}
  let head = String(text ?? '')
  const marker = ' warnings='
  const index = head.indexOf(marker)
  if (index >= 0) {
    fields.warnings = head.slice(index + marker.length).trim()
    head = head.slice(0, index)
  }
  const pattern = /([A-Za-z][A-Za-z0-9]*)=(\S+)/g
  let hit = pattern.exec(head)
  while (hit) {
    fields[hit[1]] = hit[2]
    hit = pattern.exec(head)
  }
  return fields
}

export function caseRows(rows) {
  const parsed = {}
  for (const row of rows) {
    const match = /^case=(\S+) (.*)$/.exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseFields(match[2])
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b19-s04-'))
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

export function planOrder(root) {
  const text = readFileSync(resolve(root, PLANNER_FILE), 'utf8')
  const plan = text.slice(text.indexOf('func (p *Planner) Plan('))
  const indexOf = (needle) => plan.indexOf(needle)
  return {
    dedupeBeforeCapability: indexOf('deduplicateCandidates(') >= 0 && indexOf('deduplicateCandidates(') < indexOf('filterCandidatesByCapability('),
    capabilityBeforeRank: indexOf('filterCandidatesByCapability(') < indexOf('rankedCandidates('),
    rankBeforePlan: indexOf('rankedCandidates(') < indexOf('buildPlan(')
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const approval = cases['plan-approval'] ?? {}
  const auto = cases['plan-auto'] ?? {}
  const deny = cases['plan-deny'] ?? {}
  const dedupe = cases['plan-dedupe'] ?? {}
  const requested = cases['plan-requested'] ?? {}
  const noCandidate = cases['no-candidate'] ?? {}
  const noCompatible = cases['no-compatible'] ?? {}
  const tools = cases.tools ?? {}

  if (approval.action !== 'require_approval') problems.push(`敏感权限候选期望 action=require_approval，实际 ${approval.action ?? '缺失'}`)
  if (approval.steps !== '4') problems.push(`敏感权限候选期望 4 步，实际 ${approval.steps ?? '缺失'}`)
  if (approval.actions !== EXPECTED_APPROVAL_STEPS) problems.push(`敏感权限候选步骤期望 ${EXPECTED_APPROVAL_STEPS}，实际 ${approval.actions ?? '缺失'}`)
  if (approval.autoAllowed !== 'false') problems.push('敏感权限候选不得 IsAutoAllowed=true')
  if (approval.needsApproval !== 'true') problems.push('敏感权限候选必须 NeedsApproval=true')
  if (!String(approval.requiredPermissions ?? '').includes('filesystem.write')) problems.push('敏感权限候选必须把 filesystem.write 带进所需权限')

  if (auto.action !== 'allow_auto') problems.push(`已安装候选期望 action=allow_auto，实际 ${auto.action ?? '缺失'}`)
  if (auto.steps !== '2') problems.push(`已安装候选期望 2 步，实际 ${auto.steps ?? '缺失'}`)
  if (auto.actions !== EXPECTED_AUTO_STEPS) problems.push(`已安装候选步骤期望 ${EXPECTED_AUTO_STEPS}，实际 ${auto.actions ?? '缺失'}`)
  if (auto.autoAllowed !== 'true') problems.push('已安装候选必须 IsAutoAllowed=true')
  if (auto.needsApproval !== 'false') problems.push('已安装候选不得 NeedsApproval=true')

  if (deny.action !== 'deny') problems.push(`全部被拒期望 action=deny，实际 ${deny.action ?? '缺失'}`)
  if (deny.steps !== '0') problems.push(`全部被拒不得产出步骤，实际 ${deny.steps ?? '缺失'}`)
  if (deny.warnings !== EXPECTED_DENY_WARNING) problems.push(`全部被拒警告期望「${EXPECTED_DENY_WARNING}」，实际「${deny.warnings ?? '缺失'}」`)
  if (deny.denied !== 'true') problems.push('全部被拒必须 IsDenied=true')

  if (dedupe.candidate !== 'candidate.b19/dup') problems.push(`去重后候选期望 candidate.b19/dup，实际 ${dedupe.candidate ?? '缺失'}`)
  if (dedupe.steps !== '2') problems.push(`去重后应保留首个候选的 2 步计划，实际 ${dedupe.steps ?? '缺失'}`)
  if (dedupe.actions !== EXPECTED_AUTO_STEPS) problems.push(`去重后步骤期望 ${EXPECTED_AUTO_STEPS}，实际 ${dedupe.actions ?? '缺失'}`)

  if (requested.candidate !== 'candidate.b19/enable/second') problems.push(`指定候选未被锁定，实际 ${requested.candidate ?? '缺失'}`)
  if (requested.steps !== '2') problems.push(`指定候选的计划步骤期望 2，实际 ${requested.steps ?? '缺失'}`)

  if (noCandidate.sentinel !== 'true') problems.push('空候选必须以 ErrNoCandidate 判定')
  if (noCandidate.code !== EXPECTED_NO_CANDIDATE_CODE) problems.push(`空候选期望 code=${EXPECTED_NO_CANDIDATE_CODE}，实际 ${noCandidate.code ?? '缺失'}`)
  if (noCompatible.sentinel !== 'true') problems.push('无兼容候选必须以 ErrNoCompatibleCandidate 判定')
  if (noCompatible.code !== EXPECTED_NO_COMPATIBLE_CODE) problems.push(`无兼容候选期望 code=${EXPECTED_NO_COMPATIBLE_CODE}，实际 ${noCompatible.code ?? '缺失'}`)

  if (tools.count !== '2') problems.push(`工具注册面期望 2 个工具，实际 ${tools.count ?? '缺失'}`)
  if (tools.ids !== EXPECTED_TOOL_IDS.join(',')) problems.push(`工具身份期望 ${EXPECTED_TOOL_IDS.join(',')}，实际 ${tools.ids ?? '缺失'}`)

  const order = planOrder(root)
  if (!order.dedupeBeforeCapability) problems.push('计划链必须先做候选去重再做能力过滤')
  if (!order.capabilityBeforeRank) problems.push('计划链必须先做能力过滤再做排序')
  if (!order.rankBeforePlan) problems.push('计划链必须先排序再构建计划')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `plan-approval candidate=${approval.candidate} action=${approval.action} steps=${approval.steps} actions=${approval.actions} needsApproval=${approval.needsApproval}`,
    `plan-auto candidate=${auto.candidate} action=${auto.action} steps=${auto.steps} actions=${auto.actions} autoAllowed=${auto.autoAllowed}`,
    `plan-deny action=${deny.action} steps=${deny.steps} warnings=${deny.warnings} denied=${deny.denied}`,
    `plan-dedupe candidate=${dedupe.candidate} steps=${dedupe.steps} actions=${dedupe.actions}`,
    `plan-requested candidate=${requested.candidate} steps=${requested.steps} actions=${requested.actions}`,
    `no-candidate sentinel=${noCandidate.sentinel} code=${noCandidate.code}；no-compatible sentinel=${noCompatible.sentinel} code=${noCompatible.code}`,
    `tools count=${tools.count} ids=${tools.ids}`
  ]
  const checks = [
    {
      id: 'plan-approval',
      ok:
        approval.action === 'require_approval' &&
        approval.steps === '4' &&
        approval.actions === EXPECTED_APPROVAL_STEPS &&
        approval.needsApproval === 'true' &&
        approval.autoAllowed === 'false',
      detail: `敏感权限候选 ${approval.actions ?? '缺失'}（needsApproval=${approval.needsApproval ?? '缺失'}）`
    },
    {
      id: 'plan-auto',
      ok: auto.action === 'allow_auto' && auto.steps === '2' && auto.actions === EXPECTED_AUTO_STEPS && auto.autoAllowed === 'true',
      detail: `已安装候选 ${auto.actions ?? '缺失'}（autoAllowed=${auto.autoAllowed ?? '缺失'}）`
    },
    {
      id: 'plan-deny',
      ok: deny.action === 'deny' && deny.steps === '0' && deny.warnings === EXPECTED_DENY_WARNING && deny.denied === 'true',
      detail: `全部被拒 warnings=${deny.warnings ?? '缺失'}`
    },
    {
      id: 'plan-dedupe',
      ok: dedupe.candidate === 'candidate.b19/dup' && dedupe.steps === '2' && dedupe.actions === EXPECTED_AUTO_STEPS,
      detail: `去重后 ${dedupe.actions ?? '缺失'}`
    },
    {
      id: 'plan-requested',
      ok: requested.candidate === 'candidate.b19/enable/second' && requested.steps === '2',
      detail: `指定候选 ${requested.candidate ?? '缺失'} 被锁定`
    },
    {
      id: 'plan-errors',
      ok:
        noCandidate.sentinel === 'true' &&
        noCandidate.code === EXPECTED_NO_CANDIDATE_CODE &&
        noCompatible.sentinel === 'true' &&
        noCompatible.code === EXPECTED_NO_COMPATIBLE_CODE,
      detail: `无候选 ${noCandidate.code ?? '缺失'}、无兼容候选 ${noCompatible.code ?? '缺失'} 分别可判`
    },
    { id: 'tool-surface', ok: tools.count === '2' && tools.ids === EXPECTED_TOOL_IDS.join(','), detail: `工具面 ${tools.ids ?? '缺失'}` },
    {
      id: 'plan-order',
      ok: order.dedupeBeforeCapability && order.capabilityBeforeRank && order.rankBeforePlan,
      detail: '去重→能力过滤→排序→计划 次序正确'
    },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      plans: 5,
      errorCases: 2,
      tools: Number(tools.count ?? 0),
      installed: 0,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [
      PLANNER_FILE,
      PLAN_FILE,
      DEPLOYMENT_FILE,
      POLICY_FILE,
      RANKING_FILE,
      AGENT_FILE,
      WIRING_FILE,
      SERVICE_FILE,
      CONTAINER_FILE,
      'backend/internal/extension/kernel/container_build_acquisition.go',
      SPEC_FILE
    ]),
    command: `node scripts/rsi/b19-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存搜索源、真实策略引擎与真实计划器，不安装插件）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '搜索源、策略引擎、落地位规划与计划器全部在测试进程内构造；未安装插件、未发起出网请求、未启动 Core、未写 backend 目录、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
