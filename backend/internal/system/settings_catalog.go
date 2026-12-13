package system

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

type SettingConsumer interface {
	Apply(ctx context.Context, key, value string) error
	ReadState(ctx context.Context, key string) (string, bool, error)
}

type SettingConsumerFuncs struct {
	ApplyFn func(ctx context.Context, key, value string) error
	ReadFn  func(ctx context.Context, key string) (string, bool, error)
}

func (f SettingConsumerFuncs) Apply(ctx context.Context, key, value string) error {
	if f.ApplyFn == nil {
		return nil
	}
	return f.ApplyFn(ctx, key, value)
}

func (f SettingConsumerFuncs) ReadState(ctx context.Context, key string) (string, bool, error) {
	if f.ReadFn == nil {
		return "", false, nil
	}
	return f.ReadFn(ctx, key)
}

type SettingDescriptor struct {
	Key             string   `json:"key"`
	ValueType       string   `json:"valueType"`
	Scope           string   `json:"scope"`
	Risk            string   `json:"risk"`
	Writable        bool     `json:"writable"`
	Owner           string   `json:"owner"`
	Consumer        string   `json:"consumer"`
	Description     string   `json:"description"`
	AllowedValues   []string `json:"allowedValues,omitempty"`
	RequiresRestart bool     `json:"requiresRestart,omitempty"`
	RuntimeConsumed bool     `json:"runtimeConsumed,omitempty"`
}

type SettingKeyClass string

const (
	SettingClassManaged  SettingKeyClass = "managed"
	SettingClassInternal SettingKeyClass = "internal"
	SettingClassGeneric  SettingKeyClass = "generic"
)

var internalSettingKeys = map[string]struct{}{
	"last_release_check":       {},
	"last_update_check":        {},
	"config_last_reload":       {},
	"rsi_state_storage":        {},
	"rsi.runtime.state.v1":     {},
	"rsi.trusted.cases.v1":     {},
	"rsi.package.snapshots.v1": {},
}

type SettingsCatalog struct {
	mu          sync.RWMutex
	descriptors map[string]SettingDescriptor
	consumers   map[string]SettingConsumer
}

func NewSettingsCatalog() *SettingsCatalog {
	catalog := &SettingsCatalog{
		descriptors: make(map[string]SettingDescriptor),
		consumers:   make(map[string]SettingConsumer),
	}
	defaults := []SettingDescriptor{
		{Key: "language", ValueType: "string", Scope: "global", Risk: "medium", Writable: true, Owner: "system.settings", Consumer: "app.locale", Description: "Application UI and assistant locale tag (e.g. zh-CN, en-US)"},
		{Key: "timezone", ValueType: "string", Scope: "global", Risk: "medium", Writable: true, Owner: "system.settings", Description: "Display-only IANA timezone label; never a time source"},
		{Key: "theme", ValueType: "string", Scope: "global", Risk: "high", Writable: true, Owner: "system.settings", Consumer: "ui.theme", Description: "Application UI theme identifier"},
		{Key: "theme_mode", ValueType: "enum", Scope: "global", Risk: "high", Writable: true, Owner: "system.settings", Consumer: "ui.theme_mode", Description: "Application appearance mode", AllowedValues: []string{"dark", "light", "system", "auto"}},
		{Key: "theme_accent_color", ValueType: "color", Scope: "global", Risk: "high", Writable: true, Owner: "system.settings", Consumer: "ui.theme_accent_color", Description: "Application accent hex color (#RRGGBB)"},
		{Key: "onboarding_completed", ValueType: "boolean", Scope: "global", Risk: "medium", Writable: true, Owner: "system.settings", Consumer: "app.onboarding", Description: "Whether initial setup onboarding has completed", AllowedValues: []string{"true", "false"}},
		{Key: "setup_step", ValueType: "string", Scope: "global", Risk: "medium", Writable: true, Owner: "system.settings", Consumer: "app.onboarding", Description: "Current onboarding setup step identifier"},
		{Key: "task_runtime_max_concurrent", ValueType: "integer", Scope: "global", Risk: "high", Writable: true, Owner: "system.settings", Consumer: "task_runtime.concurrency", Description: "Maximum concurrent background task runtime slots (1-64)", RuntimeConsumed: true},
		{Key: "rsi.auto_reflect", ValueType: "boolean", Scope: "global", Risk: "medium", Writable: true, Owner: "rsi.runtime", Consumer: "rsi.reflection_scheduler", Description: "Enable or disable automatic turn reflection", AllowedValues: []string{"true", "false"}, RuntimeConsumed: true},
		{Key: "rsi.auto_evolve", ValueType: "boolean", Scope: "global", Risk: "high", Writable: true, Owner: "rsi.runtime", Consumer: "rsi.evolution_scheduler", Description: "Enable or disable automatic autonomous evolution cycles", AllowedValues: []string{"true", "false"}, RuntimeConsumed: true},
		{Key: "features.route-inventory", ValueType: "boolean", Scope: "global", Risk: "high", Writable: false, Owner: "featuregate", Consumer: "router.startup_inventory", Description: "Expose route inventory and RSI endpoints on startup", AllowedValues: []string{"true", "false"}, RequiresRestart: true},
		{Key: "features.runtime-canary", ValueType: "boolean", Scope: "global", Risk: "high", Writable: true, Owner: "featuregate", Consumer: "featuregate.runtime_canary", Description: "Enable or disable runtime canary verification hooks", AllowedValues: []string{"true", "false"}, RuntimeConsumed: true},
	}
	for _, d := range defaults {
		catalog.descriptors[d.Key] = d
	}
	return catalog
}

func (c *SettingsCatalog) RegisterDescriptor(desc SettingDescriptor) error {
	if c == nil {
		return errors.New("system: settings catalog is nil")
	}
	key := strings.TrimSpace(desc.Key)
	if key == "" {
		return errors.New("system: setting descriptor key is empty")
	}
	desc.Key = key
	if strings.TrimSpace(desc.Scope) == "" {
		desc.Scope = "global"
	}
	if strings.TrimSpace(desc.Risk) == "" {
		desc.Risk = "medium"
	}
	c.mu.Lock()
	c.descriptors[key] = desc
	c.mu.Unlock()
	return nil
}

func (c *SettingsCatalog) RegisterConsumer(key string, consumer SettingConsumer) error {
	if c == nil {
		return errors.New("system: settings catalog is nil")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("system: setting consumer key is empty")
	}
	if consumer == nil {
		return fmt.Errorf("system: setting consumer for %q is nil", key)
	}
	c.mu.Lock()
	c.consumers[key] = consumer
	c.mu.Unlock()
	return nil
}

func (c *SettingsCatalog) UnregisterConsumer(key string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.consumers, strings.TrimSpace(key))
	c.mu.Unlock()
}

func (c *SettingsCatalog) Classify(key string) SettingKeyClass {
	if c == nil {
		return SettingClassGeneric
	}
	normalized := strings.TrimSpace(key)
	c.mu.RLock()
	_, managed := c.descriptors[normalized]
	c.mu.RUnlock()
	if managed {
		return SettingClassManaged
	}
	if _, ok := internalSettingKeys[normalized]; ok {
		return SettingClassInternal
	}
	return SettingClassGeneric
}

func (c *SettingsCatalog) PruneInvalidConsumers() []string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	pruned := make([]string, 0)
	for key := range c.consumers {
		desc, ok := c.descriptors[key]
		if !ok || !desc.Writable || desc.RequiresRestart {
			delete(c.consumers, key)
			pruned = append(pruned, key)
		}
	}
	sort.Strings(pruned)
	return pruned
}

func (c *SettingsCatalog) Describe(key string) (SettingDescriptor, bool) {
	if c == nil {
		return SettingDescriptor{}, false
	}
	c.mu.RLock()
	desc, ok := c.descriptors[strings.TrimSpace(key)]
	c.mu.RUnlock()
	return desc, ok
}

func (c *SettingsCatalog) HasConsumer(key string) bool {
	if c == nil {
		return false
	}
	key = strings.TrimSpace(key)
	c.mu.RLock()
	desc, hasDesc := c.descriptors[key]
	_, hasConsumer := c.consumers[key]
	c.mu.RUnlock()
	if !hasDesc || desc.RequiresRestart || !desc.Writable {
		return false
	}
	return hasConsumer
}

func (c *SettingsCatalog) List() []SettingDescriptor {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	out := make([]SettingDescriptor, 0, len(c.descriptors))
	for _, desc := range c.descriptors {
		if len(desc.AllowedValues) > 0 {
			desc.AllowedValues = append([]string(nil), desc.AllowedValues...)
		}
		out = append(out, desc)
	}
	c.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out
}

func (c *SettingsCatalog) NotifyApplied(ctx context.Context, key, value string) error {
	if c == nil {
		return nil
	}
	key = strings.TrimSpace(key)
	c.mu.RLock()
	consumer, ok := c.consumers[key]
	c.mu.RUnlock()
	if !ok || consumer == nil {
		return nil
	}
	if err := consumer.Apply(ctx, key, value); err != nil {
		return fmt.Errorf("system: notify consumer for %q: %w", key, err)
	}
	return nil
}

func (c *SettingsCatalog) ReadConsumerState(ctx context.Context, key string) (string, bool, error) {
	if c == nil {
		return "", false, nil
	}
	key = strings.TrimSpace(key)
	c.mu.RLock()
	consumer, ok := c.consumers[key]
	c.mu.RUnlock()
	if !ok || consumer == nil {
		return "", false, nil
	}
	return consumer.ReadState(ctx, key)
}
