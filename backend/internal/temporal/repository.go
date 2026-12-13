package temporal

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Repository interface {
	InitSchema() error
	GetProfile(ownerType, ownerID string) (*Profile, error)
	SaveProfile(*Profile) error
	CharacterOwner(characterID string) (string, error)
}

type SQLiteRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *SQLiteRepository { return &SQLiteRepository{db: db} }

func (r *SQLiteRepository) InitSchema() error {
	return r.db.AutoMigrate(&Profile{})
}

func (r *SQLiteRepository) GetProfile(ownerType, ownerID string) (*Profile, error) {
	var profile Profile
	err := r.db.Where("owner_type = ? AND owner_id = ?", ownerType, ownerID).First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &profile, err
}

func (r *SQLiteRepository) SaveProfile(profile *Profile) error {
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_type"}, {Name: "owner_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"locale", "calendar_system", "week_start", "holiday_region", "hemisphere", "daypart_config_json", "quiet_hours_json", "enabled", "holiday_awareness", "daypart_awareness", "memory_resonance", "allow_shared_date_mention", "version", "updated_at_utc"}),
	}).Create(profile).Error
}

func (r *SQLiteRepository) CharacterOwner(characterID string) (string, error) {
	var owner string
	err := r.db.Table("characters").Select("space_id").Where("id = ?", characterID).Take(&owner).Error
	return owner, err
}

func utc(value time.Time) time.Time { return value.UTC().Round(0) }
