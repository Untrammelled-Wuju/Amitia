//go:build rsi_replay && rsi_workflow

package acquisition

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrReplayInvalid      = errors.New("acquisition: replay request invalid")
	ErrReplayUnauthorized = errors.New("acquisition: replay skill is not authorized")
	ErrReplayDuplicate    = errors.New("acquisition: replay request already executed")
)

type SkillAuth struct {
	SkillID     string
	Scope       string
	Permissions []string
	Authorized  bool
}

type SkillNode struct {
	Auth   SkillAuth
	Effect WorkflowEffect
}

type ReplayRegistry struct {
	seen map[string]bool
}

func NewReplayRegistry() *ReplayRegistry {
	return &ReplayRegistry{seen: make(map[string]bool)}
}

type ReplayTranscript struct {
	RequestID string
	Calls     []string
	Receipts  map[string]string
	Result    WorkflowResult
}

func (t ReplayTranscript) Executed(nodeID string) bool {
	for _, call := range t.Calls {
		if call == nodeID {
			return true
		}
	}
	return false
}

func ComposeSkills(ctx context.Context, first, second SkillNode) (WorkflowPlan, error) {
	if err := ctx.Err(); err != nil {
		return WorkflowPlan{}, err
	}
	if strings.TrimSpace(first.Auth.SkillID) == "" || strings.TrimSpace(second.Auth.SkillID) == "" {
		return WorkflowPlan{}, fmt.Errorf("%w: skill id is empty", ErrReplayInvalid)
	}
	if first.Auth.SkillID == second.Auth.SkillID {
		return WorkflowPlan{}, fmt.Errorf("%w: duplicate skill id %q", ErrReplayInvalid, first.Auth.SkillID)
	}
	if !first.Auth.Authorized || !second.Auth.Authorized {
		return WorkflowPlan{}, fmt.Errorf("%w: first=%v second=%v", ErrReplayUnauthorized, first.Auth.Authorized, second.Auth.Authorized)
	}
	if strings.TrimSpace(first.Auth.Scope) == "" || first.Auth.Scope != second.Auth.Scope {
		return WorkflowPlan{}, fmt.Errorf("%w: scope first=%q second=%q", ErrReplayUnauthorized, first.Auth.Scope, second.Auth.Scope)
	}
	if len(first.Auth.Permissions) == 0 || len(second.Auth.Permissions) == 0 {
		return WorkflowPlan{}, fmt.Errorf("%w: authorized skill needs at least one permission", ErrReplayUnauthorized)
	}
	plan, err := CompileWorkflow(WorkflowSpec{
		Name: "skill-replay",
		Nodes: []WorkflowNode{
			{ID: first.Auth.SkillID, Tool: "skill." + first.Auth.SkillID, Effect: first.Effect},
			{ID: second.Auth.SkillID, Tool: "skill." + second.Auth.SkillID, DependsOn: []string{first.Auth.SkillID}, Effect: second.Effect},
		},
	})
	if err != nil {
		return WorkflowPlan{}, err
	}
	return plan, nil
}

func Replay(ctx context.Context, registry *ReplayRegistry, requestID string, plan WorkflowPlan, checkpoint WorkflowCheckpoint, invoker NodeInvoker) (ReplayTranscript, error) {
	transcript := ReplayTranscript{RequestID: requestID, Receipts: make(map[string]string)}
	if err := ctx.Err(); err != nil {
		return transcript, err
	}
	if strings.TrimSpace(requestID) == "" {
		return transcript, fmt.Errorf("%w: request id is empty", ErrReplayInvalid)
	}
	if registry == nil || invoker == nil {
		return transcript, fmt.Errorf("%w: registry or invoker is nil", ErrReplayInvalid)
	}
	if len(plan.Steps) != 2 {
		return transcript, fmt.Errorf("%w: plan has %d steps, want 2", ErrReplayInvalid, len(plan.Steps))
	}
	if registry.seen[requestID] {
		return transcript, fmt.Errorf("%w: request=%s", ErrReplayDuplicate, requestID)
	}
	registry.seen[requestID] = true
	recorder := NodeInvokerFunc(func(callCtx context.Context, node WorkflowNode) (string, error) {
		transcript.Calls = append(transcript.Calls, node.ID)
		receipt, err := invoker.InvokeNode(callCtx, node)
		if err == nil && strings.TrimSpace(receipt) != "" {
			transcript.Receipts[node.ID] = receipt
		}
		return receipt, err
	})
	transcript.Result = RunWorkflow(ctx, plan, checkpoint, recorder)
	return transcript, nil
}
