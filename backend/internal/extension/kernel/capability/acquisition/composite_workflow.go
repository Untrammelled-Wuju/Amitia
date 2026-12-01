//go:build rsi_workflow

package acquisition

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	ErrWorkflowInvalid        = errors.New("acquisition: workflow definition invalid")
	ErrWorkflowCycle          = errors.New("acquisition: workflow contains a cycle")
	ErrWorkflowNodeFailed     = errors.New("acquisition: workflow node failed")
	ErrWorkflowReceiptMissing = errors.New("acquisition: workflow node returned no receipt")
	ErrWorkflowCanceled       = errors.New("acquisition: workflow canceled")
)

type WorkflowEffect string

const (
	WorkflowRead         WorkflowEffect = "read"
	WorkflowWrite        WorkflowEffect = "write"
	WorkflowIrreversible WorkflowEffect = "irreversible"
)

type WorkflowNode struct {
	ID        string
	Tool      string
	DependsOn []string
	Effect    WorkflowEffect
}

type WorkflowSpec struct {
	Name  string
	Nodes []WorkflowNode
}

type WorkflowStep struct {
	Node  WorkflowNode
	Deps  []string
	Layer int
}

type WorkflowPlan struct {
	Name  string
	Steps []WorkflowStep
}

type NodeInvoker interface {
	InvokeNode(ctx context.Context, node WorkflowNode) (string, error)
}

type NodeInvokerFunc func(ctx context.Context, node WorkflowNode) (string, error)

func (f NodeInvokerFunc) InvokeNode(ctx context.Context, node WorkflowNode) (string, error) {
	return f(ctx, node)
}

type WorkflowCheckpoint struct {
	Completed map[string]string
	Failed    map[string]string
}

type WorkflowResult struct {
	Completed map[string]string
	Attempts  map[string]int
	Failed    string
	Blocked   []string
	Err       error
}

func validWorkflowEffect(effect WorkflowEffect) bool {
	switch effect {
	case WorkflowRead, WorkflowWrite, WorkflowIrreversible:
		return true
	}
	return false
}

func CompileWorkflow(spec WorkflowSpec) (WorkflowPlan, error) {
	plan := WorkflowPlan{Name: spec.Name}
	if strings.TrimSpace(spec.Name) == "" {
		return plan, fmt.Errorf("%w: name is empty", ErrWorkflowInvalid)
	}
	if len(spec.Nodes) < 2 || len(spec.Nodes) > 4 {
		return plan, fmt.Errorf("%w: nodes=%d want 2..4", ErrWorkflowInvalid, len(spec.Nodes))
	}
	index := make(map[string]int, len(spec.Nodes))
	for position, node := range spec.Nodes {
		if strings.TrimSpace(node.ID) == "" {
			return plan, fmt.Errorf("%w: node at position %d has empty id", ErrWorkflowInvalid, position)
		}
		if strings.TrimSpace(node.Tool) == "" {
			return plan, fmt.Errorf("%w: node=%q has empty tool", ErrWorkflowInvalid, node.ID)
		}
		if !validWorkflowEffect(node.Effect) {
			return plan, fmt.Errorf("%w: node=%q has unknown effect %q", ErrWorkflowInvalid, node.ID, node.Effect)
		}
		if _, exists := index[node.ID]; exists {
			return plan, fmt.Errorf("%w: duplicate node id %q", ErrWorkflowInvalid, node.ID)
		}
		index[node.ID] = position
	}
	for _, node := range spec.Nodes {
		seen := make(map[string]bool, len(node.DependsOn))
		for _, dep := range node.DependsOn {
			if dep == node.ID {
				return plan, fmt.Errorf("%w: node=%q depends on itself", ErrWorkflowCycle, node.ID)
			}
			if _, exists := index[dep]; !exists {
				return plan, fmt.Errorf("%w: node=%q depends on unknown %q", ErrWorkflowInvalid, node.ID, dep)
			}
			if seen[dep] {
				return plan, fmt.Errorf("%w: node=%q repeats dependency %q", ErrWorkflowInvalid, node.ID, dep)
			}
			seen[dep] = true
		}
	}
	resolved := make(map[string]bool, len(spec.Nodes))
	level := make(map[string]int, len(spec.Nodes))
	for len(resolved) < len(spec.Nodes) {
		progressed := false
		for _, node := range spec.Nodes {
			if resolved[node.ID] || !depsResolved(node, resolved) {
				continue
			}
			deps := append([]string(nil), node.DependsOn...)
			sort.Strings(deps)
			nodeLevel := 0
			for _, dep := range deps {
				if level[dep]+1 > nodeLevel {
					nodeLevel = level[dep] + 1
				}
			}
			plan.Steps = append(plan.Steps, WorkflowStep{Node: node, Deps: deps, Layer: nodeLevel})
			level[node.ID] = nodeLevel
			resolved[node.ID] = true
			progressed = true
		}
		if !progressed {
			break
		}
	}
	if len(resolved) != len(spec.Nodes) {
		unresolved := make([]string, 0, len(spec.Nodes)-len(resolved))
		for _, node := range spec.Nodes {
			if !resolved[node.ID] {
				unresolved = append(unresolved, node.ID)
			}
		}
		sort.Strings(unresolved)
		return WorkflowPlan{Name: spec.Name}, fmt.Errorf("%w: unresolved=%s", ErrWorkflowCycle, strings.Join(unresolved, ","))
	}
	return plan, nil
}

func depsResolved(node WorkflowNode, resolved map[string]bool) bool {
	for _, dep := range node.DependsOn {
		if !resolved[dep] {
			return false
		}
	}
	return true
}

func RunWorkflow(ctx context.Context, plan WorkflowPlan, checkpoint WorkflowCheckpoint, invoker NodeInvoker) WorkflowResult {
	result := WorkflowResult{Completed: make(map[string]string, len(plan.Steps)), Attempts: make(map[string]int, len(plan.Steps))}
	if ctx == nil {
		ctx = context.Background()
	}
	if invoker == nil {
		result.Err = fmt.Errorf("%w: invoker is nil", ErrWorkflowInvalid)
		return result
	}
	known := make(map[string]bool, len(plan.Steps))
	for _, step := range plan.Steps {
		known[step.Node.ID] = true
	}
	for id, reason := range checkpoint.Failed {
		if !known[id] {
			result.Err = fmt.Errorf("%w: failed checkpoint node %q is not in the plan", ErrWorkflowInvalid, id)
			return result
		}
		if strings.TrimSpace(reason) == "" {
			result.Err = fmt.Errorf("%w: failed checkpoint node %q has empty reason", ErrWorkflowInvalid, id)
			return result
		}
	}
	for id, receipt := range checkpoint.Completed {
		if !known[id] {
			result.Err = fmt.Errorf("%w: checkpoint node %q is not in the plan", ErrWorkflowInvalid, id)
			return result
		}
		if strings.TrimSpace(receipt) == "" {
			result.Err = fmt.Errorf("%w: checkpoint node %q has empty receipt", ErrWorkflowReceiptMissing, id)
			return result
		}
		result.Completed[id] = receipt
	}
	blocked := make(map[string]bool, len(plan.Steps))
	for _, step := range plan.Steps {
		if _, done := result.Completed[step.Node.ID]; done {
			continue
		}
		if reason, failed := checkpoint.Failed[step.Node.ID]; failed {
			if result.Err == nil {
				result.Err = fmt.Errorf("%w: node=%q not retried: %s", ErrWorkflowNodeFailed, step.Node.ID, reason)
			}
			blocked[step.Node.ID] = true
			continue
		}
		if err := ctx.Err(); err != nil {
			result.Err = fmt.Errorf("%w: %w", ErrWorkflowCanceled, err)
			blocked[step.Node.ID] = true
			continue
		}
		missing := make([]string, 0, len(step.Deps))
		for _, dep := range step.Deps {
			if _, done := result.Completed[dep]; !done {
				missing = append(missing, dep)
			}
		}
		if len(missing) > 0 {
			blocked[step.Node.ID] = true
			continue
		}
		result.Attempts[step.Node.ID]++
		receipt, err := invoker.InvokeNode(ctx, step.Node)
		if err != nil {
			result.Failed = step.Node.ID
			if result.Err == nil {
				result.Err = fmt.Errorf("%w: node=%q err=%w", ErrWorkflowNodeFailed, step.Node.ID, err)
			}
			continue
		}
		if strings.TrimSpace(receipt) == "" {
			result.Failed = step.Node.ID
			if result.Err == nil {
				result.Err = fmt.Errorf("%w: node=%q", ErrWorkflowReceiptMissing, step.Node.ID)
			}
			continue
		}
		result.Completed[step.Node.ID] = receipt
	}
	result.Blocked = result.Blocked[:0]
	for _, step := range plan.Steps {
		if blocked[step.Node.ID] {
			result.Blocked = append(result.Blocked, step.Node.ID)
		}
	}
	return result
}
