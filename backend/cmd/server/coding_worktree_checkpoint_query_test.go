package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/gitworktree"
	"github.com/u-ai/backend/internal/runtimeidentity"
	workspacegit "github.com/u-ai/backend/internal/workspace/git"
)

type fakeCheckpointQuerySource struct {
	entries     []gitworktree.Entry
	checkpoints map[string]*gitworktree.ReviewCheckpoint
	errs        map[string]error
	listErr     error
	listedURI   string
	calls       int
}

func (f *fakeCheckpointQuerySource) ListTaskWorktrees(_ context.Context, workspaceURI string) ([]gitworktree.Entry, error) {
	f.listedURI = workspaceURI
	return f.entries, f.listErr
}

func (f *fakeCheckpointQuerySource) ReadTaskCheckpoint(_ context.Context, req workspacegit.WorktreeCheckpointRequest) (*gitworktree.ReviewCheckpoint, error) {
	f.calls++
	if err := f.errs[req.ID]; err != nil {
		return nil, err
	}
	return f.checkpoints[req.ID], nil
}

func codingCheckpointQueryEntry(id, task, conversation string) gitworktree.Entry {
	return gitworktree.Entry{ID: id, Head: "head-" + task, Managed: true, TaskBinding: &gitworktree.TaskBinding{TaskID: task, ConversationID: conversation, BaseHead: "base"}}
}

func findCodingCheckpointQueryItem(items []codingCheckpointQueryItem, worktreeID string) codingCheckpointQueryItem {
	for _, item := range items {
		if item.WorktreeID == worktreeID {
			return item
		}
	}
	return codingCheckpointQueryItem{}
}

func TestCodingCheckpointQueryRejectsCrossSpaceAndDevice(t *testing.T) {
	services := &AppServices{LocalSpaceID: "space-a", LocalDeviceID: "device-a"}
	if err := codingCheckpointQueryActorAllowed(services, &auth.ActorContext{SpaceID: runtimeidentity.SpaceID("space-a"), DeviceID: runtimeidentity.DeviceID("device-a")}); err != nil {
		t.Fatalf("owner rejected: %v", err)
	}
	if err := codingCheckpointQueryActorAllowed(services, &auth.ActorContext{SpaceID: runtimeidentity.SpaceID("space-b"), DeviceID: runtimeidentity.DeviceID("device-a")}); !errors.Is(err, ErrCodingCheckpointQueryUnauthorized) {
		t.Fatalf("cross-space accepted: %v", err)
	}
	if err := codingCheckpointQueryActorAllowed(services, &auth.ActorContext{SpaceID: runtimeidentity.SpaceID("space-a"), DeviceID: runtimeidentity.DeviceID("device-b")}); !errors.Is(err, ErrCodingCheckpointQueryUnauthorized) {
		t.Fatalf("cross-device accepted: %v", err)
	}
	if err := codingCheckpointQueryActorAllowed(&AppServices{}, &auth.ActorContext{SpaceID: runtimeidentity.SpaceID("space-a"), DeviceID: runtimeidentity.DeviceID("device-a")}); err != nil {
		t.Fatalf("unknown local identity must not invent ownership: %v", err)
	}
	if err := codingCheckpointQueryActorAllowed(services, nil); !errors.Is(err, ErrCodingCheckpointQueryUnauthorized) {
		t.Fatalf("missing actor accepted: %v", err)
	}
}

func TestCodingCheckpointQueryHTTPRejectsCrossSpace(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/workspaces/git/worktrees/checkpoints/query", nil)
	serveCodingCheckpointQuery(c, &AppServices{LocalSpaceID: "space-a", LocalDeviceID: "device-a"}, &auth.ActorContext{SpaceID: runtimeidentity.SpaceID("space-b"), DeviceID: runtimeidentity.DeviceID("device-a")}, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main"})
	if recorder.Code != http.StatusForbidden || !strings.Contains(recorder.Body.String(), ErrCodingCheckpointQueryUnauthorized.Error()) {
		t.Fatalf("cross-space HTTP status/body wrong: %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/workspaces/git/worktrees/checkpoints/query", nil)
	serveCodingCheckpointQuery(c, &AppServices{LocalSpaceID: "space-a", LocalDeviceID: "device-a"}, &auth.ActorContext{SpaceID: runtimeidentity.SpaceID("space-a"), DeviceID: runtimeidentity.DeviceID("device-a")}, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main"})
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing git surface status wrong: %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestCodingCheckpointQueryReturnsAvailableSummaries(t *testing.T) {
	now := time.Now().UTC()
	source := &fakeCheckpointQuerySource{
		entries: []gitworktree.Entry{
			codingCheckpointQueryEntry(strings.Repeat("a", 32), "task-a", "conv-a"),
			codingCheckpointQueryEntry(strings.Repeat("b", 32), "task-b", "conv-b"),
		},
		checkpoints: map[string]*gitworktree.ReviewCheckpoint{
			strings.Repeat("a", 32): {Version: 1, WorktreeID: strings.Repeat("a", 32), TaskID: "task-a", ConversationID: "conv-a", BaseHead: "base", Head: "head-task-a", Revision: strings.Repeat("1", 64), CreatedAt: now, ApprovedAt: &now, Tests: []gitworktree.VerifiedTest{{Profile: "go", Revision: strings.Repeat("1", 64), StartedAt: now, ExitCode: 0, Passed: true, OutputDigest: strings.Repeat("c", 64)}}},
			strings.Repeat("b", 32): {Version: 1, WorktreeID: strings.Repeat("b", 32), TaskID: "task-b", ConversationID: "conv-b", BaseHead: "base", Head: "head-task-b", Revision: strings.Repeat("2", 64), CreatedAt: now},
		},
	}
	items, hasMore, err := queryCodingCheckpoints(context.Background(), source, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main"})
	if err != nil || hasMore || len(items) != 2 {
		t.Fatalf("invalid listing: %+v %v %v", items, hasMore, err)
	}
	if source.listedURI != "amitia://workspace/@main" || source.calls != 2 {
		t.Fatalf("source not scoped to workspace: %q calls=%d", source.listedURI, source.calls)
	}
	first := findCodingCheckpointQueryItem(items, strings.Repeat("a", 32))
	second := findCodingCheckpointQueryItem(items, strings.Repeat("b", 32))
	if !first.Available || first.TestState != "passed" || first.ApprovalState != "approved" || first.Head != "head-task-a" || first.BaseHead != "base" || first.Revision != strings.Repeat("1", 64) {
		t.Fatalf("verified summary wrong: %+v", first)
	}
	if !second.Available || second.TestState != "not_run" || second.ApprovalState != "pending" {
		t.Fatalf("untested summary wrong: %+v", second)
	}
}

func TestCodingCheckpointQueryMarksStaleCheckpointUnavailable(t *testing.T) {
	id := strings.Repeat("c", 32)
	source := &fakeCheckpointQuerySource{
		entries: []gitworktree.Entry{codingCheckpointQueryEntry(id, "task-c", "conv-c")},
		errs:    map[string]error{id: gitworktree.ErrCheckpointRequired},
	}
	items, _, err := queryCodingCheckpoints(context.Background(), source, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main"})
	if err != nil || len(items) != 1 {
		t.Fatalf("stale checkpoint failed listing: %+v %v", items, err)
	}
	item := findCodingCheckpointQueryItem(items, id)
	if item.Available || item.ErrorCode != "CHECKPOINT_REQUIRED" || item.WorktreeID != id {
		t.Fatalf("stale checkpoint not marked unavailable: %+v", item)
	}
	if _, directErr := source.ReadTaskCheckpoint(context.Background(), workspacegit.WorktreeCheckpointRequest{WorkspaceURI: "amitia://workspace/@main", ID: id, TaskID: "task-c", ConversationID: "conv-c"}); !errors.Is(directErr, gitworktree.ErrCheckpointRequired) {
		t.Fatalf("revision mismatch must surface ErrCheckpointRequired: %v", directErr)
	}
}

func TestCodingCheckpointQueryPropagatesUnexpectedFailure(t *testing.T) {
	id := strings.Repeat("d", 32)
	boom := errors.New("disk read failed")
	source := &fakeCheckpointQuerySource{
		entries: []gitworktree.Entry{codingCheckpointQueryEntry(id, "task-d", "conv-d")},
		errs:    map[string]error{id: boom},
	}
	if _, _, err := queryCodingCheckpoints(context.Background(), source, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main"}); !errors.Is(err, boom) {
		t.Fatalf("unexpected failure rewritten: %v", err)
	}
}

func TestCodingCheckpointQueryLimitOffsetBounded(t *testing.T) {
	source := &fakeCheckpointQuerySource{checkpoints: map[string]*gitworktree.ReviewCheckpoint{}}
	for i := 0; i < 5; i++ {
		entry := codingCheckpointQueryEntry(strings.Repeat(string(rune('e'+i)), 32), "task", "conv")
		source.entries = append(source.entries, entry)
		source.checkpoints[entry.ID] = &gitworktree.ReviewCheckpoint{Version: 1, WorktreeID: entry.ID, TaskID: "task", ConversationID: "conv", Revision: strings.Repeat("3", 64)}
	}
	items, hasMore, err := queryCodingCheckpoints(context.Background(), source, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main", Limit: 2})
	if err != nil || !hasMore || len(items) != 2 {
		t.Fatalf("first page wrong: %d %v %v", len(items), hasMore, err)
	}
	items, hasMore, err = queryCodingCheckpoints(context.Background(), source, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main", Limit: 2, Offset: 4})
	if err != nil || hasMore || len(items) != 1 {
		t.Fatalf("last page wrong: %d %v %v", len(items), hasMore, err)
	}
	items, hasMore, err = queryCodingCheckpoints(context.Background(), source, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main", Limit: 999, Offset: 9999})
	if err != nil || hasMore || len(items) != 0 {
		t.Fatalf("out-of-range page wrong: %d %v %v", len(items), hasMore, err)
	}
	if got := codingCheckpointQueryLimit(999); got != codingCheckpointQueryMaxLimit {
		t.Fatalf("limit not clamped: %d", got)
	}
	if got := codingCheckpointQueryOffset(9999); got != codingCheckpointQueryMaxOffset {
		t.Fatalf("offset not clamped: %d", got)
	}
}

func TestCodingCheckpointQueryFiltersByBinding(t *testing.T) {
	source := &fakeCheckpointQuerySource{
		entries: []gitworktree.Entry{
			codingCheckpointQueryEntry(strings.Repeat("f", 32), "task-a", "conv-a"),
			codingCheckpointQueryEntry(strings.Repeat("g", 32), "task-b", "conv-b"),
		},
		checkpoints: map[string]*gitworktree.ReviewCheckpoint{},
	}
	items, _, err := queryCodingCheckpoints(context.Background(), source, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main", TaskID: "task-a", ConversationID: "conv-a"})
	if err != nil || len(items) != 1 || findCodingCheckpointQueryItem(items, strings.Repeat("f", 32)).TaskID != "task-a" {
		t.Fatalf("binding filter ignored: %+v %v", items, err)
	}
	items, _, err = queryCodingCheckpoints(context.Background(), source, codingCheckpointQueryRequest{WorkspaceURI: "amitia://workspace/@main", TaskID: "task-a", ConversationID: "other"})
	if err != nil || len(items) != 0 {
		t.Fatalf("conversation filter ignored: %+v %v", items, err)
	}
}
