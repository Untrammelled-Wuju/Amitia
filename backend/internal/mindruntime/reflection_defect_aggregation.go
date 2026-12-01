package mindruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

const MaxDefectSignatureLength = 96

type ReflectionDefect struct {
	ID          string
	TaskID      string
	Signature   string
	Stage       string
	ErrorCode   string
	Summary     string
	ObservedAt  time.Time
	Importance  float64
	EvidenceRef string
}

type DefectAggregationConfig struct {
	MinOccurrences int
	TimeWindow     time.Duration
	MinImportance  float64
	MaxClusters    int
}

func DefaultDefectAggregationConfig() DefectAggregationConfig {
	return DefectAggregationConfig{
		MinOccurrences: 3,
		TimeWindow:     7 * 24 * time.Hour,
		MinImportance:  0.1,
		MaxClusters:    10,
	}
}

func (c DefectAggregationConfig) Normalize() DefectAggregationConfig {
	normalized := c
	if normalized.MinOccurrences <= 0 {
		normalized.MinOccurrences = 3
	}
	if normalized.MinImportance <= 0 {
		normalized.MinImportance = 0.1
	}
	if normalized.MaxClusters <= 0 {
		normalized.MaxClusters = 10
	}
	return normalized
}

type DefectCluster struct {
	ID           string
	Signature    string
	DefectIDs    []string
	TaskIDs      []string
	EvidenceRefs []string
	Occurrences  int
	FirstSeen    time.Time
	LastSeen     time.Time
	Confidence   float64
}

func AggregateReflectionDefects(defects []ReflectionDefect, config DefectAggregationConfig) []DefectCluster {
	cfg := config.Normalize()
	signatureByID := make(map[string]string, len(defects))
	events := make([]PatternEvent, 0, len(defects))
	for _, defect := range defects {
		id := strings.TrimSpace(defect.ID)
		if id == "" {
			continue
		}
		if defect.Importance < cfg.MinImportance {
			continue
		}
		signature := NormalizeDefectSignature(defect.Signature, defect.Stage, defect.ErrorCode, defect.Summary)
		if signature == "" {
			continue
		}
		if _, exists := signatureByID[id]; exists {
			continue
		}
		signatureByID[id] = signature
		events = append(events, PatternEvent{
			ID:         id,
			Kind:       signature,
			Summary:    defect.Summary,
			Timestamp:  defect.ObservedAt,
			Tags:       []string{"defect:" + signature},
			Importance: defect.Importance,
		})
	}
	if len(events) < cfg.MinOccurrences {
		return nil
	}

	patterns := RecognizePatterns(events, PatternRecognitionConfig{
		MinIndependentEvents: cfg.MinOccurrences,
		TimeWindow:           cfg.TimeWindow,
		MinImportance:        cfg.MinImportance,
		MaxPatternsPerRun:    cfg.MaxClusters * 4,
	})
	if len(patterns) == 0 {
		return nil
	}
	patterns = MergePatternCandidates(patterns)

	bySignature := make(map[string][]string)
	for _, pattern := range patterns {
		for _, eventID := range pattern.EventIDs {
			signature, ok := signatureByID[eventID]
			if !ok {
				continue
			}
			bySignature[signature] = append(bySignature[signature], eventID)
		}
	}

	clusters := make([]DefectCluster, 0, len(bySignature))
	for signature, eventIDs := range bySignature {
		uniqueIDs := mergeUniqueStrings(eventIDs, nil)
		if len(uniqueIDs) < cfg.MinOccurrences {
			continue
		}
		clusters = append(clusters, buildDefectCluster(signature, uniqueIDs, defects, signatureByID))
	}
	sort.Slice(clusters, func(i, j int) bool {
		if clusters[i].Occurrences != clusters[j].Occurrences {
			return clusters[i].Occurrences > clusters[j].Occurrences
		}
		return clusters[i].ID < clusters[j].ID
	})
	if len(clusters) > cfg.MaxClusters {
		clusters = clusters[:cfg.MaxClusters]
	}
	return clusters
}

func buildDefectCluster(signature string, defectIDs []string, defects []ReflectionDefect, signatureByID map[string]string) DefectCluster {
	known := make(map[string]ReflectionDefect, len(defects))
	for _, defect := range defects {
		if id := strings.TrimSpace(defect.ID); id != "" {
			if _, exists := known[id]; !exists {
				known[id] = defect
			}
		}
	}
	refs := make([]string, 0, len(defectIDs))
	taskIDs := make([]string, 0, len(defectIDs))
	importanceTotal := 0.0
	var firstSeen time.Time
	var lastSeen time.Time
	for _, id := range defectIDs {
		defect := known[id]
		if ref := strings.TrimSpace(defect.EvidenceRef); ref != "" {
			refs = append(refs, ref)
		}
		if taskID := strings.TrimSpace(defect.TaskID); taskID != "" {
			taskIDs = append(taskIDs, taskID)
		}
		importanceTotal += defect.Importance
		if !defect.ObservedAt.IsZero() {
			if firstSeen.IsZero() || defect.ObservedAt.Before(firstSeen) {
				firstSeen = defect.ObservedAt
			}
			if lastSeen.IsZero() || defect.ObservedAt.After(lastSeen) {
				lastSeen = defect.ObservedAt
			}
		}
	}
	avgImportance := 0.0
	if len(defectIDs) > 0 {
		avgImportance = importanceTotal / float64(len(defectIDs))
	}
	return DefectCluster{
		ID:           defectClusterID(signature),
		Signature:    signature,
		DefectIDs:    defectIDs,
		TaskIDs:      mergeUniqueStrings(taskIDs, nil),
		EvidenceRefs: mergeUniqueStrings(refs, nil),
		Occurrences:  len(defectIDs),
		FirstSeen:    firstSeen,
		LastSeen:     lastSeen,
		Confidence:   defectClusterConfidence(len(defectIDs), avgImportance),
	}
}

func defectClusterID(signature string) string {
	sum := sha256.Sum256([]byte("defect-cluster|" + strings.TrimSpace(signature)))
	return "defect-" + hex.EncodeToString(sum[:])[:16]
}

func defectClusterConfidence(occurrences int, avgImportance float64) float64 {
	if occurrences <= 0 {
		return 0
	}
	countPart := float64(occurrences) / float64(occurrences+2) * 0.6
	return clampStrength(countPart + clampStrength(avgImportance)*0.4)
}

func NormalizeDefectSignature(parts ...string) string {
	fields := make([]string, 0, len(parts))
	for _, part := range parts {
		normalized := normalizeDefectSignaturePart(part)
		if normalized == "" {
			continue
		}
		fields = append(fields, normalized)
	}
	if len(fields) == 0 {
		return ""
	}
	signature := "defect/" + strings.Join(fields, "|")
	if len(signature) > MaxDefectSignatureLength {
		signature = signature[:MaxDefectSignatureLength]
	}
	return signature
}

func normalizeDefectSignaturePart(part string) string {
	lowered := strings.ToLower(strings.TrimSpace(part))
	if lowered == "" {
		return ""
	}
	builder := strings.Builder{}
	inDigits := false
	for _, r := range lowered {
		switch {
		case unicode.IsDigit(r):
			if !inDigits {
				builder.WriteRune('#')
			}
			inDigits = true
		case unicode.IsLetter(r):
			builder.WriteRune(r)
			inDigits = false
		case r == '-' || r == '_' || r == '/' || r == '.':
			builder.WriteRune(r)
			inDigits = false
		default:
			if !inDigits {
				builder.WriteRune(' ')
			}
			inDigits = false
		}
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

func IsDefectClusterSignificant(cluster DefectCluster, config DefectAggregationConfig) bool {
	cfg := config.Normalize()
	if strings.TrimSpace(cluster.Signature) == "" {
		return false
	}
	return len(cluster.DefectIDs) > 0 && cluster.Occurrences >= cfg.MinOccurrences
}

func DefectClustersToPatternCandidates(clusters []DefectCluster) []PatternCandidate {
	candidates := make([]PatternCandidate, 0, len(clusters))
	for _, cluster := range clusters {
		candidates = append(candidates, PatternCandidate{
			ID:          cluster.ID,
			Kind:        "defect_signature",
			Description: fmt.Sprintf("缺陷签名 %s 复发 %d 次", cluster.Signature, cluster.Occurrences),
			EventIDs:    cluster.DefectIDs,
			Count:       cluster.Occurrences,
			FirstSeen:   cluster.FirstSeen,
			LastSeen:    cluster.LastSeen,
			Confidence:  cluster.Confidence,
		})
	}
	return candidates
}
