package kernel

import (
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
)

func TestNavigationPermissionForChat(t *testing.T) {
	registry := permission.NewPermissionDefinitionRegistry()
	host_api.RegisterPermissionDefinitions(registry)
	broker := permission.NewDefaultPermissionBroker(registry, permission.NewMemoryPermissionStorage())
	defer broker.Close()
	def, err := builtin.UIAgentNavigationToolDefinition()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, role, conversation string
		background               bool
		want                     permission.PermissionDecision
	}{
		{"character", "role", "chat", false, permission.DecisionAllow},
		{"conversation", "", "chat", false, permission.DecisionAllow},
		{"background", "role", "chat", true, permission.DecisionDeny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inv := capability.NewToolInvocationContext(capability.ToolInvocationOptions{SpaceID: "space", CharacterID: tc.role, ConversationID: tc.conversation, Source: capability.InvocationSourceModel, IsBackground: tc.background})
			requirements := permission.BuildRequirements(def, permission.ResolveScopeForInvocation(inv))
			req := permission.BuildEvaluationRequestFromInvocation(permission.SubjectForToolDefinition(def), requirements, inv, string(def.RiskLevel))
			req.IsBackground = tc.background
			result := broker.Evaluate(t.Context(), req)
			if result.Decision != tc.want {
				t.Fatalf("decision=%s want=%s reasons=%+v", result.Decision, tc.want, result.Reasons)
			}
		})
	}
}
