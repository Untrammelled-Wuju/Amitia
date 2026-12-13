package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/continuity"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/pkg/util"
)

func registerMeshBusinessRouter(group *gin.RouterGroup, services *AppServices, coreID string) {
	if services.DeviceMesh == nil || services.OwnedBusiness == nil {
		return
	}
	mesh := group.Group("/device-mesh/v1/business")
	registerMeshSpeechRouter(mesh, services, coreID)
	registerMeshRealtimeRouter(mesh, services, coreID)
	registerMeshRealtimeInvitationRouter(mesh, services, coreID)
	registerMeshProjectRouter(mesh, services, coreID)
	registerMeshMemoryManagementRouter(mesh, services, coreID)
	registerMeshTeamDispatchRouter(mesh, services, coreID)
	registerMeshCrossDeviceRouter(mesh, services, coreID)
	registerMeshWorldbookRouter(mesh, services, coreID)
	registerMeshRuntimeStateRouter(mesh, services, coreID)
	registerMeshRelationshipTimeRouter(mesh, services, coreID)
	registerMeshChatManagementRouter(mesh, services, coreID)
	registerMeshGroupChatRouter(mesh, services, coreID)
	registerMeshChatRuntimeRouter(mesh, services, coreID)
	registerMeshChatAttachmentRouter(mesh, services, coreID)
	registerMeshTaskOwnerRouter(mesh, services)
	registerMeshTaskSubmissionRouter(mesh, services, coreID)
	registerMeshConsoleRouter(mesh, services, coreID)
	mesh.POST("/continuity/signals", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		var payload struct {
			RequestID      string            `json:"requestId"`
			CharacterID    string            `json:"characterId"`
			TargetDeviceID string            `json:"targetDeviceId"`
			Signal         continuity.Signal `json:"signal"`
		}
		if c.ShouldBindJSON(&payload) != nil {
			c.JSON(400, gin.H{"message": "持续事项事件参数无效"})
			return
		}
		resolved, err := services.OwnedBusiness.SignalContinuity(c.Request.Context(), business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: payload.TargetDeviceID, RoleOwnerID: coreID, RoleID: payload.CharacterID, RequestID: payload.RequestID}, payload.Signal)
		if err != nil {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": gin.H{"resolvedWaitIds": resolved}})
	})
	mesh.GET("/continuity", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		request := business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: c.Query("targetDeviceId"), RoleOwnerID: coreID, RoleID: c.Query("characterId"), RequestID: uuid.NewString()}
		if id := c.Query("id"); id != "" {
			request.MemoryView = c.Query("memoryView")
			document, _, err := services.OwnedBusiness.Continuity(c.Request.Context(), request, business.ContinuityMutation{ID: id, Action: "read"})
			if err != nil {
				c.JSON(409, gin.H{"message": err.Error()})
				return
			}
			c.JSON(200, gin.H{"code": 200, "data": document})
			return
		}
		cursor := c.Query("cursor")
		if len(cursor) > 4096 {
			c.JSON(400, gin.H{"message": "持续事项分页参数无效"})
			return
		}
		request.MemoryView = c.Query("memoryView")
		result, err := services.OwnedBusiness.Query(c.Request.Context(), request, coordination.DataQuery{ResourceKind: "continuity", Cursor: cursor, Limit: 128, Management: true})
		if err != nil {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		documents := []business.OwnedContinuity{}
		for _, resource := range result.Snapshot.Resources {
			if resource.Kind != "continuity" {
				continue
			}
			var document business.OwnedContinuity
			if json.Unmarshal(resource.Body, &document) != nil {
				c.JSON(503, gin.H{"message": "持续事项数据格式无效"})
				return
			}
			documents = append(documents, services.OwnedBusiness.PresentManagedContinuity(c.Request.Context(), document, result.Scope, resource.RoleID))
		}
		if c.Query("pagination") == "1" {
			c.JSON(200, gin.H{"code": 200, "data": gin.H{"documents": documents, "executionScope": result.Scope, "nextCursor": result.Snapshot.NextCursors["continuity"]}})
		} else {
			c.JSON(200, gin.H{"code": 200, "data": documents})
		}
	})
	mesh.POST("/continuity", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		var payload struct {
			business.ContinuityMutation
			RequestID      string `json:"requestId"`
			RoleID         string `json:"characterId"`
			TargetDeviceID string `json:"targetDeviceId"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
		if err := c.ShouldBindJSON(&payload); err != nil {
			c.JSON(400, gin.H{"message": err.Error()})
			return
		}
		if payload.ExpectedScope == nil || payload.ExpectedCoreID == "" || payload.ExpectedOwnerID == "" || payload.ExpectedModeRevision < 1 {
			c.JSON(400, gin.H{"message": "持续事项操作缺少服务提供者和数据归属版本，请刷新后重试"})
			return
		}
		if payload.Action == "claim" || payload.Action == "heartbeat" || payload.Action == "finish" || payload.Action == "mark_unknown" || payload.Action == "read" || payload.Action == "bind" || payload.Action == "observe" || payload.Action == "runtime_event" {
			c.JSON(403, gin.H{"message": "执行租约只能由 Core 调度器管理"})
			return
		}
		document, ack, err := services.OwnedBusiness.Continuity(c.Request.Context(), business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: payload.TargetDeviceID, RoleID: payload.RoleID, RequestID: payload.RequestID}, payload.ContinuityMutation)
		if err != nil {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": gin.H{"document": document, "acknowledgement": ack}})
	})
	queryHandler := func(c *gin.Context) {
		started := time.Now()
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		request := business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: actor.DeviceID.String(), ResourceOwnerID: actor.DeviceID.String(), RoleOwnerID: coreID, RoleID: c.Query("characterId")}
		query := coordination.DataQuery{ConversationID: c.Param("conversationId"), HistoricalRoleID: c.Query("historicalRoleId"), ListConversations: c.Param("conversationId") == "", Limit: 128}
		search, searchErr := coordination.NormalizeConversationSearch(c.Query("keyword"))
		if searchErr != nil || search != "" && !query.ListConversations {
			c.JSON(400, gin.H{"message": util.OriginalErrorMessage(searchErr, "搜索关键词仅支持会话列表")})
			return
		}
		query.SearchQuery = search
		if owner := c.Query("conversationOwnerId"); owner != "" {
			if query.ConversationID == "" || len(owner) > 512 {
				c.JSON(400, gin.H{"message": "会话来源参数无效"})
				return
			}
			request.ConversationOrigin = &business.ConversationOrigin{OwnerID: owner, ID: query.ConversationID}
			if services.RuntimeProfile == runtimeprofile.ProfileLocal && actor.IsLocalTrusted && owner == coreID {
				request.ResourceOwnerID = coreID
			}
		}
		query.ResourceKind, query.Cursor, query.HistoricalCursor = c.Query("resourceKind"), c.Query("cursor"), c.Query("historicalCursor")
		if query.ResourceKind == "worldbook" {
			policy, policyErr := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
			if policyErr != nil {
				c.JSON(503, gin.H{"message": policyErr.Error()})
				return
			}
			if policy.Coordinated {
				request.ResourceOwnerID, request.RoleOwnerID = coreID, coreID
			}
		}
		query.HistoricalListCursor = c.Query("historicalListCursor")
		if len(query.HistoricalListCursor) > 4096 || (query.HistoricalListCursor != "" && (!query.ListConversations || query.ResourceKind != "conversation")) {
			c.JSON(400, gin.H{"message": "设备历史会话分页参数无效"})
			return
		}
		if query.ResourceKind != "" && query.ResourceKind != "message" && query.ResourceKind != "conversation" {
			c.JSON(400, gin.H{"message": "聊天历史类型无效"})
			return
		}
		if len(query.Cursor) > 4096 || len(query.HistoricalCursor) > 4096 || ((query.Cursor != "" || query.HistoricalCursor != "") && query.ResourceKind == "") {
			c.JSON(400, gin.H{"message": "聊天历史分页参数无效"})
			return
		}
		if value := c.Query("limit"); value != "" {
			limit, err := strconv.Atoi(value)
			if err != nil || limit < 1 || limit > 128 {
				c.JSON(400, gin.H{"message": util.OriginalErrorMessage(err, "聊天历史分页参数无效")})
				return
			}
			query.Limit = limit
		}
		filter := coordination.ConversationListFilter{
			Archive:   c.Query("archive"),
			ProjectID: c.Query("projectId"),
			Channel:   c.Query("channel"),
		}
		if filter != (coordination.ConversationListFilter{}) {
			if !query.ListConversations || (filter.Archive != "" && filter.Archive != "active" && filter.Archive != "archived") || len(filter.ProjectID) > 512 || len(filter.Channel) > 128 {
				c.JSON(400, gin.H{"message": "会话筛选参数无效"})
				return
			}
			query.ConversationListFilter = filter
		}
		coreCursor := c.Query("coreCursor")
		if len(coreCursor) > 4096 || coreCursor != "" && (!query.ListConversations || query.ResourceKind != "conversation") {
			c.JSON(400, gin.H{"message": "核心会话分页参数无效"})
			return
		}
		continuingList := query.ListConversations && (query.Cursor != "" || query.HistoricalListCursor != "" || coreCursor != "")
		if query.ListConversations {
			query.ResourceKind = "conversation"
			query.SkipConversationSnapshot = continuingList && query.Cursor == ""
			query.SkipHistoricalConversationList = continuingList && query.HistoricalListCursor == ""
		}
		result, err := services.OwnedBusiness.Query(c.Request.Context(), request, query)
		coordination.W7BMark("router.primaryQuery", started)
		if err != nil {
			status := 409
			if errors.Is(err, coordination.ErrCapabilityGrant) {
				status = 403
			}
			c.JSON(status, gin.H{"code": "mesh.context_unavailable", "message": err.Error()})
			return
		}
		if query.ListConversations && (!continuingList || coreCursor != "") && services.RuntimeProfile == runtimeprofile.ProfileLocal && actor.IsLocalTrusted && actor.DeviceID.String() != coreID {
			coreRequest := request
			coreRequest.ResourceOwnerID = coreID
			coreQuery := query
			coreQuery.Cursor = coreCursor
			coreQuery.HistoricalListCursor = ""
			coreQuery.SkipConversationSnapshot = false
			coreQuery.SkipHistoricalConversationList = true
			coreQuery.CoreReminderConversations = true
			page, err := services.OwnedBusiness.Query(c.Request.Context(), coreRequest, coreQuery)
			coordination.W7BMark("router.coreQuery", started)
			if err != nil {
				c.JSON(409, gin.H{"code": "mesh.context_unavailable", "message": err.Error()})
				return
			}
			for _, resource := range page.Snapshot.Resources {
				if resource.Kind != "conversation" {
					continue
				}
				var document map[string]any
				if err := json.Unmarshal(resource.Body, &document); err != nil {
					c.JSON(500, gin.H{"message": err.Error()})
					return
				}
				if document["source"] != "reminder" && document["source"] != "proactive" {
					continue
				}
				document["ownerId"] = resource.OwnerID
				encoded, err := json.Marshal(document)
				if err != nil {
					c.JSON(500, gin.H{"message": err.Error()})
					return
				}
				result.HistoricalConversations = append(result.HistoricalConversations, encoded)
			}
			result.NextCoreCursor = page.Snapshot.NextCursors["conversation"]
		}
		coordination.W7BMark("router.queryTotal", started)
		c.JSON(200, gin.H{"code": 200, "data": result})
	}
	mesh.GET("/conversations", queryHandler)
	mesh.GET("/conversations/:conversationId", queryHandler)
	mesh.POST("/conversations/:conversationId/summary/generate", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		var input struct {
			RequestID        string                       `json:"requestId"`
			RoleID           string                       `json:"characterId"`
			TargetDeviceID   string                       `json:"targetDeviceId"`
			Origin           *business.ConversationOrigin `json:"conversationOrigin"`
			ExpectedScope    *coordination.ExecutionScope `json:"expectedExecutionScope"`
			ExpectedRevision *int64                       `json:"expectedRevision"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		if c.ShouldBindJSON(&input) != nil || input.ExpectedRevision == nil || input.ExpectedScope == nil {
			c.JSON(400, gin.H{"message": "摘要生成缺少页面权限或数据版本"})
			return
		}
		if input.TargetDeviceID != "" && input.TargetDeviceID != actor.DeviceID.String() {
			c.JSON(403, gin.H{"message": "会话属于设备本地数据，不能读取其他设备会话摘要"})
			return
		}
		result, err := services.OwnedBusiness.GenerateSummary(c.Request.Context(), business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: actor.DeviceID.String(), ResourceOwnerID: actor.DeviceID.String(), RoleOwnerID: coreID, RoleID: input.RoleID, ConversationID: c.Param("conversationId"), RequestID: input.RequestID, ExpectedScope: input.ExpectedScope, ConversationOrigin: input.Origin}, *input.ExpectedRevision)
		if err != nil {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": result})
	})
	mesh.GET("/data", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		kind := c.Query("kind")
		switch kind {
		case "memory", "working", "profile", "episodic", "fact", "vector", "graph", "summary", "continuity", "worldbook":
		default:
			c.JSON(400, gin.H{"message": "记忆层类型无效"})
			return
		}
		cursor := c.Query("cursor")
		if len(cursor) > 4096 {
			c.JSON(400, gin.H{"message": "记忆分页参数无效"})
			return
		}
		request := business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: c.Query("targetDeviceId"), RoleOwnerID: coreID, RoleID: c.Query("characterId")}
		historicalRole := c.Query("historicalRoleId")
		request.MemoryView = c.Query("memoryView")
		historicalCursor := c.Query("historicalCursor")
		if len(historicalRole) > 512 || len(historicalCursor) > 4096 {
			c.JSON(400, gin.H{"message": "历史记忆参数无效"})
			return
		}
		result, err := services.OwnedBusiness.Query(c.Request.Context(), request, coordination.DataQuery{ResourceKind: kind, Cursor: cursor, HistoricalCursor: historicalCursor, HistoricalRoleID: historicalRole, ConversationID: c.Query("conversationId"), Management: true, Limit: 128})
		if err != nil {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": result})
	})
	mesh.GET("/historical-roles", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		roles, scope, err := services.OwnedBusiness.HistoricalRoles(c.Request.Context(), business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: actor.DeviceID.String(), ResourceOwnerID: actor.DeviceID.String(), RoleOwnerID: coreID, RoleID: c.Query("characterId"), RequestID: uuid.NewString()})
		if err != nil {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": gin.H{"roles": roles, "executionScope": scope}})
	})
	mesh.GET("/historical-scope", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		target := strings.TrimSpace(c.Query("targetDeviceId"))
		roleID := strings.TrimSpace(c.Query("characterId"))
		if target == "" || roleID == "" {
			c.JSON(400, gin.H{"code": "mesh.invalid_historical_scope", "message": "需要目标设备与角色"})
			return
		}
		policy, err := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
		if err != nil {
			c.JSON(503, gin.H{"message": err.Error()})
			return
		}
		isConsole, err := services.DeviceMesh.Coordination.IsCoreConsole(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
		if err != nil {
			c.JSON(503, gin.H{"message": err.Error()})
			return
		}
		if !policy.Administrator && !isConsole {
			c.JSON(403, gin.H{"code": "mesh.administrator_required", "message": "管理其他设备的原库数据需要统筹中心管理员授权"})
			return
		}
		if _, err := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), target); err != nil {
			c.JSON(404, gin.H{"code": "mesh.device_not_found", "message": "设备未接入统筹中心"})
			return
		}
		ctx, scope, finish, err := services.DeviceMesh.Coordination.BeginWithOwners(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String(), target, coreID, roleID, uuid.NewString(), target, target)
		if err != nil {
			c.JSON(409, gin.H{"code": "mesh.historical_scope_unavailable", "message": err.Error()})
			return
		}
		defer finish()
		roles, err := services.DeviceMesh.Roles(ctx, scope)
		if err != nil {
			c.JSON(503, gin.H{"code": "mesh.role_source_unavailable", "message": err.Error()})
			return
		}
		role, err := coordination.ResolveRole(roleID, roles)
		if err != nil {
			c.JSON(409, gin.H{"code": "mesh.historical_scope_unavailable", "message": err.Error()})
			return
		}
		scope.RoleID, scope.RoleRevision = role.ID, role.Revision
		if err := coordination.ResolveMemoryScope(&scope, c.Query("memoryView")); err != nil {
			c.JSON(409, gin.H{"code": "mesh.historical_scope_unavailable", "message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": gin.H{"executionScope": scope}})
	})
	projectionHandler := func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		request := business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: actor.DeviceID.String(), RoleOwnerID: coreID, RoleID: c.Query("characterId"), RequestID: uuid.NewString()}
		var expected *coordination.ExecutionScope
		request.MemoryView = c.Query("memoryView")
		rebuild := c.Request.Method == http.MethodPost
		if rebuild {
			var input struct {
				RoleID         string                       `json:"characterId"`
				TargetDeviceID string                       `json:"targetDeviceId"`
				ExpectedScope  *coordination.ExecutionScope `json:"expectedExecutionScope"`
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
			if err := c.ShouldBindJSON(&input); err != nil || input.ExpectedScope == nil {
				c.JSON(400, gin.H{"message": util.OriginalErrorMessage(err, "投影重建请求缺少原始执行范围")})
				return
			}
			request.RoleID, expected = input.RoleID, input.ExpectedScope
			if target := strings.TrimSpace(input.TargetDeviceID); target != "" {
				if target != request.DeviceID {
					c.JSON(http.StatusForbidden, gin.H{"code": "mesh.local_data_forbidden", "message": "投影属于设备本地数据，不能通过统筹中心重建其他设备投影"})
					return
				}
				request.TargetDeviceID = target
			}
			request.ExpectedScope = expected
		}
		status, scope, err := services.OwnedBusiness.Projections(c.Request.Context(), request, rebuild, expected)
		if err != nil {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": gin.H{"status": status, "executionScope": scope, "queued": rebuild}})
	}
	mesh.GET("/projections", projectionHandler)
	mesh.POST("/projections/rebuild", projectionHandler)
	mesh.GET("/resources", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		kind, id := c.Query("kind"), c.Query("id")
		if kind == "checkpoint" || kind == "continuity" || id == "" || len(id) > 512 {
			c.JSON(400, gin.H{"message": "数据查询参数无效"})
			return
		}
		policy, err := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
		if err != nil {
			c.JSON(503, gin.H{"message": err.Error()})
			return
		}
		roleOwner := actor.DeviceID.String()
		if policy.Coordinated {
			roleOwner = coreID
		}
		resource, scope, err := services.OwnedBusiness.ReadResource(c.Request.Context(), business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID, TargetDeviceID: actor.DeviceID.String(), ResourceOwnerID: actor.DeviceID.String(), RoleOwnerID: roleOwner, RoleID: c.Query("characterId"), MemoryView: c.Query("memoryView"), RequestID: uuid.NewString()}, kind, id)
		if err != nil {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": gin.H{"resource": resource, "executionScope": scope}})
	})
	mesh.POST("/resources/edit", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		var edit business.EditRequest
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
		if err := c.ShouldBindJSON(&edit); err != nil {
			c.JSON(400, gin.H{"message": err.Error()})
			return
		}
		if edit.ExpectedScope == nil || edit.ExpectedScope.CoreID == "" || edit.ExpectedScope.ResourceOwnerID == "" || edit.ExpectedScope.ModeRevision < 1 {
			c.JSON(400, gin.H{"message": "修改请求缺少数据来源版本，请刷新后重试"})
			return
		}
		if target := edit.ExpectedScope.TargetDeviceID; target != "" && target != actor.DeviceID.String() {
			policy, policyErr := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
			if policyErr != nil {
				c.JSON(503, gin.H{"message": policyErr.Error()})
				return
			}
			isConsole, consoleErr := services.DeviceMesh.Coordination.IsCoreConsole(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
			if consoleErr != nil {
				c.JSON(503, gin.H{"message": consoleErr.Error()})
				return
			}
			if !policy.Administrator && !isConsole {
				c.JSON(403, gin.H{"code": "mesh.administrator_required", "message": "跨设备修改历史数据需要统筹中心管理员授权"})
				return
			}
			if edit.ExpectedScope.RoleOwnerID != target || edit.ExpectedScope.ResourceOwnerID != target {
				c.JSON(409, gin.H{"code": "mesh.historical_scope_required", "message": "跨设备写入必须携带该设备原归属的执行范围"})
				return
			}
			if _, targetErr := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), target); targetErr != nil {
				c.JSON(404, gin.H{"code": "mesh.device_not_found", "message": "设备未接入统筹中心"})
				return
			}
			edit.TargetDeviceID = target
		}
		ack, err := services.OwnedBusiness.Edit(c.Request.Context(), business.Request{SpaceID: actor.SpaceID.String(), DeviceID: actor.DeviceID.String(), CoreID: coreID}, edit)
		if err != nil {
			c.JSON(409, gin.H{"code": "mesh.edit_conflict", "message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"code": 200, "data": ack})
	})
	mesh.POST("/messages/:requestId/interrupt", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(401)
			return
		}
		requestID := c.Param("requestId")
		if requestID == "" || len(requestID) > 128 {
			c.JSON(400, gin.H{"message": "请求编号无效"})
			return
		}
		stopped := services.OwnedBusiness.Interrupt(actor.SpaceID.String(), actor.DeviceID.String(), requestID)
		c.JSON(200, gin.H{"code": 200, "data": gin.H{"interrupted": stopped, "requestId": requestID}})
	})
	mesh.GET("/devices/events", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || !actor.HasPermission(auth.PermSystemAdmin) {
			c.AbortWithStatusJSON(403, gin.H{"code": "mesh.administrator_required", "message": "只有统筹中心管理员可以订阅设备能力目录"})
			return
		}
		events, cancel := services.DeviceMesh.Coordination.WatchCapabilityCatalogs()
		defer cancel()
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-store")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)
		if _, err := c.Writer.WriteString("event: ready\ndata: {}\n\n"); err != nil {
			return
		}
		c.Writer.Flush()
		heartbeat := time.NewTicker(20 * time.Second)
		defer heartbeat.Stop()
		for {
			select {
			case <-c.Request.Context().Done():
				return
			case event, ok := <-events:
				if !ok {
					return
				}
				data, err := json.Marshal(event)
				if err != nil {
					return
				}
				if _, err := c.Writer.WriteString("event: device_capabilities\ndata: " + string(data) + "\n\n"); err != nil {
					return
				}
				c.Writer.Flush()
			case <-heartbeat.C:
				if _, err := c.Writer.WriteString(": keepalive\n\n"); err != nil {
					return
				}
				c.Writer.Flush()
			}
		}
	})
	mesh.GET("/devices/:deviceId/capabilities", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || !actor.HasPermission(auth.PermSystemAdmin) {
			c.AbortWithStatusJSON(403, gin.H{"code": "mesh.administrator_required", "message": "只有统筹中心管理员可以查看设备能力目录"})
			return
		}
		catalog, err := services.DeviceMesh.Coordination.CapabilityCatalog(c.Request.Context(), actor.SpaceID.String(), c.Param("deviceId"))
		if err != nil {
			c.JSON(503, gin.H{"message": err.Error()})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, catalog)
	})
	mesh.GET("/devices/:deviceId/grants", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || !actor.HasPermission(auth.PermSystemAdmin) {
			c.AbortWithStatusJSON(403, gin.H{"code": "mesh.administrator_required", "message": "只有统筹中心管理员可以查看设备调用授权"})
			return
		}
		grants, err := services.DeviceMesh.Coordination.CapabilityGrants(c.Request.Context(), actor.SpaceID.String(), c.Param("deviceId"))
		if err != nil {
			c.JSON(503, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"grants": grants})
	})
	mesh.PUT("/devices/:deviceId/grants", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || !actor.HasPermission(auth.PermSystemAdmin) {
			c.AbortWithStatusJSON(403, gin.H{"code": "mesh.administrator_required", "message": "只有统筹中心管理员可以修改设备调用授权"})
			return
		}
		finish, valid := security.BeginDeviceManagementIntent(c, services.DeviceMesh.Coordination)
		if !valid {
			return
		}
		defer finish()
		var request struct {
			CallerID         string `json:"callerId" binding:"required"`
			ExpectedCoreID   string `json:"expectedCoreId" binding:"required"`
			Capability       string `json:"capability" binding:"required"`
			Allowed          bool   `json:"allowed"`
			ExpectedRevision int64  `json:"expectedRevision"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(400, gin.H{"message": err.Error()})
			return
		}
		if request.ExpectedCoreID != coreID {
			c.JSON(409, gin.H{"code": "mesh.scope_expired", "message": "服务提供者已变化，请刷新后重新授权"})
			return
		}
		grant, err := services.DeviceMesh.Coordination.SetCapabilityGrant(c.Request.Context(), actor.SpaceID.String(), request.CallerID, c.Param("deviceId"), request.Capability, request.ExpectedRevision, request.Allowed)
		if err != nil {
			c.JSON(409, gin.H{"code": "mesh.grant_conflict", "message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"grant": grant})
	})
	mesh.GET("/roles", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		domain := strings.TrimSpace(c.Query("domain"))
		if domain != "" && domain != coordination.RoleDomainCenter && domain != coordination.RoleDomainLocal {
			c.JSON(400, gin.H{"code": "mesh.invalid_role_domain", "message": coordination.ErrRoleDomain.Error()})
			return
		}
		target := actor.DeviceID.String()
		roleOwner := coreID
		if domain == coordination.RoleDomainLocal {
			roleOwner = target
		}
		if requestedDevice := strings.TrimSpace(c.Query("device")); requestedDevice != "" && requestedDevice != target {
			callerPolicy, policyErr := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
			if policyErr != nil {
				c.JSON(503, gin.H{"code": "mesh.policy_unavailable", "message": policyErr.Error()})
				return
			}
			callerConsole, consoleErr := services.DeviceMesh.Coordination.IsCoreConsole(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
			if consoleErr != nil {
				c.JSON(503, gin.H{"code": "mesh.policy_unavailable", "message": consoleErr.Error()})
				return
			}
			if !callerPolicy.Administrator && !callerConsole {
				c.JSON(403, gin.H{"code": "mesh.administrator_required", "message": "调用其他设备的角色目录需要统筹中心管理员授权"})
				return
			}
			targetPolicy, targetErr := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), requestedDevice)
			if targetErr != nil {
				c.JSON(404, gin.H{"code": "mesh.device_not_found", "message": "设备未接入统筹中心"})
				return
			}
			registered, registeredErr := services.KernelContainer.DeviceRegistry.GetDevice(c.Request.Context(), runtimeidentity.ParseDeviceID(requestedDevice))
			if registeredErr != nil || registered == nil || registered.SpaceID != actor.SpaceID {
				c.JSON(404, gin.H{"code": "mesh.device_not_found", "message": "设备未接入统筹中心"})
				return
			}
			if domain == coordination.RoleDomainCenter && !targetPolicy.Coordinated {
				c.JSON(409, gin.H{"code": "mesh.device_not_coordinated", "message": "目标设备处于本机模式，统筹中心角色目录不可用"})
				return
			}
			target = requestedDevice
			if domain == coordination.RoleDomainLocal {
				roleOwner = requestedDevice
			}
		}
		ctx, scope, finish, err := services.DeviceMesh.Coordination.BeginWithOwners(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String(), target, coreID, "", uuid.NewString(), target, roleOwner)
		if err != nil {
			c.JSON(409, gin.H{"code": "mesh.scope_expired", "message": err.Error()})
			return
		}
		roles, err := services.DeviceMesh.Roles(ctx, scope)
		if err != nil {
			finish()
			c.JSON(503, gin.H{"code": "mesh.role_source_unavailable", "message": err.Error()})
			return
		}
		defer finish()
		visibleRoles := make([]gin.H, 0, len(roles))
		for _, role := range roles {
			visibleRoles = append(visibleRoles, gin.H{
				"id": role.ID, "name": role.Name, "avatar": role.Avatar, "revision": role.Revision,
				"modelConfigId": role.ModelConfigID, "reasoningEffort": role.ReasoningEffort,
				"reasoningEnabled": role.ReasoningEnabled,
			})
		}
		chatScope := scope
		targetPolicy, policyErr := services.DeviceMesh.Coordination.Get(c.Request.Context(), actor.SpaceID.String(), actor.DeviceID.String())
		if policyErr != nil {
			c.JSON(503, gin.H{"message": policyErr.Error()})
			return
		}
		chatScope.TargetDeviceID = actor.DeviceID.String()
		chatScope.ResourceOwnerID = actor.DeviceID.String()
		chatScope.TargetPermissionRevision = targetPolicy.PermissionRevision
		chatScope.TargetProviderEpoch = targetPolicy.ProviderEpoch
		chatScope.ModeRevision = targetPolicy.ModeRevision
		chatScope.Coordinated = targetPolicy.Coordinated
		c.JSON(200, gin.H{"roles": visibleRoles, "roleOwnerId": scope.RoleOwnerID, "domain": domain, "providerEpoch": scope.ProviderEpoch, "modeRevision": scope.ModeRevision, "executionScope": chatScope})
	})
	mesh.POST("/messages", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		var request business.Request
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(400, gin.H{"code": "mesh.invalid_message", "message": err.Error()})
			return
		}
		if err := business.ValidateAttachments(request.Attachments); err != nil {
			c.JSON(400, gin.H{"code": "mesh.invalid_attachment", "message": err.Error()})
			return
		}
		request.SpaceID = actor.SpaceID.String()
		request.DeviceID = actor.DeviceID.String()
		request.CoreID = coreID
		if request.TargetDeviceID != "" && request.TargetDeviceID != request.DeviceID {
			c.JSON(403, gin.H{"code": "mesh.local_data_forbidden", "message": "会话属于设备本地数据，不能通过统筹中心读取或写入其他设备会话"})
			return
		}
		request.TargetDeviceID = request.DeviceID
		request.ResourceOwnerID = request.DeviceID
		request.RoleOwnerID = coreID
		if request.RequestID == "" {
			request.RequestID = uuid.NewString()
		}
		owner := interaction.EntryOwner{SpaceID: request.SpaceID, DeviceID: request.DeviceID, TargetDeviceID: request.TargetDeviceID, CoreID: request.CoreID}
		threadID := ""
		if services.ContinuityOwner != nil {
			var resolveErr error
			threadID, resolveErr = services.ContinuityOwner.Resolve(c.Request.Context(), owner, request.RoleID, request.ConversationID, request.PrimaryWorkspaceID, request.Message, "", request.RequestID, continuityOwnerRequestID(request.RequestID+"|continuity-resolve"))
			if resolveErr != nil {
				c.JSON(409, gin.H{"code": codeForOwnedRuntimeError(resolveErr), "message": resolveErr.Error()})
				return
			}
		}
		messageContext := ownedMessageContext(c.Request.Context(), threadID)
		streaming := strings.Contains(c.GetHeader("Accept"), "text/event-stream")
		var emit func(business.Event) error
		if streaming {
			var emitMu sync.Mutex
			var clientDisconnected atomic.Bool
			emit = func(event business.Event) error {
				if err := c.Request.Context().Err(); err != nil {
					clientDisconnected.Store(true)
				}
				if clientDisconnected.Load() {
					return nil
				}
				emitMu.Lock()
				defer emitMu.Unlock()
				c.Header("Cache-Control", "no-store")
				c.Header("X-Accel-Buffering", "no")
				c.SSEvent("message", event)
				c.Writer.Flush()
				return nil
			}
		}
		if request.Group != nil || len(request.Mentions) > 0 {
			if request.Group == nil {
				request.Group = &business.GroupMessageOptions{}
			}
			groupResponse, groupErr := services.OwnedBusiness.RunGroupEvents(messageContext, request, emit)
			if groupErr != nil {
				groupErr = contextualizeOwnedRuntimeError(groupErr, request)
				runtimeError := business.DescribeRuntimeError(groupErr)
				if streaming && c.Writer.Written() {
					eventType := "failed"
					if errors.Is(groupErr, business.ErrInterrupted) {
						eventType = "interrupted"
					}
					payload := meshRuntimeErrorPayload("mesh.group_failed", runtimeError, groupResponse)
					payload["type"] = eventType
					c.SSEvent("message", payload)
					c.Writer.Flush()
					return
				}
				status := http.StatusConflict
				if errors.Is(groupErr, coordination.ErrCapabilityGrant) {
					status = http.StatusForbidden
				}
				c.JSON(status, meshRuntimeErrorPayload("mesh.group_failed", runtimeError, groupResponse))
				return
			}
			if streaming {
				c.Header("Cache-Control", "no-store")
				c.SSEvent("message", gin.H{"type": "group.completed", "data": groupResponse})
				c.Writer.Flush()
				return
			}
			c.JSON(http.StatusOK, gin.H{"code": 200, "data": groupResponse})
			return
		}
		started := time.Now()
		response, err := services.OwnedBusiness.RunEvents(messageContext, request, emit)
		coordination.W7BMark("router.chatRun", started)
		if err == nil && response.Saved && services.ContinuityOwner != nil && threadID != "" {
			if observeErr := services.ContinuityOwner.Observe(context.WithoutCancel(c.Request.Context()), owner, response.Scope.RoleID, threadID, continuity.ObservePayload{Version: "v1", ThreadID: threadID, SpaceID: owner.SpaceID, CharacterID: response.Scope.RoleID, ConversationID: response.ConversationID, RequestID: response.RequestID, ExecutionID: response.ExecutionID, UserMessage: request.Message, AssistantReply: response.Text, Source: "owned"}); observeErr != nil {
				response.AddPostProcessingIssue("continuity", observeErr)
			}
		}
		var evolutionReceipt EvolutionIngressReceipt
		if err == nil && response.Saved && services.RSIRuntime != nil {
			userMessageID := ""
			if response.UserRevision > 0 && len(response.Evidence) > 0 {
				last := response.Evidence[len(response.Evidence)-1]
				if last.Kind == "message" && last.Revision == response.UserRevision {
					userMessageID = last.ID
				}
			}
			receipt, observeErr := services.RSIRuntime.observeChatTurnWithReceipt(context.WithoutCancel(c.Request.Context()), interaction.InteractionScope{SpaceID: owner.SpaceID, CharacterID: response.Scope.RoleID, ConversationID: response.ConversationID, ThreadID: threadID}, response.RequestID, response.TurnID, userMessageID, response.ExecutionID, request.Message, response.Text, nil, true)
			if observeErr != nil {
				response.AddPostProcessingIssue("rsi", observeErr)
			}
			evolutionReceipt = receipt
		}
		if err != nil {
			err = contextualizeOwnedRuntimeError(err, request)
			runtimeError := business.DescribeRuntimeError(err)
			if streaming && c.Writer.Written() {
				eventType := "failed"
				if errors.Is(err, business.ErrInterrupted) {
					eventType = "interrupted"
				}
				payload := meshRuntimeErrorPayload(codeForOwnedRuntimeError(err), runtimeError, response)
				payload["type"] = eventType
				c.SSEvent("message", payload)
				c.Writer.Flush()
				return
			}
			status := 503
			code := "mesh.business_unavailable"
			switch {
			case errors.Is(err, business.ErrInvalidRequest):
				status = 400
				code = "mesh.invalid_request"
			case errors.Is(err, business.ErrRequestInFlight):
				status = 409
				code = "mesh.request_in_progress"
			case errors.Is(err, coordination.ErrCapabilityGrant):
				status = 403
				code = "mesh.target_grant_required"
			case errors.Is(err, coordination.ErrRoleRequired), errors.Is(err, coordination.ErrRoleSelection):
				status = 409
				code = "mesh.role_required"
			case errors.Is(err, coordination.ErrScopeExpired):
				status = 409
				code = "mesh.scope_expired"
			case errors.Is(err, coordination.ErrResourceVersion):
				status = 409
				code = "mesh.owned_resource_version"
			case errors.Is(err, coordination.ErrWrongOwner):
				status = 403
				code = "mesh.wrong_owner"
			case errors.Is(err, business.ErrUncertainExecution):
				status = 409
				code = "mesh.execution_uncertain"
			case errors.Is(err, coordination.ErrRequestConflict):
				status = 409
				code = "mesh.request_conflict"
			}
			c.JSON(status, meshRuntimeErrorPayload(code, runtimeError, response))
			return
		}
		evolutionExtensions := meshBusinessEvolutionExtensions(evolutionReceipt)
		if streaming {
			c.Header("Cache-Control", "no-store")
			completed := gin.H{"type": "completed", "data": response}
			if evolutionExtensions != nil {
				completed["extensions"] = evolutionExtensions
			}
			c.SSEvent("message", completed)
			c.Writer.Flush()
			return
		}
		envelope := gin.H{"code": 200, "data": response, "msg": "操作成功"}
		if evolutionExtensions != nil {
			envelope["extensions"] = evolutionExtensions
		}
		c.JSON(200, envelope)
	})
}

func contextualizeOwnedRuntimeError(err error, request business.Request) error {
	if err == nil || !errors.Is(err, coordination.ErrWrongOwner) {
		return err
	}
	return fmt.Errorf(
		"设备专属数据归属校验失败: request=%q role=%q conversation=%q initiatorDevice=%q targetDevice=%q core=%q: %w",
		request.RequestID, request.RoleID, request.ConversationID, request.DeviceID, request.TargetDeviceID, request.CoreID, err,
	)
}

func codeForOwnedRuntimeError(err error) string {
	switch {
	case errors.Is(err, business.ErrInvalidRequest):
		return "mesh.invalid_request"
	case errors.Is(err, business.ErrRequestInFlight):
		return "mesh.request_in_progress"
	case errors.Is(err, coordination.ErrCapabilityGrant):
		return "mesh.target_grant_required"
	case errors.Is(err, coordination.ErrRoleRequired), errors.Is(err, coordination.ErrRoleSelection):
		return "mesh.role_required"
	case errors.Is(err, coordination.ErrScopeExpired):
		return "mesh.scope_expired"
	case errors.Is(err, coordination.ErrResourceVersion):
		return "mesh.owned_resource_version"
	case errors.Is(err, coordination.ErrWrongOwner):
		return "mesh.wrong_owner"
	case errors.Is(err, business.ErrUncertainExecution):
		return "mesh.execution_uncertain"
	case errors.Is(err, coordination.ErrRequestConflict):
		return "mesh.request_conflict"
	default:
		return "mesh.business_unavailable"
	}
}

func meshRuntimeErrorPayload(code string, runtimeError business.RuntimeError, data any) gin.H {
	payload := gin.H{
		"code":            code,
		"errorCode":       runtimeError.ErrorCode,
		"message":         runtimeError.Message,
		"userMessage":     runtimeError.UserMessage,
		"internalMessage": runtimeError.InternalMessage,
		"error":           runtimeError.Error,
		"detail":          runtimeError.Detail,
		"cause":           runtimeError.Cause,
		"rawError":        runtimeError.RawError,
		"stage":           runtimeError.Stage,
		"toolName":        runtimeError.ToolName,
		"provider":        runtimeError.Provider,
		"retryable":       runtimeError.Retryable,
	}
	if data != nil {
		payload["data"] = data
	}
	return payload
}

func ownedMessageContext(ctx context.Context, threadID string) context.Context {
	return business.WithIngress(
		context.WithoutCancel(ctx),
		business.Ingress{Source: "owned", Channel: "web", ThreadID: threadID},
	)
}

// meshBusinessEvolutionExtensions 把结构化进化回执挂到网页聊天响应的扩展字段。
// 该入口只接受本地 UI 会话或已配对设备凭证（security.AuthenticationMiddleware），
// 都属于直接用户，因此观察时 directUser 传 true；第三方渠道文字走 /api/channels/inbound。
// 回执只在真实提交了目标时出现（GoalID 非空），普通聊天不新增字段。
func meshBusinessEvolutionExtensions(receipt EvolutionIngressReceipt) gin.H {
	if strings.TrimSpace(receipt.GoalID) == "" {
		return nil
	}
	return gin.H{"evolutionReceipt": receipt}
}
