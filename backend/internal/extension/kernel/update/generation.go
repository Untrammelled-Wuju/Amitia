package update

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

type GenerationState string

const (
	GenerationStatePreparing    GenerationState = "preparing"
	GenerationStateValidated    GenerationState = "validated"
	GenerationStateRuntimeReady GenerationState = "runtime_ready"
	GenerationStateActive       GenerationState = "active"
	GenerationStateDraining     GenerationState = "draining"
	GenerationStateStopped      GenerationState = "stopped"
	GenerationStateFailed       GenerationState = "failed"
	GenerationStateRemoved      GenerationState = "removed"
)

type Generation struct {
	GenerationID   string
	ExtensionID    string
	Version        string
	Generation     int
	State          GenerationState
	DefinitionHash string
	RuntimeHash    string
	DependencyHash string
	CreatedAt      time.Time
	ActivatedAt    *time.Time
	StoppedAt      *time.Time
	Invocations    int
}

type GenerationManager struct {
	mu          sync.RWMutex
	generations map[string][]Generation
	active      map[string]string
	highwater   map[string]int
	repo        *GenerationStateRepository
}

func NewGenerationManager() *GenerationManager {
	return &GenerationManager{
		generations: make(map[string][]Generation),
		active:      make(map[string]string),
		highwater:   make(map[string]int),
	}
}

func NewGenerationManagerWithRepo(repo *GenerationStateRepository) *GenerationManager {
	return &GenerationManager{
		generations: make(map[string][]Generation),
		active:      make(map[string]string),
		highwater:   make(map[string]int),
		repo:        repo,
	}
}

func (m *GenerationManager) Prepare(ctx context.Context, extensionID, version, definitionHash string) (Generation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	gens := m.generations[extensionID]
	genNum := m.highwater[extensionID] + 1
	gen := Generation{
		GenerationID:   fmt.Sprintf("gen-%s-%d", extensionID, genNum),
		ExtensionID:    extensionID,
		Version:        version,
		Generation:     genNum,
		State:          GenerationStatePreparing,
		DefinitionHash: definitionHash,
		CreatedAt:      time.Now().UTC(),
	}
	if m.repo != nil {
		if err := m.repo.SaveGeneration(ctx, &gen); err != nil {
			return Generation{}, fmt.Errorf("update: persist prepared generation: %w", err)
		}
	}
	m.generations[extensionID] = append(gens, gen)
	m.highwater[extensionID] = genNum
	return gen, nil
}

func (m *GenerationManager) Transition(ctx context.Context, extensionID, generationID string, target GenerationState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	gens := m.generations[extensionID]
	for i := range gens {
		if gens[i].GenerationID == generationID {
			if !isValidTransition(gens[i].State, target) {
				return fmt.Errorf("update: invalid transition %s -> %s", gens[i].State, target)
			}
			if m.repo != nil {
				if target == GenerationStateActive {
					if err := m.repo.SetActiveGeneration(ctx, extensionID, generationID); err != nil {
						return fmt.Errorf("update: persist active generation: %w", err)
					}
				} else if err := m.repo.UpdateGenerationState(ctx, generationID, string(target)); err != nil {
					return fmt.Errorf("update: persist generation state: %w", err)
				}
			}
			gens[i].State = target
			if target == GenerationStateActive {
				now := time.Now().UTC()
				gens[i].ActivatedAt = &now
				m.active[extensionID] = generationID
				for j := range gens {
					if i != j && gens[j].State == GenerationStateActive {
						gens[j].State = GenerationStateDraining
					}
				}
			}
			if target == GenerationStateStopped {
				now := time.Now().UTC()
				gens[i].StoppedAt = &now
			}
			m.generations[extensionID] = gens
			return nil
		}
	}
	return fmt.Errorf("update: generation %s not found", generationID)
}

func isValidTransition(from, to GenerationState) bool {
	transitions := map[GenerationState][]GenerationState{
		GenerationStatePreparing:    {GenerationStateValidated, GenerationStateFailed},
		GenerationStateValidated:    {GenerationStateRuntimeReady, GenerationStateFailed},
		GenerationStateRuntimeReady: {GenerationStateActive, GenerationStateFailed},
		GenerationStateActive:       {GenerationStateDraining, GenerationStateFailed},
		GenerationStateDraining:     {GenerationStateStopped, GenerationStateFailed},
		GenerationStateStopped:      {},
		GenerationStateFailed:       {},
	}
	allowed, ok := transitions[from]
	if !ok {
		return false
	}
	for _, t := range allowed {
		if t == to {
			return true
		}
	}
	return false
}

func (m *GenerationManager) Get(ctx context.Context, extensionID, generationID string) (*Generation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	gens := m.generations[extensionID]
	for _, g := range gens {
		if g.GenerationID == generationID {
			result := g
			return &result, nil
		}
	}
	return nil, fmt.Errorf("update: generation %s not found", generationID)
}

func (m *GenerationManager) Active(ctx context.Context, extensionID string) *Generation {
	m.mu.RLock()
	defer m.mu.RUnlock()
	activeID, ok := m.active[extensionID]
	if !ok {
		return nil
	}
	gens := m.generations[extensionID]
	for _, g := range gens {
		if g.GenerationID == activeID {
			result := g
			return &result
		}
	}
	return nil
}

func (m *GenerationManager) List(ctx context.Context, extensionID string) []Generation {
	m.mu.RLock()
	defer m.mu.RUnlock()
	gens := m.generations[extensionID]
	out := make([]Generation, len(gens))
	copy(out, gens)
	sort.Slice(out, func(i, j int) bool {
		return out[i].Generation < out[j].Generation
	})
	return out
}

func (m *GenerationManager) ListAll(ctx context.Context) []Generation {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Generation
	for _, gens := range m.generations {
		out = append(out, gens...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ExtensionID != out[j].ExtensionID {
			return out[i].ExtensionID < out[j].ExtensionID
		}
		return out[i].Generation < out[j].Generation
	})
	return out
}

func (m *GenerationManager) Drain(ctx context.Context, extensionID string) error {
	active := m.Active(ctx, extensionID)
	if active == nil {
		return errors.New("update: no active generation")
	}
	return m.Transition(ctx, extensionID, active.GenerationID, GenerationStateDraining)
}

func (m *GenerationManager) IncrementInvocation(ctx context.Context, extensionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	activeID, ok := m.active[extensionID]
	if !ok {
		return nil
	}
	gens := m.generations[extensionID]
	for i := range gens {
		if gens[i].GenerationID == activeID {
			if m.repo != nil {
				if err := m.repo.UpdateInvocations(ctx, activeID, gens[i].Invocations+1); err != nil {
					return fmt.Errorf("update: persist invocation: %w", err)
				}
			}
			gens[i].Invocations++
			m.generations[extensionID] = gens
			return nil
		}
	}
	return fmt.Errorf("update: active generation %s not found", activeID)
}

func (m *GenerationManager) CanRollback(ctx context.Context, extensionID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	gens := m.generations[extensionID]
	activeCount := 0
	stoppedCount := 0
	for _, g := range gens {
		if g.State == GenerationStateActive || g.State == GenerationStateDraining {
			activeCount++
		}
		if g.State == GenerationStateStopped {
			stoppedCount++
		}
	}
	return activeCount >= 1 && stoppedCount >= 1
}

func (m *GenerationManager) RollbackTarget(ctx context.Context, extensionID string) (*Generation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	gens := m.generations[extensionID]
	var target *Generation
	for i := range gens {
		if gens[i].State == GenerationStateStopped {
			if target == nil || gens[i].Generation > target.Generation {
				g := gens[i]
				target = &g
			}
		}
	}
	if target == nil {
		return nil, errors.New("update: no rollback target available")
	}
	return target, nil
}

func (m *GenerationManager) RemoveGeneration(ctx context.Context, extensionID, generationID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	gens := m.generations[extensionID]
	for i, g := range gens {
		if g.GenerationID == generationID {
			if g.State == GenerationStateActive {
				return errors.New("update: cannot remove active generation")
			}
			if m.repo != nil {
				if err := m.repo.UpdateGenerationState(ctx, generationID, string(GenerationStateRemoved)); err != nil {
					return fmt.Errorf("update: remove generation: %w", err)
				}
			}
			m.generations[extensionID] = append(gens[:i], gens[i+1:]...)
			if m.active[extensionID] == generationID {
				delete(m.active, extensionID)
			}
			return nil
		}
	}
	return fmt.Errorf("update: generation %s not found", generationID)
}

func (m *GenerationManager) DrainGeneration(ctx context.Context, extensionID, generationID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	gens := m.generations[extensionID]
	for i := range gens {
		if gens[i].GenerationID == generationID {
			if gens[i].State == GenerationStateDraining || gens[i].State == GenerationStateStopped {
				return nil
			}
			if !isValidTransition(gens[i].State, GenerationStateDraining) {
				return fmt.Errorf("update: cannot drain generation %s in state %s", generationID, gens[i].State)
			}
			if m.repo != nil {
				if err := m.repo.UpdateGenerationState(ctx, generationID, string(GenerationStateDraining)); err != nil {
					return fmt.Errorf("update: persist draining generation: %w", err)
				}
			}
			gens[i].State = GenerationStateDraining
			m.generations[extensionID] = gens
			return nil
		}
	}
	return fmt.Errorf("update: generation %s not found", generationID)
}

func (m *GenerationManager) StopGeneration(ctx context.Context, extensionID, generationID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	gens := m.generations[extensionID]
	for i := range gens {
		if gens[i].GenerationID == generationID {
			if gens[i].State == GenerationStateStopped {
				return nil
			}
			if !isValidTransition(gens[i].State, GenerationStateStopped) {
				return fmt.Errorf("update: cannot stop generation %s in state %s", generationID, gens[i].State)
			}
			if m.repo != nil {
				if err := m.repo.UpdateGenerationState(ctx, generationID, string(GenerationStateStopped)); err != nil {
					return fmt.Errorf("update: persist stopped generation: %w", err)
				}
			}
			gens[i].State = GenerationStateStopped
			now := time.Now().UTC()
			gens[i].StoppedAt = &now
			if m.active[extensionID] == generationID {
				delete(m.active, extensionID)
			}
			m.generations[extensionID] = gens
			return nil
		}
	}
	return fmt.Errorf("update: generation %s not found", generationID)
}

func (m *GenerationManager) DrainingGenerations(ctx context.Context, extensionID string) []Generation {
	m.mu.RLock()
	defer m.mu.RUnlock()
	gens := m.generations[extensionID]
	var out []Generation
	for _, g := range gens {
		if g.State == GenerationStateDraining {
			result := g
			out = append(out, result)
		}
	}
	return out
}

func (m *GenerationManager) LoadFromStore(ctx context.Context) error {
	if m == nil || m.repo == nil {
		return nil
	}
	all, err := m.repo.LoadAll(ctx)
	if err != nil {
		return fmt.Errorf("update: load from store: %w", err)
	}
	generations := make(map[string][]Generation)
	active := make(map[string]string)
	highwater := make(map[string]int)
	for _, gen := range all {
		extID := gen.ExtensionID
		if gen.Generation <= 0 || gen.GenerationID != fmt.Sprintf("gen-%s-%d", extID, gen.Generation) {
			return fmt.Errorf("update: invalid persisted generation %s for extension %s number %d", gen.GenerationID, extID, gen.Generation)
		}
		if gen.Generation > highwater[extID] {
			highwater[extID] = gen.Generation
		}
		switch gen.State {
		case GenerationStateRemoved:
			continue
		case GenerationStatePreparing, GenerationStateValidated, GenerationStateRuntimeReady, GenerationStateActive, GenerationStateDraining, GenerationStateStopped, GenerationStateFailed:
		default:
			return fmt.Errorf("update: generation %s has unknown state %q", gen.GenerationID, gen.State)
		}
		generations[extID] = append(generations[extID], gen)
		if gen.State == GenerationStateActive {
			if active[extID] != "" {
				return fmt.Errorf("update: multiple active generations for %s: %s and %s", extID, active[extID], gen.GenerationID)
			}
			active[extID] = gen.GenerationID
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generations = generations
	m.active = active
	m.highwater = highwater
	return nil
}

func (m *GenerationManager) CASActive(ctx context.Context, extensionID, generationID string, expectedGeneration int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if expectedGeneration > 0 {
		activeID, ok := m.active[extensionID]
		if !ok {
			return fmt.Errorf("update: CAS failed for %s: expected generation %d, no active generation", extensionID, expectedGeneration)
		}
		if ok {
			gens := m.generations[extensionID]
			for _, g := range gens {
				if g.GenerationID == activeID {
					if g.Generation != expectedGeneration {
						return fmt.Errorf("update: CAS failed for %s: expected generation %d, got %d", extensionID, expectedGeneration, g.Generation)
					}
					break
				}
			}
		}
	}
	gens := m.generations[extensionID]
	for i := range gens {
		if gens[i].GenerationID == generationID {
			if !isValidTransition(gens[i].State, GenerationStateActive) {
				return fmt.Errorf("update: CAS invalid transition %s -> %s", gens[i].State, GenerationStateActive)
			}
			if m.repo != nil {
				if err := m.repo.SetActiveGenerationCAS(ctx, extensionID, generationID, expectedGeneration); err != nil {
					return fmt.Errorf("update: persist active generation: %w", err)
				}
			}
			gens[i].State = GenerationStateActive
			now := time.Now().UTC()
			gens[i].ActivatedAt = &now
			m.active[extensionID] = generationID
			for j := range gens {
				if i != j && gens[j].State == GenerationStateActive {
					gens[j].State = GenerationStateDraining
				}
			}
			m.generations[extensionID] = gens
			return nil
		}
	}
	return fmt.Errorf("update: generation %s not found", generationID)
}
