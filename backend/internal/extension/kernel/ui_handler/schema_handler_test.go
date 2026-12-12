package ui_handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/ui_contribution"
)

type schemaActivator struct {
	calls int
	err   error
}

func (a *schemaActivator) EnsureActivated(_ context.Context, id string, trigger extension_page_host.ActivationTrigger) error {
	a.calls++
	if id != "com.amitia/plugin-market" || trigger != extension_page_host.TriggerPage {
		return fmt.Errorf("unexpected activation %s %s", id, trigger)
	}
	return a.err
}

func TestSchemaSessionActivation(t *testing.T) {
	failure := fmt.Errorf("spawn: %w", errors.New("runtime failed to start"))
	for _, tc := range []struct {
		name    string
		denied  bool
		static  bool
		failure error
		status  int
		calls   int
	}{
		{"cold", false, false, nil, 200, 1},
		{"denied", true, false, nil, 403, 0},
		{"static", false, true, nil, 200, 0},
		{"failed", false, false, failure, 502, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := ui_contribution.NewUIHost()
			def := &ui_contribution.UIContributionDefinition{
				ContributionID: "plugin-market-desktop-page", ExtensionID: "com.amitia/plugin-market", ModuleID: "market-ui",
				Kind: ui_contribution.UIContributionSchemaPage, ContractVersion: 1,
				Slot:      ui_contribution.UISlotReference{SlotID: "test.market", ContractVersion: 1},
				Entry:     ui_contribution.UIEntryDefinition{Type: ui_contribution.SandboxSchemaRenderer, Path: "ui/page.json", ContentHash: "test"},
				Sandbox:   ui_contribution.UISandboxPolicy{Type: ui_contribution.SandboxSchemaRenderer},
				Integrity: ui_contribution.ContributionIntegrity{DefinitionHash: "test", Generation: 1},
			}
			if !tc.static {
				def.Actions = []ui_contribution.UIActionDefinition{{ActionID: "command", RiskLevel: "high", Target: ui_contribution.UIActionTarget{Type: ui_contribution.ActionTargetTool, ToolID: "com.amitia/plugin-market/command"}}}
			}
			if tc.denied {
				def.Permissions = []ui_contribution.PermissionRequirement{{Name: "tool.invoke", Required: true}}
			}
			if err := host.RegisterContribution(def); err != nil {
				t.Fatal(err)
			}
			pages := extension_page_host.NewPageHost(extension_page_host.NewPageRegistry(), extension_page_host.NewSessionManager())
			activation := &schemaActivator{err: tc.failure}
			pages.SetExtensionActivator(activation)
			h := NewHTTPHandler(host, nil, pages)
			h.SetAuthorizer(permission.NewUISessionAuthorizer(nil, nil))
			req := httptest.NewRequest(http.MethodPost, "/api/extensions/ui/sessions", strings.NewReader(`{"contributionId":"plugin-market-desktop-page"}`))
			rec := httptest.NewRecorder()
			h.handleSessionsCollection(rec, req)
			if rec.Code != tc.status || activation.calls != tc.calls {
				t.Fatalf("status=%d calls=%d", rec.Code, activation.calls)
			}
			if tc.failure != nil && (!strings.Contains(rec.Body.String(), tc.failure.Error()) || strings.Contains(rec.Body.String(), "sessionId")) {
				t.Fatalf("failed activation response: %s", rec.Body.String())
			}
		})
	}
}

func TestSchemaHandlerUsesRendererAndPreservesOwnership(t *testing.T) {
	for _, tc := range []struct {
		name       string
		kind       ui_contribution.UIContributionKind
		entry      ui_contribution.UISandboxType
		sandbox    ui_contribution.UISandboxType
		path       string
		extension  string
		registered bool
		want       int
		wantLookup bool
	}{
		{"page", ui_contribution.UIContributionSchemaPage, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "ui/page.json", "com.amitia%2Femote", true, 200, true},
		{"composer", ui_contribution.UIContributionComposerAction, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "ui/composer.json", "com.amitia%2Femote", true, 200, true},
		{"message_action", ui_contribution.UIContributionMessageAction, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "ui/message.json", "com.amitia%2Femote", true, 200, true},
		{"message_renderer", ui_contribution.UIContributionMessageRenderer, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "ui/message.json", "com.amitia%2Femote", true, 200, true},
		{"panel", ui_contribution.UIContributionPanel, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "ui/panel.json", "com.amitia%2Femote", true, 200, true},
		{"wrong_extension", ui_contribution.UIContributionComposerAction, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "ui/composer.json", "com.other%2Fplugin", true, 404, false},
		{"client_entry", ui_contribution.UIContributionComposerAction, ui_contribution.SandboxClientModule, ui_contribution.SandboxSchemaRenderer, "ui/composer.json", "com.amitia%2Femote", true, 404, false},
		{"client_sandbox", ui_contribution.UIContributionComposerAction, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxClientModule, "ui/composer.json", "com.amitia%2Femote", true, 404, false},
		{"inline_schema", ui_contribution.UIContributionSchemaPage, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "", "com.amitia%2Femote", true, 200, true},
		{"missing_schema", ui_contribution.UIContributionSchemaPage, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "", "com.amitia%2Femote", false, 404, true},
		{"schema_not_loaded", ui_contribution.UIContributionComposerAction, ui_contribution.SandboxSchemaRenderer, ui_contribution.SandboxSchemaRenderer, "ui/composer.json", "com.amitia%2Femote", false, 404, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := ui_contribution.NewUIHost()
			def := &ui_contribution.UIContributionDefinition{
				ContributionID:  "emote-composer",
				ExtensionID:     "com.amitia/emote",
				ModuleID:        "emote-ui",
				Kind:            tc.kind,
				Slot:            ui_contribution.UISlotReference{SlotID: "test.schema", ContractVersion: 1},
				ContractVersion: 1,
				Entry:           ui_contribution.UIEntryDefinition{Type: tc.entry, Path: "ui/entry", SchemaPath: tc.path, ContentHash: "test-content"},
				Sandbox:         ui_contribution.UISandboxPolicy{Type: tc.sandbox},
				Integrity:       ui_contribution.ContributionIntegrity{DefinitionHash: "test-definition", Generation: 1},
			}
			if err := host.RegisterContribution(def); err != nil {
				t.Fatal(err)
			}
			lookupCalled := false
			handler := &HTTPHandler{uiHost: host}
			handler.SetSchemaLookup(func(extension, contribution string) (json.RawMessage, bool) {
				lookupCalled = true
				if extension != "com.amitia/emote" || contribution != "emote-composer" {
					t.Fatalf("unexpected schema identity %q %q", extension, contribution)
				}
				return json.RawMessage(`{"schemaVersion":"schema-ui/1"}`), tc.registered
			})
			request := httptest.NewRequest(http.MethodGet, "/api/extensions/ui/schema/"+tc.extension+"/emote-composer", nil)
			recorder := httptest.NewRecorder()
			mux := http.NewServeMux()
			handler.Register(mux)
			mux.ServeHTTP(recorder, request)
			if recorder.Code != tc.want || lookupCalled != tc.wantLookup {
				t.Fatalf("status=%d lookup=%t, want status=%d lookup=%t: %s", recorder.Code, lookupCalled, tc.want, tc.wantLookup, recorder.Body.String())
			}
			if recorder.Code == http.StatusOK {
				var response struct {
					ExtensionID    string          `json:"extensionId"`
					ContributionID string          `json:"contributionId"`
					SchemaPath     string          `json:"schemaPath"`
					Document       json.RawMessage `json:"document"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if response.ExtensionID != "com.amitia/emote" || response.ContributionID != "emote-composer" || response.SchemaPath != tc.path || string(response.Document) != `{"schemaVersion":"schema-ui/1"}` {
					t.Fatalf("unexpected schema response: %s", recorder.Body.String())
				}
			}
		})
	}
}
