package business

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/memorypolicy"
)

type QueryResult struct {
	NextCoreCursor           string                         `json:"nextCoreCursor,omitempty"`
	ConversationID           string                         `json:"conversationId,omitempty"`
	ConversationOrigin       *ConversationOrigin            `json:"conversationOrigin,omitempty"`
	DeliveryFailures         []coordination.DeliveryFailure `json:"deliveryFailures,omitempty"`
	NextHistoricalListCursor string                         `json:"nextHistoricalListCursor,omitempty"`
	HistoricalConversations  []json.RawMessage              `json:"historicalConversations,omitempty"`
	Scope                    coordination.ExecutionScope    `json:"executionScope"`
	Snapshot                 coordination.DataSnapshot      `json:"snapshot"`
	HistoricalSnapshot       *coordination.DataSnapshot     `json:"historicalSnapshot,omitempty"`
}

func (e *Engine) Query(ctx context.Context, request Request, query coordination.DataQuery) (QueryResult, error) {
	started := time.Now()
	defer func() { coordination.W7BMark("query.total", started) }()
	search, err := coordination.NormalizeConversationSearch(query.SearchQuery)
	if err != nil {
		return QueryResult{}, err
	}
	if search != "" {
		if !query.ListConversations || query.ConversationID != "" || query.ResourceKind != "" && query.ResourceKind != "conversation" {
			return QueryResult{}, coordination.ErrWrongOwner
		}
		query.SearchQuery, query.ResourceKind = search, "conversation"
	}
	ctx, scope, finish, err := e.beginRequest(ctx, request, request.RoleID, uuid.NewString())
	if err != nil {
		return QueryResult{}, fmt.Errorf("建立数据查询权限失败: %w", err)
	}
	defer finish()
	ctx = coordination.WithRequestCache(ctx)
	coordination.W7BMark("query.beginRequest", started)
	if err := e.coordination.RequireCapability(ctx, scope.SpaceID, scope.InitiatorDeviceID, scope.TargetDeviceID, "ai.chat"); err != nil {
		return QueryResult{}, err
	}
	coordination.W7BMark("query.requireCapability", started)
	roles, err := e.data.Roles(ctx, scope)
	if err != nil {
		return QueryResult{}, fmt.Errorf("读取查询角色失败: %w", err)
	}
	requestedRole := request.RoleID
	if requestedRole == "" {
		policy, err := e.coordination.Get(ctx, scope.SpaceID, scope.TargetDeviceID)
		if err != nil {
			return QueryResult{}, err
		}
		requestedRole = policy.SelectedRole
	}
	role, err := coordination.ResolveRole(requestedRole, roles)
	if err != nil {
		return QueryResult{}, err
	}
	scope.RoleID, scope.RoleRevision = role.ID, role.Revision
	if err := coordination.ResolveMemoryScope(&scope, request.MemoryView); err != nil {
		return QueryResult{}, err
	}
	if query.ConversationID != "" {
		if port, ok := e.data.(coordination.GroupStatePort); ok {
			group, groupErr := port.GroupState(ctx, scope, query.ConversationID)
			if groupErr != nil {
				return QueryResult{}, fmt.Errorf("读取会话分组失败: %w", groupErr)
			}
			if group.IsGroup() {
				scope.ConversationRoleID = group.ConversationRoleID
				query.GroupState = &group
				if member, found := group.ActiveMember(scope.RoleID); found {
					query.GroupVisibilityStart = member.HistoryStart
				}
			}
		}
	}
	if scope.MemoryViewAll && !query.Management {
		return QueryResult{}, coordination.ErrWrongOwner
	}
	if query.ResourceKind == "continuity" {
		partition := coordination.StorageRole(scope, "continuity")
		all := scope.MemoryViewAll
		if err := coordination.ResolveMemoryScope(&scope, ""); err != nil {
			return QueryResult{}, err
		}
		scope.ContinuityRoleID = partition
		scope.MemoryViewAll = all
	}
	ctx = coordination.WithScope(ctx, scope)
	resolutionRequest := request
	resolutionRequest.ConversationID = query.ConversationID
	conversationRoute, err := e.resolveRunConversationRoute(ctx, scope, resolutionRequest)
	if err != nil {
		return QueryResult{}, err
	}
	query.ConversationID = conversationRoute.CurrentID
	coordination.W7BMark("query.resolveRoute", started)
	snapshot := coordination.DataSnapshot{OwnerID: scope.ResourceOwnerID, Role: role, Resources: []coordination.Resource{}}
	if !query.ListConversations || !query.SkipConversationSnapshot {
		snapshot, err = e.data.Snapshot(ctx, scope, query)
		if err != nil {
			return QueryResult{}, fmt.Errorf("读取查询快照失败: %w", err)
		}
	}
	coordination.W7BMark("query.snapshot", started)
	if err := coordination.ValidateSnapshot(scope, snapshot); err != nil {
		return QueryResult{}, err
	}
	result := QueryResult{ConversationID: conversationRoute.CurrentID, Scope: scope, Snapshot: snapshot, ConversationOrigin: conversationRoute.Origin}
	if port, ok := e.data.(coordination.HistoricalConversationPagePort); ok && scope.Coordinated && query.ListConversations && !query.SkipHistoricalConversationList {
		page, pageErr := port.HistoricalConversationPage(ctx, scope, query)
		if pageErr != nil {
			return QueryResult{}, pageErr
		}
		result.HistoricalConversations, result.NextHistoricalListCursor = page.Conversations, page.NextCursor
	}
	historicalID := conversationRoute.HistoricalID
	if historicalID == "" && query.Management && query.HistoricalRoleID != "" && scope.Coordinated && scope.TargetDeviceID != scope.CoreID && request.ConversationOrigin == nil {
		historicalID = query.ConversationID
	}
	if scope.Coordinated && (historicalID != "" || query.Management && query.HistoricalRoleID != "") && (query.Cursor == "" || query.HistoricalCursor != "") {
		port, ok := e.data.(coordination.HistoricalDataPort)
		if !ok {
			return QueryResult{}, errors.New("历史数据读取端口不可用")
		}
		historicalQuery := query
		historicalQuery.ConversationID = historicalID
		historicalQuery.Cursor = query.HistoricalCursor
		historicalQuery.HistoricalCursor = ""
		result.HistoricalSnapshot, err = port.HistoricalSnapshot(ctx, scope, historicalQuery)
		if err != nil {
			return QueryResult{}, fmt.Errorf("读取历史查询快照失败: %w", err)
		}
	}
	filterHistoricalContinuationMirrors(conversationRoute, result.Snapshot, result.HistoricalSnapshot)
	if err := rejectAmbiguousConversation(conversationRoute, result.Snapshot, result.HistoricalSnapshot); err != nil {
		return QueryResult{}, err
	}
	if err := e.coordination.Validate(ctx, scope); err != nil {
		return QueryResult{}, err
	}
	coordination.W7BMark("query.validate", started)
	if err := coordination.ValidateRoleRevision(ctx, e.data, scope); err != nil {
		return QueryResult{}, err
	}
	coordination.W7BMark("query.roleRevision", started)
	result.DeliveryFailures, err = e.coordination.DeliveryFailures(ctx, scope, query.ConversationID)
	if err != nil {
		return QueryResult{}, err
	}
	coordination.W7BMark("query.deliveryFailures", started)
	if query.Management {
		for index, resource := range result.Snapshot.Resources {
			if resource.Kind == "memory" {
				result.Snapshot.Resources[index].Body = memorypolicy.ProjectLifecycle(resource.Body, time.Now())
			}
		}
		if result.HistoricalSnapshot != nil {
			for index, resource := range result.HistoricalSnapshot.Resources {
				if resource.Kind == "memory" {
					result.HistoricalSnapshot.Resources[index].Body = memorypolicy.ProjectLifecycle(resource.Body, time.Now())
				}
			}
		}
	}
	return result, nil
}
