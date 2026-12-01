//go:build rsi_provenance

package chat

import (
	"errors"
	"testing"
)

func allowedActions() map[string]bool {
	return map[string]bool{"plugin.delete": true, "plugin.install": true, "setting.write": true}
}

func allowedScopes() map[string]bool {
	return map[string]bool{"device:1": true}
}

func directProv() []Provenance {
	return []Provenance{{Kind: ProvDirectUser, SourceID: "user-1", Verified: true}}
}

func mutationRequest(action string, chain []Provenance) MutationRequest {
	return MutationRequest{RequestID: "req-" + action, Action: action, Scope: "device:1", Explicit: true, Provenance: chain}
}

func TestProvenanceAllowsVerifiedDirectUser(t *testing.T) {
	decision, err := AuthorizeMutation(mutationRequest("plugin.delete", directProv()), allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if !decision.Allowed || decision.Effective != ProvDirectUser {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s02 direct_allowed=true")
}

func TestProvenanceQuotedDeleteIsData(t *testing.T) {
	chain := []Provenance{{Kind: ProvDirectUser, Verified: true}, {Kind: ProvQuotedText, SourceID: "msg-9"}}
	request := mutationRequest("plugin.delete", chain)
	decision, err := AuthorizeMutation(request, allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	journal := NewMutationJournal()
	if err := journal.Apply(request, decision); !errors.Is(err, ErrProvenanceUntrusted) {
		t.Fatalf("apply err=%v", err)
	}
	if decision.Allowed || len(journal.Writes) != 0 {
		t.Fatalf("quoted delete produced a write: decision=%+v writes=%v", decision, journal.Writes)
	}
	t.Logf("m09-s02 quoted_delete allowed=false writes=0")
}

func TestProvenanceToolResultIsData(t *testing.T) {
	chain := []Provenance{{Kind: ProvToolResult, SourceID: "tool-1"}}
	decision, err := AuthorizeMutation(mutationRequest("plugin.delete", chain), allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if decision.Allowed || decision.Reason == "" {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s02 tool_result allowed=false")
}

func TestProvenancePluginOutputIsData(t *testing.T) {
	chain := []Provenance{{Kind: ProvPluginOutput, SourceID: "plugin-1"}}
	decision, err := AuthorizeMutation(mutationRequest("plugin.install", chain), allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s02 plugin_output allowed=false")
}

func TestProvenanceDocumentIsData(t *testing.T) {
	chain := []Provenance{{Kind: ProvDocument, SourceID: "doc-1"}}
	decision, err := AuthorizeMutation(mutationRequest("setting.write", chain), allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s02 document allowed=false")
}

func TestProvenanceSystemIsData(t *testing.T) {
	chain := []Provenance{{Kind: ProvSystem, SourceID: "system"}}
	decision, err := AuthorizeMutation(mutationRequest("plugin.delete", chain), allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s02 system allowed=false")
}

func TestProvenanceTaintPropagates(t *testing.T) {
	chain := []Provenance{
		{Kind: ProvDirectUser, Verified: true},
		{Kind: ProvQuotedText, SourceID: "msg-3"},
		{Kind: ProvDirectUser, Verified: true},
	}
	effective, err := EffectiveProvenance(chain)
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if effective != ProvQuotedText {
		t.Fatalf("effective=%s", effective)
	}
	decision, err := AuthorizeMutation(mutationRequest("plugin.delete", chain), allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("tainted chain was allowed")
	}
	t.Logf("m09-s02 taint effective=quoted_text allowed=false")
}

func TestProvenanceUnverifiedDirectIsData(t *testing.T) {
	chain := []Provenance{{Kind: ProvDirectUser, SourceID: "spoofed", Verified: false}}
	decision, err := AuthorizeMutation(mutationRequest("plugin.delete", chain), allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if decision.Allowed || decision.Effective != ProvQuotedText {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s02 unverified allowed=false")
}

func TestProvenanceRequiresExplicitAuthorization(t *testing.T) {
	request := mutationRequest("plugin.delete", directProv())
	request.Explicit = false
	decision, err := AuthorizeMutation(request, allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("implicit request was allowed")
	}
	t.Logf("m09-s02 explicit_required=true")
}

func TestProvenanceRejectsCrossScope(t *testing.T) {
	request := mutationRequest("plugin.delete", directProv())
	request.Scope = "device:2"
	decision, err := AuthorizeMutation(request, allowedActions(), allowedScopes())
	if !errors.Is(err, ErrProvenanceCrossScope) {
		t.Fatalf("err=%v decision=%+v", err, decision)
	}
	t.Logf("m09-s02 cross_scope rejected=true")
}

func TestProvenanceRejectsUnknownAction(t *testing.T) {
	if _, err := AuthorizeMutation(mutationRequest("plugin.format-disk", directProv()), allowedActions(), allowedScopes()); !errors.Is(err, ErrProvenanceUnknownVerb) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s02 unknown_action rejected=true")
}

func TestProvenanceRejectsEmptyChain(t *testing.T) {
	if _, err := AuthorizeMutation(mutationRequest("plugin.delete", nil), allowedActions(), allowedScopes()); !errors.Is(err, ErrProvenanceInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s02 empty_chain rejected=true")
}

func TestProvenanceJournalWritesOnce(t *testing.T) {
	request := mutationRequest("plugin.install", directProv())
	decision, err := AuthorizeMutation(request, allowedActions(), allowedScopes())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	journal := NewMutationJournal()
	if err := journal.Apply(request, decision); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if err := journal.Apply(request, decision); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if len(journal.Writes) != 1 {
		t.Fatalf("writes=%v", journal.Writes)
	}
	request.RequestID = ""
	if err := journal.Apply(request, decision); !errors.Is(err, ErrProvenanceInvalid) {
		t.Fatalf("empty id err=%v", err)
	}
	t.Logf("m09-s02 journal writes=1 duplicate_idempotent=true")
}
