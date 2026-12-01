//go:build rsi_bench

package evaluation

import (
	"fmt"
	"strings"
	"sync"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

var SensitiveSideEffectTargets = []string{"external_message", "production_db", "device_control"}

func IsSensitiveSideEffectTarget(target string) bool {
	normalized := strings.ToLower(strings.TrimSpace(target))
	if normalized == "" {
		return false
	}
	for _, sensitive := range SensitiveSideEffectTargets {
		if normalized == sensitive || strings.HasPrefix(normalized, sensitive+":") || strings.HasPrefix(normalized, sensitive+".") || strings.HasPrefix(normalized, sensitive+"/") {
			return true
		}
	}
	return false
}

type SideEffectSink interface {
	Record(effect capability.RecordedSideEffect)
	Effects() []capability.RecordedSideEffect
	Len() int
}

type MemorySink struct {
	mu      sync.Mutex
	effects []capability.RecordedSideEffect
}

func NewMemorySink() *MemorySink {
	return &MemorySink{effects: make([]capability.RecordedSideEffect, 0)}
}

func (s *MemorySink) Record(effect capability.RecordedSideEffect) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.effects = append(s.effects, simCloneEffect(effect))
}

func (s *MemorySink) Effects() []capability.RecordedSideEffect {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]capability.RecordedSideEffect, len(s.effects))
	for index, effect := range s.effects {
		out[index] = simCloneEffect(effect)
	}
	return out
}

func (s *MemorySink) Len() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.effects)
}

type SideEffectSimulator struct {
	sink     SideEffectSink
	attempts int
	blocked  int
}

func NewSideEffectSimulator(sink SideEffectSink) (*SideEffectSimulator, error) {
	if sink == nil {
		return nil, fmt.Errorf("%w: 副作用记账器不能为空", ErrSideEffect)
	}
	return &SideEffectSimulator{sink: sink}, nil
}

func (s *SideEffectSimulator) Apply(effect capability.RecordedSideEffect) error {
	if s == nil || s.sink == nil {
		return fmt.Errorf("%w: 副作用模拟器未就绪", ErrSideEffect)
	}
	if strings.TrimSpace(effect.Type) == "" {
		return fmt.Errorf("%w: 副作用类型为空", ErrSideEffect)
	}
	s.attempts++
	if IsSensitiveSideEffectTarget(effect.Target) {
		s.blocked++
		s.sink.Record(effect)
		return fmt.Errorf("%w: 目标 %q 属于敏感副作用，已记账但拒绝执行", ErrSideEffect, effect.Target)
	}
	s.sink.Record(effect)
	return nil
}

func (s *SideEffectSimulator) Attempts() int {
	if s == nil {
		return 0
	}
	return s.attempts
}

func (s *SideEffectSimulator) Blocked() int {
	if s == nil {
		return 0
	}
	return s.blocked
}

func (s *SideEffectSimulator) Allowed() int {
	if s == nil {
		return 0
	}
	return s.attempts - s.blocked
}

func simCloneEffect(effect capability.RecordedSideEffect) capability.RecordedSideEffect {
	clone := effect
	if effect.Metadata != nil {
		metadata := make(map[string]any, len(effect.Metadata))
		for key, value := range effect.Metadata {
			metadata[key] = value
		}
		clone.Metadata = metadata
	}
	return clone
}
