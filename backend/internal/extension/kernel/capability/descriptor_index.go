package capability

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode"
)

type DescriptorEntry struct {
	ToolID          string
	ModelName       string
	Description     string
	Source          ToolSource
	CapabilityID    string
	SchemaRef       SchemaRef
	SchemaBytes     int
	EstimatedTokens int
}

type DescriptorIndex struct {
	mu         sync.RWMutex
	entries    []DescriptorEntry
	byID       map[string]int
	revision   uint64
	mutations  uint64
	rebuilds   uint64
	skipped    uint64
	postings   map[string]map[string]struct{}
	searchByID map[string][]string
}

func searchGrams(text string) []string {
	runes := []rune(strings.ToLower(text))
	seen := make(map[string]bool)
	grams := make([]string, 0, len(runes))
	for n := 0; n+1 < len(runes); n++ {
		if !unicode.IsLetter(runes[n]) && !unicode.IsDigit(runes[n]) || !unicode.IsLetter(runes[n+1]) && !unicode.IsDigit(runes[n+1]) {
			continue
		}
		gram := string(runes[n : n+2])
		if !seen[gram] {
			seen[gram] = true
			grams = append(grams, gram)
		}
	}
	return grams
}

func (i *DescriptorIndex) removeSearchLocked(id string) {
	for _, gram := range i.searchByID[id] {
		delete(i.postings[gram], id)
		if len(i.postings[gram]) == 0 {
			delete(i.postings, gram)
		}
	}
	delete(i.searchByID, id)
}

func (i *DescriptorIndex) updateSearch(tool ToolDefinition) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.updateSearchLocked(tool)
}

func (i *DescriptorIndex) updateSearchLocked(tool ToolDefinition) bool {
	old := append([]string(nil), i.searchByID[tool.ID]...)
	i.removeSearchLocked(tool.ID)
	if tool.Internal || !tool.Enabled {
		return len(old) > 0
	}
	terms := []string{tool.Name, tool.ModelName, tool.Description}
	terms = append(terms, toolMetadataStrings(tool.Metadata, "keywords", "tags")...)
	for _, domain := range toolDomains(tool) {
		terms = append(terms, string(domain))
	}
	grams := searchGrams(strings.Join(terms, " "))
	for _, gram := range grams {
		if i.postings[gram] == nil {
			i.postings[gram] = make(map[string]struct{})
		}
		i.postings[gram][tool.ID] = struct{}{}
	}
	i.searchByID[tool.ID] = grams
	return !equalStrings(old, grams)
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func (i *DescriptorIndex) removeTool(id string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.removeSearchLocked(id)
	if pos, ok := i.byID[id]; ok {
		i.entries = append(i.entries[:pos], i.entries[pos+1:]...)
		i.reindex()
		i.revision++
		i.mutations++
	}
}

func (i *DescriptorIndex) SearchCandidates(query string, limit int) []string {
	if i == nil || limit < 1 {
		return nil
	}
	i.mu.RLock()
	counts := make(map[string]int)
	for _, gram := range searchGrams(query) {
		for id := range i.postings[gram] {
			counts[id]++
		}
	}
	i.mu.RUnlock()
	ids := make([]string, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool {
		if counts[ids[a]] != counts[ids[b]] {
			return counts[ids[a]] > counts[ids[b]]
		}
		return ids[a] < ids[b]
	})
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids
}

func assembleDescriptors(store *SchemaStore, tools []ToolDefinition, base map[string]DescriptorEntry) ([]DescriptorEntry, map[string]int, error) {
	if store == nil {
		return nil, nil, fmt.Errorf("%w: schema store is required", ErrDescriptorInvalid)
	}
	entries := make([]DescriptorEntry, 0, len(tools)+len(base))
	byID := map[string]int{}
	for _, tool := range tools {
		if strings.TrimSpace(tool.ID) == "" {
			return nil, nil, fmt.Errorf("%w: tool id is empty", ErrDescriptorInvalid)
		}
		if strings.TrimSpace(tool.ModelName) == "" {
			return nil, nil, fmt.Errorf("%w: tool %s has no model name", ErrDescriptorInvalid, tool.ID)
		}
		if _, exists := byID[tool.ID]; exists {
			return nil, nil, fmt.Errorf("%w: duplicate tool id %s", ErrDescriptorInvalid, tool.ID)
		}
		entry, err := descriptorEntryFor(store, tool)
		if err != nil {
			return nil, nil, err
		}
		byID[entry.ToolID] = len(entries)
		entries = append(entries, entry)
	}
	for id, entry := range base {
		if _, exists := byID[id]; exists {
			continue
		}
		byID[id] = len(entries)
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(left, right int) bool {
		return entries[left].ToolID < entries[right].ToolID
	})
	for position, entry := range entries {
		byID[entry.ToolID] = position
	}
	return entries, byID, nil
}

func descriptorEntryFor(store *SchemaStore, tool ToolDefinition) (DescriptorEntry, error) {
	ref, _, err := store.Put(tool.InputSchema)
	if err != nil {
		return DescriptorEntry{}, fmt.Errorf("tool %s: %w", tool.ID, err)
	}
	return DescriptorEntry{
		ToolID:          tool.ID,
		ModelName:       tool.ModelName,
		Description:     tool.Description,
		Source:          tool.Source,
		CapabilityID:    string(tool.CapabilityID),
		SchemaRef:       ref,
		SchemaBytes:     len(tool.InputSchema),
		EstimatedTokens: (len(tool.ModelName) + len(tool.Description)) / 4,
	}, nil
}

func BuildDescriptorIndex(store *SchemaStore, tools []ToolDefinition) (*DescriptorIndex, error) {
	entries, byID, err := assembleDescriptors(store, tools, nil)
	if err != nil {
		return nil, err
	}
	index := &DescriptorIndex{entries: entries, byID: byID, revision: 1, postings: make(map[string]map[string]struct{}), searchByID: make(map[string][]string)}
	for _, tool := range tools {
		index.updateSearch(tool)
	}
	return index, nil
}

func (i *DescriptorIndex) Len() int {
	if i == nil {
		return 0
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return len(i.entries)
}

func (i *DescriptorIndex) Revision() uint64 {
	if i == nil {
		return 0
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.revision
}

func (i *DescriptorIndex) Mutations() uint64 {
	if i == nil {
		return 0
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.mutations
}

func (i *DescriptorIndex) Rebuilds() uint64 {
	if i == nil {
		return 0
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.rebuilds
}

func (i *DescriptorIndex) Skipped() uint64 {
	if i == nil {
		return 0
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.skipped
}

func (i *DescriptorIndex) Entry(toolID string) (DescriptorEntry, bool) {
	if i == nil {
		return DescriptorEntry{}, false
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	position, ok := i.byID[strings.TrimSpace(toolID)]
	if !ok {
		return DescriptorEntry{}, false
	}
	return i.entries[position], true
}

func (i *DescriptorIndex) Query(filter ToolFilter) []DescriptorEntry {
	if i == nil {
		return []DescriptorEntry{}
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	result := make([]DescriptorEntry, 0, len(i.entries))
	for _, entry := range i.entries {
		if filter.Source != "" && entry.Source != filter.Source {
			continue
		}
		result = append(result, entry)
	}
	return result
}

func (i *DescriptorIndex) Refs() []SchemaRef {
	if i == nil {
		return []SchemaRef{}
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	refs := make([]SchemaRef, 0, len(i.entries))
	for _, entry := range i.entries {
		refs = append(refs, entry.SchemaRef)
	}
	return refs
}

type HydrateOptions struct {
	RequireFresh bool
}

func (i *DescriptorIndex) Hydrate(ctx context.Context, store *SchemaStore, toolIDs []string, options HydrateOptions) ([]ModelToolView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if store == nil {
		return nil, fmt.Errorf("%w: schema store is required", ErrDescriptorInvalid)
	}
	views := make([]ModelToolView, 0, len(toolIDs))
	for _, toolID := range toolIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry, ok := i.Entry(toolID)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrDescriptorUnknown, toolID)
		}
		schema, err := store.Load(entry.SchemaRef, options.RequireFresh)
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", entry.ToolID, err)
		}
		views = append(views, ModelToolView{
			Name:         entry.ModelName,
			Description:  entry.Description,
			InputSchema:  schema,
			CapabilityID: entry.CapabilityID,
		})
	}
	return views, nil
}
