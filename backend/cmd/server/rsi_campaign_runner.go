package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	coreexec "github.com/u-ai/backend/internal/extension/kernel/execution"
	"strings"
	"sync"
	"time"

	"os"
	"strconv"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/migration"
	"github.com/u-ai/backend/internal/mindruntime"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	amitialog "log"
)

type RSICampaignPhase string

const (
	CampaignPhaseResearch RSICampaignPhase = "research"
	CampaignPhaseBuild    RSICampaignPhase = "build"
	CampaignPhaseEvaluate RSICampaignPhase = "evaluate"
	CampaignPhaseApply    RSICampaignPhase = "apply"
)

type RSICampaignStatus string

const (
	CampaignStatusQueued            RSICampaignStatus = "queued"
	CampaignStatusRunning           RSICampaignStatus = "running"
	CampaignStatusPaused            RSICampaignStatus = "paused"
	CampaignStatusCancelled         RSICampaignStatus = "cancelled"
	CampaignStatusCompleted         RSICampaignStatus = "completed"
	CampaignStatusFailed            RSICampaignStatus = "failed"
	CampaignStatusWaitingApproval   RSICampaignStatus = "waiting_approval"
	CampaignStatusUnknown           RSICampaignStatus = "unknown"
	CampaignStatusAppliedUnverified RSICampaignStatus = "applied_unverified"
)

// RSIUnknownVerdict 是 unknown 记录按 phase 与真实绑定核实后的三态结论。
type RSIUnknownVerdict string

const (
	RSIUnknownVerdictApplied      RSIUnknownVerdict = "applied"
	RSIUnknownVerdictNotApplied   RSIUnknownVerdict = "not_applied"
	RSIUnknownVerdictUnverifiable RSIUnknownVerdict = "unverifiable"
)

// RSIUnknownReconciliation 持久在 checkpoint_json 的 unknownReconciliation 键中，
// 并投影到记录 JSON，供界面展示待核实原因与允许动作。
type RSIUnknownReconciliation struct {
	Verdict        RSIUnknownVerdict `json:"verdict"`
	Reason         string            `json:"reason,omitempty"`
	AllowedActions []string          `json:"allowedActions,omitempty"`
	CheckedAt      string            `json:"checkedAt,omitempty"`
}

const campaignCheckpointUnknownReconciliation = "unknownReconciliation"
const campaignCheckpointNextRoundStop = "nextRoundStop"

type RSICampaignRecord struct {
	ID                    string                     `gorm:"column:id;primaryKey" json:"id"`
	GoalID                string                     `gorm:"column:goal_id;not null;index" json:"goalId"`
	SpaceID               string                     `gorm:"column:space_id;not null;index" json:"spaceId"`
	TargetKind            string                     `gorm:"column:target_kind;not null" json:"targetKind"`
	TargetID              string                     `gorm:"column:target_id;not null" json:"targetId"`
	Objective             string                     `gorm:"column:objective;not null" json:"objective"`
	SignalKey             string                     `gorm:"column:signal_key;uniqueIndex" json:"signalKey"`
	CompositeScore        float64                    `gorm:"column:composite_score;not null" json:"compositeScore"`
	Phase                 string                     `gorm:"column:phase;not null" json:"phase"`
	Status                string                     `gorm:"column:status;not null" json:"status"`
	Attempt               int                        `gorm:"column:attempt;not null" json:"attempt"`
	MaxAttempts           int                        `gorm:"column:max_attempts;not null" json:"maxAttempts"`
	ConsecutiveFailures   int                        `gorm:"column:consecutive_failures;not null" json:"consecutiveFailures"`
	LeaseID               string                     `gorm:"column:lease_id" json:"leaseId,omitempty"`
	LeaseOwner            string                     `gorm:"column:lease_owner" json:"leaseOwner,omitempty"`
	LeaseExpiresAt        time.Time                  `gorm:"column:lease_expires_at" json:"leaseExpiresAt"`
	CheckpointJSON        string                     `gorm:"column:checkpoint_json" json:"checkpointJson,omitempty"`
	LastCandidateID       string                     `gorm:"column:last_candidate_id" json:"lastCandidateId,omitempty"`
	LastCycleID           string                     `gorm:"column:last_cycle_id" json:"lastCycleId,omitempty"`
	LastError             string                     `gorm:"column:last_error" json:"lastError,omitempty"`
	ForegroundReason      string                     `gorm:"-" json:"foregroundReason,omitempty"`
	UnknownReconciliation *RSIUnknownReconciliation  `gorm:"-" json:"unknownReconciliation,omitempty"`
	NextRoundStop         *interaction.NextRoundStop `gorm:"-" json:"nextRoundStop,omitempty"`
	Revision              int64                      `gorm:"column:revision;not null" json:"revision"`
	CreatedAt             time.Time                  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt             time.Time                  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (RSICampaignRecord) TableName() string {
	return "rsi_campaigns"
}

type RSIOpportunitySignal struct {
	SpaceID     string   `json:"spaceId"`
	OriginType  string   `json:"originType"`
	TargetKind  string   `json:"targetKind"`
	TargetID    string   `json:"targetId"`
	Scope       string   `json:"scope"`
	Objective   string   `json:"objective"`
	SignalRefs  []string `json:"signalRefs"`
	Benefit     float64  `json:"benefit"`
	Risk        float64  `json:"risk"`
	Cost        float64  `json:"cost"`
	MaxAttempts int      `json:"maxAttempts"`
}

type RSICampaignStepOptions struct {
	ForegroundBusy   bool
	BypassAutoEvolve bool
	Payload          map[string]string
	ApprovalID       string
	LeaseDuration    time.Duration
}

type RSICampaignStepResult struct {
	Campaign  RSICampaignRecord `json:"campaign"`
	Cycle     *RSICycleRecord   `json:"cycle,omitempty"`
	Deferred  bool              `json:"deferred,omitempty"`
	DeferCode string            `json:"deferCode,omitempty"`
}

type RSICampaignRunner struct {
	mu             sync.Mutex
	goalMu         sync.Mutex
	foregroundMu   sync.Mutex
	db             *gorm.DB
	orch           *rsiOrchestrator
	research       RSICampaignResearchFunc
	verifyBusiness func(context.Context, RSICampaignRecord, RSIApplicationVerification) (string, error)
	activeCancels  map[string]context.CancelFunc
	leaseOwner     string
	leaseDuration  time.Duration
	foregroundGate chan struct{}
	foregroundWhy  string

	yieldedMu  sync.Mutex
	yieldedIDs map[string]bool

	autonomousMu     sync.Mutex
	autonomousPolicy RSIAutonomousResearchPolicy
}

func (r *RSICampaignRunner) markForegroundYielded(id string) {
	if r == nil || strings.TrimSpace(id) == "" {
		return
	}
	r.yieldedMu.Lock()
	if r.yieldedIDs == nil {
		r.yieldedIDs = map[string]bool{}
	}
	r.yieldedIDs[id] = true
	r.yieldedMu.Unlock()
}

func (r *RSICampaignRunner) clearForegroundYielded(id string) {
	if r == nil || strings.TrimSpace(id) == "" {
		return
	}
	r.yieldedMu.Lock()
	delete(r.yieldedIDs, id)
	r.yieldedMu.Unlock()
}

// ResumeForegroundYielded 把「因前台抢占而让路」的 campaign 重新入队，与用户主动
// 暂停区分开：前者在前台释放后的下一个调度 tick 自动续跑，后者保持 paused 直到
// 用户显式 resume。标记只存在内存中，进程重启后让路记录按 paused 保守处理，不丢任务。
func (r *RSICampaignRunner) ResumeForegroundYielded(ctx context.Context) (int, error) {
	if r == nil || r.db == nil || r.ForegroundPreempted() {
		return 0, nil
	}
	r.yieldedMu.Lock()
	ids := make([]string, 0, len(r.yieldedIDs))
	for id := range r.yieldedIDs {
		ids = append(ids, id)
	}
	r.yieldedMu.Unlock()
	if len(ids) == 0 {
		return 0, nil
	}
	resumed := 0
	var errs []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		now := time.Now().UTC()
		res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
			Where("id = ? AND status = ?", id, string(CampaignStatusPaused)).
			Updates(map[string]any{
				"status":     string(CampaignStatusQueued),
				"last_error": "",
				"revision":   gorm.Expr("revision + 1"),
				"updated_at": now,
			})
		if res.Error != nil {
			errs = append(errs, fmt.Errorf("rsi campaign: resume foreground-yielded %s: %w", id, res.Error))
			continue
		}
		if res.RowsAffected != 1 {
			continue
		}
		r.yieldedMu.Lock()
		delete(r.yieldedIDs, id)
		r.yieldedMu.Unlock()
		resumed++
	}
	return resumed, errors.Join(errs...)
}

var (
	errCampaignForegroundYield = errors.New("rsi campaign: yielded to user foreground")
	errCampaignLeaseLost       = errors.New("rsi campaign: lease lost before step completion")
)

// foregroundChannel 返回当前门控 channel，必要时惰性创建，保证监视器拿到的
// channel 与后续 PreemptForeground 关闭的是同一个。
func (r *RSICampaignRunner) foregroundChannel() chan struct{} {
	if r.foregroundGate == nil {
		r.foregroundGate = make(chan struct{})
	}
	return r.foregroundGate
}

// PreemptForeground 关闭前台门控：进行中的低优先级步骤会被要求让行，新步骤在
// 门控关闭期间不得启动。reason 只用于落库解释，不改变状态语义。
func (r *RSICampaignRunner) PreemptForeground(reason string) {
	if r == nil {
		return
	}
	r.foregroundMu.Lock()
	defer r.foregroundMu.Unlock()
	gate := r.foregroundChannel()
	select {
	case <-gate:
	default:
		close(gate)
	}
	if strings.TrimSpace(reason) != "" {
		r.foregroundWhy = reason
	}
}

// ReleaseForeground 重新放行调度；让路步骤保持落定状态，随后由调度器在下一个
// tick 通过 ResumeForegroundYielded 自动续跑。
func (r *RSICampaignRunner) ReleaseForeground() {
	if r == nil {
		return
	}
	r.foregroundMu.Lock()
	defer r.foregroundMu.Unlock()
	if r.foregroundGate != nil {
		select {
		case <-r.foregroundGate:
			r.foregroundGate = make(chan struct{})
		default:
		}
	}
	r.foregroundWhy = ""
}

func (r *RSICampaignRunner) ForegroundPreempted() bool {
	if r == nil {
		return false
	}
	r.foregroundMu.Lock()
	defer r.foregroundMu.Unlock()
	if r.foregroundGate == nil {
		return false
	}
	select {
	case <-r.foregroundGate:
		return true
	default:
		return false
	}
}

func (r *RSICampaignRunner) ForegroundReason() string {
	if r == nil {
		return ""
	}
	r.foregroundMu.Lock()
	defer r.foregroundMu.Unlock()
	return r.foregroundWhy
}

// watchForegroundGate 在门控关闭时用 errCampaignForegroundYield 取消步骤上下文。
// 返回的停止函数会等待监视 goroutine 退出，避免悬挂的取消调用。
func (r *RSICampaignRunner) watchForegroundGate(ctx context.Context, cancel context.CancelCauseFunc) func() {
	if r == nil || ctx == nil || cancel == nil {
		return func() {}
	}
	r.foregroundMu.Lock()
	gate := r.foregroundChannel()
	r.foregroundMu.Unlock()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-gate:
			r.foregroundMu.Lock()
			closed := false
			if r.foregroundGate != nil {
				select {
				case <-r.foregroundGate:
					closed = true
				default:
				}
			}
			r.foregroundMu.Unlock()
			if closed {
				cancel(errCampaignForegroundYield)
			}
		case <-ctx.Done():
		case <-stop:
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(stop) })
		<-done
	}
}

// stepContextError 返回 ctx 的取消原因，保留调度器注入的哨兵错误，避免统一折叠成
// context.Canceled 后丢失「前台让路 / 租约丢失」语义。
func stepContextError(ctx context.Context) error {
	if ctx == nil || ctx.Err() == nil {
		return nil
	}
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return ctx.Err()
}

// normalizeStepError 把外部组件返回的 context.Canceled/DeadlineExceeded 归一到
// 真正的调度原因，同时保留原始错误链（多个 %w）。
func normalizeStepError(ctx context.Context, err error) error {
	if err == nil {
		return stepContextError(ctx)
	}
	cause := context.Cause(ctx)
	if cause == nil || errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", cause, err)
	}
	return err
}

// stepInterruptionCause 只报告调度器驱动的让路/租约丢失，普通上游取消不算。
func stepInterruptionCause(ctx context.Context) error {
	cause := stepContextError(ctx)
	if errors.Is(cause, errCampaignForegroundYield) || errors.Is(cause, errCampaignLeaseLost) {
		return cause
	}
	return nil
}

func NewRSICampaignRunner(db *gorm.DB, orch *rsiOrchestrator) (*RSICampaignRunner, error) {
	if db != nil {
		if err := migration.ValidateModels(db, &RSICampaignRecord{}); err != nil {
			return nil, fmt.Errorf("rsi campaign: validate table: %w", err)
		}
	}
	hostname, _ := os.Hostname()
	if len(hostname) > 16 {
		hostname = hostname[:16]
	}
	return &RSICampaignRunner{
		db:               db,
		orch:             orch,
		activeCancels:    make(map[string]context.CancelFunc),
		leaseOwner:       "rsi-" + hostname + "-" + strconv.Itoa(os.Getpid()),
		leaseDuration:    2 * time.Minute,
		autonomousPolicy: DefaultRSIAutonomousResearchPolicy(),
	}, nil
}

func (r *RSICampaignRunner) EnqueueGoal(ctx context.Context, goal interaction.EvolutionGoal) (RSICampaignRecord, bool, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: runner or db unavailable")
	}
	if strings.TrimSpace(goal.ID) == "" || strings.TrimSpace(goal.SpaceID) == "" || strings.TrimSpace(goal.Objective) == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: goal id, space and objective are required")
	}
	r.goalMu.Lock()
	defer r.goalMu.Unlock()
	var stored interaction.EvolutionGoalRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", goal.ID, goal.SpaceID).Take(&stored).Error; err != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: load goal: %w", err)
	}
	if stored.LongTerm && stored.Status != string(interaction.EvolutionProposed) {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: long-term goal %s status %s cannot be queued", stored.ID, stored.Status)
	}
	var existing RSICampaignRecord
	err := r.db.WithContext(ctx).Where("signal_key = ? AND goal_id = ? AND space_id = ?", "goal:"+stored.ID, stored.ID, stored.SpaceID).Take(&existing).Error
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: lookup goal campaign: %w", err)
	}
	if stored.Status != string(interaction.EvolutionProposed) {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: goal status %s cannot be queued", stored.Status)
	}
	if stored.LongTerm && stored.CurrentRound > 0 {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: long-term goal %s already advanced to round %d", stored.ID, stored.CurrentRound)
	}
	if stored.Objective != goal.Objective || stored.TargetKind != goal.TargetKind || stored.TargetID != goal.TargetID {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: goal no longer matches persisted record")
	}
	now := time.Now().UTC()
	rec := RSICampaignRecord{
		ID: "cmp-" + uuid.NewString()[:12], GoalID: stored.ID, SpaceID: stored.SpaceID,
		TargetKind: stored.TargetKind, TargetID: stored.TargetID, Objective: stored.Objective,
		SignalKey: "goal:" + stored.ID, Phase: string(CampaignPhaseResearch), Status: string(CampaignStatusQueued),
		MaxAttempts: 5, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	result := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "signal_key"}}, DoNothing: true}).Create(&rec)
	if result.Error != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: queue goal: %w", result.Error)
	}
	if result.RowsAffected == 1 {
		if stored.LongTerm && stored.CurrentRound < 1 {
			cooldown := now.Add(interaction.DefaultLongTermCooldown)
			if _, advanceErr := r.orch.evolutionStore.AdvanceGoalRoundCAS(ctx, stored, 1, &cooldown); advanceErr != nil {
				return rec, true, fmt.Errorf("rsi campaign: mark long-term goal round 1: %w", advanceErr)
			}
		}
		return rec, true, nil
	}
	if err := r.db.WithContext(ctx).Where("signal_key = ? AND goal_id = ? AND space_id = ?", rec.SignalKey, stored.ID, stored.SpaceID).Take(&rec).Error; err != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: load existing goal campaign: %w", err)
	}
	return rec, false, nil
}

// campaignGoalRound 从 signal_key 解析轮次：首轮 "goal:<id>" 记为第 1 轮，
// 后续轮次使用 "goal:<id>:round:<n>"。无法解析时返回 0。
func campaignGoalRound(signalKey, goalID string) int {
	base := "goal:" + goalID
	if signalKey == base {
		return 1
	}
	prefix := base + ":round:"
	if !strings.HasPrefix(signalKey, prefix) {
		return 0
	}
	raw := strings.TrimPrefix(signalKey, prefix)
	round, err := strconv.Atoi(raw)
	if err != nil || round < 2 {
		return 0
	}
	return round
}

// CreateGoalNextRound 为长期目标创建下一轮 campaign：signal_key 带唯一轮次
// （goal:<id>:round:<n>），CurrentRound 以 CAS 单调递增落库，并写入新的冷却
// 截止时间。已存在同轮次 campaign、目标被暂停/取消或目标非长期时都不会产生
// 新轮；调用方需自行保证只有已验证完成的轮次才会触发下一轮。
func (r *RSICampaignRunner) CreateGoalNextRound(ctx context.Context, goalID, spaceID string) (RSICampaignRecord, bool, error) {
	if r == nil || r.orch == nil || r.db == nil || r.orch.evolutionStore == nil {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: runner or db unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSICampaignRecord{}, false, err
	}
	goalID = strings.TrimSpace(goalID)
	spaceID = strings.TrimSpace(spaceID)
	if goalID == "" || spaceID == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: goal id and space id are required")
	}
	r.goalMu.Lock()
	defer r.goalMu.Unlock()
	var row interaction.EvolutionGoalRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", goalID, spaceID).Take(&row).Error; err != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: load long-term goal: %w", err)
	}
	if !row.LongTerm {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: goal %s is not long-term", goalID)
	}
	if row.Status != string(interaction.EvolutionProposed) {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: goal status %s cannot start a next round", row.Status)
	}
	byRound := map[int]RSICampaignRecord{}
	var campaigns []RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("goal_id = ? AND space_id = ?", goalID, spaceID).Find(&campaigns).Error; err != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: list goal campaigns: %w", err)
	}
	for _, item := range campaigns {
		if round := campaignGoalRound(item.SignalKey, goalID); round > 0 {
			byRound[round] = item
		}
	}
	maxRound := 0
	for round := range byRound {
		if round > maxRound {
			maxRound = round
		}
	}
	if maxRound > 0 {
		latest := byRound[maxRound]
		if latest.Status == string(CampaignStatusQueued) || latest.Status == string(CampaignStatusRunning) || latest.Status == string(CampaignStatusPaused) {
			return latest, false, nil
		}
	}
	nextRound := row.CurrentRound + 1
	if nextRound < 1 {
		nextRound = 1
	}
	now := time.Now().UTC()
	advance := func(round int) error {
		cooldown := now.Add(interaction.DefaultLongTermCooldown)
		if _, err := r.orch.evolutionStore.AdvanceGoalRoundCAS(ctx, row, round, &cooldown); err != nil {
			return fmt.Errorf("rsi campaign: advance goal %s to round %d: %w", goalID, round, err)
		}
		return nil
	}
	if existing, ok := byRound[nextRound]; ok {
		if err := advance(nextRound); err != nil {
			return RSICampaignRecord{}, false, err
		}
		return existing, false, nil
	}
	rec := RSICampaignRecord{
		ID: "cmp-" + uuid.NewString()[:12], GoalID: row.ID, SpaceID: row.SpaceID,
		TargetKind: row.TargetKind, TargetID: row.TargetID, Objective: row.Objective,
		SignalKey: fmt.Sprintf("goal:%s:round:%d", row.ID, nextRound),
		Phase:     string(CampaignPhaseResearch), Status: string(CampaignStatusQueued),
		MaxAttempts: 5, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	result := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "signal_key"}}, DoNothing: true}).Create(&rec)
	if result.Error != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: queue next round: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		if err := r.db.WithContext(ctx).Where("signal_key = ?", rec.SignalKey).Take(&rec).Error; err != nil {
			return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: load existing next round: %w", err)
		}
		if err := advance(nextRound); err != nil {
			return RSICampaignRecord{}, false, err
		}
		return rec, false, nil
	}
	if err := advance(nextRound); err != nil {
		return RSICampaignRecord{}, false, err
	}
	return rec, true, nil
}

// materializeDueLongTermRounds 物化已到期的长期目标下一轮：仅当目标仍是
// proposed、冷却已到期（或新证据清除了冷却）、最近一轮已 verified 完成且不
// 存在排队/运行中 campaign 时创建。它不改变 EnqueueGoal/ListQueuedCampaigns
// 的既有语义，只补足"冷却后自动开轮"的触发点。
func (r *RSICampaignRunner) materializeDueLongTermRounds(ctx context.Context, limit int) {
	if r == nil || r.db == nil || limit <= 0 {
		return
	}
	now := time.Now().UTC()
	var goals []interaction.EvolutionGoalRecord
	query := r.db.WithContext(ctx).
		Where("long_term = ?", true).
		Where("status = ?", string(interaction.EvolutionProposed)).
		Where("cooldown_until IS NULL OR cooldown_until <= ?", now)
	if err := query.Limit(limit).Find(&goals).Error; err != nil {
		amitialog.Printf("[original-error] rsi campaign: scan due long-term goals: %v", err)
		return
	}
	for _, goal := range goals {
		if ctx.Err() != nil {
			return
		}
		var latest RSICampaignRecord
		err := r.db.WithContext(ctx).
			Where("goal_id = ? AND space_id = ?", goal.ID, goal.SpaceID).
			Order("created_at DESC, id DESC").
			Limit(1).
			Take(&latest).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			amitialog.Printf("[original-error] rsi campaign: load latest campaign for goal %s: %v", goal.ID, err)
			continue
		}
		if latest.Status != string(CampaignStatusCompleted) {
			continue
		}
		var active int64
		if err := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
			Where("goal_id = ? AND space_id = ? AND status IN ?", goal.ID, goal.SpaceID, []string{
				string(CampaignStatusQueued), string(CampaignStatusRunning), string(CampaignStatusPaused),
				string(CampaignStatusWaitingApproval), string(CampaignStatusAppliedUnverified), string(CampaignStatusUnknown),
			}).
			Count(&active).Error; err != nil {
			amitialog.Printf("[original-error] rsi campaign: count active campaigns for goal %s: %v", goal.ID, err)
			continue
		}
		if active > 0 {
			continue
		}
		if _, _, err := r.CreateGoalNextRound(ctx, goal.ID, goal.SpaceID); err != nil {
			amitialog.Printf("[original-error] rsi campaign: create next round for goal %s: %v", goal.ID, err)
		}
	}
}

func (r *RSICampaignRunner) EnqueueOpportunitySignal(ctx context.Context, sig RSIOpportunitySignal) (RSICampaignRecord, bool, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: runner or db unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSICampaignRecord{}, false, err
	}
	spaceID := strings.TrimSpace(sig.SpaceID)
	if spaceID == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: authenticated space is required")
	}
	scope := strings.TrimSpace(sig.Scope)
	if scope == "" {
		scope = "space:" + spaceID
	}
	objective := strings.TrimSpace(sig.Objective)
	if objective == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: objective is required")
	}
	signalKey := interaction.EvolutionGoalDedupeKey(fmt.Sprintf("%d:%s%s", len(spaceID), spaceID, scope), objective, sig.SignalRefs)

	var existing RSICampaignRecord
	err := r.db.WithContext(ctx).Where("signal_key = ?", signalKey).Take(&existing).Error
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: lookup signal: %w", err)
	}

	scored, err := interaction.EvolutionCompositeScore(interaction.EvolutionGoalMetrics{
		Benefit: sig.Benefit,
		Risk:    sig.Risk,
		Cost:    sig.Cost,
	}, interaction.EvolutionWeightConfig{Benefit: 0.6, Risk: 0.25, Cost: 0.15})
	if err != nil {
		return RSICampaignRecord{}, false, err
	}

	targetKind := strings.TrimSpace(sig.TargetKind)
	if targetKind == "" {
		targetKind = interaction.EvolutionTargetKindStrategy
	}
	targetID := strings.TrimSpace(sig.TargetID)
	if targetID == "" {
		targetID = rsiProviderDefault
	}
	originType := strings.TrimSpace(sig.OriginType)
	if originType == "" {
		originType = "multi_signal"
	}
	goal, _, err := r.orch.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
		OriginType:      originType,
		SpaceID:         spaceID,
		SourceRequestID: "signal:" + signalKey,
		TargetKind:      targetKind,
		TargetID:        targetID,
		Objective:       objective,
		Scope:           scope,
		EvidenceRefs:    sig.SignalRefs,
	})
	if err != nil {
		return RSICampaignRecord{}, false, err
	}
	maxAttempts := sig.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	now := time.Now().UTC()
	rec := RSICampaignRecord{
		ID:             "cmp-" + uuid.NewString()[:12],
		GoalID:         goal.ID,
		SpaceID:        goal.SpaceID,
		TargetKind:     targetKind,
		TargetID:       targetID,
		Objective:      objective,
		SignalKey:      signalKey,
		CompositeScore: scored.Composite,
		Phase:          string(CampaignPhaseResearch),
		Status:         string(CampaignStatusQueued),
		Attempt:        0,
		MaxAttempts:    maxAttempts,
		Revision:       1,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := r.db.WithContext(ctx).Create(&rec).Error; err != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: create record: %w", err)
	}
	return rec, true, nil
}

// EnqueueImprovementProposal 把反思改进建议转成机会信号入队：proposal id 写入
// SignalRefs 作为溯源，分数缺省（旧事件反序列化后为 nil）时回退到按 kind 的保守默认。
func (r *RSICampaignRunner) EnqueueImprovementProposal(ctx context.Context, spaceID string, proposal mindruntime.ImprovementProposal) (RSICampaignRecord, bool, error) {
	if strings.TrimSpace(spaceID) == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: authenticated space is required")
	}
	id := strings.TrimSpace(proposal.ID)
	if id == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: improvement proposal id is required")
	}
	scores := proposal.Scores()
	refs := make([]string, 0, len(proposal.EvidenceRefs)+1)
	refs = append(refs, proposal.EvidenceRefs...)
	refs = append(refs, "proposal:"+id)
	return r.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
		SpaceID:    strings.TrimSpace(spaceID),
		OriginType: "reflection_proposal",
		Objective:  "apply improvement proposal " + id,
		SignalRefs: refs,
		Benefit:    scores.Benefit,
		Risk:       scores.Risk,
		Cost:       scores.Cost,
	})
}

func (r *RSICampaignRunner) EnqueueCampaignFailureEvidence(ctx context.Context, rec RSICampaignRecord) (RSICampaignRecord, bool, error) {
	if strings.TrimSpace(rec.SpaceID) == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: authenticated space is required")
	}
	id := strings.TrimSpace(rec.ID)
	if id == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: campaign id is required")
	}
	scores := mindruntime.DefaultImprovementProposalScores("")
	refs := []string{"campaign:" + id}
	if goalID := strings.TrimSpace(rec.GoalID); goalID != "" {
		refs = append(refs, "goal:"+goalID)
	}
	if candidateID := strings.TrimSpace(rec.LastCandidateID); candidateID != "" {
		refs = append(refs, "candidate:"+candidateID)
	}
	targetKind := strings.TrimSpace(rec.TargetKind)
	if targetKind == "" {
		targetKind = interaction.EvolutionTargetKindStrategy
	}
	targetID := strings.TrimSpace(rec.TargetID)
	if targetID == "" {
		targetID = rsiProviderDefault
	}
	return r.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
		SpaceID:    strings.TrimSpace(rec.SpaceID),
		OriginType: "campaign_failure",
		TargetKind: targetKind,
		TargetID:   targetID,
		Objective:  "resolve campaign failure " + id,
		SignalRefs: refs,
		Benefit:    scores.Benefit,
		Risk:       scores.Risk,
		Cost:       scores.Cost,
	})
}

func (r *RSICampaignRunner) enqueueFailureEvidenceBestEffort(ctx context.Context, rec RSICampaignRecord) {
	if _, _, err := r.EnqueueCampaignFailureEvidence(ctx, rec); err != nil {
		amitialog.Printf("[original-error] rsi campaign: enqueue failure evidence for %s: %v", rec.ID, err)
	}
}

func (r *RSICampaignRunner) RecoverExpiredLeases(ctx context.Context, now time.Time) (int, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("rsi campaign: runner or db unavailable")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("status = ? AND lease_expires_at <= ?", string(CampaignStatusRunning), now).
		Updates(map[string]any{
			"status":           string(CampaignStatusUnknown),
			"lease_id":         "",
			"lease_owner":      "",
			"lease_expires_at": time.Time{},
			"last_error":       "rsi campaign: lease expired while running; outcome requires reconciliation",
			"revision":         gorm.Expr("revision + 1"),
			"updated_at":       now,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("rsi campaign: recover leases: %w", res.Error)
	}
	return int(res.RowsAffected), nil
}

func (r *RSICampaignRunner) MaintainMetaPolicy(ctx context.Context) (RSIMetaMaintenanceResult, error) {
	if r == nil || r.orch == nil {
		return RSIMetaMaintenanceResult{}, errors.New("rsi campaign: runner or orchestrator unavailable")
	}
	controller := r.orch.MetaController()
	if controller == nil {
		return RSIMetaMaintenanceResult{}, nil
	}
	return controller.MaintainMetaPolicy(ctx, "rsi-meta-maintenance", "")
}

// ---------------------------------------------------------------------------
// R06-04 自主探索与用户目标协调
// ---------------------------------------------------------------------------

// RSIAutonomousResearchOrigin 标记由调度空闲期自主创建的研究任务，供界面区分
// 用户显式目标与系统自主任务。
const RSIAutonomousResearchOrigin = "autonomous_research"

// 自主探索跳过原因：对外可读，界面可直接展示为什么本轮没有创建自主任务。
const (
	RSIAutonomousSkipAutoEvolveDisabled   = "auto_evolve_disabled"
	RSIAutonomousSkipForegroundBusy       = "foreground_priority_yield"
	RSIAutonomousSkipUserGoalPriority     = "user_goal_priority"
	RSIAutonomousSkipBusyExistingWork     = "busy_existing_work"
	RSIAutonomousSkipCooldown             = "cooldown"
	RSIAutonomousSkipMaxActive            = "max_active_reached"
	RSIAutonomousSkipThemeActive          = "theme_already_active"
	RSIAutonomousSkipAttemptsExhausted    = "attempts_exhausted"
	RSIAutonomousSkipInsufficientEvidence = "insufficient_evidence"
	RSIAutonomousSkipBudget               = "budget_unavailable"
	RSIAutonomousSkipEnqueued             = "already_enqueued"
)

// RSIAutonomousResearchTheme 是一个受控的自主优化方向：只允许落在预热/检索、
// 工具排序、工作流与插件策略这类可进化对象上，不触碰可信评估与安全上限。
type RSIAutonomousResearchTheme struct {
	Key         string
	TargetKind  string
	TargetID    string
	Objective   string
	Benefit     float64
	Risk        float64
	Cost        float64
	MinEvidence int
}

// DefaultRSIAutonomousResearchThemes 返回默认的自主探索主题目录，顺序即优先级。
func DefaultRSIAutonomousResearchThemes() []RSIAutonomousResearchTheme {
	return []RSIAutonomousResearchTheme{
		{
			Key: "preheat_retrieval", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy",
			Objective: "优化检索预热与召回排序", Benefit: 0.70, Risk: 0.25, Cost: 0.30, MinEvidence: 1,
		},
		{
			Key: "tool_ranking", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: interaction.ToolRankingStrategyTarget,
			Objective: "优化工具选择与排序", Benefit: 0.72, Risk: 0.22, Cost: 0.28, MinEvidence: 1,
		},
		{
			Key: "workflow_plan", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "orchestration.plan",
			Objective: "优化工作流编排与并发控制", Benefit: 0.68, Risk: 0.30, Cost: 0.35, MinEvidence: 1,
		},
		{
			Key: "plugin_strategy", TargetKind: interaction.EvolutionTargetKindPlugin, TargetID: "new-capability",
			Objective: "优化插件能力发现与启用策略", Benefit: 0.65, Risk: 0.35, Cost: 0.40, MinEvidence: 1,
		},
	}
}

// RSIAutonomousResearchPolicy 是自主探索的硬门控：任何一项不满足都不会创建新的
// 自主任务。MaxActivePerSpace/MaxCreatedPerTheme/Cooldown 共同保证 open-ended
// 不会无限占用资源。
type RSIAutonomousResearchPolicy struct {
	Themes              []RSIAutonomousResearchTheme
	MaxActivePerSpace   int
	MaxCreatedPerTheme  int
	Cooldown            time.Duration
	MinBudgetAvailable  int
	RequireMetaEvidence bool
}

func DefaultRSIAutonomousResearchPolicy() RSIAutonomousResearchPolicy {
	return RSIAutonomousResearchPolicy{
		Themes:             append([]RSIAutonomousResearchTheme(nil), DefaultRSIAutonomousResearchThemes()...),
		MaxActivePerSpace:  2,
		MaxCreatedPerTheme: 2,
		Cooldown:           5 * time.Minute,
		MinBudgetAvailable: 1,
	}
}

type RSIAutonomousResearchDecision struct {
	Theme        RSIAutonomousResearchTheme `json:"theme"`
	Eligible     bool                       `json:"eligible"`
	Reason       string                     `json:"reason,omitempty"`
	EvidenceRefs []string                   `json:"evidenceRefs,omitempty"`
	Campaign     *RSICampaignRecord         `json:"campaign,omitempty"`
}

// RSIAutonomousResearchPlan 是本轮自主探索的完整决策，包含被跳过的主题与原因，
// 供界面展示「看到了什么、为什么不做」。
type RSIAutonomousResearchPlan struct {
	SpaceID   string                          `json:"spaceId,omitempty"`
	Decisions []RSIAutonomousResearchDecision `json:"decisions"`
	Created   int                             `json:"created"`
	Skipped   int                             `json:"skipped"`
	Reason    string                          `json:"reason,omitempty"`
}

func (r *RSICampaignRunner) AutonomousResearchPolicy() RSIAutonomousResearchPolicy {
	if r == nil {
		return DefaultRSIAutonomousResearchPolicy()
	}
	r.autonomousMu.Lock()
	defer r.autonomousMu.Unlock()
	if len(r.autonomousPolicy.Themes) == 0 {
		r.autonomousPolicy = DefaultRSIAutonomousResearchPolicy()
	}
	themes := append([]RSIAutonomousResearchTheme(nil), r.autonomousPolicy.Themes...)
	policy := r.autonomousPolicy
	policy.Themes = themes
	return policy
}

func (r *RSICampaignRunner) SetAutonomousResearchPolicy(policy RSIAutonomousResearchPolicy) {
	if r == nil {
		return
	}
	if len(policy.Themes) == 0 {
		policy.Themes = DefaultRSIAutonomousResearchThemes()
	}
	r.autonomousMu.Lock()
	r.autonomousPolicy = policy
	r.autonomousMu.Unlock()
}

func autonomousTargetKey(kind, id string) string {
	return strings.TrimSpace(kind) + "\x00" + strings.TrimSpace(id)
}

var autonomousBlockingStatuses = []string{
	string(CampaignStatusQueued), string(CampaignStatusRunning), string(CampaignStatusPaused),
	string(CampaignStatusWaitingApproval), string(CampaignStatusAppliedUnverified), string(CampaignStatusUnknown),
}

// autonomousActiveTargets 返回该空间当前占用的目标（含 paused/waiting/unknown，
// 避免重复创建与暂停态被绕过）。
func (r *RSICampaignRunner) autonomousActiveTargets(ctx context.Context, spaceID string) (map[string]RSICampaignRecord, error) {
	items := []RSICampaignRecord{}
	if err := r.db.WithContext(ctx).
		Where("space_id = ? AND status IN ?", spaceID, autonomousBlockingStatuses).
		Find(&items).Error; err != nil {
		return nil, fmt.Errorf("rsi campaign: list active campaigns for %s: %w", spaceID, err)
	}
	out := make(map[string]RSICampaignRecord, len(items))
	for _, item := range items {
		out[autonomousTargetKey(item.TargetKind, item.TargetID)] = item
	}
	return out, nil
}

// autonomousUserGoalPriority 报告是否存在进行中的用户显式目标；存在时自主探索
// 必须让路，保证用户目标优先。
func (r *RSICampaignRunner) autonomousUserGoalPriority(ctx context.Context, spaceID string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Joins("JOIN rsi_evolution_goals g ON g.id = rsi_campaigns.goal_id AND g.space_id = rsi_campaigns.space_id").
		Where("rsi_campaigns.space_id = ? AND rsi_campaigns.status IN ? AND g.origin_type = ?",
			spaceID, []string{string(CampaignStatusQueued), string(CampaignStatusRunning)}, "user_explicit").
		Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("rsi campaign: count user-explicit campaigns for %s: %w", spaceID, err)
	}
	return count > 0, nil
}

// autonomousBusyWork 报告该空间是否还有排队或运行中的工作：非空闲不得创建新任务。
func (r *RSICampaignRunner) autonomousBusyWork(ctx context.Context, spaceID string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("space_id = ? AND status IN ?", spaceID, []string{string(CampaignStatusQueued), string(CampaignStatusRunning)}).
		Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("rsi campaign: count busy campaigns for %s: %w", spaceID, err)
	}
	return count > 0, nil
}

type autonomousResearchStats struct {
	active      int64
	lastCreated time.Time
	perTheme    map[string]int
}

// autonomousStats 汇总该空间的自主探索占用、最近创建时间与每个主题的累计创建次数。
// 全部从持久化记录推导，重启后冷却与次数上限仍然生效。
func (r *RSICampaignRunner) autonomousStats(ctx context.Context, spaceID string) (autonomousResearchStats, error) {
	stats := autonomousResearchStats{perTheme: map[string]int{}}
	if err := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Joins("JOIN rsi_evolution_goals g ON g.id = rsi_campaigns.goal_id AND g.space_id = rsi_campaigns.space_id").
		Where("rsi_campaigns.space_id = ? AND g.origin_type = ? AND rsi_campaigns.status IN ?",
			spaceID, RSIAutonomousResearchOrigin, autonomousBlockingStatuses).
		Count(&stats.active).Error; err != nil {
		return stats, fmt.Errorf("rsi campaign: count active autonomous campaigns for %s: %w", spaceID, err)
	}
	rows := []RSICampaignRecord{}
	if err := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Joins("JOIN rsi_evolution_goals g ON g.id = rsi_campaigns.goal_id AND g.space_id = rsi_campaigns.space_id").
		Where("rsi_campaigns.space_id = ? AND g.origin_type = ?", spaceID, RSIAutonomousResearchOrigin).
		Find(&rows).Error; err != nil {
		return stats, fmt.Errorf("rsi campaign: list autonomous campaigns for %s: %w", spaceID, err)
	}
	for _, row := range rows {
		stats.perTheme[autonomousTargetKey(row.TargetKind, row.TargetID)]++
		if row.CreatedAt.After(stats.lastCreated) {
			stats.lastCreated = row.CreatedAt
		}
	}
	return stats, nil
}

// autonomousThemeEvidence 收集同一目标上的失败/待核实/暂停记录作为「新问题」证据。
func (r *RSICampaignRunner) autonomousThemeEvidence(ctx context.Context, spaceID string, theme RSIAutonomousResearchTheme) ([]string, error) {
	rows := []RSICampaignRecord{}
	err := r.db.WithContext(ctx).
		Where("space_id = ? AND target_kind = ? AND target_id = ? AND status IN ?",
			spaceID, theme.TargetKind, theme.TargetID, []string{
				string(CampaignStatusFailed), string(CampaignStatusUnknown), string(CampaignStatusPaused),
			}).
		Order("created_at ASC, id ASC").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("rsi campaign: list theme evidence for %s/%s: %w", theme.TargetKind, theme.TargetID, err)
	}
	refs := make([]string, 0, len(rows))
	for _, row := range rows {
		refs = append(refs, "campaign:"+row.ID)
	}
	return refs, nil
}

func (r *RSICampaignRunner) autonomousBudgetAvailable(policy RSIAutonomousResearchPolicy) bool {
	if r == nil || r.orch == nil {
		return false
	}
	account, ok := r.orch.EvolutionBudgetAccount(interaction.BudgetScope{Kind: interaction.BudgetScopeGlobal, Key: "rsi"})
	if !ok {
		// 全局账户尚未建立表示还没有任何周期消耗预算，不构成阻塞。
		return true
	}
	return account.Available() >= policy.MinBudgetAvailable
}

// CreateAutonomousResearch 在预算、空闲、证据门槛内为该空间创建自主任务。
// 它复用 EnqueueOpportunitySignal 的既有持久化与去重语义，创建出来的就是普通
// campaign：用户可通过 /campaigns 看到，并通过 /campaigns/control 暂停或取消。
func (r *RSICampaignRunner) CreateAutonomousResearch(ctx context.Context, spaceID string) (RSIAutonomousResearchPlan, error) {
	policy := r.AutonomousResearchPolicy()
	plan := RSIAutonomousResearchPlan{SpaceID: strings.TrimSpace(spaceID)}
	if r == nil || r.orch == nil || r.db == nil {
		return plan, errors.New("rsi campaign: runner or db unavailable")
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return plan, errors.New("rsi campaign: authenticated space is required")
	}
	if err := ctx.Err(); err != nil {
		return plan, err
	}
	if !r.orch.IsAutoEvolveEnabled() {
		plan.Reason = RSIAutonomousSkipAutoEvolveDisabled
		return plan, nil
	}
	if r.ForegroundPreempted() {
		plan.Reason = RSIAutonomousSkipForegroundBusy
		return plan, nil
	}
	if !r.autonomousBudgetAvailable(policy) {
		plan.Reason = RSIAutonomousSkipBudget
		return plan, nil
	}

	active, err := r.autonomousActiveTargets(ctx, spaceID)
	if err != nil {
		return plan, err
	}
	userPriority, err := r.autonomousUserGoalPriority(ctx, spaceID)
	if err != nil {
		return plan, err
	}
	busyWork, err := r.autonomousBusyWork(ctx, spaceID)
	if err != nil {
		return plan, err
	}
	stats, err := r.autonomousStats(ctx, spaceID)
	if err != nil {
		return plan, err
	}
	cooldownActive := policy.Cooldown > 0 && !stats.lastCreated.IsZero() && time.Since(stats.lastCreated) < policy.Cooldown

	for _, theme := range policy.Themes {
		decision := RSIAutonomousResearchDecision{Theme: theme}
		maxActiveReached := policy.MaxActivePerSpace > 0 && int(stats.active)+plan.Created >= policy.MaxActivePerSpace
		switch {
		case userPriority:
			decision.Reason = RSIAutonomousSkipUserGoalPriority
		case busyWork:
			decision.Reason = RSIAutonomousSkipBusyExistingWork
		case cooldownActive:
			decision.Reason = RSIAutonomousSkipCooldown
		case maxActiveReached:
			decision.Reason = RSIAutonomousSkipMaxActive
		default:
			key := autonomousTargetKey(theme.TargetKind, theme.TargetID)
			_, themeActive := active[key]
			switch {
			case themeActive:
				decision.Reason = RSIAutonomousSkipThemeActive
			case policy.MaxCreatedPerTheme > 0 && stats.perTheme[key] >= policy.MaxCreatedPerTheme:
				decision.Reason = RSIAutonomousSkipAttemptsExhausted
			default:
				evidence, evidenceErr := r.autonomousThemeEvidence(ctx, spaceID, theme)
				if evidenceErr != nil {
					return plan, evidenceErr
				}
				if policy.RequireMetaEvidence {
					controller := r.orch.MetaController()
					if controller == nil || controller.ExplorationEvidence().Outcomes < theme.MinEvidence {
						decision.Reason = RSIAutonomousSkipInsufficientEvidence
					}
				}
				if decision.Reason == "" && len(evidence) < theme.MinEvidence {
					decision.Reason = RSIAutonomousSkipInsufficientEvidence
				}
				if decision.Reason == "" {
					decision.Eligible = true
					decision.EvidenceRefs = evidence
				}
			}
		}
		if !decision.Eligible {
			plan.Skipped++
			plan.Decisions = append(plan.Decisions, decision)
			continue
		}
		rec, created, err := r.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
			SpaceID:     spaceID,
			OriginType:  RSIAutonomousResearchOrigin,
			TargetKind:  theme.TargetKind,
			TargetID:    theme.TargetID,
			Objective:   theme.Objective,
			SignalRefs:  decision.EvidenceRefs,
			Benefit:     theme.Benefit,
			Risk:        theme.Risk,
			Cost:        theme.Cost,
			MaxAttempts: RSICampaignMaxAttemptsDefault,
		})
		if err != nil {
			return plan, fmt.Errorf("rsi campaign: enqueue autonomous research %s: %w", theme.Key, err)
		}
		if !created {
			decision.Eligible = false
			decision.Reason = RSIAutonomousSkipEnqueued
			plan.Skipped++
			plan.Decisions = append(plan.Decisions, decision)
			continue
		}
		snapshot := rec
		checkpoint := map[string]any{
			"autonomousOrigin":       RSIAutonomousResearchOrigin,
			"autonomousTheme":        theme.Key,
			"autonomousEvidenceRefs": decision.EvidenceRefs,
		}
		raw, marshalErr := json.Marshal(checkpoint)
		if marshalErr != nil {
			return plan, fmt.Errorf("rsi campaign: encode autonomous checkpoint %s: %w", snapshot.ID, marshalErr)
		}
		if updateErr := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
			Where("id = ? AND revision = ?", snapshot.ID, snapshot.Revision).
			Update("checkpoint_json", string(raw)).Error; updateErr != nil {
			return plan, fmt.Errorf("rsi campaign: persist autonomous checkpoint %s: %w", snapshot.ID, updateErr)
		}
		snapshot.CheckpointJSON = string(raw)
		decision.Campaign = &snapshot
		plan.Created++
		plan.Decisions = append(plan.Decisions, decision)
	}
	return plan, nil
}

// ListEvolutionSpaces 返回已有进化目标的空间，供调度器逐空间执行自主探索。
func (r *RSICampaignRunner) ListEvolutionSpaces(ctx context.Context, limit int) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("rsi campaign: db unavailable")
	}
	if limit <= 0 {
		limit = defaultEvolutionSchedulerBatch
	}
	spaces := []string{}
	if err := r.db.WithContext(ctx).Model(&interaction.EvolutionGoalRecord{}).
		Distinct().Limit(limit).Pluck("space_id", &spaces).Error; err != nil {
		return nil, fmt.Errorf("rsi campaign: list evolution spaces: %w", err)
	}
	return spaces, nil
}

// AutonomousResearchTick 跨空间执行一轮自主探索，最多创建 maxCreations 个任务。
func (r *RSICampaignRunner) AutonomousResearchTick(ctx context.Context, maxCreations int) (RSIAutonomousResearchPlan, error) {
	combined := RSIAutonomousResearchPlan{}
	if r == nil || r.orch == nil || r.db == nil {
		return combined, errors.New("rsi campaign: runner or db unavailable")
	}
	if maxCreations <= 0 {
		maxCreations = 1
	}
	spaces, err := r.ListEvolutionSpaces(ctx, maxEvolutionSchedulerBatch)
	if err != nil {
		return combined, err
	}
	for _, space := range spaces {
		if combined.Created >= maxCreations {
			break
		}
		if err := ctx.Err(); err != nil {
			return combined, err
		}
		plan, err := r.CreateAutonomousResearch(ctx, space)
		if err != nil {
			return combined, err
		}
		combined.Created += plan.Created
		combined.Skipped += plan.Skipped
		combined.Decisions = append(combined.Decisions, plan.Decisions...)
	}
	return combined, nil
}

func (r *RSICampaignRunner) ListCampaigns(ctx context.Context, spaceID string, limit, offset int) ([]RSICampaignRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("rsi campaign: db unavailable")
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return nil, 0, errors.New("rsi campaign: authenticated space is required")
	}
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, fmt.Errorf("rsi campaign: invalid pagination limit=%d offset=%d", limit, offset)
	}
	var total int64
	if err := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).Where("space_id = ?", spaceID).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("rsi campaign: count campaigns: %w", err)
	}
	items := []RSICampaignRecord{}
	if err := r.db.WithContext(ctx).Where("space_id = ?", spaceID).Order("created_at DESC, id ASC").Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return nil, 0, fmt.Errorf("rsi campaign: list campaigns: %w", err)
	}
	for index := range items {
		items[index] = items[index].withUnknownReconciliation().withNextRoundStop()
	}
	return items, total, nil
}

func (r *RSICampaignRunner) ListQueuedCampaigns(ctx context.Context, limit int) ([]RSICampaignRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("rsi campaign: db unavailable")
	}
	if limit < 1 || limit > maxEvolutionSchedulerBatch {
		return nil, fmt.Errorf("rsi campaign: invalid queued limit=%d", limit)
	}
	items := []RSICampaignRecord{}
	r.materializeDueLongTermRounds(ctx, limit)
	query := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("(rsi_campaigns.status = ? OR (rsi_campaigns.status = ? AND rsi_campaigns.phase = ?))", string(CampaignStatusQueued), string(CampaignStatusAppliedUnverified), string(CampaignPhaseApply)).
		Where("EXISTS (SELECT 1 FROM rsi_evolution_goals WHERE rsi_evolution_goals.id = rsi_campaigns.goal_id AND rsi_evolution_goals.space_id = rsi_campaigns.space_id AND rsi_evolution_goals.status = ?)", string(interaction.EvolutionProposed))
	if r.research == nil {
		query = query.Where("rsi_campaigns.phase NOT IN ?", []string{string(CampaignPhaseResearch), string(CampaignPhaseBuild), string(CampaignPhaseEvaluate)})
	}
	if r.verifyBusiness == nil {
		query = query.Where("rsi_campaigns.phase <> ?", string(CampaignPhaseApply))
	}
	scan := limit * 4
	if scan > maxEvolutionSchedulerBatch {
		scan = maxEvolutionSchedulerBatch
	}
	if err := query.
		Order("CASE WHEN rsi_campaigns.status = 'applied_unverified' THEN 0 ELSE 1 END, rsi_campaigns.composite_score DESC, rsi_campaigns.created_at ASC, rsi_campaigns.id ASC").
		Limit(scan).
		Find(&items).Error; err != nil {
		return nil, fmt.Errorf("rsi campaign: list queued campaigns: %w", err)
	}
	return fairRoundRobinBySpace(items, limit), nil
}

// ReconcileOrphanGoals 补偿"目标已存、队列未存"的中断：扫描处于 proposed 且
// 尚未关联任何 campaign 的已解析目标并补入队。对账按 goal_id 判定归属，覆盖
// EnqueueGoal 的 goal:<id> signal_key 与其他来源（如机会信号）创建的 campaign，
// 避免同一目标被重复派发；EnqueueGoal 的 signal_key 唯一索引继续兜底并发重跑。
func (r *RSICampaignRunner) ReconcileOrphanGoals(ctx context.Context, limit int) (int, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return 0, errors.New("rsi campaign: runner or db unavailable")
	}
	if r.orch.evolutionStore == nil {
		return 0, errors.New("rsi campaign: evolution store unavailable")
	}
	if limit < 1 || limit > maxEvolutionSchedulerBatch {
		return 0, fmt.Errorf("rsi campaign: invalid orphan reconcile limit=%d", limit)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var rows []interaction.EvolutionGoalRecord
	query := r.db.WithContext(ctx).
		Where("status = ? AND target_kind <> '' AND target_id <> ''", string(interaction.EvolutionProposed)).
		Where("NOT EXISTS (SELECT 1 FROM rsi_campaigns WHERE rsi_campaigns.goal_id = rsi_evolution_goals.id AND rsi_campaigns.space_id = rsi_evolution_goals.space_id)")
	if err := query.Order("created_at ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return 0, fmt.Errorf("rsi campaign: scan orphan goals: %w", err)
	}
	reconciled := 0
	var errs []error
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		goal, err := r.orch.evolutionStore.GetGoal(ctx, row.ID)
		if err != nil {
			errs = append(errs, fmt.Errorf("rsi campaign: load orphan goal %s: %w", row.ID, err))
			continue
		}
		_, created, err := r.EnqueueGoal(ctx, goal)
		if err != nil {
			errs = append(errs, fmt.Errorf("rsi campaign: enqueue orphan goal %s: %w", row.ID, err))
			continue
		}
		if created {
			reconciled++
		}
	}
	return reconciled, errors.Join(errs...)
}

// fairRoundRobinBySpace interleaves queued campaigns across spaces so a busy
// space cannot starve others within one scheduling batch. Per-space ordering by
// creation time is preserved; no space contributes more than ceil(limit/spaces)
// entries in a single batch.
func fairRoundRobinBySpace(items []RSICampaignRecord, limit int) []RSICampaignRecord {
	if len(items) == 0 {
		return items
	}
	bySpace := map[string][]RSICampaignRecord{}
	order := []string{}
	for _, item := range items {
		if _, ok := bySpace[item.SpaceID]; !ok {
			order = append(order, item.SpaceID)
		}
		bySpace[item.SpaceID] = append(bySpace[item.SpaceID], item)
	}
	fair := make([]RSICampaignRecord, 0, limit)
	for len(fair) < limit {
		added := 0
		for _, space := range order {
			if len(fair) >= limit {
				break
			}
			group := bySpace[space]
			if len(group) == 0 {
				continue
			}
			fair = append(fair, group[0])
			bySpace[space] = group[1:]
			added++
		}
		if added == 0 {
			break
		}
	}
	return fair
}

// reconcileApprovalOutcome moves a waiting_approval campaign forward after the
// linked promotion approval was applied or failed. Missing campaigns are not an
// error because cycles can run outside campaign context.
func (r *RSICampaignRunner) reconcileApprovalOutcome(ctx context.Context, spaceID, candidateID, status, lastError string) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("rsi campaign: db unavailable")
	}
	var rec RSICampaignRecord
	err := r.db.WithContext(ctx).
		Where("status = ? AND space_id = ? AND last_candidate_id = ?", string(CampaignStatusWaitingApproval), spaceID, candidateID).
		Take(&rec).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("rsi campaign: load waiting campaign: %w", err)
	}
	checkpoint := map[string]any{}
	if err := json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint); err != nil {
		return false, fmt.Errorf("rsi campaign: decode approval checkpoint: %w", err)
	}
	if checkpoint == nil {
		return false, errors.New("rsi campaign: approval checkpoint is null")
	}
	outcome := map[string]any{
		"status":      status,
		"candidateId": candidateID,
		"at":          time.Now().UTC().Format(time.RFC3339),
	}
	if strings.TrimSpace(lastError) != "" {
		outcome["error"] = lastError
	}
	checkpoint["approvalOutcome"] = outcome
	cpBytes, err := json.Marshal(checkpoint)
	if err != nil {
		return false, fmt.Errorf("rsi campaign: encode approval outcome: %w", err)
	}
	updates := map[string]any{
		"phase":           string(CampaignPhaseApply),
		"status":          status,
		"lease_id":        "",
		"last_error":      lastError,
		"checkpoint_json": string(cpBytes),
		"revision":        rec.Revision + 1,
		"updated_at":      time.Now().UTC(),
	}
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND revision = ?", rec.ID, rec.Revision).
		Updates(updates)
	if res.Error != nil {
		return false, fmt.Errorf("rsi campaign: persist approval outcome: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		// 重复批准或并发回写时，落库方可能已被另一请求推进：若记录已处于同一
		// 目标状态，则视为幂等成功，不再把冲突暴露给调用方。
		var current RSICampaignRecord
		if err := r.db.WithContext(ctx).Where("id = ?", rec.ID).Take(&current).Error; err != nil {
			return false, fmt.Errorf("rsi campaign: approval outcome revision conflict for %s: %w", rec.ID, err)
		}
		if current.Status == status && current.LastCandidateID == candidateID && current.Phase == string(CampaignPhaseApply) {
			return true, nil
		}
		return false, fmt.Errorf("rsi campaign: approval outcome revision conflict for %s", rec.ID)
	}
	return true, nil
}

func (r *RSICampaignRunner) controlGoalCampaigns(ctx context.Context, goalID, spaceID, action string) ([]RSICampaignRecord, error) {
	var campaigns []RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("goal_id = ? AND space_id = ?", goalID, spaceID).Order("id ASC").Find(&campaigns).Error; err != nil {
		return nil, fmt.Errorf("rsi campaign: list goal campaigns: %w", err)
	}
	for index, campaign := range campaigns {
		switch campaign.Status {
		case string(CampaignStatusCompleted), string(CampaignStatusFailed), string(CampaignStatusCancelled):
			continue
		case string(CampaignStatusUnknown), string(CampaignStatusAppliedUnverified):
			return campaigns, fmt.Errorf("rsi campaign: goal campaign %s requires reconciliation: status=%s", campaign.ID, campaign.Status)
		case string(CampaignStatusWaitingApproval):
			if action != "cancel" {
				return campaigns, fmt.Errorf("rsi campaign: goal campaign %s is waiting for approval", campaign.ID)
			}
		case string(CampaignStatusQueued):
			if action == "resume" {
				continue
			}
		case string(CampaignStatusPaused):
			if action == "pause" {
				continue
			}
		case string(CampaignStatusRunning):
		default:
			return campaigns, fmt.Errorf("rsi campaign: unsupported goal campaign status %s", campaign.Status)
		}
		updated, err := r.ControlCampaign(ctx, campaign.ID, spaceID, action)
		if err != nil {
			return campaigns, fmt.Errorf("rsi campaign: control goal campaign %s: %w", campaign.ID, err)
		}
		campaigns[index] = updated
		if updated.Status == string(CampaignStatusUnknown) {
			return campaigns, fmt.Errorf("rsi campaign: goal campaign %s execution outcome is unknown", campaign.ID)
		}
	}
	return campaigns, nil
}

func (r *RSICampaignRunner) ControlCampaign(ctx context.Context, campaignID, spaceID, action string) (RSICampaignRecord, error) {
	if r == nil || r.db == nil {
		return RSICampaignRecord{}, errors.New("rsi campaign: db unavailable")
	}
	if strings.TrimSpace(spaceID) == "" {
		return RSICampaignRecord{}, errors.New("rsi campaign: authenticated space is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var rec RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", campaignID, spaceID).Take(&rec).Error; err != nil {
		return RSICampaignRecord{}, err
	}
	nextStatus := rec.Status
	retryResetCounters := false
	clearLease := false
	clearError := false
	extraUpdates := map[string]any{}
	applyPhaseOverride := false
	var unknownReconciliation *RSIUnknownReconciliation
	retryRejected := false
	var retryRejectErr error
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "pause":
		if rec.Status == string(CampaignStatusRunning) {
			nextStatus = string(CampaignStatusUnknown)
		} else if rec.Status == string(CampaignStatusQueued) {
			nextStatus = string(CampaignStatusPaused)
		} else {
			return RSICampaignRecord{}, fmt.Errorf("rsi campaign: cannot pause status %s", rec.Status)
		}
		clearLease = true
		var activeExperiments int64
		if err := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
			Where("space_id = ? AND status IN ?", rec.SpaceID, []string{string(CampaignStatusQueued), string(CampaignStatusRunning)}).
			Count(&activeExperiments).Error; err != nil {
			return RSICampaignRecord{}, err
		}
		decision, err := task_runtime.DecideForegroundPreemption(task_runtime.ForegroundPreemptionFacts{
			UserForeground:    true,
			ActiveExperiments: int(activeExperiments),
		})
		if err != nil {
			return RSICampaignRecord{}, err
		}
		if decision.MustYield {
			rec.ForegroundReason = decision.Reason
		}
	case "cancel":
		if rec.Status == string(CampaignStatusCompleted) || rec.Status == string(CampaignStatusFailed) || rec.Status == string(CampaignStatusCancelled) {
			return RSICampaignRecord{}, fmt.Errorf("rsi campaign: cannot cancel status %s", rec.Status)
		}
		if rec.Status == string(CampaignStatusWaitingApproval) {
			return r.cancelWaitingApproval(ctx, rec)
		}
		if rec.Status == string(CampaignStatusQueued) || rec.Status == string(CampaignStatusPaused) {
			nextStatus = string(CampaignStatusCancelled)
		} else {
			nextStatus = string(CampaignStatusUnknown)
		}
		clearLease = true
	case "resume":
		if rec.Status == string(CampaignStatusPaused) {
			nextStatus = string(CampaignStatusQueued)
			clearError = true
			encoded, cpErr := clearNextRoundStopCheckpoint(rec)
			if cpErr != nil {
				return RSICampaignRecord{}, cpErr
			}
			extraUpdates["checkpoint_json"] = encoded
		} else {
			return RSICampaignRecord{}, fmt.Errorf("rsi campaign: cannot resume status %s", rec.Status)
		}
	case "retry":
		switch rec.Status {
		case string(CampaignStatusQueued):
			return rec.withUnknownReconciliation(), nil
		case string(CampaignStatusFailed), string(CampaignStatusUnknown):
			if err := r.validateRetryTarget(ctx, rec); err != nil {
				return RSICampaignRecord{}, err
			}
			nextStatus = string(CampaignStatusQueued)
			retryResetCounters = true
			clearLease = true
			checkpoint, checkpointErr := decodeCampaignCheckpoint(rec.CheckpointJSON)
			if checkpointErr != nil {
				return RSICampaignRecord{}, fmt.Errorf("rsi campaign: decode retry checkpoint: %w", checkpointErr)
			}
			if rec.Status == string(CampaignStatusUnknown) {
				reconciliation, reconErr := r.reconcileUnknownCampaign(ctx, rec)
				if reconErr != nil {
					return RSICampaignRecord{}, reconErr
				}
				checkpoint[campaignCheckpointUnknownReconciliation] = reconciliation
				unknownReconciliation = &reconciliation
				allowed := false
				for _, item := range reconciliation.AllowedActions {
					if item == "retry" || item == "verify" {
						allowed = true
						break
					}
				}
				if !allowed {
					// 保留 unknown，只把核实结论落库并拒绝本次重放。
					retryRejected = true
					retryRejectErr = fmt.Errorf("rsi campaign: cannot retry unknown outcome: %s", reconciliation.Reason)
					nextStatus = rec.Status
					retryResetCounters = false
				} else if reconciliation.Verdict == RSIUnknownVerdictApplied {
					// 已生效但未验证：只允许进入既有 apply 核验路径，绝不重放构建/晋升。
					nextStatus = string(CampaignStatusAppliedUnverified)
					applyPhaseOverride = true
					extraUpdates["phase"] = string(CampaignPhaseApply)
				}
			} else {
				delete(checkpoint, campaignCheckpointUnknownReconciliation)
			}
			delete(checkpoint, campaignCheckpointNextRoundStop)
			encoded, encodeErr := json.Marshal(checkpoint)
			if encodeErr != nil {
				return RSICampaignRecord{}, fmt.Errorf("rsi campaign: encode retry checkpoint: %w", encodeErr)
			}
			extraUpdates["checkpoint_json"] = string(encoded)
		default:
			return RSICampaignRecord{}, fmt.Errorf("rsi campaign: cannot retry status %s", rec.Status)
		}
	default:
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: unsupported control action %q", action)
	}
	now := time.Now().UTC()
	updates := map[string]any{"status": nextStatus, "revision": rec.Revision + 1, "updated_at": now}
	for key, value := range extraUpdates {
		updates[key] = value
	}
	if clearLease || retryResetCounters {
		updates["lease_id"] = ""
		updates["lease_owner"] = ""
		updates["lease_expires_at"] = time.Time{}
	}
	if clearError || retryResetCounters {
		updates["last_error"] = ""
	}
	if retryResetCounters {
		updates["attempt"] = 0
		updates["consecutive_failures"] = 0
	}
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND revision = ?", rec.ID, rec.Revision).
		Updates(updates)
	if res.Error != nil {
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: control cas failed: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return RSICampaignRecord{}, errors.New("rsi campaign: control cas conflict")
	}
	r.clearForegroundYielded(rec.ID)
	rec.Status = nextStatus
	rec.Revision++
	rec.UpdatedAt = now
	if clearLease || retryResetCounters {
		rec.LeaseID = ""
		rec.LeaseOwner = ""
		rec.LeaseExpiresAt = time.Time{}
	}
	if clearError || retryResetCounters {
		rec.LastError = ""
	}
	if retryResetCounters {
		rec.Attempt = 0
		rec.ConsecutiveFailures = 0
	}
	if encoded, ok := extraUpdates["checkpoint_json"].(string); ok {
		rec.CheckpointJSON = encoded
	}
	if applyPhaseOverride {
		rec.Phase = string(CampaignPhaseApply)
	}
	if unknownReconciliation != nil {
		rec.UnknownReconciliation = unknownReconciliation
	}
	if nextStatus == string(CampaignStatusUnknown) || nextStatus == string(CampaignStatusCancelled) || nextStatus == string(CampaignStatusPaused) {
		if r.activeCancels != nil {
			if cancel, ok := r.activeCancels[rec.ID]; ok && cancel != nil {
				cancel()
			}
		}
	}
	if retryRejected {
		return rec, retryRejectErr
	}
	return rec, nil
}

func (r *RSICampaignRunner) cancelWaitingApproval(ctx context.Context, rec RSICampaignRecord) (RSICampaignRecord, error) {
	if r.orch == nil || r.orch.db != r.db {
		return RSICampaignRecord{}, errors.New("rsi campaign: approval and campaign must share the same database")
	}
	var checkpoint struct {
		ApprovalID string `json:"approvalId"`
	}
	if err := json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint); err != nil {
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: decode approval checkpoint: %w", err)
	}
	if strings.TrimSpace(checkpoint.ApprovalID) == "" || strings.TrimSpace(rec.LastCandidateID) == "" {
		return RSICampaignRecord{}, errors.New("rsi campaign: approval checkpoint or candidate is missing")
	}
	r.orch.mu.Lock()
	defer r.orch.mu.Unlock()
	now := time.Now().UTC()
	broker, err := r.orch.approvalBroker()
	if err != nil {
		return RSICampaignRecord{}, err
	}
	approval, err := broker.Get(checkpoint.ApprovalID)
	if err != nil {
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: load linked approval: %w", err)
	}
	if approval.SpaceID != rec.SpaceID || approval.Action != "evolution.promote" || approval.TargetID != rec.LastCandidateID {
		return RSICampaignRecord{}, errors.New("rsi campaign: approval context mismatch")
	}
	if approval.Consumed || approval.PromotionState != "ready" || (approval.Status != coreexec.ApprovalStatusPending && approval.Status != coreexec.ApprovalStatusApproved) {
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: approval cannot be revoked: status=%s consumed=%t promotionState=%s promotionError=%s", approval.Status, approval.Consumed, approval.PromotionState, approval.PromotionError)
	}
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&RSICampaignRecord{}).Where("id = ? AND space_id = ? AND status = ? AND revision = ?", rec.ID, rec.SpaceID, string(CampaignStatusWaitingApproval), rec.Revision).Updates(map[string]any{"status": string(CampaignStatusCancelled), "revision": rec.Revision + 1, "updated_at": now})
		if result.Error != nil {
			return fmt.Errorf("rsi campaign: cancel awaiting campaign: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return errors.New("rsi campaign: campaign changed during cancellation")
		}
		return nil
	})
	if err != nil {
		return RSICampaignRecord{}, err
	}
	if err := broker.Revoke(ctx, checkpoint.ApprovalID, coreexec.ApprovalActor{ID: "campaign-runner", PrincipalType: "system"}, "rsi campaign cancelled"); err != nil {
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: revoke linked approval: %w", err)
	}
	rec.Status = string(CampaignStatusCancelled)
	rec.Revision++
	rec.UpdatedAt = now
	return rec, nil
}

func campaignSteppable(rec RSICampaignRecord) bool {
	return rec.Status == string(CampaignStatusQueued) ||
		(rec.Status == string(CampaignStatusAppliedUnverified) && rec.Phase == string(CampaignPhaseApply))
}

func campaignSteppableStatuses(rec RSICampaignRecord) []string {
	if rec.Status == string(CampaignStatusAppliedUnverified) && rec.Phase == string(CampaignPhaseApply) {
		return []string{string(CampaignStatusQueued), string(CampaignStatusAppliedUnverified)}
	}
	return []string{string(CampaignStatusQueued)}
}

// withUnknownReconciliation 从持久化的 checkpoint 投影出待核实结论，供界面直接消费。
func (rec RSICampaignRecord) withUnknownReconciliation() RSICampaignRecord {
	if strings.TrimSpace(rec.CheckpointJSON) == "" {
		return rec
	}
	var checkpoint map[string]any
	if err := json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint); err != nil {
		return rec
	}
	raw, ok := checkpoint[campaignCheckpointUnknownReconciliation]
	if !ok {
		return rec
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return rec
	}
	var reconciliation RSIUnknownReconciliation
	if err := json.Unmarshal(data, &reconciliation); err != nil || reconciliation.Verdict == "" {
		return rec
	}
	rec.UnknownReconciliation = &reconciliation
	return rec
}

// withNextRoundStop 从持久化的 checkpoint 投影出 Meta 下一轮停止结论，供界面
// 直接展示停止类别与原因；未停止或 checkpoint 损坏时保持空值。
func (rec RSICampaignRecord) withNextRoundStop() RSICampaignRecord {
	if strings.TrimSpace(rec.CheckpointJSON) == "" || rec.NextRoundStop != nil {
		return rec
	}
	var checkpoint map[string]any
	if err := json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint); err != nil {
		return rec
	}
	raw, ok := checkpoint[campaignCheckpointNextRoundStop]
	if !ok {
		return rec
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return rec
	}
	var stop interaction.NextRoundStop
	if err := json.Unmarshal(data, &stop); err != nil || !stop.Stopping() {
		return rec
	}
	rec.NextRoundStop = &stop
	return rec
}

// clearNextRoundStopCheckpoint 在用户恢复/重试时移除停止原因，避免陈旧结论
// 继续挂在已恢复的 campaign 上。返回更新后的 checkpoint JSON。
func clearNextRoundStopCheckpoint(rec RSICampaignRecord) (string, error) {
	checkpoint, err := decodeCampaignCheckpoint(rec.CheckpointJSON)
	if err != nil {
		return "", fmt.Errorf("rsi campaign: decode stop checkpoint: %w", err)
	}
	delete(checkpoint, campaignCheckpointNextRoundStop)
	encoded, err := json.Marshal(checkpoint)
	if err != nil {
		return "", fmt.Errorf("rsi campaign: encode stop checkpoint: %w", err)
	}
	return string(encoded), nil
}

func decodeCampaignCheckpoint(raw string) (map[string]any, error) {
	checkpoint := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return checkpoint, nil
	}
	if err := json.Unmarshal([]byte(raw), &checkpoint); err != nil {
		return nil, fmt.Errorf("decode campaign checkpoint: %w", err)
	}
	if checkpoint == nil {
		checkpoint = map[string]any{}
	}
	return checkpoint, nil
}

// reconcileUnknownCampaign 按 phase 与真实绑定核实 unknown 记录，产出三态结论与允许动作。
// 它只读目标存储、审批 broker 与线上绑定，不执行任何安装或发消息副作用。
func (r *RSICampaignRunner) reconcileUnknownCampaign(ctx context.Context, rec RSICampaignRecord) (RSIUnknownReconciliation, error) {
	if r == nil || r.db == nil {
		return RSIUnknownReconciliation{}, errors.New("rsi campaign: runner or db unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIUnknownReconciliation{}, err
	}
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	fromVerification := func(verdict RSIUnknownVerdict, reason string, err error) RSIUnknownReconciliation {
		if err != nil {
			return RSIUnknownReconciliation{Verdict: RSIUnknownVerdictUnverifiable, Reason: reason, AllowedActions: []string{"inspect", "cancel"}, CheckedAt: checkedAt}
		}
		actions := []string{"inspect", "cancel"}
		switch verdict {
		case RSIUnknownVerdictApplied:
			actions = []string{"verify"}
		case RSIUnknownVerdictNotApplied:
			actions = []string{"retry"}
		}
		return RSIUnknownReconciliation{Verdict: verdict, Reason: reason, AllowedActions: actions, CheckedAt: checkedAt}
	}
	checkpoint, err := decodeCampaignCheckpoint(rec.CheckpointJSON)
	if err != nil {
		return RSIUnknownReconciliation{Verdict: RSIUnknownVerdictUnverifiable, Reason: err.Error(), AllowedActions: []string{"inspect", "cancel"}, CheckedAt: checkedAt}, nil
	}
	switch RSICampaignPhase(rec.Phase) {
	case CampaignPhaseResearch:
		return RSIUnknownReconciliation{
			Verdict:        RSIUnknownVerdictNotApplied,
			Reason:         "research phase has no external side effects",
			AllowedActions: []string{"retry"},
			CheckedAt:      checkedAt,
		}, nil
	case CampaignPhaseBuild, CampaignPhaseEvaluate:
		if strings.TrimSpace(rec.LastCandidateID) != "" {
			verdict, reason, probeErr := r.reconcileCandidateApplication(ctx, rec)
			return fromVerification(verdict, reason, probeErr), nil
		}
		approvalID, _ := checkpoint["approvalId"].(string)
		if strings.TrimSpace(approvalID) == "" {
			return RSIUnknownReconciliation{
				Verdict:        RSIUnknownVerdictNotApplied,
				Reason:         "no promotion candidate or linked approval evidence",
				AllowedActions: []string{"retry"},
				CheckedAt:      checkedAt,
			}, nil
		}
		return r.reconcileLinkedApproval(approvalID, checkedAt), nil
	case CampaignPhaseApply:
		if strings.TrimSpace(rec.LastCandidateID) == "" {
			return RSIUnknownReconciliation{
				Verdict:        RSIUnknownVerdictUnverifiable,
				Reason:         "apply phase is missing promotion candidate evidence",
				AllowedActions: []string{"inspect", "cancel"},
				CheckedAt:      checkedAt,
			}, nil
		}
		verdict, reason, probeErr := r.reconcileCandidateApplication(ctx, rec)
		return fromVerification(verdict, reason, probeErr), nil
	default:
		return RSIUnknownReconciliation{
			Verdict:        RSIUnknownVerdictUnverifiable,
			Reason:         fmt.Sprintf("unsupported campaign phase %q", rec.Phase),
			AllowedActions: []string{"inspect", "cancel"},
			CheckedAt:      checkedAt,
		}, nil
	}
}

// reconcileCandidateApplication 用持久化的候选证据与线上 champion/绑定比对，判断
// 「已生效 / 未生效 / 无法核实」。候选未 promoted 视为未生效；已 promoted 但线上
// 核对不一致时不得判定为可重试，必须落入无法核实。
func (r *RSICampaignRunner) reconcileCandidateApplication(ctx context.Context, rec RSICampaignRecord) (RSIUnknownVerdict, string, error) {
	if r.orch == nil || r.orch.evolutionStore == nil {
		return RSIUnknownVerdictUnverifiable, "evolution store unavailable", errors.New("rsi campaign: evolution store unavailable")
	}
	candidateID := strings.TrimSpace(rec.LastCandidateID)
	cand, err := r.orch.evolutionStore.Get(candidateID)
	if err != nil {
		return RSIUnknownVerdictUnverifiable, "promotion candidate is unreadable: " + err.Error(), fmt.Errorf("rsi campaign: load promotion candidate %s: %w", candidateID, err)
	}
	if cand.State != interaction.EvolutionPromoted {
		return RSIUnknownVerdictNotApplied, fmt.Sprintf("candidate %s state=%s not promoted", cand.ID, cand.State), nil
	}
	verification, err := r.orch.VerifyCampaignApplication(ctx, rec)
	if err != nil {
		return RSIUnknownVerdictUnverifiable, "live application verification failed: " + err.Error(), fmt.Errorf("rsi campaign: verify live application: %w", err)
	}
	if !verification.Verified {
		return RSIUnknownVerdictUnverifiable, "promotion is recorded but live binding does not match: " + verification.Reason, nil
	}
	return RSIUnknownVerdictApplied, "live champion and binding match promoted candidate " + cand.ID, nil
}

// reconcileLinkedApproval 在候选证据缺失时改用关联审批的状态判定 unknown。
// 仍处 pending 的审批不允许重放，避免重复创建晋升审批（重复发消息）。
func (r *RSICampaignRunner) reconcileLinkedApproval(approvalID, checkedAt string) RSIUnknownReconciliation {
	unverifiable := func(reason string) RSIUnknownReconciliation {
		return RSIUnknownReconciliation{Verdict: RSIUnknownVerdictUnverifiable, Reason: reason, AllowedActions: []string{"inspect", "cancel"}, CheckedAt: checkedAt}
	}
	if r.orch == nil {
		return unverifiable("orchestrator unavailable")
	}
	broker, err := r.orch.approvalBroker()
	if err != nil {
		return unverifiable("linked approval broker unavailable: " + err.Error())
	}
	appr, err := broker.Get(approvalID)
	if err != nil {
		return unverifiable("linked approval is unreadable: " + err.Error())
	}
	if appr.Action != "evolution.promote" {
		return unverifiable(fmt.Sprintf("linked approval %s action=%s is not a promotion", approvalID, appr.Action))
	}
	switch {
	case appr.Status == coreexec.ApprovalStatusPending && !appr.Consumed:
		return RSIUnknownReconciliation{
			Verdict:        RSIUnknownVerdictNotApplied,
			Reason:         fmt.Sprintf("linked promotion approval %s is still pending", approvalID),
			AllowedActions: []string{"approve", "cancel"},
			CheckedAt:      checkedAt,
		}
	case appr.Status == coreexec.ApprovalStatusDenied || appr.Status == coreexec.ApprovalStatusCancelled:
		return RSIUnknownReconciliation{
			Verdict:        RSIUnknownVerdictNotApplied,
			Reason:         fmt.Sprintf("linked promotion approval %s was %s", approvalID, appr.Status),
			AllowedActions: []string{"retry"},
			CheckedAt:      checkedAt,
		}
	case appr.Status == coreexec.ApprovalStatusExpired:
		return RSIUnknownReconciliation{
			Verdict:        RSIUnknownVerdictNotApplied,
			Reason:         fmt.Sprintf("linked promotion approval %s expired", approvalID),
			AllowedActions: []string{"retry"},
			CheckedAt:      checkedAt,
		}
	case appr.Status == coreexec.ApprovalStatusApproved:
		switch appr.PromotionState {
		case "applied_unverified":
			return RSIUnknownReconciliation{
				Verdict:        RSIUnknownVerdictApplied,
				Reason:         fmt.Sprintf("linked promotion approval %s reports applied_unverified", approvalID),
				AllowedActions: []string{"verify"},
				CheckedAt:      checkedAt,
			}
		case "unknown", "applying":
			return unverifiable(fmt.Sprintf("linked promotion approval %s outcome is %s", approvalID, appr.PromotionState))
		case "", "ready":
			return RSIUnknownReconciliation{
				Verdict:        RSIUnknownVerdictNotApplied,
				Reason:         fmt.Sprintf("linked promotion approval %s is approved but promotion has not run", approvalID),
				AllowedActions: []string{"inspect", "cancel"},
				CheckedAt:      checkedAt,
			}
		default:
			return unverifiable(fmt.Sprintf("linked promotion approval %s promotion state %q is not authoritative", approvalID, appr.PromotionState))
		}
	default:
		return unverifiable(fmt.Sprintf("linked promotion approval %s status=%s consumed=%t is not authoritative", approvalID, appr.Status, appr.Consumed))
	}
}

// validateRetryTarget 在重试前校验 owning goal 仍允许执行且目标未被并发改变。
func (r *RSICampaignRunner) validateRetryTarget(ctx context.Context, rec RSICampaignRecord) error {
	if r == nil || r.db == nil {
		return errors.New("rsi campaign: runner or db unavailable")
	}
	if strings.TrimSpace(rec.GoalID) == "" {
		return nil
	}
	var goal interaction.EvolutionGoalRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", rec.GoalID, rec.SpaceID).Take(&goal).Error; err != nil {
		return fmt.Errorf("rsi campaign: load owning goal for retry: %w", err)
	}
	if goal.Status != string(interaction.EvolutionProposed) {
		return fmt.Errorf("rsi campaign: owning goal %s status %s cannot be retried", goal.ID, goal.Status)
	}
	if strings.TrimSpace(goal.TargetKind) != "" && goal.TargetKind != rec.TargetKind {
		return fmt.Errorf("rsi campaign: owning goal %s target kind %s does not match campaign %s", goal.ID, goal.TargetKind, rec.TargetKind)
	}
	if strings.TrimSpace(goal.TargetID) != "" && goal.TargetID != rec.TargetID {
		return fmt.Errorf("rsi campaign: owning goal %s target id %s does not match campaign %s", goal.ID, goal.TargetID, rec.TargetID)
	}
	return nil
}

const rsiNextRoundHistoryLimit = 50

// applyNextRoundPlan enriches a build/evaluate checkpoint with the planner's
// next-round decision and propagates the selected candidate IDs into the cycle
// payload so the decision is actually carried by the produced candidate. The
// returned plan feeds the explicit RSIEvolutionCycleRequest.NextRound field;
// user-supplied payload keys never override it.
func (r *RSICampaignRunner) applyNextRoundPlan(ctx context.Context, rec RSICampaignRecord, checkpoint map[string]any, payload map[string]string) (interaction.EvolutionNextRoundPlan, error) {
	if r == nil || r.orch == nil || len(rec.GoalID) == 0 {
		return interaction.EvolutionNextRoundPlan{}, nil
	}
	plan, err := r.orch.PlanNextRoundCandidates(ctx, rec.GoalID, rsiNextRoundHistoryLimit)
	if err != nil {
		checkpoint["nextRoundPlanError"] = err.Error()
		return interaction.EvolutionNextRoundPlan{}, err
	}
	checkpoint["nextRoundPlan"] = plan
	if len(plan.CandidateIDs) > 0 {
		payload["nextRoundCandidateIds"] = strings.Join(plan.CandidateIDs, ",")
	}
	if plan.Decision.Digest != "" {
		payload["nextRoundDecisionDigest"] = plan.Decision.Digest
	}
	if plan.Decision.StopReason != "" {
		payload["nextRoundStopReason"] = plan.Decision.StopReason
	}
	return plan, nil
}

// finalizeGoalAfterCampaign 在 campaign 已验证完成后收敛目标状态：一次性目标
// 置为 promoted 终态；长期目标记录当前轮次并进入默认冷却期（下一轮由
// materializeDueLongTermRounds 在冷却到期或新证据出现后创建）。失败/预算耗
// 尽路径不会到达这里，因而不会开新轮，也保留既有 retry 语义。
func (r *RSICampaignRunner) finalizeGoalAfterCampaign(ctx context.Context, rec RSICampaignRecord) error {
	if r == nil || r.db == nil || r.orch == nil || r.orch.evolutionStore == nil {
		return errors.New("rsi campaign: runner or evolution store unavailable")
	}
	if strings.TrimSpace(rec.GoalID) == "" {
		return nil
	}
	var row interaction.EvolutionGoalRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", rec.GoalID, rec.SpaceID).Take(&row).Error; err != nil {
		return fmt.Errorf("rsi campaign: reload finalized goal: %w", err)
	}
	if !row.LongTerm {
		if _, err := r.orch.evolutionStore.CompleteGoalCAS(ctx, row, interaction.EvolutionPromoted); err != nil {
			return fmt.Errorf("rsi campaign: complete goal %s: %w", row.ID, err)
		}
		return nil
	}
	round := campaignGoalRound(rec.SignalKey, row.ID)
	if round < 1 {
		round = row.CurrentRound + 1
	}
	if round < row.CurrentRound {
		round = row.CurrentRound
	}
	cooldown := time.Now().UTC().Add(interaction.DefaultLongTermCooldown)
	if _, err := r.orch.evolutionStore.AdvanceGoalRoundCAS(ctx, row, round, &cooldown); err != nil {
		return fmt.Errorf("rsi campaign: advance goal %s to round %d: %w", row.ID, round, err)
	}
	return nil
}

func (r *RSICampaignRunner) StepCampaign(ctx context.Context, campaignID, spaceID string, opts RSICampaignStepOptions) (RSICampaignStepResult, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return RSICampaignStepResult{}, errors.New("rsi campaign: runner unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSICampaignStepResult{}, err
	}
	if strings.TrimSpace(spaceID) == "" {
		return RSICampaignStepResult{}, errors.New("rsi campaign: authenticated space is required")
	}
	var rec RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", campaignID, spaceID).Take(&rec).Error; err != nil {
		return RSICampaignStepResult{}, err
	}
	if !opts.BypassAutoEvolve && !r.orch.IsAutoEvolveEnabled() {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "auto_evolve_disabled"}, nil
	}
	if opts.ForegroundBusy || r.ForegroundPreempted() {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "foreground_priority_yield"}, nil
	}
	if strings.TrimSpace(rec.GoalID) != "" {
		var goal interaction.EvolutionGoalRecord
		if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", rec.GoalID, rec.SpaceID).Take(&goal).Error; err != nil {
			return RSICampaignStepResult{Campaign: rec}, fmt.Errorf("rsi campaign: load owning goal: %w", err)
		}
		if goal.Status != string(interaction.EvolutionProposed) {
			return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "goal_status_" + goal.Status}, nil
		}
	}
	if !campaignSteppable(rec) {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "status_" + rec.Status}, nil
	}
	if r.research == nil && (rec.Phase == string(CampaignPhaseResearch) || rec.Phase == string(CampaignPhaseBuild) || rec.Phase == string(CampaignPhaseEvaluate)) {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "research_executor_unavailable"}, nil
	}
	if rec.Phase == string(CampaignPhaseApply) && r.verifyBusiness == nil {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "business_verifier_unavailable"}, nil
	}
	if rec.Attempt >= rec.MaxAttempts || rec.ConsecutiveFailures >= 3 {
		previousStatus := rec.Status
		rec.Status = string(CampaignStatusFailed)
		if previousStatus == string(CampaignStatusAppliedUnverified) {
			rec.Status = string(CampaignStatusUnknown)
		}
		rec.LastError = "budget or consecutive failure limit exhausted"
		rec.Revision++
		res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
			Where("id = ? AND revision = ? AND status = ?", rec.ID, rec.Revision-1, previousStatus).
			Updates(map[string]any{"status": rec.Status, "last_error": rec.LastError, "revision": rec.Revision, "updated_at": time.Now().UTC()})
		if res.Error != nil {
			return RSICampaignStepResult{}, fmt.Errorf("rsi campaign: persist exhausted budget: %w", res.Error)
		}
		if res.RowsAffected != 1 {
			return RSICampaignStepResult{}, errors.New("rsi campaign: exhausted budget cas conflict")
		}
		r.enqueueFailureEvidenceBestEffort(ctx, rec)
		return RSICampaignStepResult{Campaign: rec}, errors.New(rec.LastError)
	}

	leaseDur := opts.LeaseDuration
	if leaseDur <= 0 {
		leaseDur = r.leaseDuration
	}
	if leaseDur <= 0 {
		leaseDur = 2 * time.Minute
	}
	now := time.Now().UTC()
	leaseID := "lease-" + uuid.NewString()[:12]
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND revision = ? AND status IN ?", rec.ID, rec.Revision, campaignSteppableStatuses(rec)).
		Updates(map[string]any{
			"status":           string(CampaignStatusRunning),
			"lease_id":         leaseID,
			"lease_owner":      r.leaseOwner,
			"lease_expires_at": now.Add(leaseDur),
			"attempt":          rec.Attempt + 1,
			"revision":         rec.Revision + 1,
			"updated_at":       now,
		})
	if res.Error != nil {
		return RSICampaignStepResult{}, res.Error
	}
	if res.RowsAffected != 1 {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "lease_conflict"}, nil
	}
	rec.Status = string(CampaignStatusRunning)
	rec.LeaseID = leaseID
	rec.Attempt++
	rec.Revision++

	stepCtx, stepCancel := context.WithCancelCause(ctx)
	r.mu.Lock()
	if r.activeCancels == nil {
		r.activeCancels = make(map[string]context.CancelFunc)
	}
	r.activeCancels[rec.ID] = func() { stepCancel(context.Canceled) }
	r.mu.Unlock()
	defer func() {
		stepCancel(nil)
		r.mu.Lock()
		delete(r.activeCancels, rec.ID)
		r.mu.Unlock()
	}()
	stopGateWatch := r.watchForegroundGate(stepCtx, stepCancel)
	defer stopGateWatch()

	heartbeatStop := make(chan struct{})
	heartbeatDone := make(chan struct{})
	var heartbeatOnce sync.Once
	stopHeartbeat := func() { heartbeatOnce.Do(func() { close(heartbeatStop) }) }
	defer func() {
		stopHeartbeat()
		<-heartbeatDone
	}()
	go func() {
		defer close(heartbeatDone)
		interval := leaseDur / 3
		if interval <= 0 {
			interval = leaseDur
		}
		if interval <= 0 {
			interval = time.Millisecond
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stepCtx.Done():
				return
			case <-heartbeatStop:
				return
			case <-ticker.C:
				res := r.db.WithContext(stepCtx).Model(&RSICampaignRecord{}).
					Where("id = ? AND revision = ? AND lease_id = ? AND status = ?", rec.ID, rec.Revision, leaseID, string(CampaignStatusRunning)).
					Update("lease_expires_at", time.Now().UTC().Add(leaseDur))
				if res.Error != nil {
					stepCancel(fmt.Errorf("%w: renew lease: %w", errCampaignLeaseLost, res.Error))
					return
				}
				if res.RowsAffected != 1 {
					stepCancel(fmt.Errorf("%w: renew affected rows=%d", errCampaignLeaseLost, res.RowsAffected))
					return
				}
			}
		}
	}()

	checkpoint := map[string]any{}
	if strings.TrimSpace(rec.CheckpointJSON) != "" {
		if err := json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint); err != nil {
			decodeErr := fmt.Errorf("rsi campaign: decode checkpoint: %w", err)
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = decodeErr.Error()
			rec.ConsecutiveFailures++
			rec.LeaseID = ""
			rec.Revision++
			rec.UpdatedAt = time.Now().UTC()
			finishCtx, cancel := context.WithTimeout(context.WithoutCancel(stepCtx), 2*time.Second)
			defer cancel()
			return RSICampaignStepResult{Campaign: rec}, errors.Join(decodeErr, r.finishStep(finishCtx, rec, leaseID))
		}
	}

	var phaseErr error
	switch RSICampaignPhase(rec.Phase) {
	case CampaignPhaseResearch:
		research, researchErr := r.research(stepCtx, rec)
		researchErr = normalizeStepError(stepCtx, researchErr)
		if researchErr != nil {
			phaseErr = fmt.Errorf("rsi campaign: research: %w", researchErr)
			rec.LastError = phaseErr.Error()
			if errors.Is(researchErr, errCampaignForegroundYield) {
				rec.Status = string(CampaignStatusPaused)
			} else {
				rec.Status = string(CampaignStatusUnknown)
				rec.ConsecutiveFailures++
			}
			break
		}
		if researchErr = validateResearchResult(rec, research); researchErr != nil {
			phaseErr = fmt.Errorf("rsi campaign: validate research result: %w", researchErr)
			rec.Status = string(CampaignStatusUnknown)
			rec.ConsecutiveFailures++
			rec.LastError = phaseErr.Error()
			break
		}
		rec.ConsecutiveFailures = 0
		rec.LastError = ""
		checkpoint["research"] = research
		rec.Phase = string(CampaignPhaseBuild)
		rec.Status = string(CampaignStatusQueued)
	case CampaignPhaseBuild, CampaignPhaseEvaluate:
		var research RSICampaignResearchResult
		rawResearch, marshalErr := json.Marshal(checkpoint["research"])
		if marshalErr != nil {
			phaseErr = fmt.Errorf("rsi campaign: encode research checkpoint: %w", marshalErr)
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = phaseErr.Error()
			break
		}
		if err := json.Unmarshal(rawResearch, &research); err != nil {
			phaseErr = fmt.Errorf("rsi campaign: decode research checkpoint: %w", err)
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = phaseErr.Error()
			break
		}
		if err := validateResearchResult(rec, research); err != nil {
			phaseErr = fmt.Errorf("rsi campaign: validate research checkpoint: %w", err)
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = phaseErr.Error()
			break
		}
		payload := make(map[string]string, len(research.Payload)+len(opts.Payload))
		for key, value := range research.Payload {
			payload[key] = value
		}
		for key, value := range opts.Payload {
			payload[key] = value
		}
		stripReservedNextRoundPayload(payload)
		plan, planErr := r.applyNextRoundPlan(stepCtx, rec, checkpoint, payload)
		var nextRoundStop interaction.NextRoundStop
		if planErr == nil {
			nextRoundStop = interaction.ClassifyNextRoundStop(plan.Decision.StopReason, len(plan.CandidateIDs))
		}
		var cycleRec RSICycleRecord
		var cycleErr error
		if nextRoundStop.Stopping() {
			// Meta 明确停止：本轮不再触发任何模型调用或构建，按类别收敛到可恢复
			// 状态并落库原因（预算/无候选/目标已满足暂停等待用户或新证据，重复失败
			// 落入 failed 由既有 retry 恢复）。元进化 stop 不是 unknown 失败。
			rec.LastError = nextRoundStop.Detail
			rec.ConsecutiveFailures = 0
			rec.NextRoundStop = &nextRoundStop
			checkpoint[campaignCheckpointNextRoundStop] = nextRoundStop
			if nextRoundStop.Class == interaction.NextRoundStopClassFailure {
				rec.Status = string(CampaignStatusFailed)
				cycleErr = fmt.Errorf("%s", nextRoundStop.Detail)
			} else {
				rec.Status = string(CampaignStatusPaused)
			}
		} else {
			cycleReq := RSIEvolutionCycleRequest{
				TargetKind: rec.TargetKind,
				TargetID:   rec.TargetID,
				Objective:  rec.Objective,
				Source:     "continuity-campaign",
				Explicit:   true,
				SpaceID:    rec.SpaceID,
				GoalID:     rec.GoalID,
				ApproverID: "continuity-worker",
				ApprovalID: opts.ApprovalID,
				Payload:    payload,
				Notes:      research.Summary,
			}
			if planErr == nil && len(plan.CandidateIDs) > 0 {
				cycleReq.NextRound = &RSINextRoundExecution{
					CandidateIDs:          plan.CandidateIDs,
					DecisionDigest:        plan.Decision.Digest,
					PolicyDigest:          plan.Decision.PolicyDigest,
					StopReason:            plan.Decision.StopReason,
					TotalCostMicro:        plan.TotalCostMicro,
					PerCandidateCostMicro: plan.PerCandidateCostMicro,
					MaxExpansions:         plan.MaxExpansions,
				}
			}
			cycleRec, cycleErr = r.orch.RunEvolutionCycle(stepCtx, cycleReq)
		}
		if nextRoundStop.Stopping() {
			// 停止结论已在上方收敛，绝不进入正常成功/失败分支覆盖状态。
		} else if cycleErr != nil {
			cycleErr = normalizeStepError(stepCtx, cycleErr)
			rec.LastError = cycleErr.Error()
			if errors.Is(cycleErr, interaction.ErrEvolutionBudget) {
				// 预算耗尽只暂停当前 campaign，不记连续失败；用户提高限额后
				// resume 可继续，其他目标与未来周期不受牵连。
				rec.Status = string(CampaignStatusPaused)
				rec.ConsecutiveFailures = 0
			} else {
				rec.Status = string(CampaignStatusUnknown)
				if stepInterruptionCause(stepCtx) == nil {
					rec.ConsecutiveFailures++
				}
			}
		} else if interrupted := stepInterruptionCause(stepCtx); interrupted != nil {
			rec.LastError = interrupted.Error()
			rec.Status = string(CampaignStatusUnknown)
		} else {
			rec.ConsecutiveFailures = 0
			rec.LastError = ""
			rec.LastCandidateID = cycleRec.CandidateID
			rec.LastCycleID = cycleRec.CycleID
			rec.Phase = string(CampaignPhaseApply)
			if cycleRec.Promoted {
				rec.Phase = string(CampaignPhaseApply)
				rec.Status = string(CampaignStatusAppliedUnverified)
			} else if cycleRec.WaitingApproval && cycleRec.ApprovalID != "" {
				checkpoint["approvalId"] = cycleRec.ApprovalID
				rec.Status = string(CampaignStatusWaitingApproval)
			} else {
				rec.Status = string(CampaignStatusUnknown)
				rec.LastError = "rsi campaign: cycle did not produce a promotion or pending approval"
			}
		}
		cpBytes, marshalErr := json.Marshal(checkpoint)
		if marshalErr != nil {
			return RSICampaignStepResult{Campaign: rec, Cycle: &cycleRec}, errors.Join(cycleErr, fmt.Errorf("rsi campaign: encode checkpoint: %w", marshalErr))
		}
		rec.CheckpointJSON = string(cpBytes)
		rec.LeaseID = ""
		rec.Revision++
		rec.UpdatedAt = time.Now().UTC()
		finishCtx := stepCtx
		if stepCtx.Err() != nil {
			var finishCancel context.CancelFunc
			finishCtx, finishCancel = context.WithTimeout(context.WithoutCancel(stepCtx), 2*time.Second)
			defer finishCancel()
		}
		if persistErr := r.finishStep(finishCtx, rec, leaseID); persistErr != nil {
			return RSICampaignStepResult{Campaign: rec, Cycle: &cycleRec}, errors.Join(cycleErr, persistErr)
		}
		if rec.Status == string(CampaignStatusFailed) {
			r.enqueueFailureEvidenceBestEffort(finishCtx, rec)
		}
		return RSICampaignStepResult{Campaign: rec, Cycle: &cycleRec}, cycleErr
	case CampaignPhaseApply:
		verification, verifyErr := r.orch.VerifyCampaignApplication(stepCtx, rec)
		if verifyErr != nil {
			verifyErr = normalizeStepError(stepCtx, verifyErr)
			rec.Status = string(CampaignStatusUnknown)
			phaseErr = fmt.Errorf("rsi campaign: application verification error: %w", verifyErr)
			rec.LastError = phaseErr.Error()
			break
		}
		if interrupted := stepInterruptionCause(stepCtx); interrupted != nil {
			rec.Status = string(CampaignStatusUnknown)
			phaseErr = fmt.Errorf("rsi campaign: application verification interrupted: %w", interrupted)
			rec.LastError = phaseErr.Error()
			break
		}
		if !verification.Verified {
			phaseErr = fmt.Errorf("rsi campaign: application unverified: %s; rollback requires reconciliation", verification.Reason)
			checkpoint["applicationVerification"] = map[string]any{
				"verified":   false,
				"reason":     verification.Reason,
				"rolledBack": false,
			}
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = phaseErr.Error()
			break
		}
		receipt, err := r.verifyBusiness(stepCtx, rec, verification)
		if err != nil {
			err = normalizeStepError(stepCtx, err)
			rec.Status = string(CampaignStatusUnknown)
			phaseErr = fmt.Errorf("rsi campaign: verify business binding: %w", err)
			rec.LastError = phaseErr.Error()
			break
		}
		if interrupted := stepInterruptionCause(stepCtx); interrupted != nil {
			rec.Status = string(CampaignStatusUnknown)
			phaseErr = fmt.Errorf("rsi campaign: business verification interrupted: %w", interrupted)
			rec.LastError = phaseErr.Error()
			break
		}
		if strings.TrimSpace(receipt) == "" {
			rec.Status = string(CampaignStatusUnknown)
			phaseErr = errors.New("rsi campaign: verified business receipt is missing")
			rec.LastError = phaseErr.Error()
			break
		}
		checkpoint["applicationVerification"] = map[string]any{
			"verified":        true,
			"businessReceipt": receipt,
			"championVersion": verification.ChampionVersion,
			"verifiedAt":      time.Now().UTC().Format(time.RFC3339),
		}
		rec.Status = string(CampaignStatusCompleted)
	default:
		return RSICampaignStepResult{Campaign: rec}, fmt.Errorf("rsi campaign: unsupported phase %q", rec.Phase)
	}

	// 让路/租约丢失的安全网：只要步骤在被取消后仍报告了非暂停态结果，一律落入
	// 核实态，避免「无法中断的副作用」被当成成功或可重试。
	if cause := stepInterruptionCause(stepCtx); cause != nil && rec.Status != string(CampaignStatusPaused) {
		rec.Status = string(CampaignStatusUnknown)
		if strings.TrimSpace(rec.LastError) == "" {
			rec.LastError = cause.Error()
		}
	}
	if errors.Is(stepInterruptionCause(stepCtx), errCampaignForegroundYield) && rec.Status == string(CampaignStatusPaused) {
		r.markForegroundYielded(rec.ID)
	}
	if rec.Status == string(CampaignStatusPaused) {
		phaseErr = nil
	}

	cpBytes, err := json.Marshal(checkpoint)
	if err != nil {
		return RSICampaignStepResult{Campaign: rec}, errors.Join(phaseErr, fmt.Errorf("rsi campaign: encode checkpoint: %w", err))
	}
	rec.CheckpointJSON = string(cpBytes)
	rec.LeaseID = ""
	rec.Revision++
	rec.UpdatedAt = time.Now().UTC()
	finishCtx := stepCtx
	if stepCtx.Err() != nil {
		var cancel context.CancelFunc
		finishCtx, cancel = context.WithTimeout(context.WithoutCancel(stepCtx), 2*time.Second)
		defer cancel()
	}
	if err := r.finishStep(finishCtx, rec, leaseID); err != nil {
		return RSICampaignStepResult{}, errors.Join(phaseErr, err)
	}
	if rec.Status == string(CampaignStatusCompleted) {
		if finalizeErr := r.finalizeGoalAfterCampaign(finishCtx, rec); finalizeErr != nil {
			return RSICampaignStepResult{Campaign: rec}, errors.Join(phaseErr, finalizeErr)
		}
	}
	result := RSICampaignStepResult{Campaign: rec}
	if rec.Status == string(CampaignStatusPaused) {
		result.Deferred = true
		result.DeferCode = "foreground_priority_yield"
	}
	return result, phaseErr
}

func (r *RSICampaignRunner) finishStep(ctx context.Context, rec RSICampaignRecord, leaseID string) error {
	// 归属由 id + status + lease_id + revision 的 CAS 唯一确定：租约 ID 只在一次
	// 认领中有效，revision 排除其他进程已推进的记录。lease_expires_at 不再作为
	// 谓词，否则心跳刚好过期会导致已完成步骤无法落库、记录滞留 running。
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND status = ? AND lease_id = ? AND revision = ?", rec.ID, string(CampaignStatusRunning), leaseID, rec.Revision-1).
		Updates(map[string]any{"phase": rec.Phase, "status": rec.Status, "consecutive_failures": rec.ConsecutiveFailures, "last_error": rec.LastError, "last_candidate_id": rec.LastCandidateID, "last_cycle_id": rec.LastCycleID, "checkpoint_json": rec.CheckpointJSON, "lease_id": "", "lease_owner": "", "revision": rec.Revision, "updated_at": rec.UpdatedAt})
	if res.Error != nil {
		return fmt.Errorf("rsi campaign: persist step: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return errors.New("rsi campaign: step lease or revision changed")
	}
	return nil
}
