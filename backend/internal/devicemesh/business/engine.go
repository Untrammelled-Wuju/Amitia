package business

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/conversationstream"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/memorypolicy"
	amitialog "log"
)

var ErrUncertainExecution = errors.New("上次执行的结果尚未确认，请查询结果后再继续，系统不会重复执行已发起的动作")

// ErrInvalidRequest marks caller supplied input that the service rejected.
// The HTTP layer answers these with 400 so clients do not treat a bad request
// as a transient outage and retry it.
var ErrInvalidRequest = errors.New("请求参数无效")

// ErrRequestInFlight reports a second delivery of a request that is still
// running. It is a conflict with the in-flight turn, not a service outage.
var ErrRequestInFlight = errors.New("当前请求正在执行")

var ErrMemoryDeleted = errors.New("该记忆已被删除，不能继续修改，请新建一条记忆")
var ErrInterrupted = errors.New("当前回复已主动停止")

type Request struct {
	queuedHash         string
	RetryRequestID     string                         `json:"retryRequestId,omitempty"`
	RecallEvidence     []coordination.ResourceVersion `json:"-"`
	MemoryView         string                         `json:"memoryView,omitempty"`
	Quote              *QuoteReference                `json:"quote,omitempty"`
	ExternalQuote      *ExternalQuote                 `json:"externalQuote,omitempty"`
	ConversationOrigin *ConversationOrigin            `json:"conversationOrigin,omitempty"`
	Attachments        []Attachment                   `json:"attachments,omitempty"`
	ExpectedScope      *coordination.ExecutionScope   `json:"expectedExecutionScope,omitempty"`
	Context            *ForwardedContext              `json:"context,omitempty"`
	Group              *GroupMessageOptions           `json:"group,omitempty"`
	Mentions           []GroupMention                 `json:"mentions,omitempty"`
	PreparedReply      *PreparedGroupReply            `json:"-"`
	ProjectID          string                         `json:"projectId,omitempty"`
	SpaceID            string                         `json:"-"`
	DeviceID           string                         `json:"-"`
	CoreID             string                         `json:"-"`
	ResourceOwnerID    string                         `json:"-"`
	RoleOwnerID        string                         `json:"-"`
	ProjectWorkspaces  []ProjectWorkspace             `json:"-"`
	PrimaryWorkspaceID string                         `json:"-"`
	TargetDeviceID     string                         `json:"targetDeviceId,omitempty"`
	RoleID             string                         `json:"characterId,omitempty"`
	HistoricalRoleID   string                         `json:"historicalRoleId,omitempty"`
	ConversationID     string                         `json:"conversationId,omitempty"`
	PermissionMode     string                         `json:"permissionMode,omitempty"`
	ModelConfigID      int                            `json:"modelConfigId,omitempty"`
	ReasoningEffort    string                         `json:"reasoningEffort,omitempty"`
	ReasoningEnabled   *bool                          `json:"reasoningEnabled,omitempty"`
	MessageStyle       string                         `json:"messageStyle,omitempty"`
	WorkingDirectory   string                         `json:"workingDirectory,omitempty"`
	RequestID          string                         `json:"requestId"`
	Message            string                         `json:"message"`
	SenderName         string                         `json:"senderName,omitempty"`
	SenderID           string                         `json:"senderId,omitempty"`
	MentionNames       []string                       `json:"mentionNames,omitempty"`
	ReplyExcerpt       string                         `json:"replyExcerpt,omitempty"`
	WorkerRole         string                         `json:"workerRole,omitempty"`
	FileURL            string                         `json:"fileUrl,omitempty"`
	FileName           string                         `json:"fileName,omitempty"`
}

type ContextMessage struct {
	ID      string `json:"id"`
	OwnerID string `json:"ownerId,omitempty"`
	Role    string `json:"role"`
	Content string `json:"content"`
	Status  string `json:"status,omitempty"`
}

type ForwardedContext struct {
	PreviousCoreID string           `json:"previousCoreId"`
	ConversationID string           `json:"conversationId"`
	Summary        string           `json:"summary,omitempty"`
	Messages       []ContextMessage `json:"messages"`
}

func validateForwardedContext(request Request) error {
	if request.Context == nil {
		return nil
	}
	context := request.Context
	if context.PreviousCoreID == "" || context.ConversationID == "" || context.ConversationID != request.ConversationID || len(context.Summary) > 64<<10 || len(context.Messages) > 128 || len(body(context)) > 1<<20 {
		return fmt.Errorf("%w: 传递的对话上下文无效或超过上限", ErrInvalidRequest)
	}
	seen := map[string]bool{}
	for _, message := range context.Messages {
		key := message.OwnerID + "\x00" + message.ID
		if message.ID == "" || len(message.ID) > 512 || len(message.OwnerID) > 512 || strings.ContainsRune(message.OwnerID, '\x00') || strings.ContainsRune(message.ID, '\x00') || seen[key] || (message.Role != "user" && message.Role != "assistant") || len(message.Content) > 128<<10 || message.Status == "sending" || message.Status == "failed" {
			return fmt.Errorf("%w: 传递的对话上下文包含无效消息", ErrInvalidRequest)
		}
		seen[key] = true
	}
	return nil
}

type Generation struct {
	StateEffects        json.RawMessage `json:"-"`
	CitationSnapshot    json.RawMessage `json:"citationSnapshot,omitempty"`
	ReasoningDurationMS int64           `json:"reasoningDurationMs,omitempty"`
	Suppressed          bool            `json:"suppressed,omitempty"`
	Outputs             json.RawMessage `json:"outputs,omitempty"`
	ForceVoice          bool            `json:"forceVoice,omitempty"`
	Text                string          `json:"reply"`
	Reasoning           string          `json:"reasoning,omitempty"`
	Tokens              int             `json:"tokens"`
	Partial             bool            `json:"-"`
	Round               int             `json:"-"`
}

type Event struct {
	Progress        json.RawMessage             `json:"progress,omitempty"`
	Task            *TaskEvent                  `json:"task,omitempty"`
	Type            string                      `json:"type"`
	ConversationID  string                      `json:"conversationId,omitempty"`
	Scope           coordination.ExecutionScope `json:"executionScope"`
	Text            string                      `json:"text,omitempty"`
	Reasoning       bool                        `json:"reasoning,omitempty"`
	GroupRoundID    string                      `json:"groupRoundId,omitempty"`
	DeliveryID      string                      `json:"deliveryId,omitempty"`
	ChildRequestID  string                      `json:"childRequestId,omitempty"`
	DeliveryIndex   int                         `json:"deliveryIndex,omitempty"`
	CharacterID     string                      `json:"characterId,omitempty"`
	CharacterName   string                      `json:"characterName,omitempty"`
	CharacterAvatar string                      `json:"characterAvatar,omitempty"`
	RoleOwnerID     string                      `json:"roleOwnerId,omitempty"`
	Round           int                         `json:"round,omitempty"`
}

type TaskEvent struct {
	CoordinationID string `json:"coordinationId"`
	Status         string `json:"status"`
}

type Inference struct {
	RecoveredRuntime    *conversationstream.ActiveTurnState                  `json:"-"`
	Preview             bool                                                 `json:"-"`
	Ingress             *Ingress                                             `json:"-"`
	RegisterCompletion  func(func(context.Context, Generation, error) error) `json:"-"`
	InternalWorker      bool
	ScheduledMessage    bool
	ConsolidateMemory   bool
	Quote               *ReviewedQuote
	Attachments         []Attachment
	AttachmentReader    coordination.ChatAttachmentReader
	AttachmentErrors    []string
	Context             *ForwardedContext
	Scope               coordination.ExecutionScope
	ConversationID      string
	ProjectID           string
	Workspaces          []ProjectWorkspace
	PrimaryWorkspaceID  string
	SandboxRoot         string
	SandboxAllowNetwork bool
	WorkingDirectory    string
	Snapshot            coordination.DataSnapshot
	HistoricalSnapshot  *coordination.DataSnapshot
	Emit                func(Event) error `json:"-"`
	PermissionMode      string
	ModelConfigID       int
	ReasoningEffort     string
	ReasoningEnabled    *bool
	MessageStyle        string
	Message             string
	Group               *GroupReplyContext
	PreparedReply       *PreparedGroupReply
	WorkerRole          string
	Round               int `json:"-"`
}

type DerivedMemory struct {
	SourceKind string          `json:"sourceKind,omitempty"`
	Kind       string          `json:"kind"`
	Key        string          `json:"key"`
	Body       json.RawMessage `json:"body"`
}

type Model interface {
	GenerateOwnedReply(context.Context, Inference) (Generation, error)
	ExtractOwnedMemory(context.Context, Inference, Generation) ([]DerivedMemory, error)
}

type OwnedStateMutator interface {
	OwnedStateMutations(context.Context, Inference, Generation) ([]coordination.Mutation, error)
}

type AudioModel interface {
	TranscribeOwnedAudio(context.Context, Inference, Attachment) (string, error)
}

type CommittedModel interface {
	OwnedReplyCommitted(context.Context, Inference, Generation, string) error
}

type SemanticModel interface {
	OwnedQueryVector(context.Context, string) ([]float32, string, error)
}

type Response struct {
	ConversationOrigin *ConversationOrigin            `json:"conversationOrigin,omitempty"`
	Transcription      string                         `json:"transcription,omitempty"`
	UserRevision       int64                          `json:"userRevision,omitempty"`
	Evidence           []coordination.ResourceVersion `json:"evidence,omitempty"`
	ConversationID     string                         `json:"conversationId"`
	RequestID          string                         `json:"requestId"`
	TurnID             string                         `json:"turnId"`
	ExecutionID        string                         `json:"executionId"`
	Scope              coordination.ExecutionScope    `json:"executionScope"`
	Generation
	Saved                bool            `json:"saved"`
	MemoryStatus         string          `json:"memoryStatus"`
	MemoryError          string          `json:"memoryError,omitempty"`
	Interrupted          bool            `json:"interrupted,omitempty"`
	GroupRoundID         string          `json:"groupRoundId,omitempty"`
	DeliveryID           string          `json:"deliveryId,omitempty"`
	CharacterName        string          `json:"characterName,omitempty"`
	CharacterAvatar      string          `json:"characterAvatar,omitempty"`
	PostProcessingIssues []ResponseIssue `json:"postProcessingIssues,omitempty"`
}

type ResponseIssue struct {
	Stage   string `json:"stage"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

func (e *Engine) beginRequest(ctx context.Context, request Request, roleID, requestID string) (context.Context, coordination.ExecutionScope, func(), error) {
	if request.ResourceOwnerID != "" || request.RoleOwnerID != "" {
		return e.coordination.BeginWithOwners(ctx, request.SpaceID, request.DeviceID, request.TargetDeviceID, request.CoreID, roleID, requestID, request.ResourceOwnerID, request.RoleOwnerID)
	}
	return e.coordination.Begin(ctx, request.SpaceID, request.DeviceID, request.TargetDeviceID, request.CoreID, roleID, requestID)
}

func (r *Response) AddPostProcessingIssue(stage string, err error) {
	if r == nil || err == nil {
		return
	}
	r.PostProcessingIssues = append(r.PostProcessingIssues, ResponseIssue{
		Stage:   stage,
		Message: err.Error(),
		Detail:  fmt.Sprintf("%+v", err),
	})
}

type checkpoint struct {
	Ingress        *Ingress                            `json:"ingress,omitempty"`
	Runtime        *conversationstream.ActiveTurnState `json:"runtime,omitempty"`
	Context        *ForwardedContext                   `json:"context,omitempty"`
	Error          *RuntimeError                       `json:"error,omitempty"`
	Hash           string                              `json:"hash"`
	Status         string                              `json:"status"`
	Response       *Response                           `json:"response,omitempty"`
	ConversationID string                              `json:"conversationId"`
	Scope          *coordination.ExecutionScope        `json:"scope,omitempty"`
}

type lane struct {
	gate  chan struct{}
	users int
}

type Engine struct {
	coordination    *coordination.Service
	data            coordination.DataPort
	model           Model
	mu              sync.Mutex
	lanes           map[string]*lane
	active          map[string]context.CancelCauseFunc
	continuitySlots chan struct{}
	continuityWork  func(context.Context, func() bool) error
	// memoryProviderDispatcher 是记忆图谱/时间线只读 Provider 的可选派发口。
	// 为 nil 时（默认）逐字走 Core Owner 内部实现。
	memoryProviderDispatcher MemoryProviderDispatcher
}

func (e *Engine) SetContinuityWork(work func(context.Context, func() bool) error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.continuityWork = work
}

func (e *Engine) ContinuityForegroundBusy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.active) > 0
}

func NewEngine(service *coordination.Service, data coordination.DataPort, model Model) *Engine {
	return &Engine{coordination: service, data: data, model: model, lanes: make(map[string]*lane), active: make(map[string]context.CancelCauseFunc), continuitySlots: make(chan struct{}, 4)}
}

func (e *Engine) ValidateWiring() error {
	if e == nil || e.coordination == nil || ownedDependencyMissing(e.data) || ownedDependencyMissing(e.model) {
		return errors.New("设备归属业务的协调、数据或计算端口未接通")
	}
	return nil
}

func (e *Engine) lockContext(ctx context.Context, key string) (func(), error) {
	e.mu.Lock()
	l := e.lanes[key]
	if l == nil {
		l = &lane{gate: make(chan struct{}, 1)}
		e.lanes[key] = l
	}
	l.users++
	e.mu.Unlock()
	select {
	case l.gate <- struct{}{}:
	case <-ctx.Done():
		e.mu.Lock()
		l.users--
		if l.users == 0 {
			delete(e.lanes, key)
		}
		e.mu.Unlock()
		return nil, context.Cause(ctx)
	}
	return func() {
		<-l.gate
		e.mu.Lock()
		l.users--
		if l.users == 0 {
			delete(e.lanes, key)
		}
		e.mu.Unlock()
	}, nil
}

func (e *Engine) lock(key string) func() {
	unlock, err := e.lockContext(context.Background(), key)
	if err != nil {
		panic(err)
	}
	return unlock
}

func body(value any) json.RawMessage { encoded, _ := json.Marshal(value); return encoded }

func (e *Engine) commit(ctx context.Context, commit coordination.Commit) (coordination.Acknowledgement, error) {
	if proof := coordination.CommitLease(ctx); proof != nil {
		if commit.LeaseProof == nil {
			commit.LeaseProof = proof
		} else if commit.LeaseProof.ContinuityID != proof.ContinuityID || commit.LeaseProof.LeaseID != proof.LeaseID || commit.LeaseProof.RequestID != proof.RequestID {
			return coordination.Acknowledgement{}, coordination.ErrRequestConflict
		}
	}
	dependencies, err := coordination.CommitDependencies(ctx)
	if err != nil {
		return coordination.Acknowledgement{}, err
	}
	for _, dependency := range dependencies {
		found := false
		for _, existing := range commit.Dependencies {
			if existing.Kind == dependency.Kind && existing.ID == dependency.ID {
				if existing.Revision != dependency.Revision {
					return coordination.Acknowledgement{}, coordination.ErrResourceVersion
				}
				found = true
				break
			}
		}
		if !found {
			commit.Dependencies = append(commit.Dependencies, dependency)
		}
	}
	return e.data.Commit(ctx, commit)
}

func version(snapshot coordination.DataSnapshot, kind, id string) int64 {
	for _, row := range snapshot.Resources {
		if row.Kind == kind && row.ID == id {
			return row.Revision
		}
	}
	return 0
}

func (e *Engine) submit(ctx context.Context, scope coordination.ExecutionScope, stage string, mutations []coordination.Mutation, dependencies ...coordination.ResourceVersion) error {
	copyScope := scope
	copyScope.RequestID = scope.RequestID + "|" + stage
	_, err := e.commit(ctx, coordination.Commit{Scope: copyScope, Mutations: mutations, Dependencies: dependencies})
	return err
}

func conversationProjectID(snapshot coordination.DataSnapshot, conversationID string) string {
	for _, row := range snapshot.Resources {
		if row.Kind != "conversation" || row.ID != conversationID {
			continue
		}
		var document struct {
			ProjectID string `json:"projectId"`
		}
		if json.Unmarshal(row.Body, &document) != nil {
			return ""
		}
		return strings.TrimSpace(document.ProjectID)
	}
	return ""
}

func ownedMessagePreview(content string) string {
	value := strings.Join(strings.Fields(strings.TrimSpace(content)), " ")
	runes := []rune(value)
	if len(runes) > 120 {
		return string(runes[:120]) + "…"
	}
	return value
}

func conversationWorkingDirectory(snapshot coordination.DataSnapshot, conversationID string) string {
	for _, row := range snapshot.Resources {
		if row.Kind != "conversation" || row.ID != conversationID {
			continue
		}
		var document struct {
			WorkingDirectory string `json:"workingDirectory"`
		}
		if json.Unmarshal(row.Body, &document) != nil {
			return ""
		}
		return strings.TrimSpace(document.WorkingDirectory)
	}
	return ""
}

func (e *Engine) resolveRunProject(ctx context.Context, scope coordination.ExecutionScope, request Request, snapshot coordination.DataSnapshot) (string, []ProjectWorkspace, string, error) {
	if worker, ok := ctx.Value(workerContextKey{}).(workerContext); ok {
		return "", append([]ProjectWorkspace(nil), worker.Workspaces...), worker.PrimaryID, nil
	}
	conversationProject := conversationProjectID(snapshot, request.ConversationID)
	projectID := strings.TrimSpace(request.ProjectID)
	if projectID == "" {
		projectID = conversationProject
	}
	if projectID == "" {
		return "", nil, "", nil
	}
	if conversationProject != "" && conversationProject != projectID {
		return "", nil, "", errors.New("现有对话不能移入或移出项目")
	}
	port, ok := e.data.(coordination.ResourcePort)
	if !ok {
		return "", nil, "", errors.New("数据来源不支持项目工作区解析")
	}
	resource, err := port.Resource(ctx, scope, "project", projectID)
	if err != nil {
		return "", nil, "", err
	}
	if resource == nil || resource.Deleted || resource.OwnerID != scope.ResourceOwnerID || resource.RoleID != scope.RoleID {
		return "", nil, "", coordination.ErrWrongOwner
	}
	var project Project
	if json.Unmarshal(resource.Body, &project) != nil || project.ID != projectID {
		return "", nil, "", errors.New("项目数据格式无效")
	}
	if project.HiddenAt != nil && conversationProject == "" {
		return "", nil, "", errors.New("项目已隐藏，不能创建新对话")
	}
	workspaces, primaryID, err := normalizeProjectWorkspaces(project.Workspaces, project.PrimaryWorkspaceID)
	if err != nil || !projectWorkspacesBelongToDevice(workspaces, scope.TargetDeviceID) {
		return "", nil, "", errors.New("项目工作区无效或不属于当前执行设备")
	}
	return projectID, workspaces, primaryID, nil
}

func (e *Engine) Run(ctx context.Context, request Request) (Response, error) {
	return e.RunEvents(ctx, request, nil)
}

func (e *Engine) Interrupt(space, device, request string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	cancel, exists := e.active[space+"\x00"+device+"\x00"+request]
	if exists {
		cancel(ErrInterrupted)
	}
	return exists
}

func (e *Engine) RunEvents(ctx context.Context, request Request, emit func(Event) error) (Response, error) {
	if request.ConversationID == "" {
		request.ConversationID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(request.SpaceID+"\x00"+request.DeviceID+"\x00"+request.RequestID)).String()
	}
	if request.TargetDeviceID == "" {
		request.TargetDeviceID = request.DeviceID
	}
	ctx, cancel := context.WithCancelCause(ctx)
	activeKey := request.SpaceID + "\x00" + request.DeviceID + "\x00" + request.RequestID
	e.mu.Lock()
	if _, exists := e.active[activeKey]; exists {
		e.mu.Unlock()
		cancel(nil)
		return Response{}, ErrRequestInFlight
	}
	e.active[activeKey] = cancel
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.active, activeKey)
		e.mu.Unlock()
		cancel(nil)
	}()
	unlock, err := e.lockContext(ctx, request.SpaceID+"\x00"+request.TargetDeviceID+"\x00"+request.ConversationID)
	if err != nil {
		return Response{}, err
	}
	defer unlock()
	if request.queuedHash != "" {
		if err := e.claimQueuedChat(ctx, request); err != nil {
			return Response{}, err
		}
	}
	return e.runEventsLocked(ctx, request, emit)
}

// validateInboundRequest normalises and checks everything the caller controls.
// Every rejection is wrapped in ErrInvalidRequest so transport layers can tell
// a bad request apart from a failing dependency.
func validateInboundRequest(request *Request) error {
	request.Message = strings.TrimSpace(request.Message)
	request.RequestID = strings.TrimSpace(request.RequestID)
	switch {
	case request.RequestID == "":
		return fmt.Errorf("%w: 请求编号为空", ErrInvalidRequest)
	case len(request.RequestID) > 128:
		return fmt.Errorf("%w: 请求编号长度 %d 超过上限 128", ErrInvalidRequest, len(request.RequestID))
	case request.Message == "":
		return fmt.Errorf("%w: 消息内容为空", ErrInvalidRequest)
	case len(request.Message) > 128<<10:
		return fmt.Errorf("%w: 消息内容长度 %d 超过上限 %d", ErrInvalidRequest, len(request.Message), 128<<10)
	}
	if err := validateForwardedContext(*request); err != nil {
		return err
	}
	return validateConversationSettings(*request)
}

func (e *Engine) runEventsLocked(ctx context.Context, request Request, emit func(Event) error) (finalResponse Response, finalErr error) {
	started := time.Now()
	defer func() { coordination.W7BMark("chat.runTotal", started) }()
	if e.coordination == nil || e.data == nil || e.model == nil {
		return Response{}, errors.New("业务服务尚未初始化")
	}
	if err := validateInboundRequest(&request); err != nil {
		return Response{}, err
	}
	if err := ValidateAttachments(request.Attachments); err != nil {
		return Response{}, err
	}
	if request.ConversationID == "" {
		request.ConversationID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(request.SpaceID+"\x00"+request.DeviceID+"\x00"+request.RequestID)).String()
	}
	if request.TargetDeviceID == "" {
		request.TargetDeviceID = request.DeviceID
	}
	ctx, scope, finish, err := e.beginRequest(ctx, request, request.RoleID, request.RequestID)
	if err != nil {
		return Response{}, fmt.Errorf("建立对话请求权限失败: %w", err)
	}
	defer finish()
	if err := e.coordination.RequireCapability(ctx, scope.SpaceID, scope.InitiatorDeviceID, scope.TargetDeviceID, "ai.chat"); err != nil {
		return Response{}, err
	}
	roles, err := e.data.Roles(ctx, scope)
	if err != nil {
		return Response{}, fmt.Errorf("读取对话角色失败: %w", err)
	}
	requestedRole := request.RoleID
	if requestedRole == "" {
		policy, err := e.coordination.Get(ctx, request.SpaceID, request.TargetDeviceID)
		if err != nil {
			return Response{}, err
		}
		requestedRole = policy.SelectedRole
	}
	role, err := coordination.ResolveRole(requestedRole, roles)
	if err != nil {
		return Response{}, err
	}
	scope.RoleID = role.ID
	scope.RoleRevision = role.Revision
	if err := coordination.ResolveMemoryScope(&scope, ""); err != nil {
		return Response{}, err
	}
	if request.ConversationID != "" {
		if port, ok := e.data.(coordination.GroupStatePort); ok {
			group, groupErr := port.GroupState(ctx, scope, request.ConversationID)
			if groupErr != nil {
				return Response{}, fmt.Errorf("读取当前对话分组失败: %w", groupErr)
			}
			if group.IsGroup() {
				scope.ConversationRoleID = group.ConversationRoleID
			}
		}
	}
	if request.ExpectedScope != nil && request.ExpectedScope.ContinuityRoleID != "" {
		if coordination.CommitLease(ctx) == nil {
			return Response{}, coordination.ErrWrongOwner
		}
		scope.ContinuityRoleID = request.ExpectedScope.ContinuityRoleID
	}
	if request.ExpectedScope != nil {
		expected := *request.ExpectedScope
		if expected.MemoryRoleID == "" {
			expected.MemoryRoleID = scope.MemoryRoleID
		}
		expected.RequestID, expected.TurnID, expected.ExecutionID = scope.RequestID, scope.TurnID, scope.ExecutionID
		if expected != scope {
			return Response{}, fmt.Errorf("对话预期范围已变化 expected=%+v current=%+v: %w", expected, scope, coordination.ErrScopeExpired)
		}
	}
	scope.TurnID = uuid.NewString()
	scope.ExecutionID = uuid.NewString()
	ctx = coordination.WithScope(ctx, scope)
	if err := e.validateChatAttachments(ctx, scope, request.Attachments); err != nil {
		return Response{}, err
	}
	conversationRoute, err := e.resolveRunConversationRoute(ctx, scope, request)
	if err != nil {
		return Response{}, fmt.Errorf("解析对话来源失败: %w", err)
	}
	quoteRequest := request
	request.ConversationID = conversationRoute.CurrentID
	dataQuery := coordination.DataQuery{RequestID: request.RequestID, ConversationID: request.ConversationID, Query: request.Message, Limit: 128}
	if scope.ConversationRoleID != "" {
		if port, ok := e.data.(coordination.GroupStatePort); ok {
			group, groupErr := port.GroupState(ctx, scope, request.ConversationID)
			if groupErr != nil {
				return Response{}, fmt.Errorf("读取对话可见范围失败: %w", groupErr)
			}
			if group.IsGroup() {
				dataQuery.GroupState = &group
				if member, found := group.ActiveMember(scope.RoleID); found {
					dataQuery.GroupVisibilityStart = member.HistoryStart
				}
			}
		}
	}
	dataQuery.ChatRuntime = &coordination.OwnedChatRuntimeQuery{Source: "manual", Channel: "web", Message: request.Message}
	if ingress, ok := IngressFromContext(ctx); ok {
		dataQuery.ChatRuntime = &coordination.OwnedChatRuntimeQuery{Source: ingress.Source, Channel: ingress.Channel, PeerID: ingress.PeerID, IsInternal: ingress.IsInternal, DeviceTimezone: ingress.DeviceTimezone, Message: request.Message}
	}
	if _, ok := ctx.Value(workerContextKey{}).(workerContext); ok {
		dataQuery.ChatRuntime.IsInternal = true
	}
	defer func() {
		port, ok := e.data.(coordination.OwnerPostCommitPort)
		if !ok {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := port.CommitOwnedChatEffects(cleanup, scope, coordination.OwnedChatEffectsRequest{ConversationID: request.ConversationID, RequestID: scope.RequestID, Abort: true}); err != nil && finalErr == nil {
			finalErr = fmt.Errorf("结束对话后处理失败: %w", err)
		}
	}()
	previousCheckpoint := false
	if port, ok := e.data.(coordination.ResourcePort); ok {
		resource, err := port.Resource(ctx, scope, "checkpoint", "turn/"+request.RequestID)
		if err != nil {
			return Response{}, fmt.Errorf("读取现有对话检查点失败: %w", err)
		}
		previousCheckpoint = resource != nil
	}
	hasAudio := false
	for _, attachment := range request.Attachments {
		hasAudio = hasAudio || attachment.Kind == "audio"
	}
	if model, ok := e.model.(SemanticModel); ok && !previousCheckpoint && !hasAudio {
		dataQuery.Vector, dataQuery.VectorModel, err = model.OwnedQueryVector(ctx, request.Message)
		if err != nil {
			return Response{}, err
		}
	}
	snapshot, err := e.data.Snapshot(ctx, scope, dataQuery)
	if err != nil {
		return Response{}, fmt.Errorf("读取对话上下文失败: %w", err)
	}
	coordination.W7BMark("chat.snapshot", started)
	if err := coordination.ValidateSnapshot(scope, snapshot); err != nil {
		return Response{}, err
	}
	if len(snapshot.RecallEvidence) == 0 && len(request.RecallEvidence) > 0 {
		snapshot.RecallEvidence = append([]coordination.ResourceVersion(nil), request.RecallEvidence...)
	}
	if request.PreparedReply != nil && request.PreparedReply.ContextSequence > 0 {
		resources := snapshot.Resources[:0]
		for _, resource := range snapshot.Resources {
			if resource.Kind == "message" {
				var message struct {
					ConversationID string `json:"conversationId"`
					Sequence       int64  `json:"sequence"`
				}
				if json.Unmarshal(resource.Body, &message) == nil && message.ConversationID == request.ConversationID && message.Sequence > request.PreparedReply.ContextSequence {
					continue
				}
			}
			resources = append(resources, resource)
		}
		snapshot.Resources = resources
	}
	var historicalSnapshot *coordination.DataSnapshot
	if port, ok := e.data.(coordination.HistoricalDataPort); ok && scope.Coordinated && conversationRoute.HistoricalID != "" {
		historicalQuery := dataQuery
		historicalQuery.ConversationID = conversationRoute.HistoricalID
		historicalQuery.HistoricalRoleID = request.HistoricalRoleID
		historicalSnapshot, err = port.HistoricalSnapshot(ctx, scope, historicalQuery)
		if err != nil {
			return Response{}, fmt.Errorf("读取历史对话快照失败: %w", err)
		}
	}
	filterHistoricalContinuationMirrors(conversationRoute, snapshot, historicalSnapshot)
	if err := rejectAmbiguousConversation(conversationRoute, snapshot, historicalSnapshot); err != nil {
		return Response{}, err
	}
	projectID, workspaces, primaryWorkspaceID, err := e.resolveRunProject(ctx, scope, request, snapshot)
	if err != nil {
		return Response{}, fmt.Errorf("解析对话项目失败: %w", err)
	}
	if ingress, ok := IngressFromContext(ctx); ok && strings.TrimSpace(ingress.SandboxRoot) != "" && strings.TrimSpace(ingress.SandboxWorkspaceID) != "" {
		workspaces = []ProjectWorkspace{{ID: ingress.SandboxWorkspaceID, DeviceID: scope.TargetDeviceID, Name: "渠道沙箱", Kind: "local", RootURI: ingress.SandboxRoot}}
		primaryWorkspaceID = ingress.SandboxWorkspaceID
	}
	request.ProjectID, request.ProjectWorkspaces, request.PrimaryWorkspaceID = projectID, workspaces, primaryWorkspaceID
	request.WorkingDirectory = strings.TrimSpace(request.WorkingDirectory)
	if request.WorkingDirectory == "" {
		request.WorkingDirectory = conversationWorkingDirectory(snapshot, request.ConversationID)
	}
	if len(request.WorkingDirectory) > 4096 || strings.ContainsAny(request.WorkingDirectory, "\x00\r\n") {
		return Response{}, errors.New("对话工作目录无效")
	}
	if err := resolveConversationSettings(&request, snapshot, role); err != nil {
		return Response{}, fmt.Errorf("解析对话设置失败: %w", err)
	}
	fingerprintData := map[string]any{"conversationId": request.ConversationID, "message": request.Message, "roleId": request.RoleID, "historicalRoleId": request.HistoricalRoleID, "targetDeviceId": request.TargetDeviceID, "context": request.Context, "projectId": projectID, "workspaces": workspaces, "primaryWorkspaceId": primaryWorkspaceID, "workingDirectory": request.WorkingDirectory}
	fingerprintData["conversationSettings"] = settingsFromRequest(request)
	fingerprintData["retryRequestId"] = request.RetryRequestID
	if request.PreparedReply != nil {
		fingerprintData["preparedReply"] = request.PreparedReply
	}
	if ingress, ok := IngressFromContext(ctx); ok {
		fingerprintData["ingress"] = ingress
	}
	if request.Quote != nil {
		fingerprintData["quote"] = request.Quote
	}
	if conversationRoute.Origin != nil {
		fingerprintData["conversationOrigin"] = conversationRoute.Origin
	}
	if len(request.Attachments) > 0 {
		fingerprintData["attachments"] = request.Attachments
	}
	digest := sha256.Sum256(body(fingerprintData))
	fingerprint := hex.EncodeToString(digest[:])
	location, firstRequest, err := e.coordination.RegisterRequest(ctx, scope, fingerprint, request.ConversationID, request.queuedHash)
	if err != nil {
		if errors.Is(err, coordination.ErrScopeExpired) && location.State == "started" {
			return Response{}, ErrUncertainExecution
		}
		return Response{}, fmt.Errorf("注册对话请求失败: %w", err)
	}
	checkpointID := "turn/" + request.RequestID
	for _, row := range snapshot.Resources {
		if row.Kind != "checkpoint" || row.ID != checkpointID {
			continue
		}
		var recorded checkpoint
		if err := json.Unmarshal(row.Body, &recorded); err != nil {
			return Response{}, err
		}
		if recorded.Hash != fingerprint {
			return Response{}, coordination.ErrRequestConflict
		}
		if recorded.Status == "completed" && recorded.Response != nil {
			if recorded.Response.MemoryStatus != "saved" && recorded.Response.MemoryStatus != "skipped" {
				message := request.Message
				if recorded.Response.Transcription != "" {
					message = recorded.Response.Transcription
				}
				inference := Inference{Context: request.Context, Scope: recorded.Response.Scope, ConversationID: request.ConversationID, ProjectID: projectID, Workspaces: workspaces, PrimaryWorkspaceID: primaryWorkspaceID, WorkingDirectory: request.WorkingDirectory, Snapshot: snapshot, HistoricalSnapshot: historicalSnapshot, PermissionMode: request.PermissionMode, Message: message}
				inference.Ingress = recorded.Ingress
				inference.SandboxRoot, inference.SandboxAllowNetwork = sandboxConstraintFromContext(ctx)
				return e.completeMemory(coordination.WithScope(ctx, recorded.Response.Scope), inference, fingerprint, *recorded.Response, row.Revision)
			}
			return *recorded.Response, nil
		}
		return Response{}, ErrUncertainExecution
	}
	if !firstRequest {
		return Response{}, ErrUncertainExecution
	}
	ingress, hasIngress := IngressFromContext(ctx)
	prepared := request.PreparedReply
	var quote *ReviewedQuote
	var quoteDependencies []coordination.ResourceVersion
	if prepared == nil {
		quote, quoteDependencies, err = e.reviewQuote(ctx, scope, quoteRequest, request.Quote)
		if err != nil {
			return Response{}, fmt.Errorf("核对引用消息失败: %w", err)
		}
	}
	if quote == nil && request.ExternalQuote != nil && strings.TrimSpace(request.ExternalQuote.Content) != "" {
		quote = &ReviewedQuote{MessageID: request.ExternalQuote.MessageID, SenderName: request.ExternalQuote.SenderName, Role: "user", Content: request.ExternalQuote.Content}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	conversation := map[string]any{"id": request.ConversationID, "conversationId": request.ConversationID, "title": request.Message, "characterId": role.ID, "createdAt": now, "ownerId": scope.ResourceOwnerID, "coreId": scope.CoreID}
	if hasIngress {
		if ingress.Channel != "" {
			conversation["channel"] = ingress.Channel
		}
		if ingress.Source != "" {
			conversation["source"] = ingress.Source
		}
		if ingress.PeerID != "" {
			conversation["peerId"] = ingress.PeerID
		}
		if ingress.PeerKind != "" {
			conversation["peerKind"] = ingress.PeerKind
		}
		if strings.TrimSpace(ingress.ConversationTitle) != "" {
			conversation["title"] = ingress.ConversationTitle
		}
	}
	if projectID != "" {
		conversation["projectId"] = projectID
	}
	conversation["lastMessagePreview"] = ownedMessagePreview(request.Message)
	conversation["lastMessageRole"] = "user"
	conversation["lastMessageType"] = "text"
	if request.WorkingDirectory != "" {
		conversation["workingDirectory"] = request.WorkingDirectory
	}
	if conversationRoute.Origin != nil {
		conversation["conversationOrigin"] = conversationRoute.Origin
	}
	for _, row := range snapshot.Resources {
		if row.Kind == "conversation" && row.ID == request.ConversationID {
			if err := json.Unmarshal(row.Body, &conversation); err != nil {
				return Response{}, err
			}
			break
		}
	}
	conversation["updatedAt"] = now
	if prepared == nil && (!hasIngress || !ingress.SuppressReplyPersistence) {
		conversation["lastMessagePreview"] = ownedMessagePreview(request.Message)
		conversation["lastMessage"] = ownedMessagePreview(request.Message)
		conversation["lastMessageRole"] = "user"
		conversation["lastMessageType"] = "text"
	}
	previousMessageSequence := conversation["lastMessageSequence"]
	userSequence := nextOwnedMessageSequence(snapshot, request.ConversationID)
	if prepared != nil {
		userSequence = prepared.UserSequence
	}
	var input []coordination.Mutation
	var userMutation *coordination.Mutation
	if prepared == nil {
		conversation["lastMessageSequence"] = userSequence + 1
		applyConversationSettings(conversation, request)
		input = []coordination.Mutation{
			{Kind: "conversation", ID: request.ConversationID, RoleID: coordination.StorageRole(scope, "conversation"), ExpectedRevision: version(snapshot, "conversation", request.ConversationID), Body: body(conversation)},
			{Kind: "message", ID: request.RequestID + "/user", RoleID: coordination.StorageRole(scope, "message"), Body: body(userMessageBody(request, role.ID, now, scope, quote, ingress))},
			{Kind: "checkpoint", ID: checkpointID, RoleID: role.ID, Body: body(checkpoint{Hash: fingerprint, Status: "running", ConversationID: request.ConversationID, Scope: &scope, Context: request.Context})},
		}
		var userDocument map[string]any
		if err := json.Unmarshal(input[1].Body, &userDocument); err != nil {
			return Response{}, err
		}
		userDocument["sequence"] = userSequence
		input[1].Body = body(userDocument)
		userMutation = &input[1]
	} else {
		input = []coordination.Mutation{{Kind: "checkpoint", ID: checkpointID, RoleID: role.ID, Body: body(checkpoint{Hash: fingerprint, Status: "running", ConversationID: request.ConversationID, Scope: &scope, Context: request.Context})}}
	}
	var storedIngress *Ingress
	if hasIngress {
		storedIngress = &ingress
	}
	input[len(input)-1].Body = body(checkpoint{Hash: fingerprint, Status: "running", ConversationID: request.ConversationID, Scope: &scope, Context: request.Context, Ingress: storedIngress})
	if hasIngress && ingress.SuppressReplyPersistence {
		if previousMessageSequence == nil {
			delete(conversation, "lastMessageSequence")
		} else {
			conversation["lastMessageSequence"] = previousMessageSequence
		}
		input[0].Body = body(conversation)
		input = append(input[:1], input[2:]...)
	}
	referenceMessageID := request.RequestID + "/user"
	if prepared == nil && len(request.Attachments) > 0 {
		if err := e.prepareChatAttachmentReferences(ctx, scope, request.Attachments, referenceMessageID); err != nil {
			return Response{}, err
		}
	}
	if err := e.submit(ctx, scope, "input", input, quoteDependencies...); err != nil {
		return Response{}, fmt.Errorf("输入尚未确认保存: %w", err)
	}
	if prepared == nil && len(request.Attachments) > 0 {
		if err := e.commitChatAttachmentReferences(context.WithoutCancel(ctx), scope, request.Attachments, referenceMessageID); err != nil {
			return Response{}, fmt.Errorf("输入已保存，但附件引用确认失败: %w", err)
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	activeKey := scope.SpaceID + "\x00" + scope.InitiatorDeviceID + "\x00" + scope.RequestID
	e.mu.Lock()
	e.active[activeKey] = cancel
	e.mu.Unlock()
	defer func() { e.mu.Lock(); delete(e.active, activeKey); e.mu.Unlock(); cancel(nil) }()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := coordination.ValidateCurrent(ctx); err != nil {
					cancel(err)
					return
				}
				if err := coordination.ValidateRoleRevision(ctx, e.data, scope); err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	emitCurrent := func(event Event) error {
		if err := coordination.ValidateCurrent(ctx); err != nil {
			return fmt.Errorf("对话事件当前权限校验失败: %w", err)
		}
		if err := e.coordination.Validate(ctx, scope); err != nil {
			return fmt.Errorf("对话事件范围校验失败: %w", err)
		}
		event.Scope = scope
		event.ConversationID = request.ConversationID
		if prepared != nil {
			event.GroupRoundID, event.DeliveryID, event.DeliveryIndex = prepared.GroupRoundID, prepared.DeliveryID, prepared.DeliveryIndex
			event.CharacterID, event.CharacterName, event.CharacterAvatar, event.RoleOwnerID = scope.RoleID, role.Name, role.Avatar, scope.RoleOwnerID
		}
		if err := publishRuntime(ctx, Inference{Scope: scope, ConversationID: request.ConversationID}, event); err != nil {
			return err
		}
		if event.Type == "tool-started" || event.Type == "tool-completed" || event.Type == "task" {
			if err := e.persistOwnedRuntime(ctx, scope, request.ConversationID, nil); err != nil {
				return err
			}
		}
		if emit != nil {
			return emit(event)
		}
		return nil
	}
	inferenceSnapshot := workerInferenceSnapshot(request.WorkerRole, snapshot)
	inferenceHistoricalSnapshot := workerHistoricalSnapshot(request.WorkerRole, historicalSnapshot)
	inference := Inference{Quote: quote, Attachments: request.Attachments, Context: request.Context, Scope: scope, ConversationID: request.ConversationID, ProjectID: projectID, Workspaces: workspaces, PrimaryWorkspaceID: primaryWorkspaceID, WorkingDirectory: request.WorkingDirectory, Snapshot: inferenceSnapshot, HistoricalSnapshot: inferenceHistoricalSnapshot, PermissionMode: request.PermissionMode, Message: request.Message, Emit: emitCurrent, WorkerRole: request.WorkerRole}
	inference.AttachmentReader, _ = e.data.(coordination.ChatAttachmentReader)
	inference.SandboxRoot, inference.SandboxAllowNetwork = sandboxConstraintFromContext(ctx)
	inference.PreparedReply = request.PreparedReply
	if prepared != nil && snapshot.Group != nil {
		sourceMember, _ := snapshot.Group.ActiveMember(scope.RoleID)
		mode := GroupModeStandard
		if request.Group != nil && strings.TrimSpace(request.Group.Mode) != "" {
			mode = request.Group.Mode
		}
		inference.Group = &GroupReplyContext{State: *snapshot.Group, Delivery: GroupDelivery{DeliveryID: prepared.DeliveryID, GroupRoundID: prepared.GroupRoundID, ChildRequestID: request.RequestID, CharacterID: scope.RoleID, CharacterName: role.Name, RoleOwnerID: scope.RoleOwnerID, MemberID: sourceMember.MemberID, Source: "user", Status: GroupDeliveryRunning}, SourceMember: sourceMember, Mode: mode}
	}
	inference.ModelConfigID, inference.ReasoningEffort, inference.ReasoningEnabled = request.ModelConfigID, request.ReasoningEffort, request.ReasoningEnabled
	inference.MessageStyle = request.MessageStyle
	if request.RetryRequestID != "" {
		inference.RecoveredRuntime, err = e.loadOwnedRetryRuntime(ctx, scope, request)
		if err != nil {
			return Response{}, err
		}
	}
	if ingress, ok := IngressFromContext(ctx); ok {
		inference.Ingress = &ingress
	}
	finishRuntime, err := beginRuntime(ctx, inference, cancel)
	if err != nil {
		return Response{}, err
	}
	defer finishRuntime()
	defer func() {
		status, eventType := "completed", "turn.completed"
		if finalErr != nil || finalResponse.Interrupted || !finalResponse.Saved {
			status, eventType = "failed", "turn.failed"
			if errors.Is(finalErr, ErrInterrupted) {
				status, eventType = "interrupted", "turn.interrupted"
			}
		}
		payload := map[string]any{"saved": finalResponse.Saved}
		if finalErr != nil {
			runtimeError := DescribeRuntimeError(finalErr)
			payload["errorCode"] = runtimeError.ErrorCode
			payload["userMessage"] = runtimeError.UserMessage
			payload["internalMessage"] = runtimeError.InternalMessage
			payload["message"] = runtimeError.Message
			payload["error"] = runtimeError.Error
			payload["detail"] = runtimeError.Detail
			payload["cause"] = runtimeError.Cause
			payload["rawError"] = runtimeError.RawError
			payload["retryable"] = runtimeError.Retryable
			payload["stage"] = runtimeError.Stage
			if runtimeError.ToolName != "" {
				payload["toolName"] = runtimeError.ToolName
			}
			if runtimeError.Provider != "" {
				payload["provider"] = runtimeError.Provider
			}
		}
		if finalErr == nil && finalResponse.Interrupted {
			runtimeError := DescribeRuntimeError(ErrInterrupted)
			payload["errorCode"] = runtimeError.ErrorCode
			payload["userMessage"] = runtimeError.UserMessage
			payload["internalMessage"] = runtimeError.InternalMessage
			payload["message"] = runtimeError.Message
			payload["error"] = runtimeError.Error
			payload["detail"] = runtimeError.Detail
			payload["cause"] = runtimeError.Cause
			payload["rawError"] = runtimeError.RawError
			payload["retryable"] = runtimeError.Retryable
			payload["stage"] = runtimeError.Stage
		}
		messageID := ""
		if finalResponse.Saved && !inference.InternalWorker && !(inference.Ingress != nil && inference.Ingress.IsInternal) {
			messageID = request.RequestID + "/assistant"
			payload["spaceId"] = scope.SpaceID
			payload["conversationId"] = request.ConversationID
			payload["characterId"] = scope.RoleID
			payload["characterName"] = role.Name
			payload["content"] = finalResponse.Text
			if inference.Ingress != nil {
				payload["source"] = inference.Ingress.Source
			}
		}
		if _, err := ownedRuntimeManager.Publish(context.WithoutCancel(ctx), conversationstream.AgentUIEvent{ConversationID: RuntimeKey(scope, request.ConversationID), RequestID: scope.RequestID, TurnID: scope.TurnID, ExecutionID: scope.ExecutionID, MessageID: messageID, Type: eventType, Status: status, Payload: payload}, false); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
		saveContext, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer saveCancel()
		if err := e.persistOwnedRuntime(saveContext, scope, request.ConversationID, finalErr); err != nil {
			finalErr = errors.Join(finalErr, err)
		}
	}()
	_, inference.InternalWorker = ctx.Value(workerContextKey{}).(workerContext)
	var completeTurn func(context.Context, Generation, error) error
	inference.RegisterCompletion = func(finish func(context.Context, Generation, error) error) { completeTurn = finish }
	defer func() {
		if completeTurn == nil {
			return
		}
		cause := finalErr
		if current := context.Cause(ctx); current != nil {
			cause = current
		}
		if cause == nil && (!finalResponse.Saved || finalResponse.Interrupted) {
			cause = ErrInterrupted
		}
		finishContext, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer finishCancel()
		if err := completeTurn(finishContext, finalResponse.Generation, cause); err != nil && finalErr == nil {
			finalErr = fmt.Errorf("完成对话回合失败: %w", err)
		}
	}()
	if err := emitCurrent(Event{Type: "started"}); err != nil {
		cancel(err)
	}
	var transcription string
	var userRevision int64
	if prepared != nil {
		userRevision = prepared.UserMessageRevision
	} else if !hasIngress || !ingress.SuppressReplyPersistence {
		transcription, userRevision, err = e.transcribeAudio(ctx, &inference, *userMutation)
	}
	var generation Generation
	coordination.W7BMark("chat.beforeModel", started)
	if err == nil {
		generation, err = e.model.GenerateOwnedReply(ctx, inference)
	}
	coordination.W7BMark("chat.afterModel", started)
	if err != nil {
		if ctx.Err() != nil {
			cause := context.Cause(ctx)
			if cause == nil {
				cause = ctx.Err()
			}
			interrupted := errors.Is(cause, ErrInterrupted)
			memoryStatus := "failed"
			if interrupted {
				memoryStatus = "interrupted"
			}
			response := Response{ConversationID: request.ConversationID, RequestID: request.RequestID, TurnID: scope.TurnID, ExecutionID: scope.ExecutionID, Scope: scope, Interrupted: true, MemoryStatus: memoryStatus}
			if generation.Partial {
				response.Generation = generation
			}
			if port, ok := e.data.(coordination.InterruptionPort); ok && ctx.Value(realtimeContextKey{}) != true {
				saveContext, saveCancel := context.WithTimeout(context.Background(), 5*time.Second)
				reason := cause.Error()
				saveErr := port.SaveInterrupted(saveContext, coordination.InterruptedReply{Scope: scope, ConversationID: request.ConversationID, Text: response.Text, Reasoning: response.Reasoning, Reason: reason})
				saveCancel()
				response.Saved = saveErr == nil
				if saveErr != nil {
					return response, errors.Join(cause, saveErr)
				}
			}
			if interrupted {
				return response, cause
			}
			return response, fmt.Errorf("对话执行期间权限校验失败: %w", cause)
		}
		return Response{}, fmt.Errorf("模型生成对话回复失败: %w", err)
	}
	if generation.Reasoning != "" {
		if err := emitCurrent(Event{Type: "reasoning-completed", Round: generation.Round}); err != nil {
			return Response{}, err
		}
	}
	if err := emitCurrent(Event{Type: "output-completed", Round: generation.Round}); err != nil {
		return Response{}, err
	}
	if err := e.coordination.Validate(ctx, scope); err != nil {
		return Response{}, fmt.Errorf("生成结果提交前权限校验失败: %w", err)
	}
	if err := coordination.ValidateRoleRevision(ctx, e.data, scope); err != nil {
		return Response{}, fmt.Errorf("生成结果提交前角色校验失败: %w", err)
	}
	var stateMutations []coordination.Mutation
	if mutator, ok := e.model.(OwnedStateMutator); ok && !generation.Suppressed && (!hasIngress || !ingress.SuppressReplyPersistence) {
		stateMutations, err = mutator.OwnedStateMutations(ctx, inference, generation)
		if err != nil {
			return Response{}, fmt.Errorf("角色运行状态尚未确认保存: %w", err)
		}
	}
	if len(generation.CitationSnapshot) == 0 || strings.TrimSpace(string(generation.CitationSnapshot)) == "null" {
		generation.CitationSnapshot = json.RawMessage("[]")
	}
	response := Response{Transcription: transcription, UserRevision: userRevision, ConversationID: request.ConversationID, RequestID: request.RequestID, TurnID: scope.TurnID, ExecutionID: scope.ExecutionID, Scope: scope, Generation: generation, Saved: true, MemoryStatus: "pending"}
	if generation.Suppressed || hasIngress && ingress.SuppressReplyPersistence {
		response.MemoryStatus = "skipped"
	}
	response.ConversationOrigin = conversationRoute.Origin
	for _, resource := range inference.Snapshot.Resources {
		if resource.Kind == "message" && (prepared == nil || resource.ID != prepared.UserMessageID) {
			response.Evidence = append(response.Evidence, coordination.ResourceVersion{Kind: "message", ID: resource.ID, Revision: resource.Revision})
		}
	}
	if prepared != nil {
		response.Evidence = append(response.Evidence, coordination.ResourceVersion{Kind: "message", ID: prepared.UserMessageID, Revision: userRevision})
		response.GroupRoundID, response.DeliveryID, response.CharacterName, response.CharacterAvatar = prepared.GroupRoundID, prepared.DeliveryID, role.Name, role.Avatar
	} else if !hasIngress || !ingress.SuppressReplyPersistence {
		response.Evidence = append(response.Evidence, coordination.ResourceVersion{Kind: "message", ID: request.RequestID + "/user", Revision: userRevision})
	}
	checkpointRuntime := ownedRuntimeManager.RuntimeSnapshot(RuntimeKey(scope, request.ConversationID)).ActiveTurn
	if checkpointRuntime != nil {
		copied := *checkpointRuntime
		switch {
		case response.Interrupted:
			copied.Status = "interrupted"
		case response.Saved:
			copied.Status = "completed"
		}
		checkpointRuntime = &copied
	}
	output := []coordination.Mutation{
		{Kind: "message", ID: request.RequestID + "/assistant", RoleID: coordination.StorageRole(scope, "message"), Body: body(map[string]any{"id": request.RequestID + "/assistant", "conversationId": request.ConversationID, "characterId": role.ID, "characterName": role.Name, "characterAvatar": role.Avatar, "roleOwnerId": scope.RoleOwnerID, "senderType": "character", "role": "assistant", "content": generation.Text, "reasoningContent": generation.Reasoning, "tokens": generation.Tokens, "outputs": generation.Outputs, "forceVoice": generation.ForceVoice, "requestId": request.RequestID, "groupRoundId": func() string {
			if prepared != nil {
				return prepared.GroupRoundID
			}
			return ""
		}(), "deliveryId": func() string {
			if prepared != nil {
				return prepared.DeliveryID
			}
			return ""
		}(), "createdAt": time.Now().UTC().Format(time.RFC3339Nano), "executionScope": scope})},
		{Kind: "checkpoint", ID: checkpointID, RoleID: role.ID, ExpectedRevision: coordination.RevisionCurrent, Body: body(checkpoint{Hash: fingerprint, Status: "completed", ConversationID: request.ConversationID, Response: &response, Context: request.Context, Runtime: checkpointRuntime})},
	}
	output[1].Body = body(checkpoint{Hash: fingerprint, Status: "completed", ConversationID: request.ConversationID, Response: &response, Context: request.Context, Runtime: checkpointRuntime, Ingress: storedIngress})
	var assistantDocument map[string]any
	if err := json.Unmarshal(output[0].Body, &assistantDocument); err != nil {
		return response, err
	}
	assistantSequence := userSequence + 1
	var conversationRevision int64
	var unlockGroupReply func()
	if prepared != nil {
		unlockGroupReply = e.lock("group-reply-save\x00" + scope.SpaceID + "\x00" + scope.ResourceOwnerID + "\x00" + request.ConversationID)
		defer func() {
			if unlockGroupReply != nil {
				unlockGroupReply()
			}
		}()
		conversation, conversationRevision, err = e.ownedConversationForReply(ctx, scope, request.ConversationID, conversation, version(snapshot, "conversation", request.ConversationID))
		if err != nil {
			return response, err
		}
		assistantSequence = ownedConversationSequence(conversation) + 1
		conversation["lastMessageSequence"] = assistantSequence
		conversation["lastMessagePreview"] = ownedMessagePreview(generation.Text)
		conversation["lastMessage"] = ownedMessagePreview(generation.Text)
		conversation["lastMessageRole"] = "assistant"
		conversation["lastMessageType"] = "text"
		conversation["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		output = append(output, coordination.Mutation{Kind: "conversation", ID: request.ConversationID, RoleID: coordination.StorageRole(scope, "conversation"), ExpectedRevision: conversationRevision, Body: body(conversation)})
	} else if !generation.Suppressed && (!hasIngress || !ingress.SuppressReplyPersistence) {
		conversation, conversationRevision, err = e.ownedConversationForReply(ctx, scope, request.ConversationID, conversation, version(snapshot, "conversation", request.ConversationID))
		if err != nil {
			return response, err
		}
		if ownedConversationSequence(conversation) <= assistantSequence {
			conversation["lastMessageSequence"] = assistantSequence
			conversation["lastMessagePreview"] = ownedMessagePreview(generation.Text)
			conversation["lastMessage"] = ownedMessagePreview(generation.Text)
			conversation["lastMessageRole"] = "assistant"
			conversation["lastMessageType"] = "text"
			conversation["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
			output = append(output, coordination.Mutation{Kind: "conversation", ID: request.ConversationID, RoleID: coordination.StorageRole(scope, "conversation"), ExpectedRevision: conversationRevision, Body: body(conversation)})
		}
	}
	assistantDocument["sequence"], assistantDocument["reasoningDurationMs"] = assistantSequence, generation.ReasoningDurationMS
	if prepared != nil {
		assistantDocument["deliveryIndex"] = prepared.DeliveryIndex
	}
	if len(generation.CitationSnapshot) == 0 {
		assistantDocument["citationSnapshot"] = json.RawMessage("[]")
	} else {
		assistantDocument["citationSnapshot"] = generation.CitationSnapshot
	}
	output[0].Body = body(assistantDocument)
	if generation.Suppressed || hasIngress && ingress.SuppressReplyPersistence {
		output = output[1:]
	}
	output = append(output, stateMutations...)
	if hasIngress && !generation.Suppressed && !ingress.SuppressReplyPersistence && ingress.Channel != "" && ingress.Channel != "web" && ingress.Channel != "voice" && ingress.Channel != "device-mesh" && ingress.PeerID != "" {
		pending := coordination.PendingChannelDelivery{Pending: true, Scope: scope, Request: coordination.ChannelDeliveryRequest{ConversationID: request.ConversationID, RequestID: scope.RequestID, Channel: ingress.Channel, PeerID: ingress.PeerID, Text: generation.Text, Outputs: generation.Outputs}}
		output = append(output, coordination.Mutation{Kind: "checkpoint", ID: "channel-delivery/" + scope.RequestID, RoleID: scope.RoleID, Body: body(pending)})
	}
	if err := e.submit(ctx, scope, "reply", output, response.Evidence...); err != nil {
		response.Saved = false
		return response, fmt.Errorf("回复尚未确认保存: %w", err)
	}
	if unlockGroupReply != nil {
		unlockGroupReply()
		unlockGroupReply = nil
	}
	checkpointRevision, err := e.ownedCheckpointRevision(ctx, scope)
	memoryReady := err == nil
	if err != nil {
		response.AddPostProcessingIssue("checkpoint_revision", err)
	}
	if err := e.coordination.CompleteRequest(ctx, scope); err != nil {
		response.AddPostProcessingIssue("request_completion", err)
	}
	if committed, ok := e.model.(CommittedModel); ok && !generation.Suppressed && (!hasIngress || !ingress.SuppressReplyPersistence) {
		if err := committed.OwnedReplyCommitted(ctx, inference, generation, request.RequestID+"/assistant"); err != nil {
			response.AddPostProcessingIssue("reply_postprocess", err)
		}
	}
	if generation.Suppressed || hasIngress && ingress.SuppressReplyPersistence {
		response.MemoryStatus = "skipped"
		return response, nil
	}
	if emit != nil {
		return response, nil
	}
	if memoryReady {
		response, err = e.completeMemory(ctx, inference, fingerprint, response, checkpointRevision)
		if err != nil {
			response.AddPostProcessingIssue("memory", err)
		}
	}
	if prepared == nil {
		if err := e.finishOwnedTitle(ctx, inference, generation); err != nil {
			response.AddPostProcessingIssue("title", err)
		}
	}
	return response, nil
}

func (e *Engine) ownedConversationForReply(ctx context.Context, scope coordination.ExecutionScope, conversationID string, fallback map[string]any, fallbackRevision int64) (map[string]any, int64, error) {
	port, ok := e.data.(coordination.ResourcePort)
	if !ok {
		return nil, 0, errors.New("Owner 会话资源端口未接通")
	}
	resource, err := port.Resource(ctx, scope, "conversation", conversationID)
	if err != nil {
		return nil, 0, err
	}
	if resource == nil || resource.Deleted {
		return fallback, fallbackRevision, nil
	}
	document := map[string]any{}
	if err := json.Unmarshal(resource.Body, &document); err != nil {
		return nil, 0, err
	}
	return document, resource.Revision, nil
}

func ownedConversationSequence(document map[string]any) int64 {
	switch value := document["lastMessageSequence"].(type) {
	case int:
		return int64(value)
	case int64:
		return value
	case float64:
		return int64(value)
	case json.Number:
		number, _ := value.Int64()
		return number
	default:
		return 0
	}
}

func (e *Engine) completeMemory(ctx context.Context, inference Inference, fingerprint string, response Response, checkpointRevision int64) (Response, error) {
	ctx = context.WithValue(ctx, forwardedMemoryContextKey{}, inference.Context)
	if inference.Ingress != nil {
		ctx = WithIngress(ctx, *inference.Ingress)
	}
	scope := inference.Scope
	if err := e.coordination.Validate(ctx, scope); err != nil {
		return response, fmt.Errorf("回复保存后权限校验失败: %w", err)
	}
	if err := coordination.ValidateRoleRevision(ctx, e.data, scope); err != nil {
		return response, fmt.Errorf("回复保存后角色校验失败: %w", err)
	}
	if err := e.finishOwnedEffects(ctx, inference, response.Generation); err != nil {
		return response, fmt.Errorf("回复已保存，Owner后处理失败: %w", err)
	}
	var planned *coordination.Commit
	for _, resource := range inference.Snapshot.Resources {
		if resource.Kind == "checkpoint" && resource.ID == "memory/"+scope.RequestID {
			var commit coordination.Commit
			if err := json.Unmarshal(resource.Body, &commit); err != nil {
				return response, err
			}
			if commit.Scope != memoryScope(scope) {
				return response, coordination.ErrRequestConflict
			}
			planned = &commit
			break
		}
	}
	if planned != nil {
		if _, err := e.commit(ctx, *planned); err != nil {
			response.MemoryStatus, response.MemoryError = memoryFailureStatus(err), err.Error()
			return e.recordMemoryStatus(ctx, scope, fingerprint, response, checkpointRevision)
		}
		response.MemoryStatus, response.MemoryError = "saved", ""
		return e.recordMemoryStatus(ctx, scope, fingerprint, response, checkpointRevision, true)
	}
	derived, err := e.model.ExtractOwnedMemory(ctx, inference, response.Generation)
	if err != nil {
		response.MemoryStatus = "failed"
		response.MemoryError = err.Error()
		return e.recordMemoryStatus(ctx, scope, fingerprint, response, checkpointRevision)
	}
	if err := e.coordination.Validate(ctx, scope); err != nil {
		return response, fmt.Errorf("后处理提交前权限校验失败: %w", err)
	}
	plannedScope := memoryScope(scope)
	mutations, err := e.prepareMemoryMutations(ctx, plannedScope, response.ConversationID, modelMemoryDerived(derived), &inference.Snapshot)
	if err != nil {
		response.MemoryStatus = "failed"
		if memoryFailureStatus(err) == "paused" {
			response.MemoryStatus = "paused"
		}
		response.MemoryError = fmt.Errorf("准备记忆写入失败: %w", err).Error()
		return e.recordMemoryStatus(ctx, scope, fingerprint, response, checkpointRevision)
	}
	recalled := snapshotForRecallEvidence(inference.Snapshot, inference.Snapshot.RecallEvidence)
	mutations = reinforceMemoryMutations(mutations, recalled, plannedScope, time.Now())
	if len(mutations) > 0 {
		var dependencies []coordination.ResourceVersion
		if plannedScope.ResourceOwnerID == scope.ResourceOwnerID {
			dependencies = append(dependencies, response.Evidence...)
		}
		for _, resource := range inference.Snapshot.Resources {
			switch resource.Kind {
			case "memory", "fact", "vector", "graph", "profile", "episodic", "working", "summary":
				if resource.OwnerID == plannedScope.ResourceOwnerID {
					dependencies = append(dependencies, coordination.ResourceVersion{Kind: resource.Kind, ID: resource.ID, Revision: resource.Revision})
				}
			}
		}
		planned = &coordination.Commit{Scope: plannedScope, Mutations: mutations, Dependencies: dependencies}
		if proof := coordination.CommitLease(ctx); proof != nil {
			proof.AllowCompleted = true
			planned.LeaseProof = proof
		}
		leaseDependencies, err := coordination.CommitDependencies(ctx)
		if err != nil {
			return response, err
		}
		planned.Dependencies = append(planned.Dependencies, leaseDependencies...)
		plan := coordination.Mutation{Kind: "checkpoint", ID: "memory/" + scope.RequestID, RoleID: scope.RoleID, Body: body(planned)}
		if err := e.submit(ctx, scope, "memory-plan", []coordination.Mutation{plan}); err != nil {
			response.MemoryStatus, response.MemoryError = "pending", err.Error()
			return e.recordMemoryStatus(ctx, scope, fingerprint, response, checkpointRevision)
		}
		if _, err := e.commit(ctx, *planned); err != nil {
			response.MemoryStatus = memoryFailureStatus(err)
			response.MemoryError = fmt.Errorf("提交记忆写入失败: %w", err).Error()
			return e.recordMemoryStatus(ctx, scope, fingerprint, response, checkpointRevision)
		}
	}
	response.MemoryStatus = "saved"
	response.MemoryError = ""
	return e.recordMemoryStatus(ctx, scope, fingerprint, response, checkpointRevision, len(mutations) > 0)
}

func memoryFailureStatus(err error) string {
	if errors.Is(err, coordination.ErrResourceVersion) || errors.Is(err, coordination.ErrScopeExpired) || errors.Is(err, coordination.ErrRoleRequired) || errors.Is(err, coordination.ErrWrongOwner) {
		return "paused"
	}
	return "pending"
}

func memoryScope(scope coordination.ExecutionScope) coordination.ExecutionScope {
	scope.RequestID += "|memory"
	if scope.Coordinated && scope.RoleOwnerID == scope.CoreID {
		scope.ResourceOwnerID = scope.CoreID
		scope.RoleOwnerID = scope.CoreID
	}
	return scope
}

func (e *Engine) recordMemoryStatus(ctx context.Context, scope coordination.ExecutionScope, fingerprint string, response Response, checkpointRevision int64, completePlan ...bool) (Response, error) {
	forwarded, _ := ctx.Value(forwardedMemoryContextKey{}).(*ForwardedContext)
	runtime, err := e.savedRuntime(ctx, scope, response.ConversationID)
	if err != nil {
		return response, err
	}
	var ingress *Ingress
	if current, ok := IngressFromContext(ctx); ok {
		ingress = &current
	}
	mutation := coordination.Mutation{Kind: "checkpoint", ID: "turn/" + scope.RequestID, RoleID: scope.RoleID, ExpectedRevision: checkpointRevision, Body: body(checkpoint{Hash: fingerprint, Status: "completed", ConversationID: response.ConversationID, Response: &response, Context: forwarded, Runtime: runtime, Ingress: ingress})}
	mutations := []coordination.Mutation{mutation}
	if len(completePlan) > 0 && completePlan[0] {
		mutations = append(mutations, coordination.Mutation{Kind: "checkpoint", ID: "memory/" + scope.RequestID, RoleID: scope.RoleID, ExpectedRevision: 1, Deleted: true, Body: json.RawMessage(`null`)})
	}
	if err := e.submit(ctx, scope, fmt.Sprintf("memory-status/%d", checkpointRevision), mutations); err != nil {
		return response, err
	}
	if response.MemoryStatus == "saved" {
		if err := e.coordination.FinishMemoryJob(ctx, scope); err != nil {
			return response, err
		}
	}
	return response, nil
}

func memoryMutations(scope coordination.ExecutionScope, conversation string, derived []DerivedMemory, snapshot coordination.DataSnapshot) ([]coordination.Mutation, error) {
	derived = partitionMemoryDerived(derived)
	if len(derived) > 160 {
		return nil, coordination.ErrPendingLimit
	}
	result := make([]coordination.Mutation, 0, len(derived)*2)
	seen := make(map[string]bool)
	sources := make(map[string]string)
	for _, item := range derived {
		if item.Kind != "fact" && item.Kind != "profile" && item.Kind != "episodic" {
			continue
		}
		if item.Key == "" || !json.Valid(item.Body) {
			return nil, errors.New("记忆计算结果无效")
		}
		var content map[string]json.RawMessage
		if json.Unmarshal(item.Body, &content) != nil || strings.TrimSpace(MemoryValue(content)) == "" {
			return nil, errors.New("记忆正文没有可用内容")
		}
		key := item.Kind + "/" + item.Key
		if sources[key] != "" {
			return nil, coordination.ErrRequestConflict
		}
		digest := sha256.Sum256([]byte(coordination.StorageRole(scope, "memory") + "\x00memory\x00" + key))
		id := hex.EncodeToString(digest[:16])
		sources[key] = id
		document := map[string]json.RawMessage{"conversationId": body(conversation), "key": body(item.Key), "kind": body(item.Kind), "content": item.Body, "executionScope": body(scope), "createdAt": body(time.Now().UTC().Format(time.RFC3339Nano)), "updatedAt": body(time.Now().UTC().Format(time.RFC3339Nano))}
		var metadata struct {
			RetentionLevel int    `json:"retentionLevel"`
			Pinned         bool   `json:"pinned"`
			Importance     int    `json:"importance"`
			MemoryType     string `json:"memoryType"`
			MemorySubtype  string `json:"memorySubtype"`
		}
		if err := json.Unmarshal(item.Body, &metadata); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
		state := memorypolicy.NewLifecycle(metadata.RetentionLevel, metadata.Pinned, metadata.Importance, time.Now())
		if metadata.RetentionLevel == 0 {
			state = memorypolicy.AssignLifecycleForKind(item.Kind, metadata.MemoryType, metadata.MemorySubtype, metadata.Importance, metadata.Pinned, time.Now())
		}
		for _, previous := range snapshot.Resources {
			if previous.Kind == "memory" && previous.ID == id {
				var old map[string]json.RawMessage
				if json.Unmarshal(previous.Body, &old) == nil {
					state = memorypolicy.ReadLifecycle(old, time.Now())
					for _, field := range []string{"allowContextUse", "allowProactiveMention", "expiresAt", "archivedAt", "createdAt"} {
						if value, found := old[field]; found {
							document[field] = value
						}
					}
				}
			}
		}
		if err := state.Validate(); err != nil {
			return nil, err
		}
		memorypolicy.WriteLifecycle(document, state)
		result = append(result, coordination.Mutation{Kind: "memory", ID: id, RoleID: coordination.StorageRole(scope, "memory"), ExpectedRevision: version(snapshot, "memory", id), Body: body(document)})
	}
	for _, item := range derived {
		if item.Key == "" || !json.Valid(item.Body) {
			return nil, errors.New("记忆计算结果无效")
		}
		switch item.Kind {
		case "working", "profile", "episodic", "fact", "vector", "graph", "summary":
		default:
			return nil, errors.New("记忆计算结果类型无效")
		}
		identityKey := item.Key
		if (item.Kind == "vector" || item.Kind == "graph") && item.SourceKind != "" && item.SourceKind != "fact" {
			identityKey = item.SourceKind + "\x00" + item.Key
		}
		digest := sha256.Sum256([]byte(coordination.StorageRole(scope, item.Kind) + "\x00" + item.Kind + "\x00" + identityKey))
		id := hex.EncodeToString(digest[:16])
		if item.Kind == "working" || item.Kind == "summary" {
			id = conversation + "/" + item.Kind
		}
		if seen[item.Kind+"/"+id] {
			return nil, coordination.ErrRequestConflict
		}
		seen[item.Kind+"/"+id] = true
		wrapped := body(map[string]any{"conversationId": conversation, "key": item.Key, "content": item.Body, "executionScope": scope})
		mutation := coordination.Mutation{Kind: item.Kind, ID: id, RoleID: coordination.StorageRole(scope, item.Kind), ExpectedRevision: version(snapshot, item.Kind, id), Body: wrapped}
		if item.Kind == "fact" || item.Kind == "profile" || item.Kind == "episodic" {
			mutation.SourceID = sources[item.Kind+"/"+item.Key]
		}
		if item.Kind == "vector" || item.Kind == "graph" {
			sourceKind := item.SourceKind
			if sourceKind == "" {
				sourceKind = "fact"
			}
			sourceID := sources[sourceKind+"/"+item.Key]
			if sourceID == "" {
				return nil, errors.New("向量或图谱必须引用本轮明确的记忆来源")
			}
			mutation.SourceID = sourceID
		}
		result = append(result, mutation)
	}
	return result, nil
}

func userMessageBody(request Request, roleID, now string, scope coordination.ExecutionScope, quote *ReviewedQuote, ingress Ingress) map[string]any {
	document := map[string]any{
		"id":             request.RequestID + "/user",
		"conversationId": request.ConversationID,
		"characterId":    roleID,
		"role":           "user",
		"senderType":     "user",
		"content":        request.Message,
		"requestId":      request.RequestID,
		"createdAt":      now,
		"executionScope": scope,
		"attachments":    request.Attachments,
		"quote":          quote,
	}
	senderName, senderID := request.SenderName, request.SenderID
	mentionNames, replyExcerpt := request.MentionNames, request.ReplyExcerpt
	peerKind := ingress.PeerKind
	if strings.TrimSpace(senderName) == "" {
		senderName = ingress.SenderName
	}
	if strings.TrimSpace(senderID) == "" {
		senderID = ingress.SenderID
	}
	if len(mentionNames) == 0 {
		mentionNames = ingress.MentionNames
	}
	if strings.TrimSpace(replyExcerpt) == "" {
		replyExcerpt = ingress.ReplyExcerpt
	}
	if strings.TrimSpace(senderName) != "" {
		document["senderName"] = senderName
	}
	if strings.TrimSpace(senderID) != "" {
		document["senderId"] = senderID
	}
	if len(mentionNames) > 0 {
		document["mentionNames"] = mentionNames
	}
	if strings.TrimSpace(replyExcerpt) != "" {
		document["replyExcerpt"] = replyExcerpt
	}
	if strings.TrimSpace(peerKind) != "" {
		document["peerKind"] = peerKind
	}
	if strings.TrimSpace(request.FileURL) != "" {
		document["fileUrl"] = request.FileURL
	}
	if strings.TrimSpace(request.FileName) != "" {
		document["fileName"] = request.FileName
	}
	return document
}

func sandboxConstraintFromContext(ctx context.Context) (string, bool) {
	ingress, ok := IngressFromContext(ctx)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(ingress.SandboxRoot), ingress.SandboxAllowNetwork
}
