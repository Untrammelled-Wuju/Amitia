package interaction

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/meta"
)

var ErrEvolutionEffectUncertain = errors.New("进化效果不确定，禁止自动重试")

const (
	EvolutionBudgetReasonOK                  = "budget_ok"
	EvolutionBudgetReasonEffectUncertain     = "effect_uncertain"
	EvolutionBudgetReasonStopSignal          = "stop_signal"
	EvolutionBudgetReasonExhausted           = "budget_exhausted"
	EvolutionBudgetReasonAttemptsExhausted   = "attempts_exhausted"
	EvolutionBudgetReasonConsecutiveFailures = "consecutive_failures"
	EvolutionBudgetReasonTransient           = "transient_retry"
	EvolutionBudgetReasonInvalid             = "budget_invalid"
	EvolutionBudgetAbandonHorizon            = 30 * time.Minute
)

type EvolutionBudget struct {
	Limit                  int
	Used                   int
	MaxAttempts            int
	MaxConsecutiveFailures int
	AutoAbandonAfter       time.Duration
	attempts               int
	consecutiveFailures    int
}

func (b EvolutionBudget) Validate() error {
	if b.Limit <= 0 {
		return fmt.Errorf("%w: limit=%d 必须为正", ErrEvolutionBudget, b.Limit)
	}
	if b.Used < 0 || b.Used > b.Limit {
		return fmt.Errorf("%w: used=%d 越界 limit=%d", ErrEvolutionBudget, b.Used, b.Limit)
	}
	if b.MaxAttempts <= 0 {
		return fmt.Errorf("%w: maxAttempts=%d 必须为正", ErrEvolutionBudget, b.MaxAttempts)
	}
	if b.MaxConsecutiveFailures <= 0 {
		return fmt.Errorf("%w: maxConsecutiveFailures=%d 必须为正", ErrEvolutionBudget, b.MaxConsecutiveFailures)
	}
	if b.AutoAbandonAfter <= 0 {
		return fmt.Errorf("%w: autoAbandonAfter=%s 必须为正", ErrEvolutionBudget, b.AutoAbandonAfter)
	}
	if b.attempts < 0 || b.attempts > b.MaxAttempts {
		return fmt.Errorf("%w: attempts=%d 越界 maxAttempts=%d", ErrEvolutionBudget, b.attempts, b.MaxAttempts)
	}
	if b.consecutiveFailures < 0 {
		return fmt.Errorf("%w: consecutiveFailures=%d 必须非负", ErrEvolutionBudget, b.consecutiveFailures)
	}
	return nil
}

func (b EvolutionBudget) Remaining() int {
	if b.Used >= b.Limit {
		return 0
	}
	return b.Limit - b.Used
}

func (b EvolutionBudget) Exhausted() bool {
	return b.Used >= b.Limit
}

func (b EvolutionBudget) AttemptsLeft() int {
	if b.attempts >= b.MaxAttempts {
		return 0
	}
	return b.MaxAttempts - b.attempts
}

func (b EvolutionBudget) AttemptsExhausted() bool {
	return b.attempts >= b.MaxAttempts
}

func (b EvolutionBudget) Attempts() int {
	return b.attempts
}

func (b EvolutionBudget) ConsecutiveFailures() int {
	return b.consecutiveFailures
}

func (b *EvolutionBudget) Consume(n int) error {
	if err := b.Validate(); err != nil {
		return err
	}
	if n <= 0 {
		return fmt.Errorf("%w: consume n=%d 必须为正", ErrEvolutionBudget, n)
	}
	if b.Used+n > b.Limit {
		return fmt.Errorf("%w: 消耗 n=%d 超出剩余 remaining=%d", ErrEvolutionBudget, n, b.Remaining())
	}
	b.Used += n
	return nil
}

func (b *EvolutionBudget) BeginAttempt() error {
	if err := b.Validate(); err != nil {
		return err
	}
	if b.AttemptsExhausted() {
		return fmt.Errorf("%w: 尝试次数已用尽 attempts=%d maxAttempts=%d", ErrEvolutionBudget, b.attempts, b.MaxAttempts)
	}
	b.attempts++
	return nil
}

func (b *EvolutionBudget) RecordSuccess() error {
	if err := b.Validate(); err != nil {
		return err
	}
	b.consecutiveFailures = 0
	return nil
}

func (b *EvolutionBudget) RecordFailure() error {
	if err := b.Validate(); err != nil {
		return err
	}
	b.consecutiveFailures++
	return nil
}

type StopDecision struct {
	Stop      bool
	Retryable bool
	Reason    string
	Deadline  time.Duration
}

func (d StopDecision) DeadlineAt(now time.Time) time.Time {
	if !d.Stop || d.Deadline <= 0 {
		return time.Time{}
	}
	return now.UTC().Add(d.Deadline)
}

func (d StopDecision) Validate() error {
	if d.Reason == "" {
		return fmt.Errorf("%w: 停止决策缺少判定原因", ErrEvolutionBudget)
	}
	if !d.Stop {
		if d.Deadline != 0 {
			return fmt.Errorf("%w: 未停止却带期限 %s reason=%s", ErrEvolutionBudget, d.Deadline, d.Reason)
		}
		return nil
	}
	if d.Deadline <= 0 {
		return fmt.Errorf("%w: 停止必须带期限 reason=%s", ErrEvolutionBudget, d.Reason)
	}
	if d.Retryable {
		return fmt.Errorf("%w: 停止不得同时可重试 reason=%s", ErrEvolutionBudget, d.Reason)
	}
	return nil
}

func evolutionBudgetHorizon(state EvolutionBudget) time.Duration {
	if state.AutoAbandonAfter > 0 {
		return state.AutoAbandonAfter
	}
	return EvolutionBudgetAbandonHorizon
}

func DecideEvolutionBudgetStop(err error, state EvolutionBudget) StopDecision {
	horizon := evolutionBudgetHorizon(state)
	if state.Validate() != nil {
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonInvalid, Deadline: horizon}
	}
	if err != nil && errors.Is(err, ErrEvolutionBudget) {
		if state.AttemptsExhausted() && !state.Exhausted() {
			return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonAttemptsExhausted, Deadline: horizon}
		}
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonExhausted, Deadline: horizon}
	}
	if state.Exhausted() {
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonExhausted, Deadline: horizon}
	}
	if state.AttemptsExhausted() {
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonAttemptsExhausted, Deadline: horizon}
	}
	if state.ConsecutiveFailures() >= state.MaxConsecutiveFailures {
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonConsecutiveFailures, Deadline: horizon}
	}
	if err != nil {
		if errors.Is(err, ErrEvolutionEffectUncertain) {
			return StopDecision{Stop: false, Retryable: false, Reason: EvolutionBudgetReasonEffectUncertain}
		}
		if errors.Is(err, ErrEvolutionStopSignal) {
			return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonStopSignal, Deadline: horizon}
		}
		return StopDecision{Stop: false, Retryable: true, Reason: EvolutionBudgetReasonTransient}
	}
	return StopDecision{Stop: false, Retryable: false, Reason: EvolutionBudgetReasonOK}
}

// BudgetScopeKind 区分预算归属层级：用户、目标、轮次与全局硬上限。
type BudgetScopeKind string

const (
	BudgetScopeUser   BudgetScopeKind = "user"
	BudgetScopeTarget BudgetScopeKind = "target"
	BudgetScopeRound  BudgetScopeKind = "round"
	BudgetScopeGlobal BudgetScopeKind = "global"
)

func (k BudgetScopeKind) Validate() error {
	switch k {
	case BudgetScopeUser, BudgetScopeTarget, BudgetScopeRound, BudgetScopeGlobal:
		return nil
	default:
		return fmt.Errorf("%w: 未知预算层级 %q", ErrEvolutionBudget, k)
	}
}

// BudgetScope 是预算账户的唯一归属键。Key 由调用方按层级语义拼装，
// 允许包含 NUL 分隔符以避免不同层级拼接后冲突。
type BudgetScope struct {
	Kind BudgetScopeKind `json:"kind"`
	Key  string          `json:"key"`
}

func (s BudgetScope) Validate() error {
	if err := s.Kind.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(s.Key) == "" {
		return fmt.Errorf("%w: 预算归属键为空 kind=%s", ErrEvolutionBudget, s.Kind)
	}
	return nil
}

func (s BudgetScope) String() string {
	return string(s.Kind) + ":" + s.Key
}

// EvolutionBudgetAccount 是单个归属层级的累计账户。Limit<=0 表示该层级未配置
// 上限，只记账不拦截；Reserved 是尚未结算的预留，Used 是已确认用量。
type EvolutionBudgetAccount struct {
	Scope    BudgetScope `json:"scope"`
	Limit    int         `json:"limit"`
	Reserved int         `json:"reserved"`
	Used     int         `json:"used"`
	Unknown  int         `json:"unknown,omitempty"`
	Revision int64       `json:"revision"`
}

func (a EvolutionBudgetAccount) Validate() error {
	if err := a.Scope.Validate(); err != nil {
		return err
	}
	if a.Limit < 0 || a.Reserved < 0 || a.Used < 0 || a.Unknown < 0 || a.Revision < 0 {
		return fmt.Errorf("%w: 账户计数非法 scope=%s limit=%d reserved=%d used=%d unknown=%d revision=%d",
			ErrEvolutionBudget, a.Scope.String(), a.Limit, a.Reserved, a.Used, a.Unknown, a.Revision)
	}
	if a.Limit > 0 && a.Used+a.Reserved > a.Limit {
		return fmt.Errorf("%w: 账户超支 scope=%s used=%d reserved=%d limit=%d",
			ErrEvolutionBudget, a.Scope.String(), a.Used, a.Reserved, a.Limit)
	}
	return nil
}

// Available 返回仍可预留的额度；未配置上限时返回进程内最大整数。
func (a EvolutionBudgetAccount) Available() int {
	if a.Limit <= 0 {
		return int(^uint(0) >> 1)
	}
	remaining := a.Limit - a.Used - a.Reserved
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (a EvolutionBudgetAccount) Exhausted() bool {
	return a.Available() <= 0
}

type BudgetReservationState string

const (
	BudgetReservationReserved BudgetReservationState = "reserved"
	BudgetReservationSettled  BudgetReservationState = "settled"
	BudgetReservationReleased BudgetReservationState = "released"
)

type BudgetReservationEntry struct {
	Scope  BudgetScope `json:"scope"`
	Amount int         `json:"amount"`
}

// BudgetReservation 一次周期跨越多个预算层级的原子预留。Settlement 时按条目
// 分摊实际用量，未消耗部分原路释放。
type BudgetReservation struct {
	ID      string                   `json:"id"`
	Entries []BudgetReservationEntry `json:"entries"`
	State   BudgetReservationState   `json:"state"`
	Unknown bool                     `json:"unknown,omitempty"`
}

func (r BudgetReservation) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return fmt.Errorf("%w: 预留缺少 ID", ErrEvolutionBudget)
	}
	if len(r.Entries) == 0 {
		return fmt.Errorf("%w: 预留 %s 缺少条目", ErrEvolutionBudget, r.ID)
	}
	switch r.State {
	case BudgetReservationReserved, BudgetReservationSettled, BudgetReservationReleased:
	default:
		return fmt.Errorf("%w: 预留 %s 状态 %q 非法", ErrEvolutionBudget, r.ID, r.State)
	}
	for _, entry := range r.Entries {
		if err := entry.Scope.Validate(); err != nil {
			return err
		}
		if entry.Amount <= 0 {
			return fmt.Errorf("%w: 预留 %s 条目金额 %d 必须为正", ErrEvolutionBudget, r.ID, entry.Amount)
		}
	}
	return nil
}

func (r BudgetReservation) AmountFor(scope BudgetScope) int {
	total := 0
	for _, entry := range r.Entries {
		if entry.Scope == scope {
			total += entry.Amount
		}
	}
	return total
}

type BudgetSettlementMode string

const (
	BudgetSettlementRelease BudgetSettlementMode = "release"
	BudgetSettlementKnown   BudgetSettlementMode = "known"
	BudgetSettlementUnknown BudgetSettlementMode = "unknown"
)

// EvolutionBudgetState 是账本的可持久化快照。预留与实耗都落在该结构里，
// 通过调用方的 CAS 存储（如设置仓库）跨进程持久化。
type EvolutionBudgetState struct {
	Accounts     []EvolutionBudgetAccount `json:"accounts"`
	Reservations []BudgetReservation      `json:"reservations,omitempty"`
	Revision     int64                    `json:"revision"`
}

func (s EvolutionBudgetState) Validate() error {
	if s.Revision < 0 {
		return fmt.Errorf("%w: 账本 revision=%d 不能为负", ErrEvolutionBudget, s.Revision)
	}
	accounts := make(map[string]bool, len(s.Accounts))
	for _, account := range s.Accounts {
		if err := account.Validate(); err != nil {
			return err
		}
		key := account.Scope.String()
		if accounts[key] {
			return fmt.Errorf("%w: 账本账户重复 scope=%s", ErrEvolutionBudget, key)
		}
		accounts[key] = true
	}
	reservations := make(map[string]bool, len(s.Reservations))
	for _, reservation := range s.Reservations {
		if err := reservation.Validate(); err != nil {
			return err
		}
		if reservations[reservation.ID] {
			return fmt.Errorf("%w: 账本预留重复 id=%s", ErrEvolutionBudget, reservation.ID)
		}
		reservations[reservation.ID] = true
	}
	return nil
}

// Digest 输出账本证据摘要，供审计与测试断言。
func (s EvolutionBudgetState) Digest() string {
	parts := []string{fmt.Sprintf("revision=%d", s.Revision)}
	for _, account := range s.Accounts {
		parts = append(parts, fmt.Sprintf("%s|%d|%d|%d|%d|%d", account.Scope.String(), account.Limit, account.Reserved, account.Used, account.Unknown, account.Revision))
	}
	for _, reservation := range s.Reservations {
		parts = append(parts, fmt.Sprintf("%s|%s|%t", reservation.ID, reservation.State, reservation.Unknown))
	}
	return meta.MetaDigest("rsi.budget.state.v1", parts...)
}

// EvolutionBudgetLedger 是并发安全的预留/结算账本。所有变更方法在内部加锁，
// 调用方无需额外串行化。
type EvolutionBudgetLedger struct {
	mu           sync.Mutex
	accounts     map[string]EvolutionBudgetAccount
	reservations map[string]BudgetReservation
	revision     int64
}

func NewEvolutionBudgetLedger() *EvolutionBudgetLedger {
	return &EvolutionBudgetLedger{
		accounts:     make(map[string]EvolutionBudgetAccount),
		reservations: make(map[string]BudgetReservation),
	}
}

func RestoreEvolutionBudgetLedger(state EvolutionBudgetState) (*EvolutionBudgetLedger, error) {
	if err := state.Validate(); err != nil {
		return nil, err
	}
	ledger := NewEvolutionBudgetLedger()
	for _, account := range state.Accounts {
		ledger.accounts[account.Scope.String()] = account
	}
	for _, reservation := range state.Reservations {
		ledger.reservations[reservation.ID] = reservation
	}
	ledger.revision = state.Revision
	return ledger, nil
}

func (l *EvolutionBudgetLedger) State() EvolutionBudgetState {
	if l == nil {
		return EvolutionBudgetState{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stateLocked()
}

func (l *EvolutionBudgetLedger) stateLocked() EvolutionBudgetState {
	accounts := make([]EvolutionBudgetAccount, 0, len(l.accounts))
	for _, account := range l.accounts {
		accounts = append(accounts, account)
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].Scope.String() < accounts[j].Scope.String() })
	reservations := make([]BudgetReservation, 0, len(l.reservations))
	for _, reservation := range l.reservations {
		reservations = append(reservations, reservation)
	}
	sort.Slice(reservations, func(i, j int) bool { return reservations[i].ID < reservations[j].ID })
	return EvolutionBudgetState{Accounts: accounts, Reservations: reservations, Revision: l.revision}
}

func (l *EvolutionBudgetLedger) Revision() int64 {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.revision
}

func (l *EvolutionBudgetLedger) Account(scope BudgetScope) (EvolutionBudgetAccount, bool) {
	if l == nil {
		return EvolutionBudgetAccount{}, false
	}
	if err := scope.Validate(); err != nil {
		return EvolutionBudgetAccount{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	account, ok := l.accounts[scope.String()]
	return account, ok
}

// EnsureAccount 登记账户；已存在时保留既有额度与计数，避免并发请求用各自
// request limit 互相覆盖目标/用户上限。
func (l *EvolutionBudgetLedger) EnsureAccount(scope BudgetScope, limit int) (EvolutionBudgetAccount, error) {
	if l == nil {
		return EvolutionBudgetAccount{}, fmt.Errorf("%w: 预算账本为空", ErrEvolutionBudget)
	}
	if err := scope.Validate(); err != nil {
		return EvolutionBudgetAccount{}, err
	}
	if limit < 0 {
		return EvolutionBudgetAccount{}, fmt.Errorf("%w: 账户 limit=%d 不能为负 scope=%s", ErrEvolutionBudget, limit, scope.String())
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	key := scope.String()
	if account, ok := l.accounts[key]; ok {
		return account, nil
	}
	account := EvolutionBudgetAccount{Scope: scope, Limit: limit, Revision: 1}
	l.accounts[key] = account
	l.revision++
	return account, nil
}

// SetLimit 更新上限。低于已提交用量的提降会被拒绝，防止限额调整造成既成
// 超支；提高限额后既有预留与未来周期立即恢复可用。
func (l *EvolutionBudgetLedger) SetLimit(scope BudgetScope, limit int) (EvolutionBudgetAccount, error) {
	if l == nil {
		return EvolutionBudgetAccount{}, fmt.Errorf("%w: 预算账本为空", ErrEvolutionBudget)
	}
	if err := scope.Validate(); err != nil {
		return EvolutionBudgetAccount{}, err
	}
	if limit < 0 {
		return EvolutionBudgetAccount{}, fmt.Errorf("%w: 账户 limit=%d 不能为负 scope=%s", ErrEvolutionBudget, limit, scope.String())
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	key := scope.String()
	account, ok := l.accounts[key]
	if !ok {
		account = EvolutionBudgetAccount{Scope: scope, Limit: limit, Revision: 1}
		l.accounts[key] = account
		l.revision++
		return account, nil
	}
	if limit > 0 && limit < account.Used+account.Reserved {
		return EvolutionBudgetAccount{}, fmt.Errorf("%w: scope=%s 新限额 %d 低于已提交 used=%d reserved=%d",
			ErrEvolutionBudget, key, limit, account.Used, account.Reserved)
	}
	account.Limit = limit
	account.Revision++
	l.accounts[key] = account
	l.revision++
	return account, nil
}

// Reserve 原子地为多个层级预留 amount 单位。任一档位余额不足时整体失败，
// 不产生部分预留。
func (l *EvolutionBudgetLedger) Reserve(id string, entries []BudgetReservationEntry) error {
	if l == nil {
		return fmt.Errorf("%w: 预算账本为空", ErrEvolutionBudget)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: 预留 ID 为空", ErrEvolutionBudget)
	}
	if len(entries) == 0 {
		return fmt.Errorf("%w: 预留 %s 缺少条目", ErrEvolutionBudget, id)
	}
	aggregated := make(map[string]BudgetReservationEntry)
	order := make([]string, 0, len(entries))
	for _, entry := range entries {
		if err := entry.Scope.Validate(); err != nil {
			return err
		}
		if entry.Amount <= 0 {
			return fmt.Errorf("%w: 预留 %s 条目金额 %d 必须为正", ErrEvolutionBudget, id, entry.Amount)
		}
		key := entry.Scope.String()
		if _, ok := aggregated[key]; !ok {
			order = append(order, key)
		}
		current := aggregated[key]
		current.Scope = entry.Scope
		current.Amount += entry.Amount
		aggregated[key] = current
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.reservations[id]; exists {
		return fmt.Errorf("%w: 预留 ID 重复 %s", ErrEvolutionBudget, id)
	}
	checked := make([]BudgetReservationEntry, 0, len(order))
	for _, key := range order {
		entry := aggregated[key]
		account, ok := l.accounts[key]
		if !ok {
			return fmt.Errorf("%w: 预留 %s 账户未登记 scope=%s", ErrEvolutionBudget, id, key)
		}
		if account.Available() < entry.Amount {
			return fmt.Errorf("%w: 预留 %s 超出 scope=%s 可用=%d 需要=%d", ErrEvolutionBudget, id, key, account.Available(), entry.Amount)
		}
		checked = append(checked, entry)
	}
	for _, entry := range checked {
		account := l.accounts[entry.Scope.String()]
		account.Reserved += entry.Amount
		account.Revision++
		l.accounts[entry.Scope.String()] = account
	}
	l.reservations[id] = BudgetReservation{ID: id, Entries: checked, State: BudgetReservationReserved}
	l.revision++
	return nil
}

// Settle 结束预留。release 全额释放；known 按实际用量结算并释放余量；
// unknown 表示缺测成本，保守地按预留全额计入 Used 并标记 Unknown，绝不按 0
// 记账后误判充足。
func (l *EvolutionBudgetLedger) Settle(id string, mode BudgetSettlementMode, actual int) error {
	if l == nil {
		return fmt.Errorf("%w: 预算账本为空", ErrEvolutionBudget)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: 结算预留 ID 为空", ErrEvolutionBudget)
	}
	switch mode {
	case BudgetSettlementRelease, BudgetSettlementKnown, BudgetSettlementUnknown:
	default:
		return fmt.Errorf("%w: 结算模式 %q 非法", ErrEvolutionBudget, mode)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	reservation, ok := l.reservations[id]
	if !ok {
		return fmt.Errorf("%w: 结算预留不存在 id=%s", ErrEvolutionBudget, id)
	}
	if reservation.State != BudgetReservationReserved {
		return fmt.Errorf("%w: 预留 %s 已处于 %s 状态", ErrEvolutionBudget, id, reservation.State)
	}
	total := 0
	for _, entry := range reservation.Entries {
		total += entry.Amount
	}
	if mode == BudgetSettlementKnown && (actual < 0 || actual > total) {
		return fmt.Errorf("%w: 预留 %s 实际用量 %d 越界 0..%d", ErrEvolutionBudget, id, actual, total)
	}
	for _, entry := range reservation.Entries {
		account := l.accounts[entry.Scope.String()]
		deduct := 0
		switch mode {
		case BudgetSettlementUnknown:
			deduct = entry.Amount
		case BudgetSettlementKnown:
			deduct = entry.Amount
			if actual < deduct {
				deduct = actual
			}
		}
		account.Reserved -= entry.Amount
		account.Used += deduct
		if mode == BudgetSettlementUnknown {
			account.Unknown++
		}
		account.Revision++
		l.accounts[entry.Scope.String()] = account
	}
	reservation.State = BudgetReservationSettled
	if mode == BudgetSettlementRelease {
		reservation.State = BudgetReservationReleased
	}
	reservation.Unknown = mode == BudgetSettlementUnknown
	l.reservations[id] = reservation
	l.revision++
	return nil
}

// ReleaseStaleReservations 释放在进程重启后仍挂在 reserved 状态的孤儿预留。
// 预留只应由持有它的进程在周期结束时结算；重启即意味着持有者已消失，保留
// 会永久占用额度。
func (l *EvolutionBudgetLedger) ReleaseStaleReservations() (int, error) {
	if l == nil {
		return 0, fmt.Errorf("%w: 预算账本为空", ErrEvolutionBudget)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	released := 0
	for id, reservation := range l.reservations {
		if reservation.State != BudgetReservationReserved {
			continue
		}
		for _, entry := range reservation.Entries {
			account := l.accounts[entry.Scope.String()]
			account.Reserved -= entry.Amount
			if account.Reserved < 0 {
				account.Reserved = 0
			}
			account.Revision++
			l.accounts[entry.Scope.String()] = account
		}
		reservation.State = BudgetReservationReleased
		l.reservations[id] = reservation
		released++
		l.revision++
	}
	return released, nil
}
