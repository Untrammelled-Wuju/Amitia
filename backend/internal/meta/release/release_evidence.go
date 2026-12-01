//go:build rsi_meta

package release

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

const FrozenStepTotal = 452

var (
	ErrReleaseInput = errors.New("发布证据输入不完整")
	ErrReleaseStep  = errors.New("发布证据步骤不满足实际通过")
)

type StepEvidence struct {
	ID        string
	Status    meta.StepStatus
	ExitCode  int
	LogSha256 string
}

type FinalPackage struct {
	Steps       []StepEvidence
	MetaVerdict meta.MetaVerdict
	Blocked     []string
}

func AssertActualPass(pkg FinalPackage) error {
	if len(pkg.Steps) == 0 {
		return fmt.Errorf("%w: 证据包没有任何步骤", meta.ErrMetaEvidence)
	}
	if pkg.MetaVerdict == meta.VerdictProven {
		return fmt.Errorf("%w: 证据包不得自证 PROVEN", meta.ErrMetaEvidence)
	}

	seen := make(map[string]struct{}, len(pkg.Steps))
	problems := make([]string, 0, 4)
	for _, step := range pkg.Steps {
		id := strings.TrimSpace(step.ID)
		if id == "" {
			problems = append(problems, "<无ID> 步骤缺少标识")
			continue
		}
		if _, ok := seen[id]; ok {
			problems = append(problems, fmt.Sprintf("%s 在证据包中重复", id))
			continue
		}
		seen[id] = struct{}{}
		switch {
		case step.Status != meta.StatusPassed:
			problems = append(problems, fmt.Sprintf("%s 状态为 %s，不是 PASSED", id, statusText(step.Status)))
		case step.ExitCode != 0:
			problems = append(problems, fmt.Sprintf("%s 退出码 %d 非 0", id, step.ExitCode))
		case !validLogDigest(step.LogSha256):
			problems = append(problems, fmt.Sprintf("%s 日志哈希非法 %q", id, step.LogSha256))
		}
	}

	for _, id := range normalizedIDs(pkg.Blocked) {
		problems = append(problems, fmt.Sprintf("%s 被标记 BLOCKED，未通过不得计入进度", id))
	}

	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", meta.ErrMetaEvidence, strings.Join(problems, "；"))
	}
	return nil
}

func MetaVerdictFrom(pkg FinalPackage) meta.MetaVerdict {
	if len(pkg.Steps) == 0 {
		return meta.VerdictRSINotProven
	}
	if len(pkg.Blocked) > 0 {
		return meta.VerdictRSINotProven
	}
	if err := AssertActualPass(pkg); err != nil {
		return meta.VerdictRSINotProven
	}
	return meta.VerdictNotProven
}

func CountByStatus(pkg FinalPackage) map[meta.StepStatus]int {
	counts := map[meta.StepStatus]int{
		meta.StatusPassed:  0,
		meta.StatusBlocked: 0,
		meta.StatusFailed:  0,
	}
	for _, step := range pkg.Steps {
		counts[step.Status]++
	}
	return counts
}

func (pkg FinalPackage) Digest() string {
	steps := make([]StepEvidence, len(pkg.Steps))
	copy(steps, pkg.Steps)
	sort.Slice(steps, func(left, right int) bool { return steps[left].ID < steps[right].ID })
	parts := make([]string, 0, len(steps)*3+1)
	parts = append(parts, string(pkg.MetaVerdict))
	for _, step := range steps {
		parts = append(parts, step.ID, string(step.Status), fmt.Sprintf("%d", step.ExitCode), strings.ToLower(strings.TrimSpace(step.LogSha256)))
	}
	parts = append(parts, normalizedIDs(pkg.Blocked)...)
	return meta.MetaDigest("m18-s08-", parts...)
}

func validLogDigest(raw string) bool {
	value := strings.TrimSpace(raw)
	if value == "" {
		return false
	}
	if trimmed, ok := strings.CutPrefix(value, "sha256:"); ok {
		value = trimmed
	}
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		switch {
		case char >= '0' && char <= '9':
		case char >= 'a' && char <= 'f':
		default:
			return false
		}
	}
	return true
}

func statusText(status meta.StepStatus) string {
	if strings.TrimSpace(string(status)) == "" {
		return "<空状态>"
	}
	return string(status)
}

func normalizedIDs(ids []string) []string {
	cleaned := make([]string, 0, len(ids))
	for _, id := range ids {
		value := strings.TrimSpace(id)
		if value == "" {
			continue
		}
		cleaned = append(cleaned, value)
	}
	sort.Strings(cleaned)
	return cleaned
}
