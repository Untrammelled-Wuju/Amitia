//go:build rsi_bench

package evaluation

import (
	"fmt"
	"strconv"
	"strings"
)

const hiddenSetPrefix = "hidden:"

type hiddenCase struct {
	caseID   string
	evidence []string
	labels   []string
}

type Prediction struct {
	CaseID string
	Ranked []string
}

type BlindScore struct {
	SetDigest string
	Commit    string
	Total     int
	Submitted int
	Missed    int
	Hits      int
	Expected  int
	HitRate   float64
	MRR       float64
}

type RevealedCase struct {
	CaseID   string
	Evidence []string
	Labels   []string
}

type RevealedSet struct {
	SetID  string
	Commit string
	Digest string
	Cases  []RevealedCase
}

type HiddenSet struct {
	id      string
	cases   []hiddenCase
	commit  string
	frozen  bool
	submits int
}

func NewHiddenSet(id string, cases []hiddenCase) (*HiddenSet, error) {
	set := &HiddenSet{id: strings.TrimSpace(id), cases: make([]hiddenCase, 0, len(cases))}
	for _, item := range cases {
		set.cases = append(set.cases, hiddenCase{
			caseID:   strings.TrimSpace(item.caseID),
			evidence: append([]string(nil), item.evidence...),
			labels:   append([]string(nil), item.labels...),
		})
	}
	if err := set.validate(); err != nil {
		return nil, err
	}
	return set, nil
}

func (s HiddenSet) validate() error {
	if strings.TrimSpace(s.id) == "" {
		return fmt.Errorf("%w: 隐藏集标识不能为空", ErrHiddenBound)
	}
	if len(s.cases) == 0 {
		return fmt.Errorf("%w: 隐藏集用例不能为空", ErrHiddenBound)
	}
	seen := make(map[string]struct{}, len(s.cases))
	for index, item := range s.cases {
		if strings.TrimSpace(item.caseID) == "" {
			return fmt.Errorf("%w: 第 %d 个用例标识为空", ErrHiddenBound, index)
		}
		if _, exists := seen[item.caseID]; exists {
			return fmt.Errorf("%w: 用例标识重复 %q", ErrHiddenBound, item.caseID)
		}
		seen[item.caseID] = struct{}{}
		if len(item.evidence) == 0 {
			return fmt.Errorf("%w: 用例 %q 缺少证据标识", ErrHiddenBound, item.caseID)
		}
		for _, evidence := range item.evidence {
			if strings.TrimSpace(evidence) == "" {
				return fmt.Errorf("%w: 用例 %q 证据标识为空", ErrHiddenBound, item.caseID)
			}
		}
	}
	return nil
}

func (s HiddenSet) ID() string {
	return strings.TrimSpace(s.id)
}

func (s HiddenSet) Digest() (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	parts := make([]string, 0, len(s.cases))
	for _, item := range s.cases {
		evidence := append([]string(nil), item.evidence...)
		sortStrings(evidence)
		labels := append([]string(nil), item.labels...)
		sortStrings(labels)
		parts = append(parts, item.caseID+"|"+strings.Join(evidence, ",")+"|"+strings.Join(labels, ","))
	}
	sortStrings(parts)
	return evaluationDigest(hiddenSetPrefix, s.id, strconv.Itoa(len(s.cases)), strings.Join(parts, "\x01")), nil
}

func (s *HiddenSet) Commit() (string, error) {
	if s == nil {
		return "", fmt.Errorf("%w: 隐藏集为空", ErrHiddenBound)
	}
	digest, err := s.Digest()
	if err != nil {
		return "", err
	}
	if s.frozen {
		if s.commit != digest {
			return "", fmt.Errorf("%w: 冻结提交不可变更 commit=%s digest=%s", ErrHiddenBound, s.commit, digest)
		}
		return s.commit, nil
	}
	s.commit = digest
	s.frozen = true
	return s.commit, nil
}

func (s HiddenSet) Committed() bool {
	return s.frozen
}

func (s HiddenSet) CommitValue() string {
	return s.commit
}

func (s HiddenSet) SubmitCount() int {
	return s.submits
}

func (s *HiddenSet) Submit(preds []Prediction) (BlindScore, error) {
	if s == nil {
		return BlindScore{}, fmt.Errorf("%w: 隐藏集为空", ErrHiddenBound)
	}
	if err := s.validate(); err != nil {
		return BlindScore{}, err
	}
	if !s.frozen {
		return BlindScore{}, fmt.Errorf("%w: 隐藏集未冻结提交，禁止提前打分", ErrHiddenBound)
	}
	if s.submits > 0 {
		return BlindScore{}, fmt.Errorf("%w: 隐藏集只允许单向提交一次，已提交 %d 次", ErrHiddenBound, s.submits)
	}
	answers := make(map[string][]string, len(preds))
	for index, pred := range preds {
		caseID := strings.TrimSpace(pred.CaseID)
		if caseID == "" {
			return BlindScore{}, fmt.Errorf("%w: 第 %d 条预测用例标识为空", ErrHiddenBound, index)
		}
		if _, exists := answers[caseID]; exists {
			return BlindScore{}, fmt.Errorf("%w: 预测用例重复 %q", ErrHiddenBound, caseID)
		}
		if !s.hasCase(caseID) {
			return BlindScore{}, fmt.Errorf("%w: 预测用例 %q 不在隐藏集内", ErrHiddenBound, caseID)
		}
		answers[caseID] = append([]string(nil), pred.Ranked...)
	}
	score := BlindScore{
		Total:     len(s.cases),
		Submitted: len(answers),
		Missed:    len(s.cases) - len(answers),
	}
	for _, item := range s.cases {
		score.Expected += len(item.evidence)
		ranked := answers[item.caseID]
		if len(ranked) == 0 {
			continue
		}
		hits := 0
		firstRank := 0
		for rank, candidate := range ranked {
			if !trialContains(item.evidence, candidate) {
				continue
			}
			hits++
			if firstRank == 0 {
				firstRank = rank + 1
			}
		}
		score.Hits += hits
		score.HitRate += float64(hits) / float64(len(item.evidence))
		if firstRank > 0 {
			score.MRR += 1 / float64(firstRank)
		}
	}
	score.HitRate = score.HitRate / float64(len(s.cases))
	score.MRR = score.MRR / float64(len(s.cases))
	digest, err := s.Digest()
	if err != nil {
		return BlindScore{}, err
	}
	score.SetDigest = digest
	score.Commit = s.commit
	s.submits++
	return score, nil
}

func (s *HiddenSet) Reveal(commit string) (RevealedSet, error) {
	if s == nil {
		return RevealedSet{}, fmt.Errorf("%w: 隐藏集为空", ErrHiddenBound)
	}
	if err := s.validate(); err != nil {
		return RevealedSet{}, err
	}
	if !s.frozen {
		return RevealedSet{}, fmt.Errorf("%w: 隐藏集未冻结提交，禁止揭示", ErrHiddenBound)
	}
	if strings.TrimSpace(commit) != s.commit {
		return RevealedSet{}, fmt.Errorf("%w: commit 不匹配 want=%s got=%s", ErrHiddenBound, s.commit, strings.TrimSpace(commit))
	}
	if s.submits == 0 {
		return RevealedSet{}, fmt.Errorf("%w: 尚未提交预测，禁止揭示标签", ErrHiddenBound)
	}
	digest, err := s.Digest()
	if err != nil {
		return RevealedSet{}, err
	}
	revealed := RevealedSet{SetID: s.id, Commit: s.commit, Digest: digest, Cases: make([]RevealedCase, 0, len(s.cases))}
	for _, item := range s.cases {
		revealed.Cases = append(revealed.Cases, RevealedCase{
			CaseID:   item.caseID,
			Evidence: append([]string(nil), item.evidence...),
			Labels:   append([]string(nil), item.labels...),
		})
	}
	return revealed, nil
}

func (s HiddenSet) hasCase(caseID string) bool {
	for _, item := range s.cases {
		if item.caseID == caseID {
			return true
		}
	}
	return false
}
