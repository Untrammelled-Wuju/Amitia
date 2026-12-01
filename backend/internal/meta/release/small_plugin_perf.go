//go:build rsi_meta

package release

import (
	"fmt"
	"math"
	"sort"

	"github.com/u-ai/backend/internal/meta"
)

type Tier int

const (
	TierZero  Tier = 0
	TierOne   Tier = 1
	TierThree Tier = 3
	TierFive  Tier = 5
	TierTen   Tier = 10
)

type Phase string

const (
	PhaseInstall  Phase = "install"
	PhaseEnable   Phase = "enable"
	PhaseActivate Phase = "activate"
	PhaseExecute  Phase = "execute"
)

func PerfTiers() []Tier {
	return []Tier{TierZero, TierOne, TierThree, TierFive, TierTen}
}

func PerfPhases() []Phase {
	return []Phase{PhaseInstall, PhaseEnable, PhaseActivate, PhaseExecute}
}

func PerfMatrixCells() int {
	return len(PerfTiers()) * len(PerfPhases())
}

type PerfRow struct {
	Tier      Tier
	Phase     Phase
	SamplesMs []float64
	Measured  bool
	Device    string
}

type PerfRatio struct {
	Tier     Tier
	Phase    Phase
	P50Ratio float64
	P95Ratio float64
	Blocked  bool
	Reason   string
}

type PerfOptions struct {
	DeviceEvidence bool
}

func WithDeviceEvidence(enabled bool) PerfOptions {
	return PerfOptions{DeviceEvidence: enabled}
}

func DefaultPerfOptions() PerfOptions {
	return WithDeviceEvidence(false)
}

func CompareToBaseline(rows []PerfRow) ([]PerfRatio, error) {
	return CompareToBaselineWith(rows, DefaultPerfOptions())
}

func CompareToBaselineWith(rows []PerfRow, opts PerfOptions) ([]PerfRatio, error) {
	if len(rows) == 0 {
		return nil, fmt.Errorf("%w: 性能行没有任何档位数据", meta.ErrMetaInput)
	}

	baseline := make(map[Phase]PerfRow, len(PerfPhases()))
	for _, row := range rows {
		if err := validatePerfRow(row); err != nil {
			return nil, err
		}
		if row.Tier != TierZero {
			continue
		}
		if _, ok := baseline[row.Phase]; ok {
			return nil, fmt.Errorf("%w: %s 出现重复的 0 档基线", meta.ErrMetaInput, row.Phase)
		}
		baseline[row.Phase] = row
	}

	ratios := make([]PerfRatio, 0, len(rows))
	for _, row := range rows {
		if row.Tier == TierZero {
			continue
		}
		base, ok := baseline[row.Phase]
		if !ok {
			return nil, fmt.Errorf("%w: %s 缺少 0 档基线，无法计算倍数", meta.ErrMetaEvidence, row.Phase)
		}

		ratio := PerfRatio{Tier: row.Tier, Phase: row.Phase}
		if !opts.DeviceEvidence {
			ratio.Blocked = true
			ratio.Reason = fmt.Sprintf("%s %d 档未开启真机证据，禁止推断性能倍数", row.Phase, row.Tier)
			ratios = append(ratios, ratio)
			continue
		}
		if !row.Measured || len(row.SamplesMs) == 0 {
			ratio.Blocked = true
			ratio.Reason = fmt.Sprintf("%s %d 档真机不可达，样本缺失", row.Phase, row.Tier)
			ratios = append(ratios, ratio)
			continue
		}
		if !base.Measured || len(base.SamplesMs) == 0 {
			ratio.Blocked = true
			ratio.Reason = fmt.Sprintf("%s 0 档基线未实测，倍数不可信", row.Phase)
			ratios = append(ratios, ratio)
			continue
		}

		baseP50 := perfPercentile(base.SamplesMs, 50)
		baseP95 := perfPercentile(base.SamplesMs, 95)
		if baseP50 <= 0 || baseP95 <= 0 {
			return nil, fmt.Errorf("%w: %s 0 档基线耗时非正数 p50=%v p95=%v", meta.ErrMetaInput, row.Phase, baseP50, baseP95)
		}
		ratio.P50Ratio = roundTo2(perfPercentile(row.SamplesMs, 50) / baseP50)
		ratio.P95Ratio = roundTo2(perfPercentile(row.SamplesMs, 95) / baseP95)
		ratios = append(ratios, ratio)
	}

	if len(ratios) == 0 {
		return nil, fmt.Errorf("%w: 只有 0 档基线，没有任何非基线档位可比较", meta.ErrMetaInput)
	}
	sort.SliceStable(ratios, func(left, right int) bool {
		if ratios[left].Phase != ratios[right].Phase {
			return ratios[left].Phase < ratios[right].Phase
		}
		return ratios[left].Tier < ratios[right].Tier
	})
	return ratios, nil
}

func BlockedRatios(ratios []PerfRatio) []PerfRatio {
	blocked := make([]PerfRatio, 0, len(ratios))
	for _, ratio := range ratios {
		if ratio.Blocked {
			blocked = append(blocked, ratio)
		}
	}
	return blocked
}

func validatePerfRow(row PerfRow) error {
	if !knownTier(row.Tier) {
		return fmt.Errorf("%w: 档位 %d 不在 0/1/3/5/10 内", meta.ErrMetaInput, row.Tier)
	}
	if !knownPhase(row.Phase) {
		return fmt.Errorf("%w: 阶段 %q 不在 install/enable/activate/execute 内", meta.ErrMetaInput, row.Phase)
	}
	for index, sample := range row.SamplesMs {
		if sample < 0 || math.IsNaN(sample) || math.IsInf(sample, 0) {
			return fmt.Errorf("%w: %s %d 档第 %d 个样本非法 %v", meta.ErrMetaInput, row.Phase, row.Tier, index, sample)
		}
	}
	return nil
}

func knownTier(tier Tier) bool {
	for _, item := range PerfTiers() {
		if item == tier {
			return true
		}
	}
	return false
}

func knownPhase(phase Phase) bool {
	for _, item := range PerfPhases() {
		if item == phase {
			return true
		}
	}
	return false
}

func perfPercentile(values []float64, percentile int) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]float64, len(values))
	copy(sorted, values)
	sort.Float64s(sorted)
	if percentile <= 0 {
		return sorted[0]
	}
	if percentile >= 100 {
		return sorted[len(sorted)-1]
	}
	index := (len(sorted)*percentile + 99) / 100
	if index < 1 {
		index = 1
	}
	if index > len(sorted) {
		index = len(sorted)
	}
	return sorted[index-1]
}

func roundTo2(value float64) float64 {
	return math.Round(value*100) / 100
}
