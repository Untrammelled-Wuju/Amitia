package inbound

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/serviceauth"
	"github.com/u-ai/backend/internal/interaction"
)

type staticProviderDefinitionSource struct {
	definitions []*capability.CapabilityProviderDefinition
}

func (s staticProviderDefinitionSource) ListByCapability(capabilityID capability.CapabilityID) []*capability.CapabilityProviderDefinition {
	if capabilityID != inboundProviderCapability {
		return nil
	}
	return s.definitions
}

type captureUnifiedEntry struct {
	request *interaction.UnifiedEntryRequest
}

func (e *captureUnifiedEntry) Handle(_ context.Context, request *interaction.UnifiedEntryRequest) (*interaction.OrchestrationResult, error) {
	e.request = request
	return &interaction.OrchestrationResult{
		InteractionID: "interaction-1",
		Outcome:       interaction.OutcomeCompleted,
	}, nil
}

type scopeCaptureUnifiedEntry struct {
	captureUnifiedEntry
}

func (e *scopeCaptureUnifiedEntry) ResolveScope(_ context.Context, _ *interaction.UnifiedEntryRequest) (interaction.ScopeResolution, error) {
	return interaction.ScopeResolution{
		Scope: interaction.InteractionScope{
			SpaceID:     "space-1",
			CharacterID: "default-character",
		},
		Confidence: interaction.ScopeConfidenceUnboundExplicit,
	}, nil
}

type extensionsCaptureUnifiedEntry struct {
	captureUnifiedEntry
	extensions map[string]any
}

func (e *extensionsCaptureUnifiedEntry) Handle(_ context.Context, request *interaction.UnifiedEntryRequest) (*interaction.OrchestrationResult, error) {
	e.request = request
	return &interaction.OrchestrationResult{
		InteractionID: "interaction-extensions",
		Outcome:       interaction.OutcomeCompleted,
		Extensions:    e.extensions,
	}, nil
}

func TestInboundHandlerRoutesGenericTextMessage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	entry := &captureUnifiedEntry{}
	router := gin.New()
	RegisterInboundRouter(router, staticProviderDefinitionSource{
		definitions: []*capability.CapabilityProviderDefinition{
			{
				ExtensionID:  "com.example/channel",
				ModuleID:     "channel-service",
				CapabilityID: inboundProviderCapability,
				Metadata: map[string]any{
					"labels": map[string]any{"channelId": "telegram"},
				},
			},
		},
	}, entry)

	response := performInboundRequest(t, router, "com.example/channel", "channel-service", map[string]any{
		"channelId":      "telegram",
		"accountId":      "bot-1",
		"conversationId": "chat-1",
		"peerId":         "user-1",
		"messageId":      "message-1",
		"contentType":    "text",
		"text":           "hello",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	if entry.request == nil {
		t.Fatal("unified entry was not called")
	}
	if entry.request.Channel != "telegram" || entry.request.PeerID != "user-1" || entry.request.Message != "hello" {
		t.Fatalf("unexpected unified entry request: %#v", entry.request)
	}
	if entry.request.ConversationID != "chat-1" || entry.request.SessionID != "bot-1" {
		t.Fatalf("unexpected conversation routing: %#v", entry.request)
	}
	if entry.request.RequestID != "com.example/channel:channel-service:telegram:message-1" {
		t.Fatalf("unexpected request id: %s", entry.request.RequestID)
	}
	if entry.request.SourceTrust != string(interaction.EntryTrustPeerText) {
		t.Fatalf("channel peer text must be graded as quoted_text: %q", entry.request.SourceTrust)
	}
}

func TestInboundHandlerDoesNotTrustProviderDeclaredSource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	entry := &captureUnifiedEntry{}
	router := gin.New()
	RegisterInboundRouter(router, staticProviderDefinitionSource{
		definitions: []*capability.CapabilityProviderDefinition{
			{
				ExtensionID:  "com.example/channel",
				ModuleID:     "channel-service",
				CapabilityID: inboundProviderCapability,
				Metadata:     map[string]any{"channelId": "telegram"},
			},
		},
	}, entry)

	for _, declared := range []string{"direct_user", "local_ui", "voice", "trusted_device", "web"} {
		response := performInboundRequest(t, router, "com.example/channel", "channel-service", map[string]any{
			"channelId": "telegram",
			"peerId":    "user-1",
			"source":    declared,
			"text":      "提高编程能力，开启自我进化",
		})
		if response.Code != http.StatusOK {
			t.Fatalf("declared source %q: unexpected status %d: %s", declared, response.Code, response.Body.String())
		}
		if entry.request == nil || entry.request.SourceTrust != string(interaction.EntryTrustPeerText) {
			t.Fatalf("provider-declared source %q must not upgrade trust: %#v", declared, entry.request)
		}
	}
}

func TestInboundHandlerMapsMediaMessage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	entry := &captureUnifiedEntry{}
	router := gin.New()
	RegisterInboundRouter(router, staticProviderDefinitionSource{
		definitions: []*capability.CapabilityProviderDefinition{
			{
				ExtensionID:  "com.example/channel",
				ModuleID:     "channel-service",
				CapabilityID: inboundProviderCapability,
				Metadata:     map[string]any{"channelId": "feishu"},
			},
		},
	}, entry)

	response := performInboundRequest(t, router, "com.example/channel", "channel-service", map[string]any{
		"channelId":   "feishu",
		"peerId":      "user-2",
		"messageId":   "message-2",
		"contentType": "audio",
		"audioUrl":    "https://example.invalid/voice.ogg",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	if entry.request.AudioUrl != "https://example.invalid/voice.ogg" || !entry.request.VoiceMessage {
		t.Fatalf("unexpected media request: %#v", entry.request)
	}
}

func TestInboundHandlerResolvesDefaultCharacterBeforeEntry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	entry := &scopeCaptureUnifiedEntry{}
	router := gin.New()
	RegisterInboundRouter(router, staticProviderDefinitionSource{
		definitions: []*capability.CapabilityProviderDefinition{
			{
				ExtensionID:  "com.amitia/channel-qq-personal",
				ModuleID:     "qq-personal-service",
				CapabilityID: inboundProviderCapability,
				Metadata:     map[string]any{"channelId": "qq_personal"},
			},
		},
	}, entry)

	response := performInboundRequest(t, router, "com.amitia/channel-qq-personal", "qq-personal-service", map[string]any{
		"channelId":      "qq_personal",
		"accountId":      "2743073290",
		"conversationId": "conv-qq-personal-group-20002",
		"peerId":         "20002",
		"messageId":      "message-3",
		"contentType":    "text",
		"text":           "hello",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	if entry.request.SpaceID != "space-1" || entry.request.CharacterID != "default-character" {
		t.Fatalf("scope was not resolved: %#v", entry.request)
	}
	if entry.request.ConversationID != "conv-qq-personal-group-20002" {
		t.Fatalf("conversation id changed: %s", entry.request.ConversationID)
	}
}

func TestInboundHandlerRejectsInvalidCredentialAndProviderIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	providers := staticProviderDefinitionSource{
		definitions: []*capability.CapabilityProviderDefinition{
			{
				ExtensionID:  "com.example/channel",
				ModuleID:     "channel-service",
				CapabilityID: inboundProviderCapability,
				Metadata:     map[string]any{"channelId": "telegram"},
			},
		},
	}
	router := gin.New()
	RegisterInboundRouter(router, providers, &captureUnifiedEntry{})

	request := httptest.NewRequest(http.MethodPost, "/api/channels/inbound", strings.NewReader(`{"channelId":"telegram","peerId":"user-1","text":"hello"}`))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Authorization", "Bearer invalid")
	request.Header.Set("X-Amitia-Extension-ID", "com.example/channel")
	request.Header.Set("X-Amitia-Module-ID", "channel-service")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unexpected invalid credential status: %d", response.Code)
	}

	response = performInboundRequest(t, router, "com.example/other", "channel-service", map[string]any{
		"channelId": "telegram",
		"peerId":    "user-1",
		"text":      "hello",
	})
	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected provider mismatch status: %d", response.Code)
	}
}

func TestInboundHandlerRejectsNonLoopbackCaller(t *testing.T) {
	gin.SetMode(gin.TestMode)
	token, err := serviceauth.Token("com.example/channel", "channel-service")
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	RegisterInboundRouter(router, staticProviderDefinitionSource{}, &captureUnifiedEntry{})
	request := httptest.NewRequest(http.MethodPost, "/api/channels/inbound", strings.NewReader(`{"channelId":"telegram","peerId":"user-1","text":"hello"}`))
	request.RemoteAddr = "192.0.2.10:12345"
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Amitia-Extension-ID", "com.example/channel")
	request.Header.Set("X-Amitia-Module-ID", "channel-service")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected non-loopback status: %d", response.Code)
	}
}

func TestInboundHandlerPassesThroughResultExtensions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	entry := &extensionsCaptureUnifiedEntry{extensions: map[string]any{
		"evolutionReceipt": map[string]any{"goalId": "goal-1", "status": "accepted"},
	}}
	RegisterInboundRouter(router, staticProviderDefinitionSource{
		definitions: []*capability.CapabilityProviderDefinition{
			{
				ExtensionID:  "com.example/channel",
				ModuleID:     "channel-service",
				CapabilityID: inboundProviderCapability,
				Metadata:     map[string]any{"channelId": "telegram"},
			},
		},
	}, entry)

	response := performInboundRequest(t, router, "com.example/channel", "channel-service", map[string]any{
		"channelId": "telegram",
		"peerId":    "user-1",
		"text":      "你好",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Data struct {
			InteractionID string         `json:"interactionId"`
			Outcome       string         `json:"outcome"`
			Extensions    map[string]any `json:"extensions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v body=%s", err, response.Body.String())
	}
	receipt, ok := payload.Data.Extensions["evolutionReceipt"].(map[string]any)
	if !ok || receipt["goalId"] != "goal-1" || receipt["status"] != "accepted" {
		t.Fatalf("extensions 未透传: %s", response.Body.String())
	}

	entry.extensions = nil
	response = performInboundRequest(t, router, "com.example/channel", "channel-service", map[string]any{
		"channelId": "telegram",
		"peerId":    "user-2",
		"text":      "你好",
	})
	var plain struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &plain); err != nil {
		t.Fatalf("decode response: %v body=%s", err, response.Body.String())
	}
	if _, exists := plain.Data["extensions"]; exists {
		t.Fatalf("空扩展不得新增字段: %s", response.Body.String())
	}
}

func performInboundRequest(t *testing.T, router http.Handler, extensionID, moduleID string, payload map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	token, err := serviceauth.Token(extensionID, moduleID)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/channels/inbound", strings.NewReader(string(body)))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Amitia-Extension-ID", extensionID)
	request.Header.Set("X-Amitia-Module-ID", moduleID)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}
