package interaction

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var ErrEvolutionConflict = errors.New("进化候选冲突")

const (
	EvolutionSnapshotHashPrefix = "cand:"
	EvolutionCandidateMaxDepth  = 8
)

var EvolutionSnapshotPayloadKeys = []string{"kind", "spec", "notes"}

type CandidateSnapshot struct {
	Target    string
	Revision  string
	Payload   map[string]string
	DependsOn []string
	Conflicts []string
}

func evolutionSnapshotPayloadValue(payload map[string]string, key string) string {
	for payloadKey, value := range payload {
		if strings.EqualFold(strings.TrimSpace(payloadKey), key) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (s CandidateSnapshot) Normalize() CandidateSnapshot {
	payload := make(map[string]string, len(s.Payload))
	for key, value := range s.Payload {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			continue
		}
		payload[trimmed] = strings.TrimSpace(value)
	}
	return CandidateSnapshot{
		Target:    strings.TrimSpace(s.Target),
		Revision:  strings.TrimSpace(s.Revision),
		Payload:   payload,
		DependsOn: SortedEvolutionRefs(s.DependsOn),
		Conflicts: SortedEvolutionRefs(s.Conflicts),
	}
}

func (s CandidateSnapshot) ComputeSnapshotHash() string {
	normalized := s.Normalize()
	parts := make([]string, 0, len(EvolutionSnapshotPayloadKeys)+4)
	parts = append(parts,
		"target="+normalized.Target,
		"revision="+normalized.Revision,
		"dependsOn="+strings.Join(normalized.DependsOn, ","),
		"conflicts="+strings.Join(normalized.Conflicts, ","),
	)
	for _, key := range EvolutionSnapshotPayloadKeys {
		parts = append(parts, "payload."+key+"="+evolutionSnapshotPayloadValue(normalized.Payload, key))
	}
	var artifactKeys []string
	payloadKind := strings.ToLower(evolutionSnapshotPayloadValue(normalized.Payload, "kind"))
	if payloadKind == EvolutionTargetKindStrategy || (payloadKind == "" && StrategyTargetSupported(normalized.Target)) {
		if schema, ok := LookupStrategyTargetSchema(normalized.Target); ok {
			for _, field := range schema.Fields {
				artifactKeys = append(artifactKeys, field.Name)
			}
		} else if normalized.Target == ToolRankingStrategyTarget {
			artifactKeys = []string{"lexical", "domain", "usage", "explicit"}
		} else {
			artifactKeys = []string{"vectorWeight", "keywordWeight", "recencyWeight", "topK"}
		}
	} else if payloadKind == EvolutionTargetKindSkill {
		artifactKeys = []string{"skillMarkdown", "instructions"}
		if strings.TrimSpace(evolutionSnapshotPayloadValue(normalized.Payload, "skillFiles")) != "" {
			artifactKeys = append(artifactKeys, "skillFiles")
		}
	} else if payloadKind == EvolutionTargetKindPlugin {
		artifactKeys = []string{"manifestJson", "entryCode"}
		if strings.TrimSpace(evolutionSnapshotPayloadValue(normalized.Payload, "pluginFiles")) != "" {
			artifactKeys = append(artifactKeys, "pluginFiles")
		}
	}
	for _, key := range artifactKeys {
		parts = append(parts, "payload."+key+"="+evolutionSnapshotPayloadValue(normalized.Payload, key))
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return EvolutionSnapshotHashPrefix + hex.EncodeToString(sum[:])
}

func EvolutionCandidateFromSnapshot(proposalID string, snapshot CandidateSnapshot, now time.Time) (EvolutionCandidate, error) {
	normalized := snapshot.Normalize()
	candidate, err := NewEvolutionCandidate(strings.TrimSpace(proposalID), normalized.ComputeSnapshotHash(), normalized.Revision, now)
	if err != nil {
		return EvolutionCandidate{}, fmt.Errorf("%w: 候选快照无法生成候选: %v", ErrEvolutionDomain, err)
	}
	candidate.DependsOn = normalized.DependsOn
	candidate.Conflicts = normalized.Conflicts
	return candidate, nil
}

func evolutionLineageIndex(parents []*EvolutionCandidate) (map[string]*EvolutionCandidate, []string, error) {
	index := make(map[string]*EvolutionCandidate, len(parents))
	for position, parent := range parents {
		if parent == nil {
			return nil, nil, fmt.Errorf("%w: 第 %d 个父候选为空", ErrEvolutionLineage, position)
		}
		id := strings.TrimSpace(parent.ID)
		if id == "" {
			return nil, nil, fmt.Errorf("%w: 第 %d 个父候选 ID 为空", ErrEvolutionLineage, position)
		}
		if _, exists := index[id]; exists {
			return nil, nil, fmt.Errorf("%w: 父候选 %s 重复", ErrEvolutionLineage, id)
		}
		index[id] = parent
	}
	ids := make([]string, 0, len(index))
	for id := range index {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return index, ids, nil
}

func ValidateLineage(parents []*EvolutionCandidate) error {
	index, ids, err := evolutionLineageIndex(parents)
	if err != nil {
		return err
	}
	for _, id := range ids {
		for _, parentID := range index[id].ParentIDs {
			cleaned := strings.TrimSpace(parentID)
			if cleaned == "" {
				return fmt.Errorf("%w: 候选 %s 的父引用为空", ErrEvolutionLineage, id)
			}
			if _, exists := index[cleaned]; !exists {
				return fmt.Errorf("%w: 父候选 %s 不存在（被 %s 引用）", ErrEvolutionLineage, cleaned, id)
			}
		}
	}
	state := make(map[string]int, len(ids))
	depth := make(map[string]int, len(ids))
	var walk func(id string) (int, error)
	walk = func(id string) (int, error) {
		switch state[id] {
		case 1:
			return 0, fmt.Errorf("%w: 谱系成环于 %s", ErrEvolutionLineage, id)
		case 2:
			return depth[id], nil
		}
		state[id] = 1
		longest := 0
		for _, parentID := range index[id].ParentIDs {
			parentDepth, err := walk(strings.TrimSpace(parentID))
			if err != nil {
				return 0, err
			}
			if parentDepth > longest {
				longest = parentDepth
			}
		}
		depth[id] = longest + 1
		state[id] = 2
		return depth[id], nil
	}
	for _, id := range ids {
		if _, err := walk(id); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if depth[id] > EvolutionCandidateMaxDepth {
			return fmt.Errorf("%w: 候选 %s 谱系深度 %d 超过上限 %d", ErrEvolutionLineage, id, depth[id], EvolutionCandidateMaxDepth)
		}
	}
	return nil
}

func evolutionDependencyCycle(deps map[string][]string, ids []string, known map[string]bool) (string, bool) {
	state := make(map[string]int, len(ids))
	var walk func(id string) (string, bool)
	walk = func(id string) (string, bool) {
		switch state[id] {
		case 1:
			return id, true
		case 2:
			return "", false
		}
		state[id] = 1
		for _, dependency := range deps[id] {
			cleaned := strings.TrimSpace(dependency)
			if !known[cleaned] {
				continue
			}
			if cycle, found := walk(cleaned); found {
				return cycle, true
			}
		}
		state[id] = 2
		return "", false
	}
	for _, id := range ids {
		if cycle, found := walk(id); found {
			return cycle, true
		}
	}
	return "", false
}

func ValidateDependencies(order []string, deps map[string][]string) error {
	position := make(map[string]int, len(order))
	ids := make([]string, 0, len(order))
	for index, id := range order {
		cleaned := strings.TrimSpace(id)
		if cleaned == "" {
			return fmt.Errorf("%w: 依赖计划第 %d 个条目为空", ErrEvolutionLineage, index)
		}
		if _, exists := position[cleaned]; exists {
			return fmt.Errorf("%w: 依赖计划条目 %s 重复", ErrEvolutionLineage, cleaned)
		}
		position[cleaned] = index
		ids = append(ids, cleaned)
	}
	dependencyIDs := make([]string, 0, len(deps))
	for id := range deps {
		dependencyIDs = append(dependencyIDs, id)
	}
	sort.Strings(dependencyIDs)
	for _, id := range dependencyIDs {
		node := strings.TrimSpace(id)
		if _, exists := position[node]; !exists {
			return fmt.Errorf("%w: 依赖声明节点 %s 不在依赖计划内", ErrEvolutionLineage, node)
		}
		for _, dependency := range deps[id] {
			cleaned := strings.TrimSpace(dependency)
			if cleaned == "" {
				return fmt.Errorf("%w: 节点 %s 的依赖为空", ErrEvolutionLineage, node)
			}
			if cleaned == node {
				return fmt.Errorf("%w: 节点 %s 依赖自身", ErrEvolutionLineage, node)
			}
			if _, exists := position[cleaned]; !exists {
				return fmt.Errorf("%w: 节点 %s 的依赖 %s 不在依赖计划内", ErrEvolutionLineage, node, cleaned)
			}
		}
	}
	known := make(map[string]bool, len(ids))
	for _, id := range ids {
		known[id] = true
	}
	if cycle, found := evolutionDependencyCycle(deps, dependencyIDs, known); found {
		return fmt.Errorf("%w: 依赖成环于 %s", ErrEvolutionLineage, cycle)
	}
	for _, id := range dependencyIDs {
		node := strings.TrimSpace(id)
		for _, dependency := range deps[id] {
			cleaned := strings.TrimSpace(dependency)
			if position[cleaned] >= position[node] {
				return fmt.Errorf("%w: 依赖 %s 必须先于 %s", ErrEvolutionLineage, cleaned, node)
			}
		}
	}
	return nil
}

func ValidateConflicts(snapshots []CandidateSnapshot) error {
	owners := make(map[string]string, len(snapshots))
	for index, snapshot := range snapshots {
		normalized := snapshot.Normalize()
		owner := normalized.Target
		if owner == "" {
			owner = fmt.Sprintf("第 %d 个快照", index)
		}
		for _, conflict := range normalized.Conflicts {
			key := strings.ToLower(conflict)
			if previous, exists := owners[key]; exists && previous != owner {
				return fmt.Errorf("%w: 冲突键 %s 同时被 %s 与 %s 声明", ErrEvolutionConflict, conflict, previous, owner)
			}
			owners[key] = owner
		}
	}
	return nil
}
