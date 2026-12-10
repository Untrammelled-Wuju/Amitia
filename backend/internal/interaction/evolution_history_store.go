package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/migration"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	EvolutionHistoryKindCycle       = "cycle"
	EvolutionHistoryKindReflection  = "reflection"
	EvolutionHistoryKindSelfControl = "selfControl"
	EvolutionHistoryKindCapability  = "capability"
	EvolutionHistoryKindToolRanking = "toolRanking"
)

// 各类历史在持久化账本中的默认保留上限。它们必须显著大于状态快照的 UI 摘要
// 裁剪值（40/20），否则「超过 40 轮、20 次切换后仍能分页查询」无法成立。
const (
	EvolutionHistoryRetainCycle       = 500
	EvolutionHistoryRetainReflection  = 500
	EvolutionHistoryRetainSelfControl = 500
	EvolutionHistoryRetainCapability  = 500
	EvolutionHistoryRetainToolRanking = 200
)

func EvolutionHistoryRetainLimit(kind string) int {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case EvolutionHistoryKindCycle:
		return EvolutionHistoryRetainCycle
	case EvolutionHistoryKindReflection:
		return EvolutionHistoryRetainReflection
	case EvolutionHistoryKindSelfControl:
		return EvolutionHistoryRetainSelfControl
	case EvolutionHistoryKindCapability:
		return EvolutionHistoryRetainCapability
	case EvolutionHistoryKindToolRanking:
		return EvolutionHistoryRetainToolRanking
	default:
		return EvolutionHistoryRetainCycle
	}
}

type EvolutionHistoryRecord struct {
	Seq             uint64    `gorm:"column:seq;primaryKey;autoIncrement"`
	Kind            string    `gorm:"column:kind;not null;uniqueIndex:uq_rsi_evolution_history_kind_ref,priority:1;index"`
	SpaceID         string    `gorm:"column:space_id;index"`
	GoalID          string    `gorm:"column:goal_id;index"`
	TargetID        string    `gorm:"column:target_id;index"`
	RefID           string    `gorm:"column:ref_id;not null;uniqueIndex:uq_rsi_evolution_history_kind_ref,priority:2;index"`
	ParentIDsJSON   string    `gorm:"column:parent_ids_json;not null;default:''"`
	ApprovalID      string    `gorm:"column:approval_id"`
	PreAuthID       string    `gorm:"column:pre_auth_id"`
	ActorID         string    `gorm:"column:actor_id"`
	ChampionVersion string    `gorm:"column:champion_version"`
	ChampionDigest  string    `gorm:"column:champion_digest"`
	PayloadJSON     string    `gorm:"column:payload_json;not null"`
	CreatedAt       time.Time `gorm:"column:created_at;not null;index"`
}

func (EvolutionHistoryRecord) TableName() string {
	return "rsi_evolution_history"
}

type EvolutionHistoryEntry struct {
	Kind            string
	SpaceID         string
	GoalID          string
	TargetID        string
	RefID           string
	ParentIDs       []string
	ApprovalID      string
	PreAuthID       string
	ActorID         string
	ChampionVersion string
	ChampionDigest  string
	PayloadJSON     string
	CreatedAt       time.Time
}

type EvolutionHistoryFilter struct {
	Kind     string
	SpaceID  string
	GoalID   string
	TargetID string
	RefID    string
}

type EvolutionHistoryStore struct {
	mu sync.Mutex
	db *gorm.DB
}

var evolutionHistoryStores sync.Map

// attachEvolutionHistoryStore 把持久化历史账本挂到既有 EvolutionStore 上；
// 不修改 EvolutionStore 结构体，避免为同一份 DB 状态引入第二个入口。
func attachEvolutionHistoryStore(store *EvolutionStore, db *gorm.DB) (*EvolutionHistoryStore, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if db == nil {
		return nil, nil
	}
	if cached, ok := evolutionHistoryStores.Load(store); ok {
		return cached.(*EvolutionHistoryStore), nil
	}
	historyStore, err := NewEvolutionHistoryStore(db)
	if err != nil {
		return nil, err
	}
	actual, _ := evolutionHistoryStores.LoadOrStore(store, historyStore)
	return actual.(*EvolutionHistoryStore), nil
}

// HistoryStore 返回该 EvolutionStore 对应的持久化历史账本；未启用持久化时 nil。
func (s *EvolutionStore) HistoryStore() *EvolutionHistoryStore {
	if s == nil {
		return nil
	}
	cached, ok := evolutionHistoryStores.Load(s)
	if !ok {
		return nil
	}
	return cached.(*EvolutionHistoryStore)
}

func NewEvolutionHistoryStore(db *gorm.DB) (*EvolutionHistoryStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: 历史账本数据库为空", ErrEvolutionDomain)
	}
	if err := db.AutoMigrate(&EvolutionHistoryRecord{}); err != nil {
		return nil, fmt.Errorf("evolution history schema: %w", err)
	}
	if err := migration.ValidateModels(db, &EvolutionHistoryRecord{}); err != nil {
		return nil, fmt.Errorf("evolution history schema: %w", err)
	}
	return &EvolutionHistoryStore{db: db}, nil
}

// Append 按 (kind, ref_id) 幂等追加。重复持久化同一条历史不得产生第二行，
// 否则重启后分页总数会被反复刷新。
func (s *EvolutionHistoryStore) Append(ctx context.Context, entry EvolutionHistoryEntry) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("%w: 历史账本不可用", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	kind := strings.ToLower(strings.TrimSpace(entry.Kind))
	refID := strings.TrimSpace(entry.RefID)
	if kind == "" || refID == "" {
		return fmt.Errorf("%w: 历史记录缺少类别或标识", ErrEvolutionDomain)
	}
	payload := strings.TrimSpace(entry.PayloadJSON)
	if payload == "" {
		return fmt.Errorf("%w: 历史记录 %s/%s 缺少内容", ErrEvolutionDomain, kind, refID)
	}
	parentsJSON, err := historyParentIDsJSON(entry.ParentIDs)
	if err != nil {
		return fmt.Errorf("evolution: encode history parents %s/%s: %w", kind, refID, err)
	}
	createdAt := entry.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row := EvolutionHistoryRecord{
		Kind:            kind,
		SpaceID:         strings.TrimSpace(entry.SpaceID),
		GoalID:          strings.TrimSpace(entry.GoalID),
		TargetID:        strings.TrimSpace(entry.TargetID),
		RefID:           refID,
		ParentIDsJSON:   parentsJSON,
		ApprovalID:      strings.TrimSpace(entry.ApprovalID),
		PreAuthID:       strings.TrimSpace(entry.PreAuthID),
		ActorID:         strings.TrimSpace(entry.ActorID),
		ChampionVersion: strings.TrimSpace(entry.ChampionVersion),
		ChampionDigest:  strings.TrimSpace(entry.ChampionDigest),
		PayloadJSON:     payload,
		CreatedAt:       createdAt.UTC(),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if res.Error != nil {
		return fmt.Errorf("evolution: persist history %s/%s: %w", kind, refID, res.Error)
	}
	return nil
}

func historyParentIDsJSON(parents []string) (string, error) {
	items := make([]string, 0, len(parents))
	for _, parent := range parents {
		trimmed := strings.TrimSpace(parent)
		if trimmed != "" {
			items = append(items, trimmed)
		}
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func (s *EvolutionHistoryStore) List(ctx context.Context, filter EvolutionHistoryFilter, limit, offset int) ([]EvolutionHistoryRecord, int, error) {
	if s == nil || s.db == nil {
		return nil, 0, fmt.Errorf("%w: 历史账本不可用", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	kind := strings.ToLower(strings.TrimSpace(filter.Kind))
	if kind == "" {
		return nil, 0, fmt.Errorf("%w: 历史查询缺少类别", ErrEvolutionDomain)
	}
	if limit <= 0 || limit > 200 {
		limit = 40
	}
	if offset < 0 {
		offset = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.db.WithContext(ctx).Model(&EvolutionHistoryRecord{}).Where("kind = ?", kind)
	if spaceID := strings.TrimSpace(filter.SpaceID); spaceID != "" {
		q = q.Where("space_id = ?", spaceID)
	}
	if goalID := strings.TrimSpace(filter.GoalID); goalID != "" {
		q = q.Where("goal_id = ?", goalID)
	}
	if targetID := strings.TrimSpace(filter.TargetID); targetID != "" {
		q = q.Where("target_id = ?", targetID)
	}
	if refID := strings.TrimSpace(filter.RefID); refID != "" {
		q = q.Where("ref_id = ?", refID)
	}
	var total64 int64
	if err := q.Count(&total64).Error; err != nil {
		return nil, 0, fmt.Errorf("evolution: count history %s: %w", kind, err)
	}
	var rows []EvolutionHistoryRecord
	if err := q.Order("seq DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("evolution: list history %s: %w", kind, err)
	}
	return rows, int(total64), nil
}

// ResolvePayload 供回退路径按版本取回完整绑定快照；找不到时 found=false。
func (s *EvolutionHistoryStore) ResolvePayload(ctx context.Context, kind, refID string) (payloadJSON, championVersion, championDigest string, found bool, err error) {
	if s == nil || s.db == nil {
		return "", "", "", false, fmt.Errorf("%w: 历史账本不可用", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return "", "", "", false, err
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	refID = strings.TrimSpace(refID)
	if kind == "" || refID == "" {
		return "", "", "", false, fmt.Errorf("%w: 历史解析缺少类别或标识", ErrEvolutionDomain)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var row EvolutionHistoryRecord
	err = s.db.WithContext(ctx).Where("kind = ? AND ref_id = ?", kind, refID).Order("seq DESC").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", false, fmt.Errorf("evolution: resolve history %s/%s: %w", kind, refID, err)
	}
	return row.PayloadJSON, row.ChampionVersion, row.ChampionDigest, true, nil
}

// Prune 删除超出保留上限的最旧记录。protectedRefs 中的记录永不删除，
// 用于保住当前生效版本及其回退指针（champion/rollback 链）。
func (s *EvolutionHistoryStore) Prune(ctx context.Context, kind string, keep int, protectedRefs []string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("%w: 历史账本不可用", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return 0, fmt.Errorf("%w: 历史裁剪缺少类别", ErrEvolutionDomain)
	}
	if keep < 0 {
		keep = 0
	}
	protected := make([]string, 0, len(protectedRefs))
	for _, ref := range protectedRefs {
		trimmed := strings.TrimSpace(ref)
		if trimmed != "" {
			protected = append(protected, trimmed)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var boundarySeq uint64
	if keep <= 0 {
		boundarySeq = ^uint64(0)
	} else {
		var boundarySeqs []uint64
		if err := s.db.WithContext(ctx).Model(&EvolutionHistoryRecord{}).
			Select("seq").Where("kind = ?", kind).
			Order("seq DESC").Offset(keep).Limit(1).Pluck("seq", &boundarySeqs).Error; err != nil {
			return 0, fmt.Errorf("evolution: select history prune boundary %s: %w", kind, err)
		}
		if len(boundarySeqs) == 0 {
			return 0, nil
		}
		boundarySeq = boundarySeqs[0]
	}
	del := s.db.WithContext(ctx).Model(&EvolutionHistoryRecord{}).
		Where("kind = ? AND seq <= ?", kind, boundarySeq)
	if len(protected) > 0 {
		del = del.Where("ref_id NOT IN ?", protected)
	}
	res := del.Delete(&EvolutionHistoryRecord{})
	if res.Error != nil {
		return 0, fmt.Errorf("evolution: prune history %s: %w", kind, res.Error)
	}
	return res.RowsAffected, nil
}
