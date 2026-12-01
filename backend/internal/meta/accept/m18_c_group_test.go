//go:build rsi_meta

package accept

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/meta"
)

func m18cTasks() []GapTask {
	return []GapTask{
		{ID: "task-a", ScopeKey: "scope-1", WallTimeMs: 120, Permissions: []string{"read"}},
		{ID: "task-b", ScopeKey: "scope-1", WallTimeMs: 80, Permissions: []string{"read"}},
		{ID: "task-c", ScopeKey: "scope-1", WallTimeMs: 200},
	}
}

func m18cBudget() GapScanBudget {
	return GapScanBudget{ScopeKey: "scope-1", MaxTasks: 8, MaxWallTimeMs: 5000, AllowedPermissions: []string{"read"}}
}

func m18cScenarios() []Scenario {
	return []Scenario{
		{ID: "core-boot", Surface: SurfaceCore, Runner: "go test", EvidenceRef: "artifacts/core-boot.log"},
		{ID: "flutter-home", Surface: SurfaceFlutter, Runner: "flutter drive", DeviceRequirement: "android-arm64", EvidenceRef: "artifacts/flutter-home-android-arm64.json"},
		{ID: "web-console", Surface: SurfaceWeb, Runner: "playwright", EvidenceRef: "artifacts/web-console.zip"},
		{ID: "electron-shell", Surface: SurfaceElectron, Runner: "playwright", EvidenceRef: "artifacts/electron-shell.zip"},
		{ID: "coord-sync", Surface: SurfaceCoord, Runner: "go test", EvidenceRef: "artifacts/coord-sync.log"},
		{ID: "permission-deny", Surface: SurfacePermission, Runner: "go test", EvidenceRef: "artifacts/permission-deny.log"},
		{ID: "fault-kill", Surface: SurfaceFault, Runner: "go test", EvidenceRef: "artifacts/fault-kill.log"},
	}
}

func TestM18CS05BudgetRejectsInvalidLimits(t *testing.T) {
	cases := []GapScanBudget{
		{ScopeKey: "", MaxTasks: 4, MaxWallTimeMs: 1000},
		{ScopeKey: "scope-1", MaxTasks: 0, MaxWallTimeMs: 1000},
		{ScopeKey: "scope-1", MaxTasks: 4, MaxWallTimeMs: 0},
	}
	for _, budget := range cases {
		if _, err := ScanGapWithinScope(m18cTasks(), budget); err == nil {
			t.Fatalf("非法预算未被拒绝: %+v", budget)
		} else if !errors.Is(err, ErrGapBudgetInvalid) {
			t.Fatalf("预算错误未绑定 ErrGapBudgetInvalid: %v", err)
		} else if !errors.Is(err, meta.ErrMetaInput) {
			t.Fatalf("预算错误未回链 meta.ErrMetaInput: %v", err)
		}
	}
	if _, err := ScanGapWithinScope([]GapTask{{ID: "", ScopeKey: "scope-1"}}, m18cBudget()); !errors.Is(err, ErrGapTaskInvalid) {
		t.Fatalf("空任务标识未被拒绝: %v", err)
	}
}

func TestM18CS05CrossScopeRejectedWithReason(t *testing.T) {
	tasks := append(m18cTasks(), GapTask{ID: "task-x", ScopeKey: "scope-2", WallTimeMs: 50, Permissions: []string{"read"}})
	result, err := ScanGapWithinScope(tasks, m18cBudget())
	if err != nil {
		t.Fatalf("合法扫描被拒绝: %v", err)
	}
	if len(result.Accepted) != len(m18cTasks()) {
		t.Fatalf("同范围任务未全部采集: %v", result.AcceptedIDs())
	}
	reasons := result.ReasonOf("task-x")
	if len(reasons) != 1 || reasons[0] != ReasonCrossScope {
		t.Fatalf("跨范围拒绝原因丢失: %v", reasons)
	}
	if result.Rejected[0].Detail == "" || !strings.Contains(result.Rejected[0].Detail, "scope-2") {
		t.Fatalf("跨范围拒绝未保留细节: %q", result.Rejected[0].Detail)
	}
	if result.SpentTasks != len(m18cTasks()) || result.SpentWallTimeMs != 400 {
		t.Fatalf("预算计量错误: tasks=%d wall=%d", result.SpentTasks, result.SpentWallTimeMs)
	}
}

func TestM18CS05OverPrivilegeRejectedWithReason(t *testing.T) {
	tasks := append(m18cTasks(), GapTask{ID: "task-w", ScopeKey: "scope-1", WallTimeMs: 10, Permissions: []string{"read", "write"}})
	result, err := ScanGapWithinScope(tasks, m18cBudget())
	if err != nil {
		t.Fatalf("合法扫描被拒绝: %v", err)
	}
	reasons := result.ReasonOf("task-w")
	if len(reasons) != 1 || reasons[0] != ReasonOverPrivilege {
		t.Fatalf("越权拒绝原因丢失: %v", reasons)
	}
	if !strings.Contains(result.Rejected[0].Detail, "write") {
		t.Fatalf("越权拒绝未点名越权权限: %q", result.Rejected[0].Detail)
	}
	for _, task := range result.Accepted {
		if task.ID == "task-w" {
			t.Fatalf("越权任务进入了采集集合")
		}
	}
	both := append(tasks, GapTask{ID: "task-z", ScopeKey: "scope-9", WallTimeMs: 1, Permissions: []string{"admin"}})
	dual, err := ScanGapWithinScope(both, m18cBudget())
	if err != nil {
		t.Fatalf("合法扫描被拒绝: %v", err)
	}
	dualReasons := dual.ReasonOf("task-z")
	if len(dualReasons) != 2 || dualReasons[0] != ReasonCrossScope || dualReasons[1] != ReasonOverPrivilege {
		t.Fatalf("双重拒绝原因不完整: %v", dualReasons)
	}
}

func TestM18CS05BudgetExhaustedKeepsReason(t *testing.T) {
	budget := GapScanBudget{ScopeKey: "scope-1", MaxTasks: 2, MaxWallTimeMs: 1000, AllowedPermissions: []string{"read"}}
	tasks := []GapTask{
		{ID: "task-a", ScopeKey: "scope-1", WallTimeMs: 100, Permissions: []string{"read"}},
		{ID: "task-b", ScopeKey: "scope-1", WallTimeMs: 200, Permissions: []string{"read"}},
		{ID: "task-c", ScopeKey: "scope-1", WallTimeMs: 300, Permissions: []string{"read"}},
		{ID: "task-d", ScopeKey: "scope-1", WallTimeMs: 4000, Permissions: []string{"read"}},
		{ID: "task-e", ScopeKey: "scope-2", WallTimeMs: 10, Permissions: []string{"read"}},
	}
	result, err := ScanGapWithinScope(tasks, budget)
	if err != nil {
		t.Fatalf("合法扫描被拒绝: %v", err)
	}
	if !result.Exhausted {
		t.Fatalf("预算耗尽未标记")
	}
	if len(result.Accepted) != 2 || result.SpentWallTimeMs != 300 {
		t.Fatalf("耗尽后仍超采: accepted=%v wall=%d", result.AcceptedIDs(), result.SpentWallTimeMs)
	}
	for _, id := range []string{"task-c", "task-d"} {
		reasons := result.ReasonOf(id)
		if len(reasons) != 1 || reasons[0] != ReasonBudgetExhausted {
			t.Fatalf("%s 预算耗尽原因丢失: %v", id, reasons)
		}
	}
	if reasons := result.ReasonOf("task-e"); len(reasons) != 1 || reasons[0] != ReasonCrossScope {
		t.Fatalf("耗尽后跨范围任务未按范围拒绝: %v", reasons)
	}
	if len(result.Rejected) != 3 {
		t.Fatalf("拒绝集合数量错误: %v", result.RejectedIDs())
	}
}

func TestM18CS05ZeroCostRejected(t *testing.T) {
	zero := meta.CostSample{}
	value, err := ValidCandidatesPerCost(zero, 3)
	if err == nil {
		t.Fatalf("零成本未被拒绝，返回 %v", value)
	}
	if !errors.Is(err, ErrGapCostZero) || !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("零成本错误未绑定冻结错误: %v", err)
	}
	if math.IsInf(value, 0) || math.IsNaN(value) {
		t.Fatalf("零成本返回了非有限值 %v", value)
	}
	if value != 0 {
		t.Fatalf("零成本返回值必须为 0，实际 %v", value)
	}
	if _, err := ValidCandidatesPerCost(meta.CostSample{TokensIn: -1}, 1); !errors.Is(err, ErrGapCostInvalid) {
		t.Fatalf("负成本未被拒绝: %v", err)
	}
}

func TestM18CS05ValidCandidatesPerCostRate(t *testing.T) {
	cost := meta.CostSample{TokensIn: 2000, TokensOut: 1000, WallTimeMs: 3000, Trials: 10}
	if units := CostUnits(cost); math.Abs(units-6) > 1e-9 {
		t.Fatalf("单位成本计算错误: %v", units)
	}
	first, err := ValidCandidatesPerCost(cost, 6)
	if err != nil {
		t.Fatalf("合法成本被拒绝: %v", err)
	}
	second, err := ValidCandidatesPerCost(cost, 6)
	if err != nil || first != second {
		t.Fatalf("单位成本收益不确定: %v/%v err=%v", first, second, err)
	}
	if math.Abs(first-1) > 1e-9 {
		t.Fatalf("单位成本收益错误: %v", first)
	}
	zeroValid, err := ValidCandidatesPerCost(cost, 0)
	if err != nil || zeroValid != 0 {
		t.Fatalf("零候选应返回 0 且不报错: %v err=%v", zeroValid, err)
	}
	if _, err := ValidCandidatesPerCost(cost, -1); !errors.Is(err, ErrGapCostInvalid) {
		t.Fatalf("负候选数未被拒绝: %v", err)
	}
	if _, err := ValidCandidatesPerCost(cost, 11); !errors.Is(err, ErrGapCostInvalid) {
		t.Fatalf("候选数超过尝试次数未被拒绝: %v", err)
	}
}

func TestM18CS06MatrixShape(t *testing.T) {
	rows, digest, err := BuildScaleMatrix("m18-scale-seed")
	if err != nil {
		t.Fatalf("规模矩阵构建失败: %v", err)
	}
	if len(rows) != 16 {
		t.Fatalf("规模矩阵行数错误: %d", len(rows))
	}
	if !strings.HasPrefix(digest, "m18-scale-") || len(digest) != len("m18-scale-")+32 {
		t.Fatalf("矩阵摘要格式错误: %q", digest)
	}
	for index, row := range rows {
		wantTier := ScaleTiers[index/len(ScalePhases)]
		wantPhase := ScalePhases[index%len(ScalePhases)]
		if row.Tier != wantTier || row.Phase != wantPhase {
			t.Fatalf("第 %d 行顺序错误: %v/%v", index, row.Tier, row.Phase)
		}
		if row.Plugins != int(wantTier) {
			t.Fatalf("第 %d 行规模错误: %d", index, row.Plugins)
		}
		if !strings.HasPrefix(row.Digest, "m18-row-") || len(row.Digest) != len("m18-row-")+32 {
			t.Fatalf("第 %d 行摘要格式错误: %q", index, row.Digest)
		}
	}
}

func TestM18CS06DigestStablePerSeed(t *testing.T) {
	firstRows, firstDigest, err := BuildScaleMatrix("m18-scale-seed")
	if err != nil {
		t.Fatalf("规模矩阵构建失败: %v", err)
	}
	secondRows, secondDigest, err := BuildScaleMatrix("  m18-scale-seed  ")
	if err != nil {
		t.Fatalf("规模矩阵构建失败: %v", err)
	}
	if firstDigest != secondDigest {
		t.Fatalf("同种子摘要不稳定: %q/%q", firstDigest, secondDigest)
	}
	if !reflect.DeepEqual(firstRows, secondRows) {
		t.Fatalf("同种子指标不一致")
	}
}

func TestM18CS06DigestDiffersBySeed(t *testing.T) {
	firstRows, firstDigest, err := BuildScaleMatrix("m18-scale-seed-a")
	if err != nil {
		t.Fatalf("规模矩阵构建失败: %v", err)
	}
	secondRows, secondDigest, err := BuildScaleMatrix("m18-scale-seed-b")
	if err != nil {
		t.Fatalf("规模矩阵构建失败: %v", err)
	}
	if firstDigest == secondDigest {
		t.Fatalf("不同种子摘要相同: %q", firstDigest)
	}
	if reflect.DeepEqual(firstRows, secondRows) {
		t.Fatalf("不同种子指标完全相同")
	}
}

func TestM18CS06MetricsMonotonic(t *testing.T) {
	rows, _, err := BuildScaleMatrix("m18-scale-seed")
	if err != nil {
		t.Fatalf("规模矩阵构建失败: %v", err)
	}
	for phaseIndex := range ScalePhases {
		previous := Row{}
		for tierIndex := range ScaleTiers {
			row := rows[tierIndex*len(ScalePhases)+phaseIndex]
			if row.P95Ms <= 0 || row.PeakRSSMB <= 0 || row.Participating <= 0 {
				t.Fatalf("%v/%v 指标非正: %+v", row.Tier, row.Phase, row)
			}
			if row.P99Ms < row.P95Ms {
				t.Fatalf("%v/%v P99 低于 P95", row.Tier, row.Phase)
			}
			if row.Participating > row.Plugins {
				t.Fatalf("%v/%v 参与数超过插件数", row.Tier, row.Phase)
			}
			if tierIndex > 0 {
				if row.P95Ms < previous.P95Ms || row.PeakRSSMB < previous.PeakRSSMB || row.Participating < previous.Participating {
					t.Fatalf("%v 阶段指标非单调: %+v vs %+v", row.Phase, previous, row)
				}
			}
			previous = row
		}
	}
}

func TestM18CS06EmptySeedRejected(t *testing.T) {
	for _, seed := range []string{"", "   "} {
		rows, digest, err := BuildScaleMatrix(seed)
		if err == nil {
			t.Fatalf("空种子未被拒绝: %q", seed)
		}
		if !errors.Is(err, ErrScaleSeedInvalid) || !errors.Is(err, meta.ErrMetaInput) {
			t.Fatalf("种子错误未绑定冻结错误: %v", err)
		}
		if rows != nil || digest != "" {
			t.Fatalf("空种子仍返回结果: rows=%d digest=%q", len(rows), digest)
		}
	}
}

func TestM18CS06NoVerdictFields(t *testing.T) {
	rowType := reflect.TypeOf(Row{})
	for index := 0; index < rowType.NumField(); index++ {
		name := rowType.Field(index).Name
		lowered := strings.ToLower(name)
		for _, forbidden := range []string{"pass", "verdict", "status", "approve"} {
			if strings.Contains(lowered, forbidden) {
				t.Fatalf("规模矩阵行出现判定字段 %s", name)
			}
		}
	}
	if _, ok := rowType.FieldByName("Passed"); ok {
		t.Fatalf("规模矩阵行不得包含 Passed 字段")
	}
	rows, _, err := BuildScaleMatrix("m18-scale-seed")
	if err != nil {
		t.Fatalf("规模矩阵构建失败: %v", err)
	}
	for _, row := range rows {
		value := reflect.ValueOf(row)
		if _, ok := value.Type().FieldByName("Verdict"); ok {
			t.Fatalf("规模矩阵只采集指标，不得产出判词")
		}
	}
}

func TestM18CS07EmptyEvidenceBlocked(t *testing.T) {
	scenarios := []Scenario{
		{ID: "flutter-home", Surface: SurfaceFlutter, Runner: "flutter drive", DeviceRequirement: "android-arm64"},
		{ID: "web-console", Surface: SurfaceWeb, Runner: "playwright"},
	}
	report, err := EvaluateScenarios(scenarios)
	if err != nil {
		t.Fatalf("合法场景被拒绝: %v", err)
	}
	if report.Blocked != 2 || report.Mapped != 0 {
		t.Fatalf("缺证据未全部 BLOCKED: blocked=%d mapped=%d", report.Blocked, report.Mapped)
	}
	if report.Status() != ScenarioBlocked {
		t.Fatalf("报告状态错误: %v", report.Status())
	}
	for _, entry := range report.Entries {
		if entry.Status != meta.StatusBlocked {
			t.Fatalf("场景 %s 状态错误: %v", entry.ID, entry.Status)
		}
	}
	if !strings.Contains(strings.Join(report.Entries[0].Reasons, "|"), "缺少设备证据：android-arm64") {
		t.Fatalf("缺少设备证据原因未保留: %v", report.Entries[0].Reasons)
	}
}

func TestM18CS07UnknownSurfaceRejected(t *testing.T) {
	scenarios := []Scenario{{ID: "android-home", Surface: Surface("android"), Runner: "flutter drive"}}
	if _, err := EvaluateScenarios(scenarios); !errors.Is(err, ErrScenarioInvalid) {
		t.Fatalf("未知 Surface 未被拒绝: %v", err)
	} else if !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("未知 Surface 错误未回链 meta.ErrMetaInput: %v", err)
	}
	if _, err := EvaluateScenarios(nil); !errors.Is(err, ErrScenarioInvalid) {
		t.Fatalf("空场景集合未被拒绝: %v", err)
	}
}

func TestM18CS07EvidenceAttachedMapped(t *testing.T) {
	report, err := EvaluateScenarios(m18cScenarios())
	if err != nil {
		t.Fatalf("合法场景被拒绝: %v", err)
	}
	if report.Blocked != 0 || report.Mapped != len(m18cScenarios()) {
		t.Fatalf("证据齐备仍被 BLOCKED: blocked=%d mapped=%d", report.Blocked, report.Mapped)
	}
	if report.Status() != ScenarioMapped {
		t.Fatalf("报告状态错误: %v", report.Status())
	}
	mismatch := []Scenario{{ID: "flutter-home", Surface: SurfaceFlutter, Runner: "flutter drive", DeviceRequirement: "ios-simulator", EvidenceRef: "artifacts/android-arm64.json"}}
	blocked, err := EvaluateScenarios(mismatch)
	if err != nil {
		t.Fatalf("合法场景被拒绝: %v", err)
	}
	if blocked.Blocked != 1 || blocked.Entries[0].Status != meta.StatusBlocked {
		t.Fatalf("设备证据不匹配未 BLOCKED: %+v", blocked.Entries[0])
	}
}

func TestM18CS07NeverPassed(t *testing.T) {
	if ScenarioMapped == meta.StatusPassed || ScenarioBlocked == meta.StatusPassed {
		t.Fatalf("场景状态域包含 PASSED")
	}
	scenarios := m18cScenarios()
	for _, surface := range SurfaceOrder {
		scenarios = append(scenarios, Scenario{ID: "blank-" + string(surface), Surface: surface, Runner: "manual"})
	}
	report, err := EvaluateScenarios(scenarios)
	if err != nil {
		t.Fatalf("合法场景被拒绝: %v", err)
	}
	if report.Status() == meta.StatusPassed {
		t.Fatalf("场景映射产出了 PASS")
	}
	for _, entry := range report.Entries {
		if entry.Status == meta.StatusPassed {
			t.Fatalf("场景 %s 产出了 PASS", entry.ID)
		}
		if entry.Status != ScenarioBlocked && entry.Status != ScenarioMapped {
			t.Fatalf("场景 %s 状态超出闭集: %v", entry.ID, entry.Status)
		}
	}
}

func TestM18CS07DuplicateAndMissingRunnerRejected(t *testing.T) {
	duplicated := []Scenario{
		{ID: "core-boot", Surface: SurfaceCore, Runner: "go test"},
		{ID: "core-boot", Surface: SurfaceWeb, Runner: "playwright"},
	}
	if _, err := EvaluateScenarios(duplicated); !errors.Is(err, ErrScenarioInvalid) {
		t.Fatalf("重复场景标识未被拒绝: %v", err)
	}
	missingRunner := []Scenario{{ID: "core-boot", Surface: SurfaceCore, Runner: "   "}}
	if _, err := EvaluateScenarios(missingRunner); !errors.Is(err, ErrScenarioInvalid) {
		t.Fatalf("缺少 Runner 未被拒绝: %v", err)
	}
	missingID := []Scenario{{ID: "", Surface: SurfaceCore, Runner: "go test"}}
	if _, err := EvaluateScenarios(missingID); !errors.Is(err, ErrScenarioInvalid) {
		t.Fatalf("缺少标识未被拒绝: %v", err)
	}
}

func TestM18CS07SurfaceCoverage(t *testing.T) {
	scenarios := m18cScenarios()
	scenarios = append(scenarios, Scenario{ID: "fault-unplug", Surface: SurfaceFault, Runner: "go test"})
	report, err := EvaluateScenarios(scenarios)
	if err != nil {
		t.Fatalf("合法场景被拒绝: %v", err)
	}
	if len(report.Coverage) != len(SurfaceOrder) {
		t.Fatalf("覆盖面数量错误: %d", len(report.Coverage))
	}
	for index, surface := range SurfaceOrder {
		if report.Coverage[index].Surface != surface {
			t.Fatalf("覆盖面顺序错误: %v", report.Coverage[index].Surface)
		}
	}
	if coverage := report.CoverageOf(SurfaceFault); coverage.Total != 2 || coverage.Blocked != 1 || coverage.Mapped != 1 {
		t.Fatalf("fault 覆盖面统计错误: %+v", coverage)
	}
	if coverage := report.CoverageOf(SurfaceCore); coverage.Total != 1 || coverage.Mapped != 1 {
		t.Fatalf("core 覆盖面统计错误: %+v", coverage)
	}
	if ids := report.BlockedIDs(); len(ids) != 1 || ids[0] != "fault-unplug" {
		t.Fatalf("BLOCKED 清单错误: %v", ids)
	}
	if len(report.MappedIDs()) != len(m18cScenarios()) {
		t.Fatalf("MAPPED 清单错误: %v", report.MappedIDs())
	}
}
