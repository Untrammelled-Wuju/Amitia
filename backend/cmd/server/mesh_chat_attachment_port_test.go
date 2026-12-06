package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/artifact"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

type attachmentChunkReaderStub struct {
	data []byte
}

func (s attachmentChunkReaderStub) ReadChatAttachmentChunk(_ context.Context, _ coordination.ExecutionScope, request coordination.ChatAttachmentRead) (coordination.ChatAttachmentChunk, error) {
	if request.Offset < 0 || request.Offset > int64(len(s.data)) || request.Length < 1 {
		return coordination.ChatAttachmentChunk{}, coordination.ErrWrongOwner
	}
	end := min(int64(len(s.data)), request.Offset+request.Length)
	digest := sha256.Sum256(s.data)
	return coordination.ChatAttachmentChunk{ArtifactID: request.ArtifactID, Digest: "sha256:" + hex.EncodeToString(digest[:]), Offset: request.Offset, Size: int64(len(s.data)), Data: append([]byte(nil), s.data[request.Offset:end]...), EOF: end == int64(len(s.data))}, nil
}

func TestMeshChatAttachmentStorageValidatesReferenceAndChunks(t *testing.T) {
	p := setupMeshLocalDataPort(t)
	runtime, err := BuildArtifactRuntime(p.services.DB, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Service.SetStorageDeviceID("device-a"); err != nil {
		t.Fatal(err)
	}
	p.services.Artifact = runtime
	data := bytes.Repeat([]byte("attachment-data"), 45000)
	stored, err := runtime.Service.Create(t.Context(), artifact.CreateRequest{OwnerSpaceID: p.spaceID, OwnerDeviceID: "device-a", Kind: artifact.KindFile, MIMEType: "application/octet-stream", Source: artifact.SourceChatUpload, Filename: "data.bin", Reader: bytes.NewReader(data), Unbounded: true})
	if err != nil {
		t.Fatal(err)
	}
	reference := coordination.ChatAttachmentReference{ArtifactID: string(stored.ID), OwnerDeviceID: "device-a", StorageDeviceID: "device-a", Kind: "file", Name: "data.bin", MIMEType: "application/octet-stream", SHA256: strings.TrimPrefix(string(stored.BlobDigest), "sha256:"), SizeBytes: stored.SizeBytes}
	scope := coordination.ExecutionScope{SpaceID: p.spaceID, InitiatorDeviceID: "device-a", TargetDeviceID: "device-a", CoreID: "core", RoleOwnerID: "device-a", ResourceOwnerID: "device-a", RoleID: "one", RoleRevision: 3, RequestID: "attachment-request"}
	if err := p.ValidateChatAttachment(t.Context(), scope, reference); err != nil {
		t.Fatal(err)
	}
	chunk, err := p.ReadChatAttachmentStorageChunk(t.Context(), scope, reference, 5, 200)
	if err != nil || !bytes.Equal(chunk.Data, data[5:205]) || chunk.Digest != string(stored.BlobDigest) {
		t.Fatalf("chunk=%+v error=%v", chunk, err)
	}
	spoofedOwner := reference
	spoofedOwner.OwnerDeviceID = "device-b"
	if err := p.ValidateChatAttachment(t.Context(), scope, spoofedOwner); err == nil {
		t.Fatalf("spoofed uploader accepted: %v", err)
	}
	wrongStorage := reference
	wrongStorage.StorageDeviceID = "device-b"
	if err := p.ValidateChatAttachment(t.Context(), scope, wrongStorage); !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("wrong storage accepted: %v", err)
	}
	tampered := reference
	tampered.SHA256 = strings.Repeat("0", 64)
	if _, err := p.ReadChatAttachmentStorageChunk(t.Context(), scope, tampered, 0, 10); !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("tampered digest accepted: %v", err)
	}
	if err := p.SetChatAttachmentReference(t.Context(), scope, reference, "message-a", coordination.ChatAttachmentReferencePrepare); err != nil {
		t.Fatal(err)
	}
	if err := p.SetChatAttachmentReference(t.Context(), scope, reference, "message-a", coordination.ChatAttachmentReferenceCommit); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Service.Delete(t.Context(), p.spaceID, stored.ID); err == nil {
		t.Fatal("referenced attachment was deleted")
	}
	if err := p.SetChatAttachmentReference(t.Context(), scope, reference, "message-a", coordination.ChatAttachmentReferenceRemove); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Service.Delete(t.Context(), p.spaceID, stored.ID); err != nil {
		t.Fatalf("unreferenced attachment was not deleted: %v", err)
	}
}

func TestSavedChatAttachmentReferenceRequiresMessageConversationAndOwner(t *testing.T) {
	reference := coordination.ChatAttachmentReference{ArtifactID: "art-a", OwnerDeviceID: "device-a", StorageDeviceID: "core", Kind: "file", Name: "a.bin", MIMEType: "application/octet-stream", SHA256: strings.Repeat("a", 64), SizeBytes: 1}
	body, err := json.Marshal(map[string]any{"conversationId": "chat-a", "executionScope": coordination.ExecutionScope{ResourceOwnerID: "device-a", InitiatorDeviceID: "device-a"}, "attachments": []coordination.ChatAttachmentReference{reference}})
	if err != nil {
		t.Fatal(err)
	}
	view := business.QueryResult{Snapshot: coordination.DataSnapshot{OwnerID: "device-a", Resources: []coordination.Resource{{Kind: "message", ID: "message-a", OwnerID: "device-a", Body: body}}}}
	resolved, err := savedChatAttachmentReference(view, "chat-a", "message-a", "art-a")
	if err != nil || resolved != reference {
		t.Fatalf("reference=%+v err=%v", resolved, err)
	}
	if _, err := savedChatAttachmentReference(view, "chat-b", "message-a", "art-a"); !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("cross-conversation message accepted: %v", err)
	}
	if _, err := savedChatAttachmentReference(view, "chat-a", "message-a", "art-b"); !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("unreferenced artifact accepted: %v", err)
	}
}

func TestSavedChatAttachmentReferenceSeparatesUploaderAndMessageOwner(t *testing.T) {
	reference := coordination.ChatAttachmentReference{ArtifactID: "art-a", OwnerDeviceID: "device-a", StorageDeviceID: "core", Kind: "file", Name: "a.bin", MIMEType: "application/octet-stream", SHA256: strings.Repeat("a", 64), SizeBytes: 1}
	makeView := func(initiator string) business.QueryResult {
		body, err := json.Marshal(map[string]any{"conversationId": "chat-a", "executionScope": coordination.ExecutionScope{ResourceOwnerID: "core", InitiatorDeviceID: initiator}, "attachments": []coordination.ChatAttachmentReference{reference}})
		if err != nil {
			t.Fatal(err)
		}
		return business.QueryResult{Snapshot: coordination.DataSnapshot{OwnerID: "core", Resources: []coordination.Resource{{Kind: "message", ID: "message-a", OwnerID: "core", Body: body}}}}
	}
	resolved, err := savedChatAttachmentReference(makeView("device-a"), "chat-a", "message-a", "art-a")
	if err != nil || resolved != reference {
		t.Fatalf("reference=%+v error=%v", resolved, err)
	}
	if _, err := savedChatAttachmentReference(makeView("device-b"), "chat-a", "message-a", "art-a"); !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("forged uploader accepted: %v", err)
	}
}

func TestCoordinatedHistoricalChatAttachmentUsesAuthorizedOrigin(t *testing.T) {
	fixture := newThreeCoreFixture(t, "attachment-history", newThreeCoreSchemas(t))
	rt := fixture.services.DeviceMesh
	device := fixture.device.DeviceID.String()
	policy, err := rt.Coordination.Get(t.Context(), fixture.core, device)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Coordination.InitializeCoordinated(t.Context(), fixture.core, device, policy.ModeRevision, "one"); err != nil {
		t.Fatal(err)
	}
	ctx, scope, finish, err := rt.Coordination.Begin(t.Context(), fixture.core, device, device, fixture.core, "one", "read-history")
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	roles, err := rt.Roles(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range roles {
		if role.ID == "one" {
			scope.RoleRevision = role.Revision
		}
	}
	if scope.RoleRevision == 0 {
		t.Fatal("role revision unavailable")
	}
	ctx = coordination.WithScope(ctx, scope)
	data := []byte("historical attachment content")
	stored, err := fixture.services.Artifact.Service.Create(ctx, artifact.CreateRequest{OwnerSpaceID: fixture.core, OwnerDeviceID: device, Kind: artifact.KindFile, MIMEType: "text/plain", Source: artifact.SourceChatUpload, Filename: "history.txt", Reader: bytes.NewReader(data), Unbounded: true})
	if err != nil {
		t.Fatal(err)
	}
	reference := chatAttachmentReference(stored)
	historicalScope := scope
	historicalScope.ResourceOwnerID = device
	message, err := json.Marshal(map[string]any{"id": "history-message", "conversationId": "history-chat", "role": "user", "executionScope": historicalScope, "attachments": []coordination.ChatAttachmentReference{reference}})
	if err != nil {
		t.Fatal(err)
	}
	local := rt.LocalDeviceDataPort.(*meshLocalDataPort)
	center := rt.CoreDataPort.(*meshLocalDataPort)
	currentMessage, err := json.Marshal(map[string]any{"id": "current-message", "conversationId": "current-chat", "role": "user", "executionScope": scope, "attachments": []coordination.ChatAttachmentReference{reference}})
	if err != nil {
		t.Fatal(err)
	}
	seedOwnedChatManagement(t, center, "message", "current-message", "one", string(currentMessage))
	seedOwnedChatManagement(t, center, "conversation", "current-chat", "one", `{"id":"current-chat"}`)
	current, err := rt.ReadChatAttachmentChunk(ctx, scope, coordination.ChatAttachmentRead{ConversationID: "current-chat", MessageID: "current-message", ArtifactID: reference.ArtifactID, Offset: 0, Length: 100})
	if err != nil || !bytes.Equal(current.Data, data) {
		t.Fatalf("coordinated attachment read: chunk=%+v error=%v", current, err)
	}
	view, resolved, err := resolveSavedChatAttachment(ctx, fixture.services, fixture.core, chatAttachmentReadTarget{SpaceID: fixture.core, DeviceID: device, ConversationID: "current-chat", MessageID: "current-message", ArtifactID: reference.ArtifactID, CharacterID: "one", ConversationOwnerID: fixture.core})
	if err != nil || view.Scope.ResourceOwnerID != fixture.core || resolved != reference {
		t.Fatalf("coordinated attachment query: scope=%+v reference=%+v error=%v", view.Scope, resolved, err)
	}
	seedOwnedChatManagement(t, local, "conversation", "history-chat", "one", `{"id":"history-chat"}`)
	seedOwnedChatManagement(t, local, "message", "history-message", "one", string(message))
	origin, err := json.Marshal(map[string]any{"id": "continuation", "conversationOrigin": map[string]string{"ownerId": device, "id": "history-chat"}})
	if err != nil {
		t.Fatal(err)
	}
	seedOwnedChatManagement(t, center, "conversation", "continuation", "one", string(origin))
	chunk, err := rt.ReadChatAttachmentChunk(ctx, scope, coordination.ChatAttachmentRead{ConversationID: "continuation", MessageID: "history-message", ArtifactID: reference.ArtifactID, Offset: 0, Length: 100})
	if err != nil || !bytes.Equal(chunk.Data, data) {
		t.Fatalf("historical attachment read: chunk=%+v error=%v", chunk, err)
	}
	seedOwnedChatManagement(t, center, "conversation", "unrelated", "one", `{"id":"unrelated"}`)
	if _, err := rt.ChatAttachmentReference(ctx, scope, "unrelated", "history-message", reference.ArtifactID); !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("unrelated conversation read historical attachment: %v", err)
	}
}

func TestRemoteChatAttachmentReaderSupportsStreamingRanges(t *testing.T) {
	data := bytes.Repeat([]byte("range-data"), 100000)
	digest := sha256.Sum256(data)
	reader := &remoteChatAttachmentReader{
		ctx:            t.Context(),
		runtime:        attachmentChunkReaderStub{data: data},
		conversationID: "chat",
		messageID:      "message",
		reference:      coordination.ChatAttachmentReference{ArtifactID: "artifact", SizeBytes: int64(len(data)), SHA256: hex.EncodeToString(digest[:])},
	}
	if _, err := reader.Seek(4097, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 9000)
	if _, err := io.ReadFull(reader, buffer); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buffer, data[4097:13097]) || reader.position != 13097 {
		t.Fatal("streamed attachment range changed")
	}
}
