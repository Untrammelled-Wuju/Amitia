package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	coredecision "github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/interaction"
)

type recordingRSIReflection struct {
	inputs []interaction.ReflectionProcessInput
	err    error
}

func (r *recordingRSIReflection) ProcessReflection(_ context.Context, input interaction.ReflectionProcessInput) (interaction.ReflectionProcessResult, error) {
	r.inputs = append(r.inputs, input)
	return interaction.ReflectionProcessResult{}, r.err
}

func TestRSIChatObservationPreservesOriginAndOutcome(t *testing.T) {
	scope := interaction.InteractionScope{SpaceID: "space-a", CharacterID: "character-a", ConversationID: "conversation-a"}
	user := "以后先核对原始证据"
	assistant := "我已理解你的要求"
	obs, err := buildRSIChatObservation(scope, "request-a", "turn-a", "message-a", "execution-a", user, assistant, nil)
	if err != nil {
		t.Fatal(err)
	}
	if obs.RequestID != "request-a" || obs.InteractionID != "turn-a" || obs.Evidence.Metadata["userMessageId"] != "message-a" || obs.Evidence.Metadata["executionId"] != "execution-a" || obs.Outcome != coredecision.ObservationOutcomeSucceeded {
		t.Fatalf("identity or outcome: %+v", obs)
	}
	var evidence struct {
		UserMessage    string `json:"userMessage"`
		AssistantReply string `json:"assistantReply"`
	}
	if err := json.Unmarshal(obs.Evidence.Structured, &evidence); err != nil {
		t.Fatal(err)
	}
	if evidence.UserMessage != user || evidence.AssistantReply != assistant {
		t.Fatalf("mixed origins: %+v", evidence)
	}
	repeated, err := buildRSIChatObservation(scope, "request-a", "turn-a", "message-a", "execution-a", user, assistant, nil)
	if err != nil || repeated.ID != obs.ID {
		t.Fatalf("duplicate request identity: %+v %v", repeated, err)
	}
	original := errors.New("network failure: original detail")
	failed, err := buildRSIChatObservation(scope, "request-a", "", "", "", user, "", original)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Outcome != coredecision.ObservationOutcomeFailed || failed.ID == obs.ID || failed.Evidence.Error == nil || failed.Evidence.Error.Message != original.Error() || failed.Evidence.Error.Retryable {
		t.Fatalf("failed observation: %+v", failed)
	}
	if _, err = buildRSIChatObservation(scope, "", "turn-a", "", "", user, assistant, nil); err == nil {
		t.Fatal("missing request identity accepted")
	}
}

func TestRSIChatObservationPropagatesCancellation(t *testing.T) {
	_, orch := newTestRSIRouter(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := orch.ObserveChatTurn(ctx, interaction.InteractionScope{CharacterID: "character-a"}, "request-a", "turn-a", "", "", "user", "assistant", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}
}

func TestRSIChatObservationPassesEvidenceAndPropagatesFailures(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi.db"))
	_, orch := newTestRSIRouter(db)
	original := errors.New("reflection failed: source evidence unavailable")
	processor := &recordingRSIReflection{err: original}
	orch.reflection = processor
	scope := interaction.InteractionScope{SpaceID: "space-a", CharacterID: "character-a", ConversationID: "conversation-a"}
	err := orch.ObserveChatTurn(context.Background(), scope, "request-a", "turn-a", "message-a", "execution-a", "user instruction", "assistant reply", nil)
	if !errors.Is(err, original) || len(processor.inputs) != 1 {
		t.Fatalf("reflection failure lost: inputs=%d error=%v", len(processor.inputs), err)
	}
	input := processor.inputs[0]
	if input.Scope != scope || input.Observation.RequestID != "request-a" || !strings.Contains(string(input.Observation.Evidence.Structured), "user instruction") || !strings.Contains(string(input.Observation.Evidence.Structured), "assistant reply") {
		t.Fatalf("reflection evidence missing: %+v", input)
	}
	processor.err = nil
	if err := db.Migrator().DropTable("app_settings"); err != nil {
		t.Fatal(err)
	}
	err = orch.ObserveChatTurn(context.Background(), scope, "request-b", "turn-b", "message-b", "execution-b", "instruction", "reply", nil)
	if err == nil || !strings.Contains(err.Error(), "app_settings") {
		t.Fatalf("persistence failure lost: %v", err)
	}
	processor.err = original
	_, err = orch.TriggerReflection(context.Background(), RSIReflectRequest{Scope: scope})
	if !errors.Is(err, original) || !strings.Contains(err.Error(), "app_settings") {
		t.Fatalf("combined reflection and persistence errors lost: %v", err)
	}
}
