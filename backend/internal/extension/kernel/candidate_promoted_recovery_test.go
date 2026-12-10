package kernel_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
)

// TestPromotedContributionSurvivesKernelRestart 证明 RSI 候选晋升的激活态已
// 写入权威 ContributionRepository：进程重启后 kernel Recover 重放这些贡献，
// 普通聊天仍可发现该工具（启用 + 扩展 scope），不再依赖内存注册残影。
func TestPromotedContributionSurvivesKernelRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping in short mode")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dbPath := filepath.Join(t.TempDir(), "kernel_promoted_recover.db")
	extRoot := filepath.Join(t.TempDir(), "extensions")

	build := func() *kernel.Container {
		t.Helper()
		container, err := kernel.NewContainerBuilder().
			WithDBPath(dbPath).
			WithExtensionRoot(extRoot).
			Build(ctx)
		if err != nil {
			t.Fatalf("build kernel container: %v", err)
		}
		return container
	}

	const extensionID = "com.example/promoted-recover"
	toolContrib := domain.ContributionDefinition{
		ID:              "promoted_tool",
		ModuleID:        "main",
		ExtensionID:     domain.ExtensionID(extensionID),
		Kind:            domain.ContributionKindTool,
		Adapter:         domain.ContributionAdapterTool,
		ContractVersion: 1,
		Name:            domain.LocalizedText{Default: "Promoted Tool"},
		Description:     domain.LocalizedText{Default: "promoted by RSI"},
		Version:         "1.0.0",
		Definition: map[string]any{
			"toolId":      "promoted_tool",
			"modelName":   "promoted_model",
			"inputSchema": json.RawMessage(`{"type":"object","properties":{}}`),
		},
	}

	first := build()
	defer first.Close()
	entry := &kernel.CandidateNamespaceEntry{
		CandidateID: "cand-promoted-recover",
		ExtensionID: domain.ExtensionID(extensionID),
		Generation:  1,
		Contribs:    []domain.ContributionDefinition{toolContrib},
		ArtifactPath: t.TempDir(),
	}
	if err := first.CandidateNS.Store(entry); err != nil {
		t.Fatalf("store candidate namespace: %v", err)
	}
	if err := first.CandidateNS.MarkValidated(entry.CandidateID); err != nil {
		t.Fatalf("mark candidate validated: %v", err)
	}
	if _, err := first.ContributionInstaller.PromoteCandidateContributions(ctx, entry.CandidateID); err != nil {
		t.Fatalf("promote candidate contributions: %v", err)
	}
	persisted, err := first.ContributionRepository.GetContribution(ctx, domain.ExtensionID(extensionID), "promoted_tool")
	if err != nil {
		t.Fatalf("promoted contribution must be persisted: %v", err)
	}
	if persisted.Metadata["rsi.promoted"] != true {
		t.Fatalf("persisted promoted contribution missing marker: %+v", persisted.Metadata)
	}
	if _, ok := first.ToolRegistry.Get(ctx, "promoted_tool"); !ok {
		t.Fatal("promoted tool missing before restart")
	}

	second := build()
	defer second.Close()
	if _, ok := second.ToolRegistry.Get(ctx, "promoted_tool"); ok {
		t.Fatal("fresh container must not know the promoted tool before recovery")
	}
	if err := second.Recover(ctx); err != nil {
		t.Fatalf("recover restarted kernel: %v", err)
	}
	recovered, ok := second.ToolRegistry.Get(ctx, "promoted_tool")
	if !ok {
		t.Fatal("promoted tool must be discoverable after restart")
	}
	if !recovered.Enabled || recovered.Internal {
		t.Fatalf("recovered promoted tool must be enabled: %+v", recovered)
	}
	decision := second.ScopeManager.Evaluate(ctx, scope.ScopeEvaluationRequest{
		SubjectType: scope.SubjectTool,
		SubjectID:   "promoted_tool",
		ExtensionID: extensionID,
		ModuleID:    "main",
	})
	if !decision.Allowed {
		t.Fatalf("recovered promoted tool must carry extension scope binding: %+v", decision.Reasons)
	}
}
