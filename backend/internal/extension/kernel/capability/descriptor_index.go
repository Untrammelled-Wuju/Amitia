package capability

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode"
)

var ErrDescriptorBudgetExceeded = errors.New("能力索引：hydration 的工具数量或 token 预算超限")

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
	mu          sync.RWMutex
	entries     []DescriptorEntry
	byID        map[string]int
	revision    uint64
	mutations   uint64
	rebuilds    uint64
	skipped     uint64
	postings    map[string]map[string]struct{}
	searchByID  map[string][]string
	domains     map[string]map[string]struct{}
	domainByID  map[string][]string
	summaries   map[string]map[string]struct{}
	summaryByID map[string][]string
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
	for _, domain := range i.domainByID[id] {
		delete(i.domains[domain], id)
		if len(i.domains[domain]) == 0 {
			delete(i.domains, domain)
		}
	}
	delete(i.domainByID, id)
	for _, atom := range i.summaryByID[id] {
		delete(i.summaries[atom], id)
		if len(i.summaries[atom]) == 0 {
			delete(i.summaries, atom)
		}
	}
	delete(i.summaryByID, id)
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
	domains := toolDomains(tool)
	for _, domain := range domains {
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
	for _, domain := range domains {
		key := strings.ToLower(strings.TrimSpace(string(domain)))
		if key == "" {
			continue
		}
		if i.domains[key] == nil {
			i.domains[key] = make(map[string]struct{})
		}
		i.domains[key][tool.ID] = struct{}{}
		i.domainByID[tool.ID] = append(i.domainByID[tool.ID], key)
	}
	for _, atom := range summaryAtoms(strings.Join(terms, " ")) {
		if i.summaries[atom] == nil {
			i.summaries[atom] = make(map[string]struct{})
		}
		i.summaries[atom][tool.ID] = struct{}{}
		i.summaryByID[tool.ID] = append(i.summaryByID[tool.ID], atom)
	}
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

func (i *DescriptorIndex) DomainCandidates(domain TaskDomain, limit int) []string {
	if i == nil || limit < 1 {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(string(domain)))
	if key == "" {
		return nil
	}
	i.mu.RLock()
	ids := make([]string, 0, len(i.domains[key]))
	for id := range i.domains[key] {
		ids = append(ids, id)
	}
	i.mu.RUnlock()
	sort.Strings(ids)
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids
}

type summaryCandidate struct {
	id    string
	score int
}

func summaryAtoms(query string) []string {
	lowered := strings.ToLower(query)
	atoms := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	add := func(atom string) {
		atom = strings.TrimSpace(atom)
		if atom == "" || seen[atom] {
			return
		}
		seen[atom] = true
		atoms = append(atoms, atom)
	}
	for _, field := range strings.FieldsFunc(lowered, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len([]rune(field)) >= 2 {
			add(field)
		}
	}
	runes := []rune(lowered)
	for index, r := range runes {
		if !isSummaryCJK(r) {
			continue
		}
		add(string(r))
		if index+1 < len(runes) && isSummaryCJK(runes[index+1]) {
			add(string(runes[index : index+2]))
		}
	}
	return atoms
}

func isSummaryCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

func (i *DescriptorIndex) SummaryCandidates(query string, limit int) []string {
	if i == nil || limit < 1 {
		return nil
	}
	atoms := summaryAtoms(query)
	if len(atoms) == 0 {
		return nil
	}
	threshold := 2
	if len(atoms) <= 2 {
		threshold = 1
	}
	i.mu.RLock()
	counts := make(map[string]int)
	for _, atom := range atoms {
		for id := range i.summaries[atom] {
			counts[id]++
		}
	}
	i.mu.RUnlock()
	candidates := make([]summaryCandidate, 0, len(counts))
	for id, score := range counts {
		if score >= threshold {
			candidates = append(candidates, summaryCandidate{id: id, score: score})
		}
	}
	sort.Slice(candidates, func(left, right int) bool {
		if candidates[left].score != candidates[right].score {
			return candidates[left].score > candidates[right].score
		}
		return candidates[left].id < candidates[right].id
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	ids := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		ids = append(ids, candidate.id)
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
	index := &DescriptorIndex{entries: entries, byID: byID, revision: 1, postings: make(map[string]map[string]struct{}), searchByID: make(map[string][]string), domains: make(map[string]map[string]struct{}), domainByID: make(map[string][]string), summaries: make(map[string]map[string]struct{}), summaryByID: make(map[string][]string)}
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
	MaxTools     int
	Budget       int
}

func (i *DescriptorIndex) Hydrate(ctx context.Context, store *SchemaStore, toolIDs []string, options HydrateOptions) ([]ModelToolView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if store == nil {
		return nil, fmt.Errorf("%w: schema store is required", ErrDescriptorInvalid)
	}
	if options.MaxTools < 0 {
		return nil, fmt.Errorf("%w: max tools=%d", ErrDescriptorInvalid, options.MaxTools)
	}
	if options.Budget < 0 {
		return nil, fmt.Errorf("%w: budget=%d", ErrDescriptorInvalid, options.Budget)
	}
	if options.MaxTools > 0 && len(toolIDs) > options.MaxTools {
		return nil, fmt.Errorf("%w: requested tools=%d max=%d", ErrDescriptorBudgetExceeded, len(toolIDs), options.MaxTools)
	}
	views := make([]ModelToolView, 0, len(toolIDs))
	usedTokens := 0
	for _, toolID := range toolIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry, ok := i.Entry(toolID)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrDescriptorUnknown, toolID)
		}
		estimated := (len(entry.ModelName)+3)/4 + (len(entry.Description)+3)/4 + (entry.SchemaBytes+3)/4
		if options.Budget > 0 && usedTokens+estimated > options.Budget {
			return nil, fmt.Errorf("%w: estimated tokens=%d budget=%d tool=%s", ErrDescriptorBudgetExceeded, usedTokens+estimated, options.Budget, entry.ToolID)
		}
		schema, err := store.Load(entry.SchemaRef, options.RequireFresh)
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", entry.ToolID, err)
		}
		view := ModelToolView{
			Name:         entry.ModelName,
			Description:  entry.Description,
			InputSchema:  schema,
			CapabilityID: entry.CapabilityID,
		}
		usedTokens += estimateViewTokens(view)
		views = append(views, view)
	}
	return views, nil
}
