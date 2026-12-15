package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
)

type recordingCharacterLister struct {
	called          bool
	includeDisabled bool
	items           []json.RawMessage
}

func (r *recordingCharacterLister) ListCharacters(_ context.Context, _ string, includeDisabled bool) ([]json.RawMessage, error) {
	r.called = true
	r.includeDisabled = includeDisabled
	return r.items, nil
}

type recordingCharacterManager struct {
	profileCalled bool
	createCalled  bool
	updateCalled  bool
	deleteCalled  bool
	activeCalled  bool
	spaceID       string
	characterID   string
	createReq     CharacterCreateRequest
	updateReq     CharacterUpdateRequest
	profiles      []json.RawMessage
	output        json.RawMessage
	err           error
}

func (r *recordingCharacterManager) ListCharacterProfiles(_ context.Context, spaceID string, _ bool) ([]json.RawMessage, error) {
	r.profileCalled = true
	r.spaceID = spaceID
	return r.profiles, r.err
}

func (r *recordingCharacterManager) CreateCharacter(_ context.Context, spaceID string, req CharacterCreateRequest) (json.RawMessage, error) {
	r.createCalled = true
	r.spaceID = spaceID
	r.createReq = req
	return r.output, r.err
}

func (r *recordingCharacterManager) UpdateCharacter(_ context.Context, spaceID string, characterID string, req CharacterUpdateRequest) (json.RawMessage, error) {
	r.updateCalled = true
	r.spaceID = spaceID
	r.characterID = characterID
	r.updateReq = req
	return r.output, r.err
}

func (r *recordingCharacterManager) DeleteCharacter(_ context.Context, spaceID string, characterID string) error {
	r.deleteCalled = true
	r.spaceID = spaceID
	r.characterID = characterID
	return r.err
}

func (r *recordingCharacterManager) SetActiveCharacter(_ context.Context, spaceID string, characterID string) (json.RawMessage, error) {
	r.activeCalled = true
	r.spaceID = spaceID
	r.characterID = characterID
	return r.output, r.err
}

func characterRouteGateway(t *testing.T, deps HostAPIRouteDeps, snapshot *scope.ScopeSnapshot) *host_api.DefaultGateway {
	t.Helper()
	if deps.ScopeSnapshotStore == nil {
		deps.ScopeSnapshotStore = &fixedConversationScopeStore{snapshot: snapshot}
	}
	gateway := newConversationMessageTestGateway()
	if err := setupDefaultHostAPIRoutes(gateway, deps); err != nil {
		t.Fatalf("setup routes: %v", err)
	}
	return gateway
}

func characterRouteCall(method host_api.Method, input string, snapshotID string) host_api.CallRequest {
	return host_api.CallRequest{
		CallID:          "call-" + string(method),
		RuntimeIdentity: runtime_supervisor.RuntimeIdentity{InstanceID: "runtime-1", ExtensionID: domain.ExtensionID("com.amitia/character-card-workshop"), ModuleID: "workshop"},
		Method:          method,
		Version:         1,
		Input:           json.RawMessage(input),
		ScopeSnapshotID: snapshotID,
	}
}

func TestCharacterWriteRoutePermissionsAndPolicies(t *testing.T) {
	def, ok := permission.NewPermissionDefinitionRegistry().Get("character.write")
	if !ok {
		t.Fatal("missing character.write permission definition")
	}
	hasExtensionScope := false
	for _, allowed := range def.AllowedScopes {
		if allowed == permission.ScopeExtension {
			hasExtensionScope = true
			break
		}
	}
	if !hasExtensionScope {
		t.Fatalf("expected character.write to allow ScopeExtension, got %+v", def.AllowedScopes)
	}

	for _, method := range []host_api.Method{
		host_api.MethodCharacterCreate,
		host_api.MethodCharacterUpdate,
		host_api.MethodCharacterDelete,
		host_api.MethodCharacterSetActive,
	} {
		perms := host_api.RoutePermissionForMethod(method)
		if len(perms) != 1 || perms[0].Name != "character.write" || perms[0].Resource != "character" {
			t.Fatalf("unexpected permissions for %s: %+v", method, perms)
		}
		if effect := host_api.RouteSideEffectForMethod(method); effect != host_api.SideEffectWrite {
			t.Fatalf("unexpected side effect for %s: %s", method, effect)
		}
		if !host_api.IsDataRouteMethod(method) || !host_api.RouteScopeForMethod(method).Namespaced {
			t.Fatalf("expected data route with namespaced scope for %s", method)
		}
	}
	if risk := host_api.RouteRiskForMethod(host_api.MethodCharacterDelete); risk != host_api.RiskHigh {
		t.Fatalf("expected high risk for delete, got %s", risk)
	}
	if risk := host_api.RouteRiskForMethod(host_api.MethodCharacterCreate); risk != host_api.RiskMedium {
		t.Fatalf("expected medium risk for create, got %s", risk)
	}
}

func TestCharacterRoutesManageSpaceScopedCharacters(t *testing.T) {
	lister := &recordingCharacterLister{items: []json.RawMessage{json.RawMessage(`{"id":"char-1"}`)}}
	manager := &recordingCharacterManager{
		profiles: []json.RawMessage{json.RawMessage(`{"id":"char-1","name":"小美","description":"助手"}`)},
		output:   json.RawMessage(`{"id":"char-2","character":{"id":"char-2","name":"莉莉丝"}}`),
	}
	gateway := characterRouteGateway(t, HostAPIRouteDeps{
		CharacterLister:  lister,
		CharacterManager: manager,
	}, &scope.ScopeSnapshot{
		SnapshotID: "scope-ext",
		SpaceID:    "space-1",
	})

	res := gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterList, `{"includeDisabled":true}`, "scope-ext"))
	if res.Status != host_api.StatusSuccess || !lister.called || manager.profileCalled {
		t.Fatalf("expected default list to call CharacterLister, got status=%s lister=%v manager=%v err=%+v", res.Status, lister.called, manager.profileCalled, res.Error)
	}

	res = gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterList, `{"includeDisabled":true,"includeProfile":true}`, "scope-ext"))
	if res.Status != host_api.StatusSuccess || !manager.profileCalled || manager.spaceID != "space-1" {
		t.Fatalf("expected profile list to call CharacterManager, got status=%s err=%+v", res.Status, res.Error)
	}

	res = gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterCreate, `{"name":"莉莉丝","description":"神秘访客","characterBase":"设定提示","isDefault":true}`, "scope-ext"))
	if res.Status != host_api.StatusSuccess || !manager.createCalled || manager.createReq.Name != "莉莉丝" || !manager.createReq.IsDefault {
		t.Fatalf("expected create to succeed, got status=%s err=%+v", res.Status, res.Error)
	}

	res = gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterUpdate, `{"characterId":"char-2","name":"莉莉丝·改"}`, "scope-ext"))
	if res.Status != host_api.StatusSuccess || !manager.updateCalled || manager.characterID != "char-2" || manager.updateReq.Name == nil || *manager.updateReq.Name != "莉莉丝·改" {
		t.Fatalf("expected update to succeed, got status=%s err=%+v", res.Status, res.Error)
	}

	res = gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterSetActive, `{"characterId":"char-2"}`, "scope-ext"))
	if res.Status != host_api.StatusSuccess || !manager.activeCalled || manager.characterID != "char-2" {
		t.Fatalf("expected set_active to succeed, got status=%s err=%+v", res.Status, res.Error)
	}

	res = gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterDelete, `{"characterId":"char-2"}`, "scope-ext"))
	if res.Status != host_api.StatusSuccess || !manager.deleteCalled || manager.characterID != "char-2" {
		t.Fatalf("expected delete to succeed, got status=%s err=%+v", res.Status, res.Error)
	}

	mismatch := gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterCreate, `{"spaceId":"space-other","name":"越权"}`, "scope-ext"))
	if mismatch.Status != host_api.StatusRejected || mismatch.Error == nil || mismatch.Error.Code != host_api.ErrorCodeScopeDenied {
		t.Fatalf("expected scope mismatch rejection, got %+v", mismatch)
	}

	missingID := gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterUpdate, `{"name":"无ID"}`, "scope-ext"))
	if missingID.Status != host_api.StatusFailed || missingID.Error == nil || missingID.Error.Code != host_api.ErrorCodeInputInvalid {
		t.Fatalf("expected missing characterId error, got %+v", missingID)
	}

	manager.err = errors.New("原始数据库写入失败")
	errRes := gateway.Call(context.Background(), characterRouteCall(host_api.MethodCharacterCreate, `{"name":"报错测试"}`, "scope-ext"))
	if errRes.Status != host_api.StatusFailed || errRes.Error == nil || errRes.Error.Message != "原始数据库写入失败" {
		t.Fatalf("expected raw error message preserved, got %+v", errRes)
	}
}
