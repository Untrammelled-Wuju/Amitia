//go:build rsi_meta

package accept

import (
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

var ErrScenarioInvalid = fmt.Errorf("%w: 多端场景映射输入非法", meta.ErrMetaInput)

type Surface string

const (
	SurfaceCore       Surface = "core"
	SurfaceFlutter    Surface = "flutter"
	SurfaceWeb        Surface = "web"
	SurfaceElectron   Surface = "electron"
	SurfaceCoord      Surface = "coord"
	SurfacePermission Surface = "permission"
	SurfaceFault      Surface = "fault"
)

var SurfaceOrder = []Surface{
	SurfaceCore,
	SurfaceFlutter,
	SurfaceWeb,
	SurfaceElectron,
	SurfaceCoord,
	SurfacePermission,
	SurfaceFault,
}

func (s Surface) Known() bool {
	for _, surface := range SurfaceOrder {
		if surface == s {
			return true
		}
	}
	return false
}

const (
	ScenarioBlocked meta.StepStatus = meta.StatusBlocked
	ScenarioMapped  meta.StepStatus = "MAPPED"
)

type Scenario struct {
	ID                string
	Surface           Surface
	Runner            string
	DeviceRequirement string
	EvidenceRef       string
}

type ScenarioEntry struct {
	ID                string
	Surface           Surface
	Runner            string
	DeviceRequirement string
	EvidenceRef       string
	Status            meta.StepStatus
	Reasons           []string
}

type SurfaceCoverage struct {
	Surface Surface
	Total   int
	Blocked int
	Mapped  int
}

type Report struct {
	Entries  []ScenarioEntry
	Coverage []SurfaceCoverage
	Blocked  int
	Mapped   int
}

func (r Report) Status() meta.StepStatus {
	if r.Blocked > 0 || len(r.Entries) == 0 {
		return ScenarioBlocked
	}
	return ScenarioMapped
}

func (r Report) BlockedIDs() []string {
	ids := make([]string, 0, r.Blocked)
	for _, entry := range r.Entries {
		if entry.Status == ScenarioBlocked {
			ids = append(ids, entry.ID)
		}
	}
	return ids
}

func (r Report) MappedIDs() []string {
	ids := make([]string, 0, r.Mapped)
	for _, entry := range r.Entries {
		if entry.Status == ScenarioMapped {
			ids = append(ids, entry.ID)
		}
	}
	return ids
}

func (r Report) CoverageOf(surface Surface) SurfaceCoverage {
	for _, coverage := range r.Coverage {
		if coverage.Surface == surface {
			return coverage
		}
	}
	return SurfaceCoverage{Surface: surface}
}

func validateScenarios(scenarios []Scenario) error {
	if len(scenarios) == 0 {
		return fmt.Errorf("%w: 场景集合为空", ErrScenarioInvalid)
	}
	seen := make(map[string]bool, len(scenarios))
	for index, scenario := range scenarios {
		id := strings.TrimSpace(scenario.ID)
		if id == "" {
			return fmt.Errorf("%w: 第 %d 个场景缺少标识", ErrScenarioInvalid, index)
		}
		if seen[id] {
			return fmt.Errorf("%w: 重复场景标识 %s", ErrScenarioInvalid, id)
		}
		seen[id] = true
		if strings.TrimSpace(scenario.Runner) == "" {
			return fmt.Errorf("%w: 场景 %s 缺少 Runner", ErrScenarioInvalid, id)
		}
		if !scenario.Surface.Known() {
			return fmt.Errorf("%w: 场景 %s 使用未知 Surface %q", ErrScenarioInvalid, id, string(scenario.Surface))
		}
	}
	return nil
}

func evaluateScenario(scenario Scenario) ScenarioEntry {
	id := strings.TrimSpace(scenario.ID)
	evidence := strings.TrimSpace(scenario.EvidenceRef)
	device := strings.TrimSpace(scenario.DeviceRequirement)
	entry := ScenarioEntry{
		ID:                id,
		Surface:           scenario.Surface,
		Runner:            strings.TrimSpace(scenario.Runner),
		DeviceRequirement: device,
		EvidenceRef:       evidence,
		Status:            ScenarioBlocked,
		Reasons:           []string{},
	}
	if evidence == "" {
		entry.Reasons = append(entry.Reasons, "证据引用为空，场景不可判定")
		if device != "" {
			entry.Reasons = append(entry.Reasons, "缺少设备证据："+device)
		}
		return entry
	}
	if device != "" && !strings.Contains(strings.ToLower(evidence), strings.ToLower(device)) {
		entry.Reasons = append(entry.Reasons, "设备证据与要求不匹配："+device)
		return entry
	}
	entry.Status = ScenarioMapped
	entry.Reasons = append(entry.Reasons, "证据已映射，待设备实跑确认")
	return entry
}

func EvaluateScenarios(scenarios []Scenario) (Report, error) {
	if err := validateScenarios(scenarios); err != nil {
		return Report{}, err
	}
	report := Report{
		Entries:  make([]ScenarioEntry, 0, len(scenarios)),
		Coverage: make([]SurfaceCoverage, 0, len(SurfaceOrder)),
	}
	index := make(map[Surface]int, len(SurfaceOrder))
	for _, surface := range SurfaceOrder {
		index[surface] = len(report.Coverage)
		report.Coverage = append(report.Coverage, SurfaceCoverage{Surface: surface})
	}
	for _, scenario := range scenarios {
		entry := evaluateScenario(scenario)
		report.Entries = append(report.Entries, entry)
		slot := index[entry.Surface]
		report.Coverage[slot].Total++
		if entry.Status == ScenarioBlocked {
			report.Coverage[slot].Blocked++
			report.Blocked++
			continue
		}
		report.Coverage[slot].Mapped++
		report.Mapped++
	}
	return report, nil
}
