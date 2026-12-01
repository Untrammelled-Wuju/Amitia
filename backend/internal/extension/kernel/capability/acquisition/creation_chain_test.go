//go:build rsi_chain

package acquisition

import (
	"context"
	"errors"
	"testing"
)

func chainArtifact() ArtifactRef {
	return ArtifactRef{Key: "sample.readonly@0.2.0", AuthorID: "core-builder", Digest: "sha256:aa11"}
}

func chainReceipt() EvaluationReceipt {
	return EvaluationReceipt{
		ArtifactKey:    "sample.readonly@0.2.0",
		ArtifactDigest: "sha256:aa11",
		VerifierID:     "independent-verifier",
		Cases:          5,
		PassedCases:    5,
		NegativeCases:  2,
	}
}

func chainApproval() Approval {
	return Approval{ApproverID: "release-manager"}
}

func TestCreationChainHappyPath(t *testing.T) {
	chain := NewCreationChain()
	if err := chain.RecordVersion("sample.readonly", "0.1.0", "sha256:old"); err != nil {
		t.Fatalf("version: %v", err)
	}
	request, err := chain.Request(context.Background(), chainArtifact(), chainReceipt(), chainApproval())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if request.State != PublishPending {
		t.Fatalf("state=%s", request.State)
	}
	published, err := chain.Publish(context.Background(), request.ID, "release-bot")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if published.State != PublishPublished || published.PublisherID != "release-bot" {
		t.Fatalf("published=%+v", published)
	}
	t.Logf("m08-s08 happy path state=published publisher=release-bot")
}

func TestCreationChainRejectsMissingReceipt(t *testing.T) {
	chain := NewCreationChain()
	if _, err := chain.Request(context.Background(), chainArtifact(), EvaluationReceipt{}, chainApproval()); !errors.Is(err, ErrChainNoEvaluation) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 missing_receipt rejected=true")
}

func TestCreationChainRejectsFailedEvaluation(t *testing.T) {
	chain := NewCreationChain()
	receipt := chainReceipt()
	receipt.PassedCases = 4
	if _, err := chain.Request(context.Background(), chainArtifact(), receipt, chainApproval()); !errors.Is(err, ErrChainNoEvaluation) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 failed_eval rejected=true")
}

func TestCreationChainRejectsNoNegativeCase(t *testing.T) {
	chain := NewCreationChain()
	receipt := chainReceipt()
	receipt.NegativeCases = 0
	if _, err := chain.Request(context.Background(), chainArtifact(), receipt, chainApproval()); !errors.Is(err, ErrChainNoEvaluation) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 no_negative rejected=true")
}

func TestCreationChainRejectsStaleReceipt(t *testing.T) {
	chain := NewCreationChain()
	receipt := chainReceipt()
	receipt.ArtifactDigest = "sha256:bb22"
	if _, err := chain.Request(context.Background(), chainArtifact(), receipt, chainApproval()); !errors.Is(err, ErrChainReceiptStale) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 stale_receipt rejected=true")
}

func TestCreationChainRejectsCoreApprover(t *testing.T) {
	chain := NewCreationChain()
	approval := Approval{ApproverID: ChainCoreIdentity}
	if _, err := chain.Request(context.Background(), chainArtifact(), chainReceipt(), approval); !errors.Is(err, ErrChainCorePublish) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 core_approver rejected=true")
}

func TestCreationChainRejectsCorePublisher(t *testing.T) {
	chain := NewCreationChain()
	request, err := chain.Request(context.Background(), chainArtifact(), chainReceipt(), chainApproval())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if _, err := chain.Publish(context.Background(), request.ID, ChainCoreIdentity); !errors.Is(err, ErrChainCorePublish) {
		t.Fatalf("err=%v", err)
	}
	state, _ := chain.Lookup(request.ID)
	if state.State != PublishPending {
		t.Fatalf("core publish must not change state: %s", state.State)
	}
	t.Logf("m08-s08 core_publisher rejected=true state=pending")
}

func TestCreationChainRejectsSelfVerification(t *testing.T) {
	chain := NewCreationChain()
	receipt := chainReceipt()
	receipt.VerifierID = "core-builder"
	if _, err := chain.Request(context.Background(), chainArtifact(), receipt, chainApproval()); !errors.Is(err, ErrChainSelfVerify) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 self_verify rejected=true")
}

func TestCreationChainRejectsDuplicateRequest(t *testing.T) {
	chain := NewCreationChain()
	if _, err := chain.Request(context.Background(), chainArtifact(), chainReceipt(), chainApproval()); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := chain.Request(context.Background(), chainArtifact(), chainReceipt(), chainApproval()); !errors.Is(err, ErrChainDuplicate) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 duplicate rejected=true")
}

func TestCreationChainCancelThenResubmit(t *testing.T) {
	chain := NewCreationChain()
	request, err := chain.Request(context.Background(), chainArtifact(), chainReceipt(), chainApproval())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := chain.Cancel(request.ID, "release-manager"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := chain.Publish(context.Background(), request.ID, "release-bot"); !errors.Is(err, ErrChainCanceled) {
		t.Fatalf("err=%v", err)
	}
	again, err := chain.Request(context.Background(), chainArtifact(), chainReceipt(), chainApproval())
	if err != nil || again.ID == request.ID {
		t.Fatalf("resubmit err=%v id=%s", err, again.ID)
	}
	t.Logf("m08-s08 cancel rejected=true resubmit=true")
}

func TestCreationChainPublishUnknownRequest(t *testing.T) {
	chain := NewCreationChain()
	if _, err := chain.Publish(context.Background(), "req-404", "release-bot"); !errors.Is(err, ErrChainNotFound) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 unknown_request rejected=true")
}

func TestCreationChainRollbackToVersion(t *testing.T) {
	chain := NewCreationChain()
	if err := chain.RecordVersion("sample.readonly", "0.1.0", "sha256:old"); err != nil {
		t.Fatalf("v1: %v", err)
	}
	if err := chain.RecordVersion("sample.readonly", "0.2.0", "sha256:aa11"); err != nil {
		t.Fatalf("v2: %v", err)
	}
	target, err := chain.Rollback("sample.readonly", "0.1.0")
	if err != nil || target.Digest != "sha256:old" {
		t.Fatalf("rollback err=%v target=%+v", err, target)
	}
	if len(chain.Versions("sample.readonly")) != 2 {
		t.Fatalf("versions=%v", chain.Versions("sample.readonly"))
	}
	t.Logf("m08-s08 rollback version=0.1.0 digest=sha256:old")
}

func TestCreationChainRollbackMissingVersion(t *testing.T) {
	chain := NewCreationChain()
	if err := chain.RecordVersion("sample.readonly", "0.1.0", "sha256:old"); err != nil {
		t.Fatalf("v1: %v", err)
	}
	if _, err := chain.Rollback("sample.readonly", "9.9.9"); !errors.Is(err, ErrChainVersionMissing) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s08 rollback_missing rejected=true")
}

func TestCreationChainRejectsInvalidInput(t *testing.T) {
	chain := NewCreationChain()
	if _, err := chain.Request(context.Background(), ArtifactRef{}, chainReceipt(), chainApproval()); !errors.Is(err, ErrChainInvalid) {
		t.Fatalf("empty artifact err=%v", err)
	}
	request, err := chain.Request(context.Background(), chainArtifact(), chainReceipt(), chainApproval())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if _, err := chain.Publish(context.Background(), request.ID, ""); !errors.Is(err, ErrChainInvalid) {
		t.Fatalf("empty publisher err=%v", err)
	}
	if err := chain.Cancel(request.ID, "release-manager"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := chain.RecordVersion("sample.readonly", "0.3.0", "sha256:cc"); err != nil {
		t.Fatalf("version: %v", err)
	}
	if err := chain.RecordVersion("sample.readonly", "0.3.0", "sha256:dd"); !errors.Is(err, ErrChainInvalid) {
		t.Fatalf("conflicting version err=%v", err)
	}
	t.Logf("m08-s08 invalid rejected=3")
}
