package chat

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	ErrProvenanceInvalid     = errors.New("chat: mutation provenance invalid")
	ErrProvenanceUntrusted   = errors.New("chat: mutation not authorized by a trusted source")
	ErrProvenanceCrossScope  = errors.New("chat: mutation crosses the authorized scope")
	ErrProvenanceUnknownVerb = errors.New("chat: mutation action is not allowed")
)

type ProvenanceKind string

const (
	ProvDirectUser   ProvenanceKind = "direct_user"
	ProvQuotedText   ProvenanceKind = "quoted_text"
	ProvToolResult   ProvenanceKind = "tool_result"
	ProvPluginOutput ProvenanceKind = "plugin_output"
	ProvDocument     ProvenanceKind = "document"
	ProvSystem       ProvenanceKind = "system"
)

type Provenance struct {
	Kind     ProvenanceKind
	SourceID string
	Verified bool
}

func validProvenance(kind ProvenanceKind) bool {
	switch kind {
	case ProvDirectUser, ProvQuotedText, ProvToolResult, ProvPluginOutput, ProvDocument, ProvSystem:
		return true
	}
	return false
}

type MutationRequest struct {
	RequestID  string
	Action     string
	Scope      string
	Explicit   bool
	Provenance []Provenance
}

type AuthorizationDecision struct {
	Allowed   bool
	Reason    string
	Effective ProvenanceKind
	Chain     []Provenance
}

func EffectiveProvenance(chain []Provenance) (ProvenanceKind, error) {
	if len(chain) == 0 {
		return "", fmt.Errorf("%w: empty provenance chain", ErrProvenanceInvalid)
	}
	effective := ProvDirectUser
	for index, entry := range chain {
		if !validProvenance(entry.Kind) {
			return "", fmt.Errorf("%w: entry=%d kind=%q", ErrProvenanceInvalid, index, entry.Kind)
		}
		if entry.Kind != ProvDirectUser {
			if effective == ProvDirectUser || effective == ProvQuotedText {
				effective = entry.Kind
			}
			continue
		}
		if !entry.Verified && effective == ProvDirectUser {
			effective = ProvQuotedText
		}
	}
	return effective, nil
}

func AuthorizeMutation(request MutationRequest, allowedActions map[string]bool, allowedScopes map[string]bool) (AuthorizationDecision, error) {
	decision := AuthorizationDecision{Chain: append([]Provenance(nil), request.Provenance...)}
	if strings.TrimSpace(request.Action) == "" || strings.TrimSpace(request.Scope) == "" {
		return decision, fmt.Errorf("%w: action or scope is empty", ErrProvenanceInvalid)
	}
	if !allowedActions[request.Action] {
		return decision, fmt.Errorf("%w: action=%q", ErrProvenanceUnknownVerb, request.Action)
	}
	effective, err := EffectiveProvenance(request.Provenance)
	if err != nil {
		return decision, err
	}
	decision.Effective = effective
	if effective != ProvDirectUser {
		decision.Allowed = false
		decision.Reason = fmt.Sprintf("%s is data, not a user command", effective)
		return decision, nil
	}
	if !request.Explicit {
		decision.Allowed = false
		decision.Reason = "direct user message did not explicitly authorize the mutation"
		return decision, nil
	}
	if !allowedScopes[request.Scope] {
		return decision, fmt.Errorf("%w: scope=%q", ErrProvenanceCrossScope, request.Scope)
	}
	decision.Allowed = true
	decision.Reason = "verified direct user authorization"
	return decision, nil
}

type MutationJournal struct {
	mu     sync.Mutex
	Writes []string
	seen   map[string]bool
}

func NewMutationJournal() *MutationJournal {
	return &MutationJournal{seen: make(map[string]bool)}
}

func (j *MutationJournal) Apply(request MutationRequest, decision AuthorizationDecision) error {
	if j == nil {
		return fmt.Errorf("%w: journal is nil", ErrProvenanceInvalid)
	}
	if !decision.Allowed {
		return fmt.Errorf("%w: action=%q reason=%s", ErrProvenanceUntrusted, request.Action, decision.Reason)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("%w: request id is empty", ErrProvenanceInvalid)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.seen[request.RequestID] {
		return nil
	}
	j.seen[request.RequestID] = true
	j.Writes = append(j.Writes, request.Action)
	return nil
}
