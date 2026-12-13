package temporal

import (
	"time"
)

const (
	OwnerSpace      = "space"
	SnapshotVersion = "temporal-snapshot-v1"
)

type Profile struct {
	ID                     string    `gorm:"column:id;primaryKey" json:"id"`
	OwnerType              string    `gorm:"column:owner_type;uniqueIndex:idx_temporal_profile_owner" json:"ownerType"`
	OwnerID                string    `gorm:"column:owner_id;uniqueIndex:idx_temporal_profile_owner" json:"ownerId"`
	Locale                 string    `gorm:"column:locale" json:"locale"`
	CalendarSystem         string    `gorm:"column:calendar_system" json:"calendarSystem"`
	WeekStart              int       `gorm:"column:week_start" json:"weekStart"`
	HolidayRegion          string    `gorm:"column:holiday_region" json:"holidayRegion"`
	Hemisphere             string    `gorm:"column:hemisphere" json:"hemisphere"`
	DaypartConfigJSON      string    `gorm:"column:daypart_config_json" json:"daypartConfigJson"`
	QuietHoursJSON         string    `gorm:"column:quiet_hours_json" json:"quietHoursJson"`
	Enabled                bool      `gorm:"column:enabled" json:"enabled"`
	HolidayAwareness       bool      `gorm:"column:holiday_awareness" json:"holidayAwareness"`
	DaypartAwareness       bool      `gorm:"column:daypart_awareness" json:"daypartAwareness"`
	MemoryResonance        bool      `gorm:"column:memory_resonance" json:"memoryResonance"`
	AllowSharedDateMention bool      `gorm:"column:allow_shared_date_mention" json:"allowSharedDateMention"`
	Version                int       `gorm:"column:version" json:"version"`
	CreatedAtUTC           time.Time `gorm:"column:created_at_utc" json:"createdAtUtc"`
	UpdatedAtUTC           time.Time `gorm:"column:updated_at_utc" json:"updatedAtUtc"`
}

func (Profile) TableName() string { return "temporal_profiles" }

type ProfilePatch struct {
	Locale                 *string `json:"locale"`
	CalendarSystem         *string `json:"calendarSystem"`
	WeekStart              *int    `json:"weekStart"`
	HolidayRegion          *string `json:"holidayRegion"`
	Hemisphere             *string `json:"hemisphere"`
	DaypartConfigJSON      *string `json:"daypartConfigJson"`
	QuietHoursJSON         *string `json:"quietHoursJson"`
	Enabled                *bool   `json:"enabled"`
	HolidayAwareness       *bool   `json:"holidayAwareness"`
	DaypartAwareness       *bool   `json:"daypartAwareness"`
	MemoryResonance        *bool   `json:"memoryResonance"`
	AllowSharedDateMention *bool   `json:"allowSharedDateMention"`
}

type CivilTimeSnapshot struct {
	Timezone      string    `json:"timezone"`
	LocalTime     time.Time `json:"localTime"`
	Weekday       string    `json:"weekday"`
	Daypart       string    `json:"daypart"`
	Season        string    `json:"season"`
	OffsetSeconds int       `json:"offsetSeconds"`
	IsWeekend     bool      `json:"isWeekend"`
	IsWorkday     bool      `json:"isWorkday"`
}

type ScheduleTemporalSnapshot struct {
	CurrentState string `json:"currentState,omitempty"`
	Busy         bool   `json:"busy"`
}

type TemporalSignals struct {
	QuietHours bool `json:"quietHours"`
}

type TemporalBehaviorPolicy struct {
	MentionTime         string `json:"mentionTime"`
	AllowProactive      bool   `json:"allowProactive"`
	MaxTemporalMentions int    `json:"maxTemporalMentions"`
}

type Snapshot struct {
	Version          string                   `json:"version"`
	NowUTC           time.Time                `json:"nowUtc"`
	UserTime         CivilTimeSnapshot        `json:"userTime"`
	CharacterTime    CivilTimeSnapshot        `json:"characterTime"`
	RelationshipTime *RelationshipTimeContext `json:"relationshipTime,omitempty"`
	Schedule         ScheduleTemporalSnapshot `json:"schedule"`
	CalendarEvents   []CalendarEvent          `json:"calendarEvents,omitempty"`
	Signals          TemporalSignals          `json:"signals"`
	Policy           TemporalBehaviorPolicy   `json:"policy"`
	GeneratedAt      time.Time                `json:"generatedAt"`
}

type SnapshotInput struct {
	SpaceID     string
	CharacterID string
	Channel     string
}
