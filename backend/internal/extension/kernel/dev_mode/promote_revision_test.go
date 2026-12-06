package dev_mode

import (
	"errors"
	"testing"
)

func TestPromoteRevisionRejectsMissingAndFailedRevisions(t *testing.T) {
	pipeline := NewRebuildPipeline(nil)
	err := pipeline.PromoteRevision("missing-ws", "missing-rev")
	if !errors.Is(err, ErrBuildFailed) {
		t.Fatalf("expected ErrBuildFailed for missing revision, got %v", err)
	}
	pipeline.commitRevision("ws-promote", Revision{
		RevisionID:  "rev-failed",
		WorkspaceID: "ws-promote",
		Status:      RevisionStatusFailed,
	})
	err = pipeline.PromoteRevision("ws-promote", "rev-failed")
	if !errors.Is(err, ErrBuildFailed) {
		t.Fatalf("expected ErrBuildFailed for failed revision, got %v", err)
	}
	pipeline.commitRevision("ws-promote", Revision{
		RevisionID:  "rev-ok",
		WorkspaceID: "ws-promote",
		Status:      RevisionStatusSucceeded,
	})
	if err := pipeline.PromoteRevision("ws-promote", "rev-ok"); err != nil {
		t.Fatalf("unexpected error promoting succeeded revision: %v", err)
	}
}
