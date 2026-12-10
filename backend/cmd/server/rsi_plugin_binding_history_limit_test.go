package main

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"

	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func TestRSIPluginBindingHistoryTrimmedOnPersist(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_plugin_binding_history.db")
	db := openTestRSIDB(t, dbPath)
	container := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if orch.initializationError != nil {
		t.Fatalf("init orchestrator: %v", orch.initializationError)
	}

	const targetID = "notes.summarize"
	total := rsiPluginBindingHistoryLimit + 5
	entries := make([]RSIPluginBindingState, 0, total)
	for i := 0; i < total; i++ {
		entries = append(entries, RSIPluginBindingState{
			HasPrevious:        true,
			CandidateID:        "cand-" + strconv.Itoa(i),
			TargetID:           targetID,
			ArtifactDigest:     "sha256:digest-" + strconv.Itoa(i),
			ContractVersion:    "plugin-v1",
			EntryPoint:         "index.js",
			SnapshotHash:       "sha256:snap-" + strconv.Itoa(i),
			RuntimeCandidateID: "candidate-" + strconv.Itoa(i),
			RuntimeInstanceID:  "instance-" + strconv.Itoa(i),
		})
	}
	active := RSIPluginBindingState{
		HasPrevious:        true,
		CandidateID:        "cand-active",
		TargetID:           targetID,
		ArtifactDigest:     "sha256:active",
		ContractVersion:    "plugin-v1",
		EntryPoint:         "index.js",
		SnapshotHash:       "sha256:active",
		RuntimeCandidateID: "candidate-active",
		RuntimeInstanceID:  "instance-active",
	}

	orch.mu.Lock()
	orch.pluginBindingHistory[targetID] = entries
	orch.pluginActiveBindings[targetID] = active
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatalf("persist state: %v", err)
	}
	inMemoryLen := len(orch.pluginBindingHistory[targetID])
	orch.mu.Unlock()
	if inMemoryLen != total {
		t.Fatalf("in-memory plugin binding history length=%d want=%d (persist must not mutate source)", inMemoryLen, total)
	}

	raw, _, err := orch.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		t.Fatalf("read persisted rsi state: %v", err)
	}
	var state RSIPersistedState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatalf("unmarshal persisted rsi state: %v", err)
	}
	persisted := state.PluginBindingHistory[targetID]
	if len(persisted) != rsiPluginBindingHistoryLimit {
		t.Fatalf("persisted plugin binding history length=%d want=%d", len(persisted), rsiPluginBindingHistoryLimit)
	}
	if got, want := persisted[len(persisted)-1].CandidateID, "cand-"+strconv.Itoa(total-1); got != want {
		t.Fatalf("persisted history tail candidate=%q want=%q", got, want)
	}
	if got, want := persisted[0].CandidateID, "cand-"+strconv.Itoa(total-rsiPluginBindingHistoryLimit); got != want {
		t.Fatalf("persisted history head candidate=%q want=%q", got, want)
	}
	if got := state.PluginActiveBindings[targetID].CandidateID; got != active.CandidateID {
		t.Fatalf("persisted active binding candidate=%q want=%q", got, active.CandidateID)
	}

	restartedDB := openTestRSIDB(t, dbPath)
	container2 := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, container2)
	if orch2.initializationError != nil {
		t.Fatalf("restart initialization: %v", orch2.initializationError)
	}
	orch2.mu.Lock()
	restored := orch2.pluginBindingHistory[targetID]
	restoredActive := orch2.pluginActiveBindings[targetID]
	orch2.mu.Unlock()
	if len(restored) != rsiPluginBindingHistoryLimit {
		t.Fatalf("restored plugin binding history length=%d want=%d", len(restored), rsiPluginBindingHistoryLimit)
	}
	if got, want := restored[len(restored)-1].CandidateID, "cand-"+strconv.Itoa(total-1); got != want {
		t.Fatalf("restored history tail candidate=%q want=%q", got, want)
	}
	if got := restoredActive.CandidateID; got != active.CandidateID {
		t.Fatalf("restored active binding candidate=%q want=%q", got, active.CandidateID)
	}
	if got := restoredActive.RuntimeInstanceID; got != active.RuntimeInstanceID {
		t.Fatalf("restored active binding runtime instance=%q want=%q", got, active.RuntimeInstanceID)
	}
	if defs := container2.CapabilityProviders.ListByCapability(capability.ParseCapabilityID(targetID)); len(defs) == 0 {
		t.Fatal("restored plugin binding must re-register the promoted provider definition")
	}
}
