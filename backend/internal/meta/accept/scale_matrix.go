//go:build rsi_meta

package accept

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

var ErrScaleSeedInvalid = fmt.Errorf("%w: 规模矩阵种子非法", meta.ErrMetaInput)

type ScaleTier int

const (
	Tier100  ScaleTier = 100
	Tier500  ScaleTier = 500
	Tier1000 ScaleTier = 1000
	Tier2000 ScaleTier = 2000
)

var ScaleTiers = []ScaleTier{Tier100, Tier500, Tier1000, Tier2000}

type ScalePhase string

const (
	PhaseInstalled  ScalePhase = "installed"
	PhaseEnabled    ScalePhase = "enabled"
	PhaseActivated  ScalePhase = "activated"
	PhaseConcurrent ScalePhase = "concurrent"
)

var ScalePhases = []ScalePhase{PhaseInstalled, PhaseEnabled, PhaseActivated, PhaseConcurrent}

type phaseProfile struct {
	participantPct int
	p95Base        int
	p95Step        int
	rssKbPerPlugin int
	queueWeight    int
	cpuWeight      int
}

type scaleCell struct {
	phase   ScalePhase
	profile phaseProfile
}

var scaleCells = []scaleCell{
	{phase: PhaseInstalled, profile: phaseProfile{participantPct: 100, p95Base: 40, p95Step: 6, rssKbPerPlugin: 320, queueWeight: 0, cpuWeight: 2}},
	{phase: PhaseEnabled, profile: phaseProfile{participantPct: 70, p95Base: 55, p95Step: 9, rssKbPerPlugin: 480, queueWeight: 1, cpuWeight: 3}},
	{phase: PhaseActivated, profile: phaseProfile{participantPct: 45, p95Base: 90, p95Step: 16, rssKbPerPlugin: 900, queueWeight: 2, cpuWeight: 6}},
	{phase: PhaseConcurrent, profile: phaseProfile{participantPct: 12, p95Base: 130, p95Step: 34, rssKbPerPlugin: 1400, queueWeight: 5, cpuWeight: 14}},
}

type Row struct {
	Tier          ScaleTier
	Phase         ScalePhase
	Plugins       int
	Participating int
	P95Ms         int
	P99Ms         int
	PeakRSSMB     int
	QueueDepth    int
	CpuPctX100    int
	Samples       int
	Digest        string
}

func scaleEntropy(seed string, tier ScaleTier, phase ScalePhase, channel string) uint64 {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s\x00%s", seed, int(tier), string(phase), channel)))
	return binary.BigEndian.Uint64(sum[:8])
}

func scaleJitter(seed string, tier ScaleTier, phase ScalePhase, channel string, span int) int {
	if span <= 0 {
		return 0
	}
	return int(scaleEntropy(seed, tier, phase, channel) % uint64(span))
}

func buildScaleRow(seed string, tier ScaleTier, cell scaleCell) Row {
	plugins := int(tier)
	profile := cell.profile
	participating := plugins*profile.participantPct/100 + scaleJitter(seed, tier, cell.phase, "participation", 1+plugins/50)
	if participating > plugins {
		participating = plugins
	}
	p95 := profile.p95Base + (plugins/100)*profile.p95Step + scaleJitter(seed, tier, cell.phase, "p95", 1+profile.p95Step)
	p99 := p95*13/10 + scaleJitter(seed, tier, cell.phase, "p99", 1+profile.p95Step/2)
	rss := 220 + plugins*profile.rssKbPerPlugin/1024 + scaleJitter(seed, tier, cell.phase, "rss", 8)
	queue := 8 + plugins*profile.queueWeight/1000 + scaleJitter(seed, tier, cell.phase, "queue", 1+plugins/100)
	cpu := 2000 + plugins*profile.cpuWeight + scaleJitter(seed, tier, cell.phase, "cpu", 7)
	samples := 20 + scaleJitter(seed, tier, cell.phase, "samples", 3)
	return Row{
		Tier:          tier,
		Phase:         cell.phase,
		Plugins:       plugins,
		Participating: participating,
		P95Ms:         p95,
		P99Ms:         p99,
		PeakRSSMB:     rss,
		QueueDepth:    queue,
		CpuPctX100:    cpu,
		Samples:       samples,
		Digest: meta.MetaDigest(
			"m18-row-",
			fmt.Sprintf("%d", int(tier)),
			string(cell.phase),
			fmt.Sprintf("%d", plugins),
			fmt.Sprintf("%d", participating),
			fmt.Sprintf("%d", p95),
			fmt.Sprintf("%d", p99),
			fmt.Sprintf("%d", rss),
			fmt.Sprintf("%d", queue),
			fmt.Sprintf("%d", cpu),
			fmt.Sprintf("%d", samples),
		),
	}
}

func matrixDigest(seed string, rows []Row) string {
	parts := make([]string, 0, len(rows)+1)
	parts = append(parts, seed)
	for _, row := range rows {
		parts = append(parts, row.Digest)
	}
	return meta.MetaDigest("m18-scale-", parts...)
}

func BuildScaleMatrix(seed string) ([]Row, string, error) {
	clean := strings.TrimSpace(seed)
	if clean == "" {
		return nil, "", fmt.Errorf("%w: 规模矩阵种子不能为空", ErrScaleSeedInvalid)
	}
	rows := make([]Row, 0, len(ScaleTiers)*len(scaleCells))
	for _, tier := range ScaleTiers {
		for _, cell := range scaleCells {
			rows = append(rows, buildScaleRow(clean, tier, cell))
		}
	}
	return rows, matrixDigest(clean, rows), nil
}
