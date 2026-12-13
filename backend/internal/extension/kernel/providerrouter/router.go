package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter/contract"
)

type DispatchRequest = contract.DispatchRequest
type DispatchResult = contract.DispatchResult
type InvokeRequest = contract.InvokeRequest
type InvokeResult = contract.InvokeResult
type DispatchError = contract.DispatchError
type Reason = contract.Reason
type DispatchAttempt = contract.DispatchAttempt
type ReceiptEvidence = contract.ReceiptEvidence

const (
	ReasonNoBuiltin   = contract.ReasonNoBuiltin
	ReasonUnavailable = contract.ReasonUnavailable
	ReasonUnknown     = contract.ReasonUnknown
	ReasonRejected    = contract.ReasonRejected
)

var (
	ErrNoBuiltin   = contract.ErrNoBuiltin
	ErrUnavailable = contract.ErrUnavailable
	ErrUnknown     = contract.ErrUnknown
	ErrRejected    = contract.ErrRejected
	ErrTrustOrder  = contract.ErrTrustOrder

	ErrIdempotencyConflict = contract.ErrIdempotencyConflict
)

func ReasonOf(err error) Reason {
	return contract.ReasonOf(err)
}

type ProviderInvoker interface {
	Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error)
}

type TrustResolver interface {
	TrustOf(providerID string) plugincontract.TrustLevel
}

type TrustFunc func(providerID string) plugincontract.TrustLevel

func (f TrustFunc) TrustOf(providerID string) plugincontract.TrustLevel {
	if f == nil {
		return plugincontract.TrustUntrusted
	}
	level := f(providerID)
	if !level.Valid() {
		return plugincontract.TrustUntrusted
	}
	return level
}

type RouterConfig struct {
	Graph         plugincontract.ServiceGraphRequest
	GraphProvider func(ctx context.Context) (plugincontract.ServiceGraphRequest, error)
	GraphRevision func(ctx context.Context) uint64
	Placements    []plugincontract.ServicePlacement
	Invoker       ProviderInvoker
	Receipts      ReceiptStore
	Trust         TrustResolver
	HealthCheck   func(providerID string) bool
	// HostHealth 是可信装配注入的真实宿主健康判定，接收 providerID 与模块坐标。
	// 提供该函数时，候选过滤以它为准：它必须基于真实宿主 readiness/健康、熔断、
	// 安装状态与当前稳定 generation，注册记录本身不得作为健康依据。未提供时
	// 回退到 HealthCheck（兼容既有装配与测试）。
	HostHealth          func(providerID string, module plugincontract.ModuleRef) bool
	PreferredProviderFn func(ctx context.Context, serviceID, scopeKey string) string
	// ReadOnlyOf 是可信装配注入的只读声明：只有该函数对某服务返回 true，且调用方
	// 也声称 ReadOnly 时，才允许只读语义（失败可回退）。仓库当前没有服务描述符/
	// 方法级只读字段，因此不允许调用方仅凭 DispatchRequest.ReadOnly 自行声明；
	// ReadOnlyOf 为 nil 时一律 fail-closed，按有副作用处理。
	ReadOnlyOf func(ctx context.Context, serviceID string) bool
	// TrustedReceiptQuery 是可信装配注入的回执核实接口，用于对未知回执做三态
	// 对账。未提供时 Reconcile/Verify 一律 fail-closed，绝不凭调用方证据放行。
	TrustedReceiptQuery TrustedReceiptQuery
	NewTraceID          func() string
	Now                 func() time.Time
}

type RouterCacheStats struct {
	GraphHits   uint64
	GraphMisses uint64
	Revision    uint64
	Generation  uint64
}

type routerGraphSnapshot struct {
	graphRevision uint64
	generation    uint64
	valid         bool
	issues        []plugincontract.ServiceGraphIssue
	byService     map[string][]plugincontract.ServiceDescriptor
}

type Router struct {
	graph         plugincontract.ServiceGraphRequest
	graphProvider func(ctx context.Context) (plugincontract.ServiceGraphRequest, error)
	graphRevision func(ctx context.Context) uint64
	placements    map[plugincontract.ServicePlacement]bool
	invoker       ProviderInvoker
	receipts      ReceiptStore
	trust         TrustResolver
	healthCheck   func(providerID string) bool
	hostHealth    func(providerID string, module plugincontract.ModuleRef) bool
	preferredFn   func(ctx context.Context, serviceID, scopeKey string) string
	readOnlyOf    func(ctx context.Context, serviceID string) bool
	trustedQuery  TrustedReceiptQuery
	generation    atomic.Uint64
	cacheMu       sync.RWMutex
	cachedGraph   *routerGraphSnapshot
	cacheHits     atomic.Uint64
	cacheMisses   atomic.Uint64
	newTraceID    func() string
	now           func() time.Time
}

func NewRouter(cfg RouterConfig) (*Router, error) {
	if cfg.Invoker == nil {
		return nil, errors.New("providerrouter: 必须提供 ProviderInvoker")
	}
	router := &Router{
		graph: plugincontract.ServiceGraphRequest{
			Providers: append([]plugincontract.ServiceDescriptor(nil), cfg.Graph.Providers...),
			Consumers: append([]plugincontract.ServiceConsumer(nil), cfg.Graph.Consumers...),
		},
		graphProvider: cfg.GraphProvider,
		graphRevision: cfg.GraphRevision,
		invoker:       cfg.Invoker,
		receipts:      cfg.Receipts,
		trust:         cfg.Trust,
		healthCheck:   cfg.HealthCheck,
		hostHealth:    cfg.HostHealth,
		preferredFn:   cfg.PreferredProviderFn,
		readOnlyOf:    cfg.ReadOnlyOf,
		trustedQuery:  cfg.TrustedReceiptQuery,
		newTraceID:    cfg.NewTraceID,
		now:           cfg.Now,
	}
	router.generation.Store(1)
	if router.receipts == nil {
		router.receipts = NewMemoryReceiptStore()
	}
	if router.trust == nil {
		router.trust = TrustFunc(nil)
	}
	if router.newTraceID == nil {
		router.newTraceID = defaultTraceID
	}
	if router.now == nil {
		router.now = func() time.Time { return time.Now().UTC() }
	}
	if len(cfg.Placements) > 0 {
		router.placements = make(map[plugincontract.ServicePlacement]bool, len(cfg.Placements))
		for _, placement := range cfg.Placements {
			router.placements[placement] = true
		}
	}
	return router, nil
}

func (r *Router) Receipts() ReceiptStore {
	if r == nil {
		return nil
	}
	return r.receipts
}

func (r *Router) CurrentGeneration() uint64 {
	if r == nil {
		return 0
	}
	return r.generation.Load()
}

func (r *Router) InvalidateGeneration() uint64 {
	if r == nil {
		return 0
	}
	next := r.generation.Add(1)
	r.cacheMu.Lock()
	r.cachedGraph = nil
	r.cacheMu.Unlock()
	return next
}

func (r *Router) CacheStats() RouterCacheStats {
	if r == nil {
		return RouterCacheStats{}
	}
	r.cacheMu.RLock()
	var rev uint64
	if r.cachedGraph != nil {
		rev = r.cachedGraph.graphRevision
	}
	r.cacheMu.RUnlock()
	return RouterCacheStats{
		GraphHits:   r.cacheHits.Load(),
		GraphMisses: r.cacheMisses.Load(),
		Revision:    rev,
		Generation:  r.generation.Load(),
	}
}

func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error) {
	if r == nil {
		return DispatchResult{}, errors.New("providerrouter: Router 未初始化")
	}
	outgoing := contract.CloneRaw(req.Input)
	serviceID := strings.TrimSpace(req.ServiceID)
	if err := ctxErr(ctx); err != nil {
		return DispatchResult{}, &DispatchError{Reason: ReasonUnavailable, ServiceID: serviceID, Cause: err}
	}
	if err := validateDispatchRequest(req, serviceID); err != nil {
		return DispatchResult{}, err
	}
	fingerprint, err := dispatchRequestFingerprint(req, serviceID)
	if err != nil {
		return DispatchResult{}, &DispatchError{Reason: ReasonRejected, ServiceID: serviceID, Cause: err}
	}

	traceID := strings.TrimSpace(req.TraceID)
	if traceID == "" {
		traceID = r.newTraceID()
	}
	rootID := strings.TrimSpace(req.RootID)
	if rootID == "" {
		rootID = strings.TrimSpace(req.InvocationID)
	}
	trace := NewTrace(traceID, rootID, req.InvocationID, req.ParentID, req.DeviceID, serviceID)
	if req.ExpectedGeneration > 0 && req.ExpectedGeneration != r.CurrentGeneration() {
		return DispatchResult{Trace: trace}, &DispatchError{
			Reason:    ReasonUnavailable,
			ServiceID: serviceID,
			Cause:     fmt.Errorf("providerrouter: hot-swap generation mismatch expected=%d current=%d", req.ExpectedGeneration, r.CurrentGeneration()),
		}
	}

	candidates, err := r.candidatesFor(ctx, serviceID, strings.TrimSpace(req.ContractHash))
	if err != nil {
		return DispatchResult{Trace: trace}, err
	}

	survivors, rejections := r.applyPlacementGate(candidates, strings.TrimSpace(req.Placement))
	survivors, scopeRejections := r.applyScopeGate(survivors, req.Scope)
	rejections = append(rejections, scopeRejections...)
	if r.hostHealth != nil {
		healthy := make([]plugincontract.ServiceDescriptor, 0, len(survivors))
		for _, cand := range survivors {
			if r.hostHealth(cand.ProviderID, cand.Module) {
				healthy = append(healthy, cand)
			} else {
				rejections = append(rejections, Rejection{
					ProviderID: cand.ProviderID,
					Gate:       GateHostHealth,
					Reason:     "provider failed real host readiness/health probe",
				})
			}
		}
		survivors = healthy
	} else if r.healthCheck != nil {
		healthy := make([]plugincontract.ServiceDescriptor, 0, len(survivors))
		for _, cand := range survivors {
			if r.healthCheck(cand.ProviderID) {
				healthy = append(healthy, cand)
			} else {
				rejections = append(rejections, Rejection{
					ProviderID: cand.ProviderID,
					Gate:       GateHealth,
					Reason:     "provider failed health check",
				})
			}
		}
		survivors = healthy
	}
	preferredID := strings.TrimSpace(req.PreferredProviderID)
	if preferredID == "" && r.preferredFn != nil {
		preferredID = strings.TrimSpace(r.preferredFn(ctx, serviceID, strings.TrimSpace(req.ScopeKey)))
	}
	if preferredID != "" && len(survivors) > 1 {
		for idx, cand := range survivors {
			if cand.ProviderID == preferredID && idx > 0 {
				reordered := make([]plugincontract.ServiceDescriptor, 0, len(survivors))
				reordered = append(reordered, cand)
				reordered = append(reordered, survivors[:idx]...)
				reordered = append(reordered, survivors[idx+1:]...)
				survivors = reordered
				break
			}
		}
	}
	ordered := make([]Candidate, 0, len(candidates))
	for _, provider := range candidates {
		ordered = append(ordered, candidateFromDescriptor(provider, r.trust.TrustOf(provider.ProviderID)))
	}
	trace = traceWithRejections(trace, rejections)

	if len(candidates) == 0 {
		return DispatchResult{Trace: trace}, &DispatchError{
			Reason:    ReasonNoBuiltin,
			ServiceID: serviceID,
			Cause:     fmt.Errorf("服务 %q 在契约哈希 %q 下没有任何可用提供者", serviceID, req.ContractHash),
		}
	}
	if len(survivors) == 0 {
		return DispatchResult{Trace: trace}, &DispatchError{
			Reason:    ReasonUnavailable,
			ServiceID: serviceID,
			Cause:     fmt.Errorf("服务 %q 的 %d 个提供者均被落地位前置闸拒绝", serviceID, len(candidates)),
		}
	}

	winner := survivors[0]
	trace = traceWithSelection(trace, ordered)
	if err := r.checkTrustOrder(winner, survivors, strings.TrimSpace(req.ApprovalToken), trace); err != nil {
		return DispatchResult{Trace: traceWithRejections(trace, append(rejections, Rejection{
			ProviderID: winner.ProviderID,
			Gate:       GateTrust,
			Reason:     err.Error(),
		}))}, err
	}
	trace = traceWithProvider(trace, winner.ProviderID)
	readOnly := r.effectiveReadOnly(ctx, req, serviceID)
	if req.ReadOnly && !readOnly {
		trace = traceWithRejections(trace, append(rejections, Rejection{
			ProviderID: winner.ProviderID,
			Gate:       GateReadOnly,
			Reason:     fmt.Sprintf("调用方声称只读但缺少可信只读声明，按有副作用处理：service=%q", serviceID),
		}))
	}

	if replayed, ok, err := r.guardReplay(ctx, req, serviceID, fingerprint, trace); err != nil || ok {
		if err != nil {
			return DispatchResult{Trace: trace}, err
		}
		return replayed, nil
	}

	pending, err := r.openAttempt(ctx, req, serviceID, winner.ProviderID, fingerprint)
	if err != nil {
		return DispatchResult{Trace: trace}, &DispatchError{Reason: ReasonUnavailable, ServiceID: serviceID, ProviderID: winner.ProviderID, Cause: err}
	}

	invoked, invokeErr := r.invoker.Invoke(ctx, InvokeRequest{
		ServiceID:      serviceID,
		ContractHash:   strings.TrimSpace(req.ContractHash),
		ProviderID:     winner.ProviderID,
		ScopeKey:       strings.TrimSpace(req.ScopeKey),
		InvocationID:   strings.TrimSpace(req.InvocationID),
		IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
		Attempt:        pending.Attempt,
		Input:          contract.CloneRaw(outgoing),
	})
	if invokeErr != nil {
		return r.resolveDispatchFailure(ctx, req, serviceID, winner, survivors, trace, outgoing, fingerprint, readOnly, invokeErr)
	}

	receipted, err := r.receipts.Advance(ctx, pending.ScopeKey, pending.IdempotencyKey, pending.Attempt, ReceiptReceipted, contract.CloneRaw(invoked.Output), contract.CloneRaw(invoked.Receipt))
	if err != nil {
		return DispatchResult{Trace: trace}, &DispatchError{Reason: ReasonUnknown, ServiceID: serviceID, ProviderID: winner.ProviderID, Cause: err}
	}

	return DispatchResult{
		ProviderID: winner.ProviderID,
		Output:     contract.CloneRaw(receipted.Output),
		Trace:      trace,
		Receipt:    receipted,
	}, nil
}

type VerifyRequest struct {
	ScopeKey       string
	IdempotencyKey string
	Attempt        int
}

func (r *Router) Verify(ctx context.Context, req VerifyRequest) (Receipt, error) {
	if r == nil {
		return Receipt{}, errors.New("providerrouter: Router 未初始化")
	}
	if err := ctxErr(ctx); err != nil {
		return Receipt{}, err
	}
	result, err := r.Reconcile(ctx, ReconcileRequest{
		ScopeKey:       req.ScopeKey,
		IdempotencyKey: req.IdempotencyKey,
		Attempt:        req.Attempt,
	})
	if err != nil {
		return Receipt{}, err
	}
	if result.Verdict != ReceiptVerdictApplied {
		return Receipt{}, &DispatchError{
			Reason:    ReasonUnknown,
			ServiceID: result.Receipt.ServiceID,
			Cause:     fmt.Errorf("核验只接受已生效结论，实际 verdict=%q", result.Verdict),
		}
	}
	return result.Receipt, nil
}

func (r *Router) Receipt(ctx context.Context, scopeKey, idempotencyKey string, attempt int) (Receipt, bool, error) {
	if r == nil {
		return Receipt{}, false, errors.New("providerrouter: Router 未初始化")
	}
	return r.receipts.Get(ctx, scopeKey, idempotencyKey, attempt)
}

func validateDispatchRequest(req DispatchRequest, serviceID string) error {
	if serviceID == "" {
		return &DispatchError{Reason: ReasonRejected, Cause: errors.New("dispatchRequest.serviceId 不能为空")}
	}
	if strings.TrimSpace(req.ScopeKey) == "" {
		return &DispatchError{Reason: ReasonRejected, Cause: errors.New("dispatchRequest.scopeKey 不能为空")}
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return &DispatchError{Reason: ReasonRejected, Cause: errors.New("dispatchRequest.idempotencyKey 不能为空")}
	}
	if strings.TrimSpace(req.InvocationID) == "" {
		return &DispatchError{Reason: ReasonRejected, Cause: errors.New("dispatchRequest.invocationId 不能为空")}
	}
	if len(req.Input) > 0 && !json.Valid(req.Input) {
		return &DispatchError{Reason: ReasonRejected, Cause: fmt.Errorf("dispatchRequest.input 不是合法 JSON：%s", string(req.Input))}
	}
	return nil
}

func (r *Router) currentGraph(ctx context.Context) (plugincontract.ServiceGraphRequest, error) {
	if r.graphProvider == nil {
		return r.graph, nil
	}
	graph, err := r.graphProvider(ctx)
	if err != nil {
		return plugincontract.ServiceGraphRequest{}, err
	}
	return plugincontract.ServiceGraphRequest{
		Providers: append([]plugincontract.ServiceDescriptor(nil), graph.Providers...),
		Consumers: append([]plugincontract.ServiceConsumer(nil), graph.Consumers...),
	}, nil
}

// Routable 报告服务在当前图快照下是否存在可替代提供者。它只读取（必要时构建）
// 快照，不执行任何外部副作用、不落地回执，供 Owner 边界判断业务直接调用是否进入
// 路由。图无效或该服务无提供者时返回 false，调用方据此走内置内部方法直连路径。
func (r *Router) Routable(ctx context.Context, serviceID string) bool {
	if r == nil {
		return false
	}
	serviceID = strings.TrimSpace(serviceID)
	if serviceID == "" {
		return false
	}
	candidates, err := r.candidatesFor(ctx, serviceID, "")
	if err != nil {
		return false
	}
	return len(candidates) > 0
}

func (r *Router) candidatesFor(ctx context.Context, serviceID, contractHash string) ([]plugincontract.ServiceDescriptor, error) {
	if r.graphRevision != nil || r.graphProvider == nil {
		rev := uint64(0)
		if r.graphRevision != nil {
			rev = r.graphRevision(ctx)
		}
		gen := r.generation.Load()
		r.cacheMu.RLock()
		cached := r.cachedGraph
		r.cacheMu.RUnlock()
		if cached != nil && cached.graphRevision == rev && cached.generation == gen {
			r.cacheHits.Add(1)
			return filterSnapshotCandidates(cached, serviceID, contractHash)
		}
		r.cacheMisses.Add(1)
		graph, err := r.currentGraph(ctx)
		if err != nil {
			return nil, &DispatchError{Reason: ReasonUnavailable, ServiceID: serviceID, Cause: err}
		}
		snapshot := buildRouterGraphSnapshot(graph, rev, gen)
		r.cacheMu.Lock()
		r.cachedGraph = snapshot
		r.cacheMu.Unlock()
		return filterSnapshotCandidates(snapshot, serviceID, contractHash)
	}
	r.cacheMisses.Add(1)
	graph, err := r.currentGraph(ctx)
	if err != nil {
		return nil, &DispatchError{Reason: ReasonUnavailable, ServiceID: serviceID, Cause: err}
	}
	snapshot := buildRouterGraphSnapshot(graph, 0, r.generation.Load())
	return filterSnapshotCandidates(snapshot, serviceID, contractHash)
}

func buildRouterGraphSnapshot(graph plugincontract.ServiceGraphRequest, graphRevision, generation uint64) *routerGraphSnapshot {
	resolution := plugincontract.ServiceGraphResolver{}.Resolve(graph)
	if !resolution.Valid() {
		return &routerGraphSnapshot{
			graphRevision: graphRevision,
			generation:    generation,
			valid:         false,
			issues:        append([]plugincontract.ServiceGraphIssue(nil), resolution.Issues...),
		}
	}
	seen := make(map[string]bool, len(graph.Providers))
	byService := make(map[string][]plugincontract.ServiceDescriptor)
	for _, provider := range graph.Providers {
		providerID := strings.TrimSpace(provider.ProviderID)
		if provider.Disabled || seen[providerID] {
			continue
		}
		seen[providerID] = true
		sid := strings.TrimSpace(provider.ServiceID)
		byService[sid] = append(byService[sid], provider)
	}
	for sid, items := range byService {
		sort.Slice(items, func(left, right int) bool {
			if items[left].Priority != items[right].Priority {
				return items[left].Priority > items[right].Priority
			}
			return items[left].ProviderID < items[right].ProviderID
		})
		byService[sid] = items
	}
	return &routerGraphSnapshot{
		graphRevision: graphRevision,
		generation:    generation,
		valid:         true,
		byService:     byService,
	}
}

func filterSnapshotCandidates(snapshot *routerGraphSnapshot, serviceID, contractHash string) ([]plugincontract.ServiceDescriptor, error) {
	if !snapshot.valid {
		return nil, &DispatchError{
			Reason:    ReasonRejected,
			ServiceID: serviceID,
			Cause:     &plugincontract.ServiceGraphInvalidError{Issues: append([]plugincontract.ServiceGraphIssue(nil), snapshot.issues...)},
		}
	}
	items := snapshot.byService[serviceID]
	candidates := make([]plugincontract.ServiceDescriptor, 0, len(items))
	for _, provider := range items {
		if contractHash != "" && strings.TrimSpace(provider.ContractHash) != contractHash {
			continue
		}
		candidates = append(candidates, provider)
	}
	return candidates, nil
}

func (r *Router) applyPlacementGate(candidates []plugincontract.ServiceDescriptor, required string) ([]plugincontract.ServiceDescriptor, []Rejection) {
	required = strings.TrimSpace(required)
	if len(r.placements) == 0 && required == "" {
		return candidates, nil
	}
	survivors := make([]plugincontract.ServiceDescriptor, 0, len(candidates))
	rejections := make([]Rejection, 0, len(candidates))
	for _, provider := range candidates {
		if required != "" && string(provider.Placement) != required {
			rejections = append(rejections, Rejection{
				ProviderID: provider.ProviderID,
				Gate:       GatePlacement,
				Reason:     fmt.Sprintf("落地位 %q 与请求要求的 %q 不一致", provider.Placement, required),
			})
			continue
		}
		if len(r.placements) > 0 && !r.placements[provider.Placement] {
			rejections = append(rejections, Rejection{
				ProviderID: provider.ProviderID,
				Gate:       GatePlacement,
				Reason:     fmt.Sprintf("落地位 %q 不在 Router 允许集合内", provider.Placement),
			})
			continue
		}
		survivors = append(survivors, provider)
	}
	return survivors, rejections
}

func (r *Router) checkTrustOrder(winner plugincontract.ServiceDescriptor, survivors []plugincontract.ServiceDescriptor, approvalToken string, trace Trace) error {
	if approvalToken != "" {
		return nil
	}
	winnerRank := r.trust.TrustOf(winner.ProviderID).Rank()
	for _, candidate := range survivors[1:] {
		suppressedRank := r.trust.TrustOf(candidate.ProviderID).Rank()
		if winnerRank < suppressedRank {
			return &DispatchError{
				Reason:     ReasonRejected,
				ServiceID:  trace.ServiceID,
				ProviderID: winner.ProviderID,
				Cause: fmt.Errorf("%w：胜者 %s 信任等级 rank=%d 低于被压制候选 %s 的 rank=%d",
					ErrTrustOrder, winner.ProviderID, winnerRank, candidate.ProviderID, suppressedRank),
			}
		}
	}
	return nil
}

func (r *Router) guardReplay(ctx context.Context, req DispatchRequest, serviceID, fingerprint string, trace Trace) (DispatchResult, bool, error) {
	latest, found, err := r.receipts.Latest(ctx, req.ScopeKey, req.IdempotencyKey)
	if err != nil {
		return DispatchResult{Trace: trace}, false, &DispatchError{Reason: ReasonUnavailable, ServiceID: serviceID, Cause: err}
	}
	if !found {
		return DispatchResult{}, false, nil
	}
	if conflict := fingerprintConflict(latest, serviceID, fingerprint); conflict != "" {
		return DispatchResult{Trace: trace}, false, &DispatchError{
			Reason:     ReasonRejected,
			ServiceID:  serviceID,
			ProviderID: latest.ProviderID,
			Cause: fmt.Errorf("%w: scope=%q key=%q attempt=%d：%s",
				ErrIdempotencyConflict, latest.ScopeKey, latest.IdempotencyKey, latest.Attempt, conflict),
		}
	}
	if latest.State == ReceiptVerified {
		return DispatchResult{
			ProviderID: latest.ProviderID,
			Output:     contract.CloneRaw(latest.Output),
			Trace:      traceWithProvider(trace, latest.ProviderID),
			Receipt:    latest.Clone(),
		}, true, nil
	}
	if latest.State == ReceiptReceipted {
		if verdict, ok := decodeReceiptVerdictEvidence(latest.Receipt); ok && verdict == ReceiptVerdictNotApplied {
			return DispatchResult{Trace: trace}, false, nil
		}
	}
	return DispatchResult{Trace: trace}, false, &DispatchError{
		Reason:     ReasonUnknown,
		ServiceID:  serviceID,
		ProviderID: latest.ProviderID,
		Cause: fmt.Errorf("幂等键 scope=%q key=%q 已有未核验回执 attempt=%d state=%q，必须先核验，禁止重试",
			latest.ScopeKey, latest.IdempotencyKey, latest.Attempt, latest.State),
	}
}

func (r *Router) nextAttempt(ctx context.Context, req DispatchRequest) (int, error) {
	latest, found, err := r.receipts.Latest(ctx, req.ScopeKey, req.IdempotencyKey)
	if err != nil {
		return 0, err
	}
	if !found {
		return 1, nil
	}
	return latest.Attempt + 1, nil
}

// openAttempt 为一次真实调用分配独立的 attempt 并先落地 invoked 回执。调用方
// 必须在本函数成功返回后才能执行外部副作用，否则失败时不得继续尝试其他 provider。
func (r *Router) openAttempt(ctx context.Context, req DispatchRequest, serviceID, providerID, fingerprint string) (Receipt, error) {
	attempt, err := r.nextAttempt(ctx, req)
	if err != nil {
		return Receipt{}, err
	}
	now := r.now().UTC()
	pending := Receipt{
		ScopeKey:       strings.TrimSpace(req.ScopeKey),
		IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
		Attempt:        attempt,
		InvocationID:   strings.TrimSpace(req.InvocationID),
		ServiceID:      serviceID,
		ProviderID:     strings.TrimSpace(providerID),
		ContractHash:   strings.TrimSpace(req.ContractHash),
		InputDigest:    fingerprint,
		State:          ReceiptInvoked,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := r.receipts.Put(ctx, pending); err != nil {
		return Receipt{}, err
	}
	return pending, nil
}

// marshalReceiptEvidence 把实际服务者的原始回执与完整调用链编码进最终回执的
// evidence；编码失败原样返回，绝不吞掉。
func marshalReceiptEvidence(providerReceipt json.RawMessage, fallbackFrom string, attempts []DispatchAttempt) (json.RawMessage, error) {
	payload := ReceiptEvidence{
		ProviderReceipt: contract.CloneRaw(providerReceipt),
		Fallback:        true,
		FallbackFrom:    strings.TrimSpace(fallbackFrom),
		Attempts:        append([]DispatchAttempt(nil), attempts...),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("providerrouter: 编码回退回执失败链证据: %w", err)
	}
	return encoded, nil
}

type dispatchFailureClass int

const (
	dispatchFailureInfrastructure dispatchFailureClass = iota
	dispatchFailureAmbiguous
	dispatchFailurePermission
	dispatchFailureBusiness
)

// isPermissionDeniedDispatchFailure reports whether the failure is an
// authorization denial. Permission failures must never be treated as a
// bypassable availability fault (no core fallback, no retry classification).
func isPermissionDeniedDispatchFailure(err error) bool {
	if err == nil {
		return false
	}
	var toolErr *capability.ToolError
	if errors.As(err, &toolErr) {
		return toolErr.Code == capability.ErrorCodePermissionDenied || toolErr.Code == capability.ErrorCodeScopeDenied
	}
	return false
}

func isAmbiguousDispatchFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrUnknown) {
		return true
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var toolErr *capability.ToolError
	if errors.As(err, &toolErr) {
		switch toolErr.Code {
		case capability.ErrorCodeTimeout, capability.ErrorCodeCancelled, capability.ErrorCodeIdempotencyIndeterminate:
			return true
		}
	}
	return false
}

func classifyDispatchFailure(err error) dispatchFailureClass {
	if err == nil {
		return dispatchFailureInfrastructure
	}
	if isAmbiguousDispatchFailure(err) {
		return dispatchFailureAmbiguous
	}
	if isPermissionDeniedDispatchFailure(err) {
		return dispatchFailurePermission
	}
	var toolErr *capability.ToolError
	if errors.As(err, &toolErr) {
		category := toolErr.Category
		if category == "" {
			category = capability.ErrorCategoryForCode(toolErr.Code)
		}
		switch category {
		case capability.ToolErrorCategoryTimeout, capability.ToolErrorCategoryCancellation:
			return dispatchFailureAmbiguous
		case capability.ToolErrorCategoryValidation,
			capability.ToolErrorCategoryConflict,
			capability.ToolErrorCategoryRateLimit,
			capability.ToolErrorCategoryResource:
			switch toolErr.Code {
			case capability.ErrorCodeSecretUnavailable, capability.ErrorCodeSecretLeaseIssueFailed:
				return dispatchFailureInfrastructure
			}
			return dispatchFailureBusiness
		}
		return dispatchFailureInfrastructure
	}
	return dispatchFailureInfrastructure
}

func dispatchFailureReason(class dispatchFailureClass) Reason {
	switch class {
	case dispatchFailureAmbiguous:
		return ReasonUnknown
	case dispatchFailurePermission, dispatchFailureBusiness:
		return ReasonRejected
	default:
		return ReasonUnavailable
	}
}

func joinDispatchCauses(causes []error) error {
	if len(causes) == 0 {
		return nil
	}
	if len(causes) == 1 {
		return causes[0]
	}
	return errors.Join(causes...)
}

// resolveDispatchFailure 在只读且失败属于基础设施故障时，沿 survivors 顺序执行
// 候选回退链：每个候选重新检查 health/trust，scope/placement/contract 已在候选
// 选择阶段过滤。权限拒绝、业务拒绝与歧义失败立即终止链路，绝不重试绕过。
// 每次真实调用都先通过 openAttempt 落地独立 attempt 的 invoked 回执，成功后才
// Advance 该行为 receipted；winner 的失败行保持 invoked 作为真实调用证据，不被
// 复用记录候选结果。回退成功时把完整调用链写入最终回执 evidence。
func (r *Router) resolveDispatchFailure(
	ctx context.Context,
	req DispatchRequest,
	serviceID string,
	winner plugincontract.ServiceDescriptor,
	survivors []plugincontract.ServiceDescriptor,
	trace Trace,
	input json.RawMessage,
	fingerprint string,
	readOnly bool,
	invokeErr error,
) (DispatchResult, error) {
	class := classifyDispatchFailure(invokeErr)
	attempts := []DispatchAttempt{{ProviderID: winner.ProviderID, Error: invokeErr.Error()}}
	causes := []error{invokeErr}
	if readOnly && class == dispatchFailureInfrastructure && !isCoreProviderDescriptor(winner) && len(survivors) > 1 {
		for index := 1; index < len(survivors); index++ {
			candidate := survivors[index]
			if r.hostHealth != nil {
				if !r.hostHealth(candidate.ProviderID, candidate.Module) {
					attempts = append(attempts, DispatchAttempt{ProviderID: candidate.ProviderID, Error: "provider failed real host readiness/health probe"})
					continue
				}
			} else if r.healthCheck != nil && !r.healthCheck(candidate.ProviderID) {
				attempts = append(attempts, DispatchAttempt{ProviderID: candidate.ProviderID, Error: "provider failed fallback health check"})
				continue
			}
			if trustErr := r.checkTrustOrder(candidate, survivors[index:], strings.TrimSpace(req.ApprovalToken), trace); trustErr != nil {
				attempts = append(attempts, DispatchAttempt{ProviderID: candidate.ProviderID, Error: trustErr.Error()})
				causes = append(causes, trustErr)
				if isCoreProviderDescriptor(candidate) {
					break
				}
				continue
			}
			candidatePending, putErr := r.openAttempt(ctx, req, serviceID, candidate.ProviderID, fingerprint)
			if putErr != nil {
				causes = append(causes, putErr)
				return DispatchResult{Trace: trace}, &DispatchError{
					Reason:     ReasonUnknown,
					ServiceID:  serviceID,
					ProviderID: candidate.ProviderID,
					Cause:      joinDispatchCauses(causes),
					Attempts:   attempts,
				}
			}
			output, candidateErr := r.invoker.Invoke(ctx, InvokeRequest{
				ServiceID:      serviceID,
				ContractHash:   strings.TrimSpace(req.ContractHash),
				ProviderID:     candidate.ProviderID,
				ScopeKey:       strings.TrimSpace(req.ScopeKey),
				InvocationID:   strings.TrimSpace(req.InvocationID),
				IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
				Attempt:        candidatePending.Attempt,
				Input:          contract.CloneRaw(input),
			})
			if candidateErr != nil {
				attempts = append(attempts, DispatchAttempt{ProviderID: candidate.ProviderID, Error: candidateErr.Error()})
				candidateClass := classifyDispatchFailure(candidateErr)
				causes = append(causes, candidateErr)
				if candidateClass != dispatchFailureInfrastructure {
					return DispatchResult{Trace: trace}, &DispatchError{
						Reason:     dispatchFailureReason(candidateClass),
						ServiceID:  serviceID,
						ProviderID: candidate.ProviderID,
						Cause:      joinDispatchCauses(causes),
						Attempts:   attempts,
					}
				}
				if isCoreProviderDescriptor(candidate) {
					break
				}
				continue
			}
			evidence, encodeErr := marshalReceiptEvidence(output.Receipt, winner.ProviderID, append(attempts, DispatchAttempt{ProviderID: candidate.ProviderID}))
			if encodeErr != nil {
				causes = append(causes, encodeErr)
				return DispatchResult{Trace: trace}, &DispatchError{
					Reason:     ReasonUnknown,
					ServiceID:  serviceID,
					ProviderID: candidate.ProviderID,
					Cause:      joinDispatchCauses(causes),
					Attempts:   attempts,
				}
			}
			receipted, receiptErr := r.receipts.Advance(ctx, candidatePending.ScopeKey, candidatePending.IdempotencyKey, candidatePending.Attempt, ReceiptReceipted, contract.CloneRaw(output.Output), evidence)
			if receiptErr != nil {
				causes = append(causes, receiptErr)
				return DispatchResult{Trace: trace}, &DispatchError{
					Reason:     ReasonUnknown,
					ServiceID:  serviceID,
					ProviderID: candidate.ProviderID,
					Cause:      joinDispatchCauses(causes),
					Attempts:   attempts,
				}
			}
			return DispatchResult{
				ProviderID:   candidate.ProviderID,
				Output:       contract.CloneRaw(receipted.Output),
				Trace:        traceWithProvider(trace, candidate.ProviderID),
				Receipt:      receipted,
				Fallback:     true,
				FallbackFrom: winner.ProviderID,
				Attempts:     attempts,
			}, nil
		}
	}
	return DispatchResult{Trace: trace}, &DispatchError{
		Reason:     dispatchFailureReason(class),
		ServiceID:  serviceID,
		ProviderID: winner.ProviderID,
		Cause:      joinDispatchCauses(causes),
		Attempts:   attempts,
	}
}

func (r *Router) applyScopeGate(candidates []plugincontract.ServiceDescriptor, scope plugincontract.ServiceScope) ([]plugincontract.ServiceDescriptor, []Rejection) {
	scope = plugincontract.ServiceScope(strings.TrimSpace(string(scope)))
	if scope == "" || !scope.Valid() {
		return candidates, nil
	}
	survivors := make([]plugincontract.ServiceDescriptor, 0, len(candidates))
	rejections := make([]Rejection, 0, len(candidates))
	for _, provider := range candidates {
		if descriptorSupportsScope(provider, scope) {
			survivors = append(survivors, provider)
			continue
		}
		rejections = append(rejections, Rejection{
			ProviderID: provider.ProviderID,
			Gate:       GateScope,
			Reason:     fmt.Sprintf("声明范围 %v 不覆盖请求范围 %q", provider.Scopes, scope),
		})
	}
	return survivors, rejections
}

func descriptorSupportsScope(provider plugincontract.ServiceDescriptor, scope plugincontract.ServiceScope) bool {
	if len(provider.Scopes) == 0 {
		return true
	}
	for _, declared := range provider.Scopes {
		if declared == plugincontract.ServiceScopeGlobal || declared == scope {
			return true
		}
	}
	return false
}

func isCoreProviderDescriptor(desc plugincontract.ServiceDescriptor) bool {
	return desc.Placement == plugincontract.ServicePlacementCore || strings.HasPrefix(desc.ProviderID, plugincontract.CoreProviderPluginID+"/")
}
