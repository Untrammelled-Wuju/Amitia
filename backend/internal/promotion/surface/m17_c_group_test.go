//go:build rsi_promote

package surface

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/promotion/core"
)

type fakeResolver struct {
	active         bool
	failPercentage int
	shadowBroken   bool
	calls          int
}

func newFakeResolver() *fakeResolver {
	return &fakeResolver{active: true, failPercentage: -1}
}

func drillBucket(entityID string) int {
	tail := entityID
	if index := strings.LastIndex(entityID, "-"); index >= 0 {
		tail = entityID[index+1:]
	}
	number, err := strconv.Atoi(tail)
	if err != nil {
		sum := 0
		for _, r := range entityID {
			sum += int(r)
		}
		return sum % 100
	}
	return (number*37 + 11) % 100
}

func (f *fakeResolver) Resolve(rule core.ScopeRule, entityID string) (core.Variant, error) {
	f.calls++
	if rule.ShadowOnly {
		if f.shadowBroken {
			return core.VariantChampion, nil
		}
		return core.VariantShadow, nil
	}
	if f.failPercentage >= 0 && rule.Percentage == f.failPercentage {
		return "", errors.New("候选解析失败")
	}
	if !f.active {
		return core.VariantChampion, nil
	}
	if rule.Percentage >= 100 {
		return core.VariantCandidate, nil
	}
	if drillBucket(entityID) < rule.Percentage {
		return core.VariantCandidate, nil
	}
	return core.VariantChampion, nil
}

type fakeSwitcher struct {
	resolver  *fakeResolver
	fail      bool
	revisions []uint64
	targets   []core.Champion
}

func (f *fakeSwitcher) Switch(expectedRevision uint64, next core.Champion) error {
	if f.fail {
		return errors.New("切换失败")
	}
	f.revisions = append(f.revisions, expectedRevision)
	f.targets = append(f.targets, next)
	if f.resolver != nil {
		f.resolver.active = next.ID == "candidate"
	}
	return nil
}

type fakeFuser struct {
	fail  bool
	opens []string
}

func (f *fakeFuser) Open(scopeKey, serviceID, providerID, reason string) error {
	if f.fail {
		return errors.New("熔断不可用")
	}
	f.opens = append(f.opens, strings.Join([]string{scopeKey, serviceID, providerID, reason}, "|"))
	return nil
}

func drillDeps() (DrillDeps, *fakeResolver, *fakeSwitcher, *fakeFuser) {
	resolver := newFakeResolver()
	switcher := &fakeSwitcher{resolver: resolver}
	fuser := &fakeFuser{}
	return DrillDeps{Resolver: resolver, Switcher: switcher, Fuser: fuser}, resolver, switcher, fuser
}

func drillObservations(success int, total int) []core.Observation {
	out := make([]core.Observation, 0, total)
	for index := 0; index < total; index++ {
		out = append(out, core.Observation{
			ScopeKey:  "local",
			Variant:   core.VariantCandidate,
			Success:   index < success,
			Errored:   index >= success,
			LatencyMs: float64(100 + index%40),
		})
	}
	return out
}

func drillScript() DrillScript {
	script := DefaultDrillScript()
	script.Observations = drillObservations(100, 100)
	return script
}

func TestM17C06ParseCoreMode(t *testing.T) {
	request, err := ParseTargetRequest("core")
	if err != nil {
		t.Fatalf("core 解析失败: %v", err)
	}
	if request.Mode != EntryModeCore || request.CapabilityID != "" {
		t.Fatalf("core 解析结果异常: %+v", request)
	}
	full, err := ParseTargetRequest("core cap.memory.write")
	if err != nil {
		t.Fatalf("带能力的 core 解析失败: %v", err)
	}
	if full.Mode != EntryModeCore || full.CapabilityID != "cap.memory.write" {
		t.Fatalf("带能力的 core 解析异常: %+v", full)
	}
}

func TestM17C06ParsePluginMode(t *testing.T) {
	for _, text := range []string{"插件", "plugin"} {
		request, err := ParseTargetRequest(text)
		if err != nil {
			t.Fatalf("%s 解析失败: %v", text, err)
		}
		if request.Mode != EntryModePlugin {
			t.Fatalf("%s 模式异常: %s", text, request.Mode)
		}
	}
	combined, err := ParseTargetRequest("插件，plugin.calendar.sync；")
	if err != nil {
		t.Fatalf("中文标点解析失败: %v", err)
	}
	if combined.Mode != EntryModePlugin || combined.CapabilityID != "plugin.calendar.sync" {
		t.Fatalf("中文标点解析异常: %+v", combined)
	}
}

func TestM17C06ParseAutoMode(t *testing.T) {
	for _, text := range []string{"自动", "auto"} {
		request, err := ParseTargetRequest(text)
		if err != nil {
			t.Fatalf("%s 解析失败: %v", text, err)
		}
		if request.Mode != EntryModeAuto {
			t.Fatalf("%s 模式异常: %s", text, request.Mode)
		}
	}
	versioned, err := ParseTargetRequest("auto cap.render.frame @2.3.1")
	if err != nil {
		t.Fatalf("auto 版本解析失败: %v", err)
	}
	if versioned.Version != "2.3.1" {
		t.Fatalf("版本解析异常: %s", versioned.Version)
	}
}

func TestM17C06VersionCharsValidated(t *testing.T) {
	if _, err := ParseTargetRequest("core cap.memory.write 1.2"); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("两段版本必须被拒: %v", err)
	}
	if _, err := ParseTargetRequest("core cap.memory.write 1.2.x"); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("非数字版本必须被拒: %v", err)
	}
	if _, err := ParseTargetRequest("core cap.memory.write 1.2.3-"); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("空预发布段必须被拒: %v", err)
	}
	if _, err := ParseTargetRequest("core 1.2.3"); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("无能力 ID 的版本必须被拒: %v", err)
	}
	request, err := ParseTargetRequest("core cap.memory.write v1.2.3-beta.1")
	if err != nil {
		t.Fatalf("合法预发布版本解析失败: %v", err)
	}
	if _, err := ResolveEntry(TargetRequest{Mode: EntryModeCore, CapabilityID: "cap.memory.write", Version: "1.2"}, nil); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("ResolveEntry 必须校验版本字符: %v", err)
	}
	if request.Version != "1.2.3-beta.1" {
		t.Fatalf("版本解析异常: %s", request.Version)
	}
}

func TestM17C06UnknownInputNeverGuessed(t *testing.T) {
	for _, text := range []string{"", "   ", "进化到最强", "内核", "core 插件", "auto core", "core cap..memory", "core cap.memory.write 1.2.3 2.0.0"} {
		request, err := ParseTargetRequest(text)
		if !errors.Is(err, core.ErrPromotionInput) {
			t.Fatalf("%q 必须报输入错误: %v %+v", text, err, request)
		}
	}
	request, err := ParseTargetRequest("cap.memory.write")
	if !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("缺少模式必须报错: %v", err)
	}
	if request.Mode != "" {
		t.Fatalf("报错时不得猜测模式: %s", request.Mode)
	}
}

func TestM17C06ResolveCrossScopeConfirm(t *testing.T) {
	available := []Target{
		{ScopeKey: "device-a", Kind: EntryModeCore, CapabilityID: "cap.memory.write", Version: "1.0.0", Generation: "g1", ServiceID: "svc.memory"},
		{ScopeKey: "device-b", Kind: EntryModePlugin, CapabilityID: "cap.memory.write", Version: "1.0.0", Generation: "g2", PluginID: "plugin.memory"},
	}
	request, err := ParseTargetRequest("auto cap.memory.write")
	if err != nil {
		t.Fatalf("auto 解析失败: %v", err)
	}
	if _, err := ResolveEntry(request, available); !errors.Is(err, core.ErrPromotionUnconfirmed) {
		t.Fatalf("跨 scope 未确认必须被拒: %v", err)
	}
	request.Confirm = true
	entry, err := ResolveEntry(request, available)
	if err != nil {
		t.Fatalf("确认后解析失败: %v", err)
	}
	if entry.Mode != ResolvedModeAuto || !entry.CrossScope || !entry.RequiresConfirm {
		t.Fatalf("确认语义异常: %+v", entry)
	}
	if len(entry.Scopes) != 2 || entry.Scopes[0] != "device-a" || entry.Scopes[1] != "device-b" {
		t.Fatalf("scope 集合异常: %v", entry.Scopes)
	}
}

func TestM17C06ResolveModeSemantics(t *testing.T) {
	available := []Target{
		{ScopeKey: "device-a", Kind: EntryModeCore, CapabilityID: "cap.memory.write", Version: "1.0.0", Generation: "g1"},
		{ScopeKey: "device-a", Kind: EntryModePlugin, CapabilityID: "cap.memory.write", Version: "1.0.0", Generation: "g2", PluginID: "plugin.memory"},
	}
	coreRequest, err := ParseTargetRequest("core cap.memory.write")
	if err != nil {
		t.Fatalf("core 解析失败: %v", err)
	}
	coreEntry, err := ResolveEntry(coreRequest, available)
	if err != nil {
		t.Fatalf("core 解析目标失败: %v", err)
	}
	if coreEntry.Mode != ResolvedModeCoreOnly || coreEntry.PluginID != "" {
		t.Fatalf("core 语义异常: %+v", coreEntry)
	}
	pluginRequest, err := ParseTargetRequest("plugin cap.memory.write")
	if err != nil {
		t.Fatalf("plugin 解析失败: %v", err)
	}
	pluginEntry, err := ResolveEntry(pluginRequest, available)
	if err != nil {
		t.Fatalf("plugin 解析目标失败: %v", err)
	}
	if pluginEntry.Mode != ResolvedModePluginOnly || pluginEntry.PluginID != "plugin.memory" {
		t.Fatalf("plugin 语义异常: %+v", pluginEntry)
	}
	if pluginEntry.CrossScope || pluginEntry.RequiresConfirm {
		t.Fatalf("单 scope 不得要求确认: %+v", pluginEntry)
	}
	ambiguous := []Target{
		{ScopeKey: "device-a", Kind: EntryModeCore, CapabilityID: "cap.a.one", Version: "1.0.0"},
		{ScopeKey: "device-a", Kind: EntryModeCore, CapabilityID: "cap.b.two", Version: "1.0.0"},
	}
	if _, err := ResolveEntry(TargetRequest{Mode: EntryModeAuto}, ambiguous); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("多能力未指定必须报错: %v", err)
	}
	if _, err := ResolveEntry(TargetRequest{Mode: EntryModeAuto, CapabilityID: "cap.memory.write"}, available); err != nil {
		t.Fatalf("auto 单 scope 解析失败: %v", err)
	}
}

func testSubmitter() Submitter {
	return Submitter{Principal: core.Principal{ID: "user-submitter", Type: core.PrincipalUser}}
}

func testPublisher() Publisher {
	return Publisher{Principal: core.Principal{ID: "operator-publisher", Type: core.PrincipalOperator}}
}

func testReceipts() []Receipt {
	return []Receipt{
		{ReceiptID: "receipt-b", Submitter: testSubmitter().Principal, GatePassed: true, Coverage: 88},
		{ReceiptID: "receipt-a", Submitter: testSubmitter().Principal, GatePassed: true, Coverage: 96},
	}
}

func testSealed(t *testing.T) SealedEvidence {
	t.Helper()
	sealed, err := SealEvidence(testReceipts())
	if err != nil {
		t.Fatalf("密封证据失败: %v", err)
	}
	return sealed
}

func testApproval(sealed SealedEvidence) []Approval {
	return []Approval{
		{ApprovalID: "approval-1", Approver: core.Principal{ID: "user-owner", Type: core.PrincipalUser}, EvidenceDigest: sealed.Digest, Confirmed: true},
	}
}

func TestM17C09SealEvidenceDigest(t *testing.T) {
	sealed := testSealed(t)
	if !strings.HasPrefix(sealed.Digest, core.PrefixEvidence) {
		t.Fatalf("摘要前缀异常: %s", sealed.Digest)
	}
	if len(sealed.ReceiptIDs) != 2 || sealed.ReceiptIDs[0] != "receipt-a" || sealed.ReceiptIDs[1] != "receipt-b" {
		t.Fatalf("收据未排序: %v", sealed.ReceiptIDs)
	}
	if !sealed.GatePassed || sealed.Coverage != 88 {
		t.Fatalf("门禁/覆盖异常: %+v", sealed)
	}
	reordered, err := SealEvidence([]Receipt{testReceipts()[1], testReceipts()[0]})
	if err != nil {
		t.Fatalf("乱序密封失败: %v", err)
	}
	if reordered.Digest != sealed.Digest {
		t.Fatalf("摘要不稳定: %s != %s", reordered.Digest, sealed.Digest)
	}
	if err := sealed.Validate(); err != nil {
		t.Fatalf("合法密封证据校验失败: %v", err)
	}
}

func TestM17C09SealRejectsBadReceipts(t *testing.T) {
	if _, err := SealEvidence(nil); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("空收据必须被拒: %v", err)
	}
	if _, err := SealEvidence([]Receipt{{ReceiptID: " ", Submitter: testSubmitter().Principal}}); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("空收据 ID 必须被拒: %v", err)
	}
	duplicate := []Receipt{testReceipts()[0], testReceipts()[0]}
	if _, err := SealEvidence(duplicate); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("重复收据必须被拒: %v", err)
	}
	mixed := []Receipt{
		testReceipts()[0],
		{ReceiptID: "receipt-c", Submitter: core.Principal{ID: "other-user", Type: core.PrincipalUser}, GatePassed: true, Coverage: 90},
	}
	if _, err := SealEvidence(mixed); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("混合提交主体必须被拒: %v", err)
	}
	invalid := []Receipt{{ReceiptID: "receipt-d", Submitter: core.Principal{}}}
	if _, err := SealEvidence(invalid); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("非法主体必须被拒: %v", err)
	}
	if err := (SealedEvidence{}).Validate(); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("未密封证据必须自检失败: %v", err)
	}
}

func TestM17C09RoleCollisionRejected(t *testing.T) {
	if _, err := BindRoles(testSubmitter(), Publisher{Principal: testSubmitter().Principal}); !errors.Is(err, ErrRoleCollision) {
		t.Fatalf("同一主体兼任必须被拒: %v", err)
	}
	binding, err := BindRoles(testSubmitter(), testPublisher())
	if err != nil {
		t.Fatalf("独立主体绑定失败: %v", err)
	}
	if !strings.HasPrefix(binding.Digest, "rb:") || binding.Submitter.ID != "user-submitter" {
		t.Fatalf("角色绑定异常: %+v", binding)
	}
	sealed := testSealed(t)
	if _, err := AuthorizePublish(sealed, Publisher{Principal: sealed.Submitter}, testApproval(sealed)); !errors.Is(err, ErrRoleCollision) {
		t.Fatalf("提交者兼任发布必须被拒: %v", err)
	}
}

func TestM17C09UnsealedEvidenceRejected(t *testing.T) {
	if _, err := AuthorizePublish(SealedEvidence{}, testPublisher(), []Approval{{ApprovalID: "approval-1", Approver: core.Principal{ID: "user-owner", Type: core.PrincipalUser}, Confirmed: true}}); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("未密封证据必须被拒: %v", err)
	}
	broken := testSealed(t)
	broken.Digest = ""
	if _, err := AuthorizePublish(broken, testPublisher(), testApproval(broken)); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("摘要被清空必须被拒: %v", err)
	}
	broken = testSealed(t)
	broken.ReceiptIDs = []string{"receipt-a", "receipt-a"}
	if _, err := AuthorizePublish(broken, testPublisher(), testApproval(broken)); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("重复收据必须被拒: %v", err)
	}
}

func TestM17C09ApprovalRequired(t *testing.T) {
	sealed := testSealed(t)
	if _, err := AuthorizePublish(sealed, testPublisher(), nil); !errors.Is(err, core.ErrPromotionNoApproval) {
		t.Fatalf("无审批必须被拒: %v", err)
	}
	unconfirmed := []Approval{{ApprovalID: "approval-1", Approver: core.Principal{ID: "user-owner", Type: core.PrincipalUser}, EvidenceDigest: sealed.Digest}}
	if _, err := AuthorizePublish(sealed, testPublisher(), unconfirmed); !errors.Is(err, core.ErrPromotionNoApproval) {
		t.Fatalf("未确认审批必须被拒: %v", err)
	}
	noID := []Approval{{ApprovalID: " ", Approver: core.Principal{ID: "user-owner", Type: core.PrincipalUser}, EvidenceDigest: sealed.Digest, Confirmed: true}}
	if _, err := AuthorizePublish(sealed, testPublisher(), noID); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("缺少审批 ID 必须被拒: %v", err)
	}
}

func TestM17C09ApprovalBinding(t *testing.T) {
	sealed := testSealed(t)
	mismatch := []Approval{{ApprovalID: "approval-1", Approver: core.Principal{ID: "user-owner", Type: core.PrincipalUser}, EvidenceDigest: "ev:deadbeef", Confirmed: true}}
	if _, err := AuthorizePublish(sealed, testPublisher(), mismatch); !errors.Is(err, core.ErrPromotionEvidence) {
		t.Fatalf("摘要不匹配必须被拒: %v", err)
	}
	candidate := []Approval{{ApprovalID: "approval-1", Approver: core.Principal{ID: "candidate", Type: core.PrincipalCandidate}, EvidenceDigest: sealed.Digest, Confirmed: true}}
	if _, err := AuthorizePublish(sealed, testPublisher(), candidate); !errors.Is(err, core.ErrPromotionSelfApproval) {
		t.Fatalf("候选自我批准必须被拒: %v", err)
	}
	submitter := []Approval{{ApprovalID: "approval-1", Approver: sealed.Submitter, EvidenceDigest: sealed.Digest, Confirmed: true}}
	if _, err := AuthorizePublish(sealed, testPublisher(), submitter); !errors.Is(err, core.ErrPromotionSelfApproval) {
		t.Fatalf("提交者自我批准必须被拒: %v", err)
	}
	duplicated := append(testApproval(sealed), testApproval(sealed)...)
	if _, err := AuthorizePublish(sealed, testPublisher(), duplicated); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("重复审批必须被拒: %v", err)
	}
}

func TestM17C09HappyPathAuthorizesPublish(t *testing.T) {
	sealed := testSealed(t)
	approvals := append(testApproval(sealed), Approval{
		ApprovalID:     "approval-0",
		Approver:       core.Principal{ID: "user-second", Type: core.PrincipalUser},
		EvidenceDigest: sealed.Digest,
		Confirmed:      true,
	})
	authorization, err := AuthorizePublish(sealed, testPublisher(), approvals)
	if err != nil {
		t.Fatalf("正常路径必须放行: %v", err)
	}
	if !authorization.Allowed || authorization.Digest != sealed.Digest {
		t.Fatalf("授权结果异常: %+v", authorization)
	}
	if authorization.Submitter.ID == authorization.Publisher.ID {
		t.Fatalf("提交与发布主体必须独立: %+v", authorization)
	}
	sorted := append([]string(nil), authorization.Approvals...)
	sort.Strings(sorted)
	for index := range sorted {
		if authorization.Approvals[index] != sorted[index] {
			t.Fatalf("审批未排序: %v", authorization.Approvals)
		}
	}
	if len(authorization.ReceiptIDs) != 2 {
		t.Fatalf("收据数量异常: %v", authorization.ReceiptIDs)
	}
}

func m17CompactReport(t *testing.T, report DrillReport) string {
	t.Helper()
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("紧凑报告序列化失败: %v", err)
	}
	return string(encoded)
}

func TestM17C08StageOrderFixed(t *testing.T) {
	order := DrillStageOrder()
	if len(order) != 10 {
		t.Fatalf("阶段数量异常: %d", len(order))
	}
	want := []Stage{StageDecision, StageShadow, StageCanary10, StageCanary50, StageFull, StageObserve, StageRegress, StageDemote, StageRollback, StageVerify}
	for index, stage := range want {
		if order[index] != stage {
			t.Fatalf("第 %d 阶段应为 %s，实际 %s", index, stage, order[index])
		}
	}
	if err := DefaultDrillScript().Validate(); err != nil {
		t.Fatalf("默认脚本校验失败: %v", err)
	}
	script := drillScript()
	script.Stages = []Stage{StageShadow, StageDecision}
	if err := script.Validate(); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("乱序阶段必须被拒: %v", err)
	}
}

func TestM17C08FullDrillPasses(t *testing.T) {
	deps, resolver, switcher, fuser := drillDeps()
	report, err := RunDrill(drillScript(), deps)
	if err != nil {
		t.Fatalf("演练失败: %v", err)
	}
	if len(report.Steps) != 10 || report.StageCount != 10 {
		t.Fatalf("必须走完十阶段: steps=%d stageCount=%d", len(report.Steps), report.StageCount)
	}
	for index, step := range report.Steps {
		if !step.OK {
			t.Fatalf("第 %d 阶段 %s 未通过: %s", index, step.Stage, step.Failure)
		}
		if step.Index != index {
			t.Fatalf("阶段序号不连续: %d != %d", step.Index, index)
		}
	}
	if report.Verdict != VerdictPassed || !report.RolledBack || !report.RollbackVerified {
		t.Fatalf("演练结论异常: %+v", report)
	}
	if report.Regression {
		t.Fatalf("健康观测不得判定回归: %+v", report)
	}
	if len(switcher.targets) != 1 || switcher.targets[0].ID != "champion" {
		t.Fatalf("必须切回冠军: %+v", switcher.targets)
	}
	if switcher.revisions[0] != drillDefaultRevision {
		t.Fatalf("切换版本异常: %d", switcher.revisions[0])
	}
	if len(fuser.opens) != 1 || !strings.Contains(fuser.opens[0], "drill-rehearsal") {
		t.Fatalf("降级记录异常: %v", fuser.opens)
	}
	if resolver.active {
		t.Fatalf("回滚后决议器仍指向候选")
	}
	if report.Metrics.Samples != 100 || report.Metrics.SuccessRate != 1 {
		t.Fatalf("观测指标异常: %+v", report.Metrics)
	}
	fmt.Printf("m17-s08-drill %s\n", m17CompactReport(t, report))
}

func TestM17C08InjectedRegressionDemotesAndRollsBack(t *testing.T) {
	deps, _, _, fuser := drillDeps()
	script := drillScript()
	script.InjectRegression = true
	report, err := RunDrill(script, deps)
	if err != nil {
		t.Fatalf("注入回归演练失败: %v", err)
	}
	if !report.Regression {
		t.Fatalf("注入回归必须被判定: %+v", report)
	}
	if report.Verdict != VerdictRolledBack || !report.RollbackVerified {
		t.Fatalf("注入回归结论异常: %s verified=%v", report.Verdict, report.RollbackVerified)
	}
	markers := map[Stage]bool{}
	for _, step := range report.Steps {
		markers[step.Stage] = step.OK
	}
	if !markers[StageDemote] || !markers[StageRollback] || !markers[StageVerify] {
		t.Fatalf("注入回归必须触发 demote+rollback: %v", markers)
	}
	if len(fuser.opens) != 1 || !strings.Contains(fuser.opens[0], "drill-regression") {
		t.Fatalf("回归降级原因异常: %v", fuser.opens)
	}
	fmt.Printf("m17-s08-regressed %s\n", m17CompactReport(t, report))
	unhealthy, _, _, _ := drillDeps()
	bad := drillScript()
	bad.Observations = drillObservations(30, 100)
	report, err = RunDrill(bad, unhealthy)
	if err != nil {
		t.Fatalf("劣化观测演练失败: %v", err)
	}
	if !report.Regression || report.Verdict != VerdictRolledBack {
		t.Fatalf("劣化观测必须触发回归回滚: %s regression=%v", report.Verdict, report.Regression)
	}
}

func TestM17C08StageFailureRollsBack(t *testing.T) {
	deps, resolver, switcher, _ := drillDeps()
	resolver.failPercentage = 50
	report, err := RunDrill(drillScript(), deps)
	if err != nil {
		t.Fatalf("演练调用失败: %v", err)
	}
	if report.Verdict != VerdictFailed {
		t.Fatalf("阶段失败必须判定失败: %s", report.Verdict)
	}
	if report.FailureStage != string(StageCanary50) {
		t.Fatalf("失败阶段异常: %s", report.FailureStage)
	}
	if !strings.Contains(report.FailureReason, "候选解析失败") {
		t.Fatalf("失败原因必须透传: %s", report.FailureReason)
	}
	if !report.RolledBack || !report.RollbackVerified {
		t.Fatalf("失败必须回滚并校验: rolled=%v verified=%v", report.RolledBack, report.RollbackVerified)
	}
	var stages []Stage
	for _, step := range report.Steps {
		stages = append(stages, step.Stage)
		if step.Stage == StageCanary50 && step.OK {
			t.Fatalf("失败阶段不得标记成功: %+v", step)
		}
	}
	if len(stages) != 6 || stages[3] != StageCanary50 || stages[4] != StageRollback || stages[5] != StageVerify {
		t.Fatalf("失败序列异常: %v", stages)
	}
	if len(switcher.targets) != 1 || switcher.targets[0].ID != "champion" {
		t.Fatalf("失败必须切回冠军: %+v", switcher.targets)
	}
	if resolver.active {
		t.Fatalf("回滚后决议器仍指向候选")
	}
	fmt.Printf("m17-s08-failed %s\n", m17CompactReport(t, report))
}

func TestM17C08ReportSerializable(t *testing.T) {
	deps, _, _, _ := drillDeps()
	report, err := RunDrill(drillScript(), deps)
	if err != nil {
		t.Fatalf("演练失败: %v", err)
	}
	encoded, err := report.JSON()
	if err != nil {
		t.Fatalf("报告序列化失败: %v", err)
	}
	var decoded DrillReport
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("报告反序列化失败: %v", err)
	}
	if decoded.Verdict != VerdictPassed || decoded.StageCount != 10 || len(decoded.Steps) != 10 {
		t.Fatalf("反序列化结果异常: %+v", decoded)
	}
	if !strings.Contains(string(encoded), `"verdict": "passed"`) || !strings.Contains(string(encoded), `"stage": "verify"`) {
		t.Fatalf("报告缺少关键字段: %s", string(encoded))
	}
	again, err := report.JSON()
	if err != nil {
		t.Fatalf("二次序列化失败: %v", err)
	}
	if string(again) != string(encoded) {
		t.Fatalf("报告序列化不稳定")
	}
}

func TestM17C08InvalidScriptRejected(t *testing.T) {
	deps, _, _, _ := drillDeps()
	sameDigest := drillScript()
	sameDigest.Candidate.Digest = sameDigest.Champion.Digest
	if _, err := RunDrill(sameDigest, deps); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("候选与冠军同摘要必须被拒: %v", err)
	}
	zeroRevision := drillScript()
	zeroRevision.Revision = 0
	if _, err := RunDrill(zeroRevision, deps); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("零版本必须被拒: %v", err)
	}
	duplicateEntity := drillScript()
	duplicateEntity.Entities = []string{"a", "a"}
	if _, err := RunDrill(duplicateEntity, deps); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("重复实体必须被拒: %v", err)
	}
	badVariant := drillScript()
	badVariant.Observations = []core.Observation{{Variant: "mystery"}}
	if _, err := RunDrill(badVariant, deps); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("非法观测变体必须被拒: %v", err)
	}
	if _, err := RunDrill(drillScript(), DrillDeps{}); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("缺少依赖必须被拒: %v", err)
	}
	noSamples := drillScript()
	noSamples.Observations = nil
	report, err := RunDrill(noSamples, deps)
	if err != nil {
		t.Fatalf("缺少观测不应返回错误: %v", err)
	}
	if report.Verdict != VerdictFailed || report.FailureStage != string(StageObserve) {
		t.Fatalf("缺少观测必须失败: %s %s", report.Verdict, report.FailureStage)
	}
}
