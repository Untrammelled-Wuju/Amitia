//go:build rsi_meta

package release

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/meta"
)

const m18DHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func m18DStep(id string, status meta.StepStatus, exit int, hash string) StepEvidence {
	return StepEvidence{ID: id, Status: status, ExitCode: exit, LogSha256: hash}
}

func m18DFrozenPackage() FinalPackage {
	steps := make([]StepEvidence, 0, FrozenStepTotal)
	for index := 1; index <= FrozenStepTotal; index++ {
		steps = append(steps, m18DStep(fmt.Sprintf("M18-S%03d", index), meta.StatusPassed, 0, m18DHash))
	}
	return FinalPackage{Steps: steps, MetaVerdict: meta.VerdictNotProven}
}

func m18DPartialPackage() []StepEvidence {
	return []StepEvidence{
		m18DStep("M18-S01", meta.StatusPassed, 0, m18DHash),
		m18DStep("M18-S07", meta.StatusBlocked, 1, ""),
		m18DStep("M18-S09", meta.StatusFailed, 2, m18DHash),
	}
}

func m18DBaselineSamples() []float64 {
	return []float64{90, 95, 100, 105, 110}
}

func m18DPerfMatrix() []PerfRow {
	rows := make([]PerfRow, 0, PerfMatrixCells())
	for _, phase := range PerfPhases() {
		rows = append(rows, PerfRow{Tier: TierZero, Phase: phase, SamplesMs: m18DBaselineSamples(), Measured: true, Device: "host"})
	}
	scales := map[Tier]float64{TierOne: 1.2, TierThree: 1.8, TierFive: 2.4}
	for _, phase := range PerfPhases() {
		for _, tier := range []Tier{TierOne, TierThree, TierFive} {
			scale := scales[tier]
			rows = append(rows, PerfRow{
				Tier:      tier,
				Phase:     phase,
				SamplesMs: []float64{90 * scale, 95 * scale, 100 * scale, roundTo2(105 * scale), roundTo2(110 * scale)},
				Measured:  true,
				Device:    "host",
			})
		}
	}
	for _, phase := range []Phase{PhaseInstall, PhaseEnable, PhaseActivate} {
		rows = append(rows, PerfRow{
			Tier:      TierTen,
			Phase:     phase,
			SamplesMs: []float64{270, 285, 300, 390, 440},
			Measured:  true,
			Device:    "host",
		})
	}
	rows = append(rows, PerfRow{Tier: TierTen, Phase: PhaseExecute, Measured: false, Device: ""})
	return rows
}

func m18DCoverageRows() []CoverageRow {
	rows := make([]CoverageRow, 0, 10)
	for index := 1; index <= 7; index++ {
		rows = append(rows, CoverageRow{
			ToolID:        fmt.Sprintf("tool-%02d", index),
			Discoverable:  true,
			Controllable:  true,
			Substitutable: true,
			Evolvable:     true,
		})
	}
	rows = append(rows, CoverageRow{ToolID: "tool-08", Discoverable: true, Controllable: true, Substitutable: true, Gap: "无进化路径"})
	rows = append(rows, CoverageRow{ToolID: "tool-09", Discoverable: true, Controllable: true, Gap: "无可替代实现"})
	rows = append(rows, CoverageRow{ToolID: "tool-10", Gap: "四维全部未取证"})
	return rows
}

func TestM18DAssertActualPassAcceptsFrozenSteps(t *testing.T) {
	pkg := m18DFrozenPackage()
	if len(pkg.Steps) != FrozenStepTotal {
		t.Fatalf("冻结步骤数异常 %d", len(pkg.Steps))
	}
	if err := AssertActualPass(pkg); err != nil {
		t.Fatalf("完整证据包被误判: %v", err)
	}
	counts := CountByStatus(pkg)
	if counts[meta.StatusPassed] != FrozenStepTotal {
		t.Fatalf("PASSED 计数异常 %+v", counts)
	}
	reversed := make([]StepEvidence, 0, len(pkg.Steps))
	for index := len(pkg.Steps) - 1; index >= 0; index-- {
		reversed = append(reversed, pkg.Steps[index])
	}
	if pkg.Digest() != (FinalPackage{Steps: reversed, MetaVerdict: meta.VerdictNotProven}).Digest() {
		t.Fatalf("证据包摘要不稳定")
	}
}

func TestM18DAssertActualPassNamesBlockedStep(t *testing.T) {
	pkg := FinalPackage{
		Steps:       m18DPartialPackage(),
		MetaVerdict: meta.VerdictNotProven,
		Blocked:     []string{"M18-S07"},
	}
	err := AssertActualPass(pkg)
	if !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("缺少证据时未返回 ErrMetaEvidence: %v", err)
	}
	for _, id := range []string{"M18-S07", "M18-S09"} {
		if !strings.Contains(err.Error(), id) {
			t.Fatalf("错误未点名步骤 %s: %v", id, err)
		}
	}
	blockedPkg := m18DFrozenPackage()
	blockedPkg.Blocked = []string{"M18-S12"}
	err = AssertActualPass(blockedPkg)
	if !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("BLOCKED 列表非空时未返回 ErrMetaEvidence: %v", err)
	}
	if !strings.Contains(err.Error(), "M18-S12") {
		t.Fatalf("错误未点名 BLOCKED 步骤: %v", err)
	}
}

func TestM18DAssertActualPassRejectsNonzeroExit(t *testing.T) {
	pkg := FinalPackage{
		Steps: []StepEvidence{
			m18DStep("M18-S01", meta.StatusPassed, 0, m18DHash),
			m18DStep("M18-S03", meta.StatusPassed, 7, m18DHash),
		},
		MetaVerdict: meta.VerdictNotProven,
	}
	err := AssertActualPass(pkg)
	if !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("非零退出码未被拒绝: %v", err)
	}
	if !strings.Contains(err.Error(), "M18-S03") {
		t.Fatalf("错误未点名非零退出码步骤: %v", err)
	}
}

func TestM18DAssertActualPassRejectsBadLogHash(t *testing.T) {
	cases := []string{"", "  ", "deadbeef", strings.Repeat("A", 64), strings.Repeat("z", 64), m18DHash + "00"}
	for _, hash := range cases {
		pkg := FinalPackage{
			Steps: []StepEvidence{
				m18DStep("M18-S01", meta.StatusPassed, 0, m18DHash),
				m18DStep("M18-S05", meta.StatusPassed, 0, hash),
			},
			MetaVerdict: meta.VerdictNotProven,
		}
		err := AssertActualPass(pkg)
		if !errors.Is(err, meta.ErrMetaEvidence) {
			t.Fatalf("非法哈希 %q 未被拒绝: %v", hash, err)
		}
		if !strings.Contains(err.Error(), "M18-S05") {
			t.Fatalf("错误未点名非法哈希步骤: %v", err)
		}
	}
	prefixed := FinalPackage{
		Steps:       []StepEvidence{m18DStep("M18-S01", meta.StatusPassed, 0, "sha256:"+m18DHash)},
		MetaVerdict: meta.VerdictNotProven,
	}
	if err := AssertActualPass(prefixed); err != nil {
		t.Fatalf("带 sha256 前缀的合法哈希被误拒: %v", err)
	}
	empty := FinalPackage{}
	if err := AssertActualPass(empty); !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("空证据包未被拒绝: %v", err)
	}
	duplicated := FinalPackage{
		Steps: []StepEvidence{
			m18DStep("M18-S01", meta.StatusPassed, 0, m18DHash),
			m18DStep("M18-S01", meta.StatusPassed, 0, m18DHash),
		},
		MetaVerdict: meta.VerdictNotProven,
	}
	if err := AssertActualPass(duplicated); !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("重复步骤未被拒绝: %v", err)
	}
}

func TestM18DAssertActualPassRejectsSelfProvenVerdict(t *testing.T) {
	pkg := m18DFrozenPackage()
	pkg.MetaVerdict = meta.VerdictProven
	err := AssertActualPass(pkg)
	if !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("自证 PROVEN 未被拒绝: %v", err)
	}
	if !strings.Contains(err.Error(), "PROVEN") {
		t.Fatalf("错误未说明拒绝了 PROVEN: %v", err)
	}
}

func TestM18DMetaVerdictFromNeverProven(t *testing.T) {
	clean := m18DFrozenPackage()
	if verdict := MetaVerdictFrom(clean); verdict != meta.VerdictNotProven {
		t.Fatalf("全绿证据包判定异常 %s", verdict)
	}
	blocked := m18DFrozenPackage()
	blocked.Blocked = []string{"M18-S08"}
	if verdict := MetaVerdictFrom(blocked); verdict != meta.VerdictRSINotProven {
		t.Fatalf("存在 BLOCKED 时未返回 RSI_NOT_PROVEN: %s", verdict)
	}
	incomplete := FinalPackage{
		Steps:       m18DPartialPackage(),
		MetaVerdict: meta.VerdictNotProven,
	}
	if verdict := MetaVerdictFrom(incomplete); verdict != meta.VerdictRSINotProven {
		t.Fatalf("未证明时未返回 RSI_NOT_PROVEN: %s", verdict)
	}
	if verdict := MetaVerdictFrom(FinalPackage{}); verdict != meta.VerdictRSINotProven {
		t.Fatalf("空证据包未返回 RSI_NOT_PROVEN: %s", verdict)
	}
	selfProven := m18DFrozenPackage()
	selfProven.MetaVerdict = meta.VerdictProven
	verdict := MetaVerdictFrom(selfProven)
	if verdict == meta.VerdictProven {
		t.Fatalf("自证 PROVEN 被接受: %s", verdict)
	}
	if verdict != meta.VerdictRSINotProven {
		t.Fatalf("自证 PROVEN 判定异常: %s", verdict)
	}
}

func TestM18DPerfTierAndPhaseMatrix(t *testing.T) {
	tiers := PerfTiers()
	if len(tiers) != 5 {
		t.Fatalf("档位数量异常 %v", tiers)
	}
	want := []Tier{TierZero, TierOne, TierThree, TierFive, TierTen}
	for index, tier := range want {
		if tiers[index] != tier {
			t.Fatalf("档位序列异常 %v", tiers)
		}
	}
	phases := PerfPhases()
	if len(phases) != 4 {
		t.Fatalf("阶段数量异常 %v", phases)
	}
	for index, phase := range []Phase{PhaseInstall, PhaseEnable, PhaseActivate, PhaseExecute} {
		if phases[index] != phase {
			t.Fatalf("阶段序列异常 %v", phases)
		}
	}
	if PerfMatrixCells() != 20 {
		t.Fatalf("矩阵单元数异常 %d", PerfMatrixCells())
	}
	if len(m18DPerfMatrix()) != PerfMatrixCells() {
		t.Fatalf("构造矩阵尺寸异常 %d", len(m18DPerfMatrix()))
	}
}

func TestM18DCompareToBaselineMultiples(t *testing.T) {
	ratios, err := CompareToBaselineWith(m18DPerfMatrix(), WithDeviceEvidence(true))
	if err != nil {
		t.Fatalf("真机证据齐全时比较失败: %v", err)
	}
	if len(ratios) != 16 {
		t.Fatalf("倍数行数异常 %d", len(ratios))
	}
	var target *PerfRatio
	for index, ratio := range ratios {
		if ratio.Blocked {
			if ratio.Phase != PhaseExecute || ratio.Tier != TierTen {
				t.Fatalf("%s %d 档被误判 BLOCKED: %s", ratio.Phase, ratio.Tier, ratio.Reason)
			}
			continue
		}
		if ratio.Phase == PhaseInstall && ratio.Tier == TierTen {
			target = &ratios[index]
		}
	}
	if target == nil {
		t.Fatalf("缺少 install 10 档倍数")
	}
	if target.P50Ratio != 3 || target.P95Ratio != 4 {
		t.Fatalf("倍数计算异常 p50=%v p95=%v", target.P50Ratio, target.P95Ratio)
	}
}

func TestM18DCompareToBaselineBlockedWithoutDevice(t *testing.T) {
	ratios, err := CompareToBaseline(m18DPerfMatrix())
	if err != nil {
		t.Fatalf("缺少真机证据时应标 BLOCKED 而非报错: %v", err)
	}
	if len(ratios) != 16 {
		t.Fatalf("倍数行数异常 %d", len(ratios))
	}
	for _, ratio := range ratios {
		if !ratio.Blocked {
			t.Fatalf("%s %d 档在无真机证据时未标 BLOCKED", ratio.Phase, ratio.Tier)
		}
		if ratio.P50Ratio != 0 || ratio.P95Ratio != 0 {
			t.Fatalf("%s %d 档在无真机证据时编造了倍数 p50=%v p95=%v", ratio.Phase, ratio.Tier, ratio.P50Ratio, ratio.P95Ratio)
		}
		if strings.TrimSpace(ratio.Reason) == "" {
			t.Fatalf("%s %d 档 BLOCKED 未给出原因", ratio.Phase, ratio.Tier)
		}
	}
	if len(BlockedRatios(ratios)) != len(ratios) {
		t.Fatalf("BLOCKED 行统计异常")
	}
}

func TestM18DCompareToBaselineBlockedWhenDeviceUnreachable(t *testing.T) {
	rows := []PerfRow{
		{Tier: TierZero, Phase: PhaseInstall, SamplesMs: m18DBaselineSamples(), Measured: true, Device: "host"},
		{Tier: TierTen, Phase: PhaseInstall, Measured: false},
	}
	ratios, err := CompareToBaselineWith(rows, WithDeviceEvidence(true))
	if err != nil {
		t.Fatalf("真机不可达时应标 BLOCKED 而非报错: %v", err)
	}
	if len(ratios) != 1 {
		t.Fatalf("倍数行数异常 %d", len(ratios))
	}
	ratio := ratios[0]
	if !ratio.Blocked {
		t.Fatalf("真机不可达的行未标 BLOCKED")
	}
	if ratio.P50Ratio != 0 || ratio.P95Ratio != 0 {
		t.Fatalf("真机不可达时编造了倍数 p50=%v p95=%v", ratio.P50Ratio, ratio.P95Ratio)
	}
	if !strings.Contains(ratio.Reason, "不可达") {
		t.Fatalf("BLOCKED 原因未说明真机不可达: %s", ratio.Reason)
	}
	unmeasuredBaseline := []PerfRow{
		{Tier: TierZero, Phase: PhaseExecute},
		{Tier: TierOne, Phase: PhaseExecute, SamplesMs: []float64{10, 20}, Measured: true},
	}
	blocked, err := CompareToBaselineWith(unmeasuredBaseline, WithDeviceEvidence(true))
	if err != nil {
		t.Fatalf("0 档未实测时应标 BLOCKED 而非报错: %v", err)
	}
	if !blocked[0].Blocked || blocked[0].P50Ratio != 0 {
		t.Fatalf("0 档未实测时倍数不可信: %+v", blocked[0])
	}
}

func TestM18DCompareToBaselineRejectsMissingBaseline(t *testing.T) {
	rows := []PerfRow{
		{Tier: TierZero, Phase: PhaseInstall, SamplesMs: m18DBaselineSamples(), Measured: true},
		{Tier: TierFive, Phase: PhaseInstall, SamplesMs: []float64{200, 210}, Measured: true},
		{Tier: TierFive, Phase: PhaseExecute, SamplesMs: []float64{200, 210}, Measured: true},
	}
	_, err := CompareToBaselineWith(rows, WithDeviceEvidence(true))
	if !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("缺少 0 档基线未返回 ErrMetaEvidence: %v", err)
	}
	if !strings.Contains(err.Error(), string(PhaseExecute)) {
		t.Fatalf("错误未点名缺失基线的阶段: %v", err)
	}
	if _, err := CompareToBaselineWith(nil, WithDeviceEvidence(true)); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("空行未返回 ErrMetaInput: %v", err)
	}
	onlyBaseline := []PerfRow{{Tier: TierZero, Phase: PhaseInstall, SamplesMs: m18DBaselineSamples(), Measured: true}}
	if _, err := CompareToBaselineWith(onlyBaseline, WithDeviceEvidence(true)); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("只有基线未报错: %v", err)
	}
}

func TestM18DCompareToBaselineRejectsUnknownTier(t *testing.T) {
	rows := []PerfRow{
		{Tier: TierZero, Phase: PhaseInstall, SamplesMs: m18DBaselineSamples(), Measured: true},
		{Tier: Tier(2), Phase: PhaseInstall, SamplesMs: []float64{1, 2}, Measured: true},
	}
	if _, err := CompareToBaselineWith(rows, WithDeviceEvidence(true)); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("未知档位未返回 ErrMetaInput: %v", err)
	}
	badPhase := []PerfRow{
		{Tier: TierZero, Phase: PhaseExecute, SamplesMs: m18DBaselineSamples(), Measured: true},
		{Tier: TierOne, Phase: Phase("startup"), SamplesMs: []float64{1, 2}, Measured: true},
	}
	if _, err := CompareToBaselineWith(badPhase, WithDeviceEvidence(true)); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("未知阶段未返回 ErrMetaInput: %v", err)
	}
	negative := []PerfRow{
		{Tier: TierZero, Phase: PhaseInstall, SamplesMs: m18DBaselineSamples(), Measured: true},
		{Tier: TierOne, Phase: PhaseInstall, SamplesMs: []float64{-1, 2}, Measured: true},
	}
	if _, err := CompareToBaselineWith(negative, WithDeviceEvidence(true)); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("负数样本未返回 ErrMetaInput: %v", err)
	}
}

func TestM18DSummarizeCountsEachDimension(t *testing.T) {
	rows := m18DCoverageRows()
	if err := ValidateCoverageRows(rows); err != nil {
		t.Fatalf("合法覆盖表被判非法: %v", err)
	}
	summary := Summarize(rows)
	if summary.Total != 10 || summary.Discoverable != 9 || summary.Controllable != 9 || summary.Substitutable != 8 || summary.Evolvable != 7 {
		t.Fatalf("四维计数异常 %+v", summary)
	}
	if summary.FullyCovered != 7 || summary.Gaps != 3 {
		t.Fatalf("全覆盖与缺口计数异常 %+v", summary)
	}
	if summary.AllDimensionsProven() {
		t.Fatalf("存在缺口时不得判定四维全证")
	}
	counts := Summarize(nil)
	if counts.Total != 0 || counts.AllDimensionsProven() {
		t.Fatalf("空表判定异常 %+v", counts)
	}
}

func TestM18DDenyAdapterInflation(t *testing.T) {
	rows := m18DCoverageRows()
	summary := Summarize(rows)
	err := DenyAdapterInflation(len(rows), summary)
	if !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("adapter 数量冒充全覆盖未返回 ErrMetaEvidence: %v", err)
	}
	for _, dim := range []string{"可发现", "可控", "可替代", "可进化"} {
		if !strings.Contains(err.Error(), dim) {
			t.Fatalf("错误未列出维度 %s: %v", dim, err)
		}
	}
	provenRows := rows[:7]
	proven := Summarize(provenRows)
	if !proven.AllDimensionsProven() {
		t.Fatalf("逐项取证的覆盖表未判定全证: %+v", proven)
	}
	if err := DenyAdapterInflation(7, proven); err != nil {
		t.Fatalf("四维逐项取证时误报: %v", err)
	}
	if err := DenyAdapterInflation(3, summary); !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("adapter 数与工具总数不一致未报错: %v", err)
	}
	if err := DenyAdapterInflation(0, Summarize(nil)); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("空统计未返回 ErrMetaInput: %v", err)
	}
	if err := DenyAdapterInflation(-1, proven); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("负 adapter 未返回 ErrMetaInput: %v", err)
	}
	withGap := Summarize([]CoverageRow{{
		ToolID: "tool-11", Discoverable: true, Controllable: true, Substitutable: true, Evolvable: true, Gap: "未接入进化回路",
	}})
	if withGap.AllDimensionsProven() {
		t.Fatalf("存在缺口文本时不得判定全证")
	}
	if err := DenyAdapterInflation(1, withGap); !errors.Is(err, meta.ErrMetaEvidence) {
		t.Fatalf("缺口未取证时未报错: %v", err)
	}
}

func TestM18DValidateCoverageRows(t *testing.T) {
	if err := ValidateCoverageRows([]CoverageRow{{ToolID: "a"}, {ToolID: ""}}); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("空工具标识未返回 ErrMetaInput: %v", err)
	}
	if err := ValidateCoverageRows([]CoverageRow{{ToolID: "a"}, {ToolID: "a"}}); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("重复工具标识未返回 ErrMetaInput: %v", err)
	}
	if err := ValidateCoverageRows([]CoverageRow{{ToolID: " a "}, {ToolID: "b"}}); err != nil {
		t.Fatalf("合法覆盖表被误拒: %v", err)
	}
}

func TestM18DEvidence(t *testing.T) {
	clean := m18DFrozenPackage()
	if err := AssertActualPass(clean); err != nil {
		t.Fatalf("冻结证据包未通过: %v", err)
	}
	counts := CountByStatus(clean)

	blockedPackage := m18DFrozenPackage()
	blockedPackage.Blocked = []string{"M18-S07"}
	blockedErr := AssertActualPass(blockedPackage)

	exitPackage := FinalPackage{
		Steps:       []StepEvidence{m18DStep("M18-S03", meta.StatusPassed, 7, m18DHash)},
		MetaVerdict: meta.VerdictNotProven,
	}
	exitErr := AssertActualPass(exitPackage)

	hashPackage := FinalPackage{
		Steps:       []StepEvidence{m18DStep("M18-S05", meta.StatusPassed, 0, "")},
		MetaVerdict: meta.VerdictNotProven,
	}
	hashErr := AssertActualPass(hashPackage)

	selfProven := m18DFrozenPackage()
	selfProven.MetaVerdict = meta.VerdictProven
	provenErr := AssertActualPass(selfProven)

	reversed := make([]StepEvidence, 0, len(clean.Steps))
	for index := len(clean.Steps) - 1; index >= 0; index-- {
		reversed = append(reversed, clean.Steps[index])
	}
	digestStable := clean.Digest() == (FinalPackage{Steps: reversed, MetaVerdict: meta.VerdictNotProven}).Digest()

	fmt.Printf("m18-s08 summary {\"steps\":%d,\"passed\":%d,\"blocked\":%d,\"blockedNamed\":%t,\"exitNamed\":%t,\"hashNamed\":%t,\"provenRefused\":%t,\"blockedVerdict\":%q,\"cleanVerdict\":%q,\"digestStable\":%t}\n",
		len(clean.Steps), counts[meta.StatusPassed], len(clean.Blocked),
		blockedErr != nil && strings.Contains(blockedErr.Error(), "M18-S07"),
		exitErr != nil && strings.Contains(exitErr.Error(), "M18-S03"),
		hashErr != nil && strings.Contains(hashErr.Error(), "M18-S05"),
		provenErr != nil && errors.Is(provenErr, meta.ErrMetaEvidence),
		string(MetaVerdictFrom(blockedPackage)), string(MetaVerdictFrom(clean)), digestStable)

	ratios, err := CompareToBaselineWith(m18DPerfMatrix(), WithDeviceEvidence(true))
	if err != nil {
		t.Fatalf("真机证据齐全时比较失败: %v", err)
	}
	blockedRatios, err := CompareToBaseline(m18DPerfMatrix())
	if err != nil {
		t.Fatalf("无真机证据时比较失败: %v", err)
	}
	zeroFabricated := true
	for _, ratio := range blockedRatios {
		if !ratio.Blocked || ratio.P50Ratio != 0 || ratio.P95Ratio != 0 {
			zeroFabricated = false
		}
	}
	var installTen PerfRatio
	for _, ratio := range ratios {
		if ratio.Phase == PhaseInstall && ratio.Tier == TierTen {
			installTen = ratio
		}
	}
	unreachable, err := CompareToBaselineWith([]PerfRow{
		{Tier: TierZero, Phase: PhaseInstall, SamplesMs: m18DBaselineSamples(), Measured: true},
		{Tier: TierTen, Phase: PhaseInstall, Measured: false},
	}, WithDeviceEvidence(true))
	if err != nil {
		t.Fatalf("真机不可达时比较失败: %v", err)
	}
	missingBaseline, missingErr := CompareToBaselineWith([]PerfRow{
		{Tier: TierZero, Phase: PhaseInstall, SamplesMs: m18DBaselineSamples(), Measured: true},
		{Tier: TierFive, Phase: PhaseInstall, SamplesMs: []float64{200, 210}, Measured: true},
		{Tier: TierFive, Phase: PhaseExecute, SamplesMs: []float64{200, 210}, Measured: true},
	}, WithDeviceEvidence(true))
	unknownTier, unknownErr := CompareToBaselineWith([]PerfRow{
		{Tier: TierZero, Phase: PhaseInstall, SamplesMs: m18DBaselineSamples(), Measured: true},
		{Tier: Tier(2), Phase: PhaseInstall, SamplesMs: []float64{1, 2}, Measured: true},
	}, WithDeviceEvidence(true))

	fmt.Printf("m18-s11 summary {\"tierCount\":%d,\"phaseCount\":%d,\"matrixCells\":%d,\"ratioRows\":%d,\"blockedWithoutDevice\":%d,\"blockedUnreachable\":%d,\"p50Multiple\":%.2f,\"p95Multiple\":%.2f,\"zeroFabricated\":%t,\"deviceSwitch\":%t,\"missingBaselineRejected\":%t,\"unknownTierRejected\":%t}\n",
		len(PerfTiers()), len(PerfPhases()), PerfMatrixCells(), len(ratios), len(BlockedRatios(blockedRatios)),
		len(BlockedRatios(unreachable)), installTen.P50Ratio, installTen.P95Ratio, zeroFabricated,
		WithDeviceEvidence(true).DeviceEvidence && !DefaultPerfOptions().DeviceEvidence,
		missingBaseline == nil && errors.Is(missingErr, meta.ErrMetaEvidence),
		unknownTier == nil && errors.Is(unknownErr, meta.ErrMetaInput))

	coverageRows := m18DCoverageRows()
	summary := Summarize(coverageRows)
	inflatedErr := DenyAdapterInflation(len(coverageRows), summary)
	fullRows := coverageRows[:7]
	fullSummary := Summarize(fullRows)
	accepted := DenyAdapterInflation(len(fullRows), fullSummary) == nil
	mismatch := DenyAdapterInflation(3, summary)
	empty := DenyAdapterInflation(0, Summarize(nil))
	duplicate := ValidateCoverageRows(append(append([]CoverageRow{}, coverageRows...), CoverageRow{ToolID: "tool-01"}))

	fmt.Printf("m18-s12 summary {\"tools\":%d,\"discoverable\":%d,\"controllable\":%d,\"substitutable\":%d,\"evolvable\":%d,\"fullyCovered\":%d,\"gaps\":%d,\"adapterDenied\":%t,\"fullAccepted\":%t,\"mismatchDenied\":%t,\"emptyDenied\":%t,\"duplicateDenied\":%t}\n",
		summary.Total, summary.Discoverable, summary.Controllable, summary.Substitutable, summary.Evolvable,
		summary.FullyCovered, summary.Gaps,
		errors.Is(inflatedErr, meta.ErrMetaEvidence), accepted,
		errors.Is(mismatch, meta.ErrMetaEvidence), errors.Is(empty, meta.ErrMetaInput),
		errors.Is(duplicate, meta.ErrMetaInput))
}
