package coordination

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type Role struct {
	Avatar           string          `json:"avatar,omitempty"`
	Description      string          `json:"description,omitempty"`
	Disabled         bool            `json:"disabled,omitempty"`
	IsDefault        bool            `json:"isDefault,omitempty"`
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Revision         int64           `json:"revision"`
	Profile          json.RawMessage `json:"profile"`
	ModelConfigID    int             `json:"modelConfigId"`
	ReasoningEffort  string          `json:"reasoningEffort"`
	ReasoningEnabled int             `json:"reasoningEnabled"`
}

type DataQuery struct {
	Attachment                     *ChatAttachmentRead      `json:"attachment,omitempty"`
	AttachmentReference            *ChatAttachmentReference `json:"attachmentReference,omitempty"`
	IncludeDisabled                bool                     `json:"includeDisabled,omitempty"`
	ChatRuntime                    *OwnedChatRuntimeQuery   `json:"chatRuntime,omitempty"`
	GroupVisibilityStart           int64                    `json:"groupVisibilityStart,omitempty"`
	Management                     bool                     `json:"management,omitempty"`
	RuntimeTurns                   bool                     `json:"runtimeTurns,omitempty"`
	QueuedChats                    bool                     `json:"queuedChats,omitempty"`
	Vector                         []float32                `json:"vector,omitempty"`
	VectorModel                    string                   `json:"vectorModel,omitempty"`
	Cursor                         string                   `json:"cursor,omitempty"`
	HistoricalCursor               string                   `json:"historicalCursor,omitempty"`
	HistoricalListCursor           string                   `json:"historicalListCursor,omitempty"`
	ResourceKind                   string                   `json:"resourceKind,omitempty"`
	ResourceID                     string                   `json:"resourceId,omitempty"`
	RequestID                      string                   `json:"requestId,omitempty"`
	ConversationID                 string                   `json:"conversationId,omitempty"`
	Query                          string                   `json:"query,omitempty"`
	SearchQuery                    string                   `json:"searchQuery,omitempty"`
	Limit                          int                      `json:"limit,omitempty"`
	HistoricalRoleID               string                   `json:"historicalRoleId,omitempty"`
	ListConversations              bool                     `json:"listConversations,omitempty"`
	ConversationListFilter         ConversationListFilter   `json:"conversationListFilter,omitempty"`
	CoreReminderConversations      bool                     `json:"coreReminderConversations,omitempty"`
	SkipConversationSnapshot       bool                     `json:"-"`
	SkipHistoricalConversationList bool                     `json:"-"`
	GroupState                     *GroupState              `json:"-"`
	Role                           *Role                    `json:"role,omitempty"`
	SkipRelationshipTime           bool                     `json:"-"`
}

type RoleCatalogPort interface {
	ListOwnedRoleCatalog(context.Context, ExecutionScope, bool) ([]Role, error)
}

type OwnedChatRuntimeQuery struct {
	Message        string `json:"message,omitempty"`
	Source         string `json:"source,omitempty"`
	Channel        string `json:"channel,omitempty"`
	PeerID         string `json:"peerId,omitempty"`
	IsInternal     bool   `json:"isInternal,omitempty"`
	DeviceTimezone string `json:"deviceTimezone,omitempty"`
}

type ConversationListFilter struct {
	Archive   string `json:"archive,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	Channel   string `json:"channel,omitempty"`
}

func (f ConversationListFilter) Predicate() (string, []any) {
	predicate := ""
	var arguments []any
	archived := `(CASE json_type(CAST(body AS TEXT),'$.archived') WHEN 'true' THEN 1 WHEN 'false' THEN 0 ELSE COALESCE(json_extract(CAST(body AS TEXT),'$.archivedAt'),'')<>'' END)`
	switch f.Archive {
	case "active":
		predicate += " AND " + archived + "=0"
	case "archived":
		predicate += " AND " + archived + "=1"
	}
	if f.ProjectID != "" {
		predicate += ` AND json_extract(CAST(body AS TEXT),'$.projectId')=?`
		arguments = append(arguments, f.ProjectID)
	}
	if f.Channel != "" {
		predicate += ` AND (CASE
			WHEN trim(COALESCE(json_extract(CAST(body AS TEXT),'$.channel'),json_extract(CAST(body AS TEXT),'$.channelId'),json_extract(CAST(body AS TEXT),'$.body.channelId'),'')) NOT IN ('','web')
				THEN trim(COALESCE(json_extract(CAST(body AS TEXT),'$.channel'),json_extract(CAST(body AS TEXT),'$.channelId'),json_extract(CAST(body AS TEXT),'$.body.channelId'),''))
			WHEN resource_id GLOB 'conv-qq-personal-*' THEN 'qq_personal'
			WHEN resource_id GLOB 'conv-group-*' THEN 'qq'
			WHEN resource_id GLOB 'wechat-ipad860-*' OR instr(resource_id,'@im.wechat')>0 OR instr(resource_id,'@chatroom')>0 THEN 'wechat'
			ELSE 'web'
		END)=?`
		arguments = append(arguments, f.Channel)
	}
	return predicate, arguments
}

func NormalizeConversationSearch(value string) (string, error) {
	if len(value) > 256 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", errors.New("会话搜索内容无效或超过 256 字节")
	}
	return strings.ToLower(strings.TrimSpace(value)), nil
}

const OwnedConversationSearchPredicate = ` AND (instr(lower(COALESCE(json_extract(CAST(body AS TEXT),'$.title'),'')),?)>0 OR EXISTS (SELECT 1 FROM kernel_device_owned_resources AS matched WHERE matched.owner_id=kernel_device_owned_resources.owner_id AND matched.role_id=kernel_device_owned_resources.role_id AND matched.kind='message' AND matched.deleted=0 AND json_extract(CAST(matched.body AS TEXT),'$.conversationId')=kernel_device_owned_resources.resource_id AND instr(lower(COALESCE(json_extract(CAST(matched.body AS TEXT),'$.content'),'')),?)>0))`

type DataSnapshot struct {
	RuntimeContext map[string]json.RawMessage `json:"runtimeContext,omitempty"`
	NextCursors    map[string]string          `json:"nextCursors,omitempty"`
	Group          *GroupState                `json:"group,omitempty"`
	GroupRoles     map[string]string          `json:"groupRoles,omitempty"`
	OwnerID        string                     `json:"ownerId"`
	Role           Role                       `json:"role"`
	RecallEvidence []ResourceVersion          `json:"recallEvidence,omitempty"`
	Resources      []Resource                 `json:"resources"`
}

type DataPort interface {
	Roles(context.Context, ExecutionScope) ([]Role, error)
	Snapshot(context.Context, ExecutionScope, DataQuery) (DataSnapshot, error)
	Commit(context.Context, Commit) (Acknowledgement, error)
}

type RoleSnapshotPort interface {
	SnapshotWithRole(context.Context, ExecutionScope, DataQuery, Role) (DataSnapshot, error)
}

type HistoricalDataPort interface {
	HistoricalSnapshot(context.Context, ExecutionScope, DataQuery) (*DataSnapshot, error)
}

type HistoricalRole struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type HistoricalRolesPort interface {
	HistoricalRoles(context.Context, ExecutionScope) ([]HistoricalRole, error)
}

type HistoricalConversationPage struct {
	Conversations []json.RawMessage `json:"conversations"`
	NextCursor    string            `json:"nextCursor,omitempty"`
}

type HistoricalConversationPagePort interface {
	HistoricalConversationPage(context.Context, ExecutionScope, DataQuery) (HistoricalConversationPage, error)
}

type ResourcePort interface {
	Resource(context.Context, ExecutionScope, string, string) (*Resource, error)
}

func ResolveRole(requested string, available []Role) (Role, error) {
	ids := make([]string, len(available))
	for i, role := range available {
		if role.ID == "" || role.Revision < 0 || !json.Valid(role.Profile) {
			return Role{}, errors.New("角色来源返回了无效数据")
		}
		ids[i] = role.ID
	}
	id, err := SelectRole(requested, ids)
	if err != nil {
		return Role{}, err
	}
	for _, role := range available {
		if role.ID == id {
			return role, nil
		}
	}
	return Role{}, ErrRoleRequired
}

func ValidateSnapshot(scope ExecutionScope, snapshot DataSnapshot) error {
	if snapshot.OwnerID != scope.ResourceOwnerID {
		return fmt.Errorf("%w: snapshot owner=%q scope owner=%q", ErrWrongOwner, snapshot.OwnerID, scope.ResourceOwnerID)
	}
	if snapshot.Role.ID != scope.RoleID {
		return fmt.Errorf("%w: snapshot role=%q scope role=%q", ErrWrongOwner, snapshot.Role.ID, scope.RoleID)
	}
	if snapshot.Role.Revision != scope.RoleRevision {
		return fmt.Errorf("%w: snapshot role revision=%d scope role revision=%d", ErrWrongOwner, snapshot.Role.Revision, scope.RoleRevision)
	}
	if !json.Valid(snapshot.Role.Profile) {
		return fmt.Errorf("%w: snapshot role profile is invalid JSON", ErrWrongOwner)
	}
	if len(snapshot.Resources) > 4096 {
		return ErrPendingLimit
	}
	if len(snapshot.RecallEvidence) > 128 {
		return ErrPendingLimit
	}
	recallEvidence := map[string]bool{}
	for _, evidence := range snapshot.RecallEvidence {
		if evidence.Kind != "memory" || evidence.ID == "" || evidence.Revision < 1 {
			return fmt.Errorf("%w: invalid recall evidence kind=%q id=%q revision=%d", ErrWrongOwner, evidence.Kind, evidence.ID, evidence.Revision)
		}
		key := evidence.Kind + "/" + evidence.ID
		if recallEvidence[key] {
			return fmt.Errorf("%w: duplicate recall evidence %s", ErrWrongOwner, key)
		}
		recallEvidence[key] = true
	}
	if len(snapshot.RuntimeContext) > 10 {
		return ErrPendingLimit
	}
	for key, value := range snapshot.RuntimeContext {
		switch key {
		case "psyche", "relationship", "life", "needs", "unresolvedThreads", "temporal", "continuity", "beliefs", "memories", "promptExtensions":
		default:
			return fmt.Errorf("%w: invalid runtime context key %q", ErrWrongOwner, key)
		}
		if len(value) > 256<<10 || !json.Valid(value) {
			return ErrPendingLimit
		}
	}
	if len(snapshot.NextCursors) > 16 {
		return ErrPendingLimit
	}
	for kind, cursor := range snapshot.NextCursors {
		if !validKind(kind) || len(cursor) > 4096 {
			return fmt.Errorf("%w: invalid next cursor kind=%q length=%d", ErrWrongOwner, kind, len(cursor))
		}
	}
	seen := make(map[string]bool)
	for _, resource := range snapshot.Resources {
		key := resource.Kind + "/" + resource.ID
		validWorldbookRole := resource.Kind == "worldbook" && (resource.RoleID == scope.RoleID || resource.RoleID == GlobalWorldbookRole)
		validGlobalMemoryRole := !scope.MemoryViewAll && scope.MemoryRoleID != GlobalMemoryRole && resource.RoleID == GlobalMemoryRole && MemoryKind(resource.Kind)
		validGroupRole := snapshot.GroupRoles != nil && GroupConversationKind(resource.Kind) && snapshot.GroupRoles[GroupResourceConversationID(resource)] == resource.RoleID
		if resource.OwnerID != DataOwnerID(scope, resource.Kind) || resource.RoleID == "" || resource.RoleID != StorageRole(scope, resource.Kind) && !validWorldbookRole && !validGroupRole && !validGlobalMemoryRole && !(scope.MemoryViewAll && MemoryKind(resource.Kind)) || resource.Deleted || !validKind(resource.Kind) || resource.ID == "" || resource.Revision < 1 || !json.Valid(resource.Body) || seen[key] {
			return fmt.Errorf("%w: 无效上下文记录", ErrWrongOwner)
		}
		seen[key] = true
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	if len(encoded) > 4<<20 {
		return ErrPendingLimit
	}
	return nil
}

func ValidateRoleRevision(ctx context.Context, port DataPort, scope ExecutionScope) error {
	roles, err := port.Roles(ctx, scope)
	if err != nil {
		return err
	}
	role, err := ResolveRole(scope.RoleID, roles)
	if err != nil {
		return err
	}
	if role.Revision != scope.RoleRevision {
		return ErrScopeExpired
	}
	return nil
}

type SourceRoleExecutionGuard interface {
	WithSourceRole(context.Context, ExecutionScope, func() error) error
}
