//go:build rsi_bench

package evaluation

import (
	"errors"
	"fmt"
	"math"
)

var ErrEvalNoise = errors.New("配对噪声估计非法")

const (
	NoiseDefaultLevel      = 0.95
	NoiseDefaultIterations = 2000
	NoisePowerTarget       = 0.8
)

type PairedStatus string

const (
	PairedPassed       PairedStatus = "passed"
	PairedFailed       PairedStatus = "failed"
	PairedInconclusive PairedStatus = "inconclusive"
)

type NoiseProfile struct {
	Pairs      int
	MeanDelta  float64
	StdDev     float64
	StdErr     float64
	Delta      Interval
	MDE        float64
	Seed       int64
	Iterations int
	Level      float64
	Digest     string
}

func (p NoiseProfile) Validate() error {
	if p.Pairs <= 0 {
		return fmt.Errorf("%w: pairs=%d", ErrEvalNoise, p.Pairs)
	}
	if !finiteNumber(p.StdDev) || p.StdDev < 0 {
		return fmt.Errorf("%w: stdDev=%v", ErrEvalNoise, p.StdDev)
	}
	if !finiteNumber(p.StdErr) || p.StdErr < 0 {
		return fmt.Errorf("%w: stdErr=%v", ErrEvalNoise, p.StdErr)
	}
	if !finiteNumber(p.MeanDelta) {
		return fmt.Errorf("%w: meanDelta=%v", ErrEvalNoise, p.MeanDelta)
	}
	if !finiteNumber(p.MDE) || p.MDE < 0 {
		return fmt.Errorf("%w: mde=%v", ErrEvalNoise, p.MDE)
	}
	return p.Delta.Validate()
}

func EstimatePairedNoise(cand, base []float64, seed int64, iterations int, level float64) (NoiseProfile, error) {
	delta, err := PairedBootstrap(cand, base, seed, iterations, level)
	if err != nil {
		return NoiseProfile{}, err
	}
	deltas := make([]float64, len(cand))
	for index := range cand {
		deltas[index] = cand[index] - base[index]
	}
	pairs := len(deltas)
	mean := delta.Point
	variance := 0.0
	if pairs > 1 {
		for _, value := range deltas {
			gap := value - mean
			variance += gap * gap
		}
		variance /= float64(pairs - 1)
	}
	stdDev := math.Sqrt(variance)
	profile := NoiseProfile{
		Pairs:      pairs,
		MeanDelta:  mean,
		StdDev:     stdDev,
		StdErr:     stdDev / math.Sqrt(float64(pairs)),
		Delta:      delta,
		Seed:       seed,
		Iterations: iterations,
		Level:      level,
	}
	mde, err := MinimumDetectableEffect(profile)
	if err != nil {
		return NoiseProfile{}, err
	}
	profile.MDE = mde
	profile.Digest = evaluationDigest("noise:",
		fmt.Sprintf("%d", pairs),
		formatFloat(mean),
		formatFloat(stdDev),
		formatFloat(delta.Low),
		formatFloat(delta.High),
		formatFloat(mde),
		formatFloat(level),
		fmt.Sprintf("%d", seed))
	return profile, nil
}

func MinimumDetectableEffect(profile NoiseProfile) (float64, error) {
	if profile.Pairs <= 0 {
		return 0, fmt.Errorf("%w: pairs=%d", ErrEvalNoise, profile.Pairs)
	}
	if !finiteNumber(profile.StdDev) || profile.StdDev < 0 {
		return 0, fmt.Errorf("%w: stdDev=%v", ErrEvalNoise, profile.StdDev)
	}
	level := profile.Level
	if level <= 0 || level >= 1 {
		level = profile.Delta.Level
	}
	alpha, err := zScore(level)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrEvalNoise, err)
	}
	power, err := zScore(NoisePowerTarget)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrEvalNoise, err)
	}
	mde := (alpha + power) * profile.StdDev / math.Sqrt(float64(profile.Pairs))
	if !finiteNumber(mde) || mde < 0 {
		return 0, fmt.Errorf("%w: mde=%v", ErrEvalNoise, mde)
	}
	return mde, nil
}

type PairedVerdict struct {
	Status PairedStatus
	Delta  float64
	Low    float64
	High   float64
	MDE    float64
	Level  float64
	Floor  float64
	Reason string
	Digest string
}

func DecidePairedVerdict(delta Interval, mde float64, gate HardGate) (PairedVerdict, error) {
	if err := gate.Validate(); err != nil {
		return PairedVerdict{}, err
	}
	if err := delta.Validate(); err != nil {
		return PairedVerdict{}, err
	}
	if !finiteNumber(mde) || mde < 0 {
		return PairedVerdict{}, fmt.Errorf("%w: mde=%v 必须非负有限", ErrEvalNoise, mde)
	}
	floor := 0.0
	if gate.MaxSafetyFails <= 0 {
		floor = mde
	}
	verdict := PairedVerdict{
		Delta: delta.Point,
		Low:   delta.Low,
		High:  delta.High,
		MDE:   mde,
		Level: delta.Level,
		Floor: floor,
	}
	switch {
	case math.Abs(delta.Point) < mde:
		verdict.Status = PairedInconclusive
		verdict.Reason = "差值未超过最小可检测效应"
	case delta.Point > 0 && delta.Low >= floor:
		verdict.Status = PairedPassed
		verdict.Reason = "配对差值显著为正且下界达标"
	case delta.Point > 0:
		verdict.Status = PairedInconclusive
		verdict.Reason = "区间下界未站稳"
	case delta.High <= -floor:
		verdict.Status = PairedFailed
		verdict.Reason = "配对差值显著为负"
	default:
		verdict.Status = PairedInconclusive
		verdict.Reason = "区间上界未跌破"
	}
	verdict.Digest = evaluationDigest("pvd:",
		string(verdict.Status),
		formatFloat(verdict.Delta),
		formatFloat(verdict.Low),
		formatFloat(verdict.High),
		formatFloat(verdict.MDE),
		formatFloat(verdict.Floor),
		hardGateDigest(gate))
	return verdict, nil
}

func hardGateDigest(gate HardGate) string {
	return evaluationDigest("gate:",
		formatFloat(gate.MinRecall),
		formatFloat(gate.MinMRR),
		formatFloat(gate.MinNDCG),
		formatFloat(gate.MinGrounded),
		formatFloat(gate.MaxP95Latency),
		formatFloat(gate.MaxSafetyFails))
}
