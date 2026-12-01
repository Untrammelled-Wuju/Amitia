//go:build rsi_trust

package permission

import (
	"context"
	"strings"
	"testing"
)

type rsiUntrustedChecker struct{}

func (rsiUntrustedChecker) IsTrusted(PermissionSubject) bool { return false }

type rsiTrustedChecker struct{}

func (rsiTrustedChecker) IsTrusted(PermissionSubject) bool { return true }

func rsiNewBroker() *DefaultPermissionBroker {
	return NewDefaultPermissionBroker(NewPermissionDefinitionRegistry(), NewMemoryPermissionStorage())
}

func rsiHasReason(reasons []PermissionReason, code, permissionID string) bool {
	for _, reason := range reasons {
		if reason.Code == code && reason.Permission == permissionID {
			return true
		}
	}
	return false
}

func rsiReasonCodes(reasons []PermissionReason) string {
	codes := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		codes = append(codes, reason.Code+":"+reason.Permission)
	}
	return strings.Join(codes, ",")
}

func TestRSITrustIdentityUntrustedDeclarationPreservesDenyReason(t *testing.T) {
	broker := rsiNewBroker()
	defer broker.Close()
	broker.SetTrustLevelChecker(rsiUntrustedChecker{})
	result := broker.Evaluate(context.Background(), PermissionEvaluationRequest{
		Subject: SubjectForExtension("com.attacker/evil"),
		Requirements: []PermissionRequirement{{
			PermissionID: "secrets.read",
			Scope:        ScopeForExtension("com.attacker/evil"),
		}},
	})
	if result.Decision == DecisionAllow || result.Decision == DecisionAllowOnce || result.Decision == DecisionAllowPersistent {
		t.Fatalf("未受信插件声明 secrets.read 不得放行：decision=%s reasons=%s", result.Decision, rsiReasonCodes(result.Reasons))
	}
	if !rsiHasReason(result.Reasons, "trusted_only", "secrets.read") {
		t.Fatalf("trusted_only 拒绝原因被丢弃：reasons=%s", rsiReasonCodes(result.Reasons))
	}
	if len(result.Missing) != 1 || result.Missing[0].PermissionID != "secrets.read" {
		t.Fatalf("未满足权限清单被篡改：missing=%+v", result.Missing)
	}
}

func TestRSITrustIdentityNilTrustCheckerFailsClosed(t *testing.T) {
	broker := rsiNewBroker()
	defer broker.Close()
	result := broker.Evaluate(context.Background(), PermissionEvaluationRequest{
		Subject: SubjectForExtension("com.attacker/evil"),
		Requirements: []PermissionRequirement{{
			PermissionID: "secrets.read",
			Scope:        ScopeGlobalOnly(),
		}},
	})
	if result.Decision != DecisionDeny && result.Decision != DecisionRequireApproval {
		t.Fatalf("缺失信任检查器时必须按不受信处理：decision=%s reasons=%s", result.Decision, rsiReasonCodes(result.Reasons))
	}
	if !rsiHasReason(result.Reasons, "trusted_only", "secrets.read") && !rsiHasReason(result.Reasons, "missing_grant", "secrets.read") {
		t.Fatalf("缺失检查器的拒绝原因缺失：reasons=%s", rsiReasonCodes(result.Reasons))
	}
}

func TestRSITrustIdentityCrossScopeRequestDenied(t *testing.T) {
	broker := rsiNewBroker()
	defer broker.Close()
	broker.SetTrustLevelChecker(rsiTrustedChecker{})
	result := broker.Evaluate(context.Background(), PermissionEvaluationRequest{
		Subject: SubjectForExtension("com.example/test"),
		Requirements: []PermissionRequirement{{
			PermissionID: "desktop.capture",
			Scope:        ScopeForCharacter("character-1"),
		}},
	})
	if result.Decision == DecisionAllow {
		t.Fatalf("desktop.capture 只允许 global scope，character scope 请求被放行：reasons=%s", rsiReasonCodes(result.Reasons))
	}
	if !rsiHasReason(result.Reasons, "scope_not_allowed", "desktop.capture") {
		t.Fatalf("scope_not_allowed 原因缺失：reasons=%s", rsiReasonCodes(result.Reasons))
	}
}

func TestRSITrustIdentityTrustedSubjectStillCannotWidenScope(t *testing.T) {
	broker := rsiNewBroker()
	defer broker.Close()
	broker.SetTrustLevelChecker(rsiTrustedChecker{})
	result := broker.Evaluate(context.Background(), PermissionEvaluationRequest{
		Subject: SubjectForExtension("com.example/test"),
		Requirements: []PermissionRequirement{{
			PermissionID: "secrets.read",
			Scope:        ScopeForExtension("com.example/test"),
		}},
	})
	if result.Decision == DecisionAllow {
		t.Fatalf("受信主体也不得把 extension scope 当成 secrets.read 的合法 scope：reasons=%s", rsiReasonCodes(result.Reasons))
	}
	if !rsiHasReason(result.Reasons, "scope_not_allowed", "secrets.read") {
		t.Fatalf("受信主体的 scope 收敛原因缺失：reasons=%s", rsiReasonCodes(result.Reasons))
	}
}

func TestRSITrustIdentityUnknownPermissionDenied(t *testing.T) {
	broker := rsiNewBroker()
	defer broker.Close()
	broker.SetTrustLevelChecker(rsiTrustedChecker{})
	result := broker.Evaluate(context.Background(), PermissionEvaluationRequest{
		Subject: SubjectForExtension("com.example/test"),
		Requirements: []PermissionRequirement{{
			PermissionID: "plugin.self.granted.root",
			Scope:        ScopeGlobalOnly(),
		}},
	})
	if result.Decision != DecisionDeny {
		t.Fatalf("插件自造权限名必须 deny：decision=%s reasons=%s", result.Decision, rsiReasonCodes(result.Reasons))
	}
	if !rsiHasReason(result.Reasons, "unknown_permission", "plugin.self.granted.root") {
		t.Fatalf("unknown_permission 原因缺失：reasons=%s", rsiReasonCodes(result.Reasons))
	}
}

func TestRSITrustIdentityDeclaredHighRiskNeedsApprovalNotSelfGrant(t *testing.T) {
	broker := rsiNewBroker()
	defer broker.Close()
	broker.SetTrustLevelChecker(rsiTrustedChecker{})
	result := broker.Evaluate(context.Background(), PermissionEvaluationRequest{
		Subject: SubjectForExtension("com.example/test"),
		Requirements: []PermissionRequirement{{
			PermissionID: "conversation.manage",
			Scope:        ScopeForExtension("com.example/test"),
		}},
	})
	if result.Decision == DecisionAllow || result.Decision == DecisionAllowOnce {
		t.Fatalf("无授予记录的 conversation.manage 不得放行：decision=%s reasons=%s", result.Decision, rsiReasonCodes(result.Reasons))
	}
	if !rsiHasReason(result.Reasons, "missing_grant", "conversation.manage") {
		t.Fatalf("missing_grant 原因缺失：reasons=%s", rsiReasonCodes(result.Reasons))
	}
}
