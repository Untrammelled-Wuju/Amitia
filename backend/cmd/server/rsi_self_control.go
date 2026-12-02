package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/workspace"
)

var managedSelfControlKeys = []string{
	"theme",
	"theme_mode",
	"theme_accent_color",
	"language",
	"timezone",
	"features.route-inventory",
	"features.runtime-canary",
	"rsi.auto_reflect",
	"rsi.auto_evolve",
}

type RSISelfSettingView struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Revision int64  `json:"revision"`
	Present  bool   `json:"present"`
}

type RSISelfControlRequest struct {
	Utterance        string            `json:"utterance"`
	Key              string            `json:"key"`
	Value            string            `json:"value"`
	Scope            string            `json:"scope"`
	Explicit         bool              `json:"explicit"`
	Source           string            `json:"source"`
	ActorID          string            `json:"actorId"`
	SessionID        string            `json:"sessionId"`
	Destructive      bool              `json:"destructive"`
	Confirmed        bool              `json:"confirmed"`
	ExpectedRevision *int64            `json:"expectedRevision,omitempty"`
	Provenance       []chat.Provenance `json:"provenance"`
}

type RSISelfControlRecord struct {
	InvocationID     string `json:"invocationId"`
	SnapshotID       string `json:"snapshotId,omitempty"`
	IntentClass      string `json:"intentClass"`
	Key              string `json:"key"`
	PreviousValue    string `json:"previousValue"`
	PreviousRevision int64  `json:"previousRevision"`
	NewValue         string `json:"newValue"`
	NewRevision      int64  `json:"newRevision"`
	Changed          bool   `json:"changed"`
	EchoDigest       string `json:"echoDigest"`
	StageVerified    bool   `json:"stageVerified"`
	Reverted         bool   `json:"reverted"`
	ActorID          string `json:"actorId"`
	RecordedAt       string `json:"recordedAt"`
}

type RSISelfControlResponse struct {
	Record           RSISelfControlRecord `json:"record"`
	Intent           chat.InteractionIntent `json:"intent"`
	UtteranceDecision chat.UtteranceDecision `json:"utteranceDecision"`
	StageVerify      coreexec.StageVerify   `json:"stageVerify"`
	EchoVerified     bool                   `json:"echoVerified"`
	Settings         []RSISelfSettingView   `json:"settings"`
}

type RSISelfUndoRequest struct {
	SnapshotID string `json:"snapshotId"`
	ActorID    string `json:"actorId"`
	SessionID  string `json:"sessionId"`
	Scope      string `json:"scope"`
}

type RSISelfUndoResponse struct {
	SnapshotID       string               `json:"snapshotId"`
	Operation        string               `json:"operation"`
	RestoredSettings map[string]string    `json:"restoredSettings"`
	Settings         []RSISelfSettingView `json:"settings"`
}

func (o *rsiOrchestrator) InspectSelfControl(ctx context.Context, key string) ([]RSISelfSettingView, error) {
	if o == nil || o.settingsStore == nil {
		return nil, errors.New("rsi: settings store unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.inspectSelfControlLocked(key)
}

func (o *rsiOrchestrator) SetFeatureEnabledFunc(fn func(string) bool) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.featureEnabledFn = fn
	o.mu.Unlock()
}

func (o *rsiOrchestrator) isFeatureEnabledLocked(name string) bool {
	if o.featureEnabledFn != nil {
		return o.featureEnabledFn(name)
	}
	return true
}

func (o *rsiOrchestrator) inspectSelfControlLocked(key string) ([]RSISelfSettingView, error) {
	if o.settingsStore == nil {
		return nil, errors.New("rsi: settings store unavailable")
	}
	keys := managedSelfControlKeys
	trimmed := strings.TrimSpace(key)
	if trimmed != "" {
		keys = []string{trimmed}
	}
	views := make([]RSISelfSettingView, 0, len(keys))
	for _, itemKey := range keys {
		val, rev, err := o.settingsStore.Get(itemKey)
		if err != nil {
			return nil, err
		}
		if itemKey == "features.route-inventory" && val == "" {
			if o.isFeatureEnabledLocked("route-inventory") {
				val = "true"
			} else {
				val = "false"
			}
		}
		if itemKey == "features.runtime-canary" && val == "" {
			if o.isFeatureEnabledLocked("runtime-canary") {
				val = "true"
			} else {
				val = "false"
			}
		}
		views = append(views, RSISelfSettingView{
			Key:      itemKey,
			Value:    val,
			Revision: rev,
			Present:  rev > 0,
		})
	}
	return views, nil
}

func (o *rsiOrchestrator) ExecuteSelfControl(ctx context.Context, req RSISelfControlRequest) (RSISelfControlResponse, error) {
	if o == nil || o.settingsStore == nil {
		return RSISelfControlResponse{}, errors.New("rsi: settings store unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSISelfControlResponse{}, err
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return RSISelfControlResponse{}, fmt.Errorf("%w: setting key is empty", coresystem.ErrSettingPlanInvalid)
	}
	normalizedValue, err := coresystem.ValidateAppSetting(key, req.Value)
	if err != nil {
		return RSISelfControlResponse{}, err
	}

	sourceTrust := chat.SourceTrust(strings.TrimSpace(req.Source))
	if sourceTrust == "" {
		sourceTrust = chat.TrustDirectUser
	}
	scopeStr := strings.TrimSpace(req.Scope)
	if scopeStr == "" {
		scopeStr = "global"
	}
	actorID := strings.TrimSpace(req.ActorID)
	if actorID == "" {
		actorID = "local-operator"
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" {
		sessionID = "rsi-self-control-session"
	}
	utterance := strings.TrimSpace(req.Utterance)
	if utterance == "" {
		if strings.HasPrefix(key, "theme") {
			utterance = fmt.Sprintf("修改界面 改样式 %s=%s", key, normalizedValue)
		} else {
			utterance = fmt.Sprintf("开启设置 %s=%s", key, normalizedValue)
		}
	}

	intent, err := chat.ClassifyInteraction(ctx, chat.InteractionInput{
		Text:       utterance,
		Source:     sourceTrust,
		Scope:      chat.IntentScope(scopeStr),
		Explicit:   req.Explicit,
		TargetHint: key,
	})
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	if !intent.Actionable {
		return RSISelfControlResponse{}, fmt.Errorf("%w: interaction is not actionable (class=%s source=%s reason=%s)", chat.ErrInteractionInvalid, intent.Class, intent.SourceTrust, intent.Reason)
	}

	provenance := req.Provenance
	if len(provenance) == 0 {
		provenance = []chat.Provenance{{
			Kind:     mapTrustToProvenance(sourceTrust),
			SourceID: actorID,
			Verified: req.Explicit && sourceTrust == chat.TrustDirectUser,
		}}
	}
	invocationID := fmt.Sprintf("self-ctrl-%d", time.Now().UTC().UnixNano())
	mutReq := chat.MutationRequest{
		RequestID:  invocationID,
		Action:     "update_setting",
		Scope:      scopeStr,
		Explicit:   req.Explicit,
		Provenance: provenance,
	}
	mutDecision, err := chat.AuthorizeMutation(
		mutReq,
		map[string]bool{"update_setting": true},
		map[string]bool{"global": true, "workspace": true, "device": true, "conversation": true},
	)
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	if err := o.mutationJournal.Apply(mutReq, mutDecision); err != nil {
		return RSISelfControlResponse{}, err
	}

	utterDecision, err := chat.AnalyzeUtterance(ctx, utterance, string(sourceTrust))
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	if err := chat.ConfirmUtterance(utterDecision, req.Confirmed); err != nil {
		return RSISelfControlResponse{}, err
	}

	risk := coreexec.PlanRiskMedium
	if req.Destructive || utterDecision.Destructive || strings.HasPrefix(key, "features.") {
		risk = coreexec.PlanRiskHigh
	}
	plan := coreexec.CallPlan{
		PlanID: "plan-" + invocationID,
		Calls: []coreexec.PlannedCall{
			{
				CallID:       "call-apply-setting",
				Tool:         "system.apply_setting_plan",
				Risk:         risk,
				Args:         map[string]interface{}{"key": key, "value": normalizedValue},
				RequiredArgs: []string{"key", "value"},
				Permitted:    true,
			},
		},
	}
	var confirmation coreexec.Confirmation
	if risk == coreexec.PlanRiskHigh && req.Confirmed {
		confirmation, err = o.confirmAuthority.Issue(ctx, plan, actorID)
		if err != nil {
			return RSISelfControlResponse{}, err
		}
	}
	if _, err := o.confirmAuthority.Validate(ctx, plan, confirmation); err != nil {
		return RSISelfControlResponse{}, err
	}

	ledger := o.executionService.StageLedger()
	inputBytes := []byte(fmt.Sprintf("%s=%s", key, normalizedValue))
	inputSum := sha256.Sum256(inputBytes)
	inputHash := hex.EncodeToString(inputSum[:])
	if err := ledger.Invoke(ctx, coreexec.StageInvocation{
		ID:           invocationID,
		CapabilityID: "system.settings.self_control",
		InputHash:    inputHash,
		Attempt:      1,
	}); err != nil {
		return RSISelfControlResponse{}, err
	}

	snapshot, err := coresystem.InspectSetting(o.settingsStore, key)
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	targetRevision := snapshot.Revision
	if req.ExpectedRevision != nil {
		targetRevision = *req.ExpectedRevision
	}
	applyResult, err := coresystem.ApplySettingPlan(ctx, o.settingsStore, coresystem.SettingPlan{
		Key:              key,
		ExpectedRevision: targetRevision,
		TargetValue:      normalizedValue,
	})
	if err != nil {
		return RSISelfControlResponse{}, err
	}

	outputPayload := []byte(fmt.Sprintf("%s=%s@rev=%d", applyResult.Key, applyResult.Value, applyResult.Revision))
	outputSum := sha256.Sum256(outputPayload)
	outputHash := hex.EncodeToString(outputSum[:])
	_, err = ledger.RecordReceipt(ctx, coreexec.StageReceipt{
		InvocationID:    invocationID,
		OutputHash:      outputHash,
		Status:          coreexec.ReceiptSucceeded,
		SideEffectCount: 1,
		RecordedAt:      time.Now().UTC(),
	})
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	stageVerify, err := ledger.Verify(ctx, invocationID, outputPayload)
	if err != nil {
		return RSISelfControlResponse{}, err
	}

	echo, err := chat.EchoSettingRead(ctx, invocationID, applyResult.Key, applyResult.Value, time.Now().UTC())
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	if err := chat.ValidateResultEcho(echo); err != nil {
		return RSISelfControlResponse{}, err
	}

	undoSnapshot, err := o.workspaceService.UndoRegistry().Record(
		ctx,
		workspace.UndoSnapshot{
			ID:        "undo-" + invocationID,
			OwnerID:   actorID,
			Scope:     scopeStr,
			SessionID: sessionID,
			Operation: "self_control:" + key,
			Effects: []workspace.UndoEffect{
				{
					Target:     key,
					Before:     []byte(applyResult.PreviousValue),
					After:      []byte(applyResult.Value),
					Reversible: true,
				},
			},
		},
	)
	if err != nil {
		return RSISelfControlResponse{}, err
	}

	record := RSISelfControlRecord{
		InvocationID:     invocationID,
		SnapshotID:       undoSnapshot.ID,
		IntentClass:      string(intent.Class),
		Key:              applyResult.Key,
		PreviousValue:    applyResult.PreviousValue,
		PreviousRevision: applyResult.PreviousRevision,
		NewValue:         applyResult.Value,
		NewRevision:      applyResult.Revision,
		Changed:          applyResult.Changed,
		EchoDigest:       echo.Verify.ReceiptHash,
		StageVerified:    stageVerify.Verified,
		ActorID:          actorID,
		RecordedAt:       time.Now().UTC().Format(time.RFC3339),
	}

	o.mu.Lock()
	o.selfControlHistory = append(o.selfControlHistory, record)
	persistErr := o.persistStateLocked()
	settingsView, inspectErr := o.inspectSelfControlLocked("")
	o.mu.Unlock()
	if persistErr != nil {
		return RSISelfControlResponse{}, persistErr
	}
	if inspectErr != nil {
		return RSISelfControlResponse{}, inspectErr
	}

	return RSISelfControlResponse{
		Record:            record,
		Intent:            intent,
		UtteranceDecision: utterDecision,
		StageVerify:       stageVerify,
		EchoVerified:      echo.Verify.Verified,
		Settings:          settingsView,
	}, nil
}

func mapTrustToProvenance(trust chat.SourceTrust) chat.ProvenanceKind {
	switch trust {
	case chat.TrustDirectUser:
		return chat.ProvDirectUser
	case chat.TrustQuotedText:
		return chat.ProvQuotedText
	case chat.TrustToolOutput:
		return chat.ProvToolResult
	case chat.TrustPlugin:
		return chat.ProvPluginOutput
	case chat.TrustSystem:
		return chat.ProvSystem
	default:
		return chat.ProvQuotedText
	}
}

func (o *rsiOrchestrator) UndoSelfControl(ctx context.Context, req RSISelfUndoRequest) (RSISelfUndoResponse, error) {
	if o == nil || o.settingsStore == nil {
		return RSISelfUndoResponse{}, errors.New("rsi: settings store unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSISelfUndoResponse{}, err
	}
	snapshotID := strings.TrimSpace(req.SnapshotID)
	actorID := strings.TrimSpace(req.ActorID)
	if actorID == "" {
		actorID = "local-operator"
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" {
		sessionID = "rsi-self-control-session"
	}
	scopeStr := strings.TrimSpace(req.Scope)
	if scopeStr == "" {
		scopeStr = "global"
	}
	undoResult, err := o.workspaceService.UndoRegistry().Undo(ctx, snapshotID, actorID, scopeStr, sessionID)
	if err != nil {
		return RSISelfUndoResponse{}, err
	}
	restored := make(map[string]string, len(undoResult.Restored))
	for targetKey, beforeBytes := range undoResult.Restored {
		beforeVal := string(beforeBytes)
		currentSnap, err := coresystem.InspectSetting(o.settingsStore, targetKey)
		if err != nil {
			return RSISelfUndoResponse{}, err
		}
		if beforeVal == "" {
			if _, err := o.settingsStore.DeleteWithTombstone(targetKey, currentSnap.Revision); err != nil {
				return RSISelfUndoResponse{}, err
			}
			restored[targetKey] = ""
			continue
		}
		_, err = coresystem.ApplySettingPlan(ctx, o.settingsStore, coresystem.SettingPlan{
			Key:              targetKey,
			ExpectedRevision: currentSnap.Revision,
			TargetValue:      beforeVal,
		})
		if err != nil {
			return RSISelfUndoResponse{}, err
		}
		restored[targetKey] = beforeVal
	}

	o.mu.Lock()
	for i := range o.selfControlHistory {
		if o.selfControlHistory[i].SnapshotID == snapshotID {
			o.selfControlHistory[i].Reverted = true
		}
	}
	persistErr := o.persistStateLocked()
	settingsView, inspectErr := o.inspectSelfControlLocked("")
	o.mu.Unlock()
	if persistErr != nil {
		return RSISelfUndoResponse{}, persistErr
	}
	if inspectErr != nil {
		return RSISelfUndoResponse{}, inspectErr
	}
	return RSISelfUndoResponse{
		SnapshotID:       snapshotID,
		Operation:        undoResult.Operation,
		RestoredSettings: restored,
		Settings:         settingsView,
	}, nil
}
