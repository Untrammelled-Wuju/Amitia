package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/gitworktree"
	workspacegit "github.com/u-ai/backend/internal/workspace/git"
)

const (
	codingCheckpointQueryDefaultLimit = 16
	codingCheckpointQueryMaxLimit     = 64
	codingCheckpointQueryMaxOffset    = 1000
)

var ErrCodingCheckpointQueryUnauthorized = errors.New("coding worktree checkpoint query is not authorized for this actor")

type codingCheckpointQueryRequest struct {
	WorkspaceURI   string `json:"workspaceUri"`
	TaskID         string `json:"taskId,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
	Limit          int    `json:"limit,omitempty"`
	Offset         int    `json:"offset,omitempty"`
}

type codingCheckpointQueryItem struct {
	WorktreeID     string `json:"worktreeId"`
	TaskID         string `json:"taskId"`
	ConversationID string `json:"conversationId"`
	BaseHead       string `json:"baseHead,omitempty"`
	Head           string `json:"head,omitempty"`
	Revision       string `json:"revision,omitempty"`
	Available      bool   `json:"available"`
	TestState      string `json:"testState"`
	ApprovalState  string `json:"approvalState"`
	ErrorCode      string `json:"errorCode,omitempty"`
}

type codingCheckpointSource interface {
	ListTaskWorktrees(context.Context, string) ([]gitworktree.Entry, error)
	ReadTaskCheckpoint(context.Context, workspacegit.WorktreeCheckpointRequest) (*gitworktree.ReviewCheckpoint, error)
}

var _ codingCheckpointSource = (*workspacegit.GitHandler)(nil)

func registerCodingWorktreeCheckpointQueryRoutes(group *gin.RouterGroup, services *AppServices) {
	if group == nil || services == nil || services.WorkspaceGitHandler == nil {
		return
	}
	group.POST("/workspaces/git/worktrees/checkpoints/query", func(c *gin.Context) {
		var req codingCheckpointQueryRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		actor, ok := auth.FromContext(c.Request.Context())
		if !ok || actor == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": ErrCodingCheckpointQueryUnauthorized.Error()})
			return
		}
		serveCodingCheckpointQuery(c, services, actor, req)
	})
}

func serveCodingCheckpointQuery(c *gin.Context, services *AppServices, actor *auth.ActorContext, req codingCheckpointQueryRequest) {
	if err := codingCheckpointQueryActorAllowed(services, actor); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	if services.WorkspaceGitHandler == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "coding worktree checkpoint query is unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	items, hasMore, err := queryCodingCheckpoints(ctx, services.WorkspaceGitHandler, req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "hasMore": hasMore, "limit": codingCheckpointQueryLimit(req.Limit), "offset": codingCheckpointQueryOffset(req.Offset)})
}

func codingCheckpointQueryActorAllowed(services *AppServices, actor *auth.ActorContext) error {
	if services == nil || actor == nil || actor.DeviceID == "" || actor.SpaceID.String() == "" {
		return ErrCodingCheckpointQueryUnauthorized
	}
	if services.LocalSpaceID != "" && actor.SpaceID.String() != services.LocalSpaceID {
		return ErrCodingCheckpointQueryUnauthorized
	}
	if services.LocalDeviceID != "" && actor.DeviceID.String() != services.LocalDeviceID {
		return ErrCodingCheckpointQueryUnauthorized
	}
	return nil
}

func codingCheckpointQueryLimit(limit int) int {
	if limit <= 0 {
		return codingCheckpointQueryDefaultLimit
	}
	if limit > codingCheckpointQueryMaxLimit {
		return codingCheckpointQueryMaxLimit
	}
	return limit
}

func codingCheckpointQueryOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	if offset > codingCheckpointQueryMaxOffset {
		return codingCheckpointQueryMaxOffset
	}
	return offset
}

func queryCodingCheckpoints(ctx context.Context, source codingCheckpointSource, req codingCheckpointQueryRequest) ([]codingCheckpointQueryItem, bool, error) {
	entries, err := source.ListTaskWorktrees(ctx, req.WorkspaceURI)
	if err != nil {
		return nil, false, err
	}
	filtered := make([]gitworktree.Entry, 0, len(entries))
	for _, entry := range entries {
		if !entry.Managed || entry.TaskBinding == nil {
			continue
		}
		if req.TaskID != "" && entry.TaskBinding.TaskID != req.TaskID {
			continue
		}
		if req.ConversationID != "" && entry.TaskBinding.ConversationID != req.ConversationID {
			continue
		}
		filtered = append(filtered, entry)
	}
	limit := codingCheckpointQueryLimit(req.Limit)
	offset := codingCheckpointQueryOffset(req.Offset)
	if offset >= len(filtered) {
		return []codingCheckpointQueryItem{}, false, nil
	}
	window := filtered[offset:]
	hasMore := len(window) > limit
	if hasMore {
		window = window[:limit]
	}
	items := make([]codingCheckpointQueryItem, 0, len(window))
	for _, entry := range window {
		item := codingCheckpointQueryItem{
			WorktreeID:     entry.ID,
			TaskID:         entry.TaskBinding.TaskID,
			ConversationID: entry.TaskBinding.ConversationID,
			TestState:      "not_run",
			ApprovalState:  "pending",
		}
		checkpoint, err := source.ReadTaskCheckpoint(ctx, workspacegit.WorktreeCheckpointRequest{
			WorkspaceURI: req.WorkspaceURI, ID: entry.ID,
			TaskID: entry.TaskBinding.TaskID, ConversationID: entry.TaskBinding.ConversationID,
		})
		if err != nil {
			reason, unavailable := codingCheckpointQueryUnavailableReason(err)
			if !unavailable {
				return nil, false, err
			}
			item.Available = false
			item.ErrorCode = reason
			items = append(items, item)
			continue
		}
		if checkpoint == nil {
			item.Available = false
			item.ErrorCode = "CHECKPOINT_REQUIRED"
			items = append(items, item)
			continue
		}
		item.Available = true
		item.BaseHead = checkpoint.BaseHead
		item.Head = checkpoint.Head
		item.Revision = checkpoint.Revision
		item.TestState = codingCheckpointQueryTestState(checkpoint)
		item.ApprovalState = codingCheckpointQueryApprovalState(checkpoint)
		items = append(items, item)
	}
	return items, hasMore, nil
}

func codingCheckpointQueryUnavailableReason(err error) (string, bool) {
	switch {
	case errors.Is(err, gitworktree.ErrCheckpointRequired):
		return "CHECKPOINT_REQUIRED", true
	case errors.Is(err, gitworktree.ErrBindingMismatch):
		return "BINDING_MISMATCH", true
	case errors.Is(err, gitworktree.ErrDirty):
		return "WORKTREE_DIRTY", true
	case errors.Is(err, gitworktree.ErrReviewOutdated):
		return "REVIEW_OUTDATED", true
	case errors.Is(err, gitworktree.ErrNotManaged):
		return "NOT_MANAGED", true
	default:
		return "", false
	}
}

func codingCheckpointQueryTestState(checkpoint *gitworktree.ReviewCheckpoint) string {
	if len(checkpoint.Tests) == 0 {
		return "not_run"
	}
	latest := checkpoint.Tests[len(checkpoint.Tests)-1]
	if gitworktree.VerifiedTestEvidenceComplete(latest, checkpoint.Revision) {
		return "passed"
	}
	return "failed"
}

func codingCheckpointQueryApprovalState(checkpoint *gitworktree.ReviewCheckpoint) string {
	if checkpoint != nil && checkpoint.ApprovedAt != nil && codingCheckpointQueryTestState(checkpoint) == "passed" {
		return "approved"
	}
	return "pending"
}
