//go:build rsi_meta && rsi_bench

package evaluation

import (
	"errors"
	"strings"
	"testing"
)

func m18RevealedCases() []RevealedCase {
	return []RevealedCase{
		{CaseID: "case-03", Evidence: []string{"ev-c", "ev-a"}, Labels: []string{"route:kb"}},
		{CaseID: "case-01", Evidence: []string{"ev-b"}, Labels: []string{"route:kb", "tier:1"}},
		{CaseID: "case-02", Evidence: []string{"ev-d", "ev-e"}, Labels: []string{"route:chat"}},
	}
}

func TestM18BS10HiddenSetFromCasesRoundTrip(t *testing.T) {
	set, err := NewHiddenSetFromCases("holdout-m18", m18RevealedCases())
	if err != nil {
		t.Fatalf("由揭示用例构造隐藏集失败: %v", err)
	}
	if set.ID() != "holdout-m18" {
		t.Fatalf("集合标识=%s", set.ID())
	}
	digest, err := set.Digest()
	if err != nil {
		t.Fatalf("摘要失败: %v", err)
	}
	if !strings.HasPrefix(digest, hiddenSetPrefix) {
		t.Fatalf("摘要前缀=%s", digest)
	}
	reordered := []RevealedCase{m18RevealedCases()[2], m18RevealedCases()[0], m18RevealedCases()[1]}
	other, err := NewHiddenSetFromCases("holdout-m18", reordered)
	if err != nil {
		t.Fatalf("重排构造失败: %v", err)
	}
	otherDigest, err := other.Digest()
	if err != nil {
		t.Fatalf("重排摘要失败: %v", err)
	}
	if otherDigest != digest {
		t.Fatalf("用例顺序必须不影响摘要 %s != %s", digest, otherDigest)
	}
	commit, err := set.Commit()
	if err != nil {
		t.Fatalf("冻结提交失败: %v", err)
	}
	if commit != digest {
		t.Fatalf("commit=%s digest=%s", commit, digest)
	}
	predictions := []Prediction{
		{CaseID: "case-01", Ranked: []string{"ev-b"}},
		{CaseID: "case-02", Ranked: []string{"ev-e", "ev-d"}},
		{CaseID: "case-03", Ranked: []string{"ev-c"}},
	}
	score, err := set.Submit(predictions)
	if err != nil {
		t.Fatalf("提交预测失败: %v", err)
	}
	if score.Total != 3 || score.Submitted != 3 || score.Hits != 4 {
		t.Fatalf("盲评分=%+v", score)
	}
	if _, err := set.Submit(predictions); err == nil {
		t.Fatal("隐藏集必须只允许单向提交一次")
	}
	revealed, err := set.Reveal(commit)
	if err != nil {
		t.Fatalf("揭示失败: %v", err)
	}
	if len(revealed.Cases) != 3 || revealed.Cases[0].CaseID != "case-03" {
		t.Fatalf("揭示用例=%+v", revealed.Cases)
	}
	if revealed.Commit != commit {
		t.Fatalf("揭示 commit=%s", revealed.Commit)
	}
}

func TestM18BS10HiddenSetFromCasesRejectsInvalid(t *testing.T) {
	if _, err := NewHiddenSetFromCases("", m18RevealedCases()); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("空标识必须拒绝: %v", err)
	}
	if _, err := NewHiddenSetFromCases("holdout-m18", nil); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("空用例必须拒绝: %v", err)
	}
	noEvidence := []RevealedCase{{CaseID: "case-09", Labels: []string{"route:kb"}}}
	if _, err := NewHiddenSetFromCases("holdout-m18", noEvidence); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("缺证据用例必须拒绝: %v", err)
	}
	blankEvidence := []RevealedCase{{CaseID: "case-10", Evidence: []string{" "}}}
	if _, err := NewHiddenSetFromCases("holdout-m18", blankEvidence); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("空白证据必须拒绝: %v", err)
	}
	duplicated := []RevealedCase{
		{CaseID: "case-11", Evidence: []string{"ev-a"}},
		{CaseID: "case-11", Evidence: []string{"ev-b"}},
	}
	if _, err := NewHiddenSetFromCases("holdout-m18", duplicated); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("重复用例必须拒绝: %v", err)
	}
	set, err := NewHiddenSetFromCases("holdout-m18", m18RevealedCases())
	if err != nil {
		t.Fatalf("合法构造失败: %v", err)
	}
	if _, err := set.Submit([]Prediction{{CaseID: "case-01", Ranked: []string{"ev-b"}}}); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("未冻结提交必须拒绝: %v", err)
	}
}
