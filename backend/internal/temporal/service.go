package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/requestidentity"
	"gorm.io/gorm"
)

var (
	ErrInvalidOwner  = errors.New("invalid temporal profile owner")
	ErrInvalidConfig = errors.New("invalid temporal configuration")
)

type ScheduleProvider interface {
	CurrentState(characterID string, at time.Time) (ScheduleTemporalSnapshot, error)
}

type Service struct {
	repo      Repository
	clock     Clock
	schedule  ScheduleProvider
	flags     FeatureFlags
	calendars []CalendarProvider
	metrics   *temporalMetrics
}

func NewService(repo Repository, clock Clock) *Service {
	return NewServiceWithFlags(repo, clock, FeatureFlagsFromEnvironment())
}

func NewServiceWithFlags(repo Repository, clock Clock, flags FeatureFlags) *Service {
	if clock == nil {
		clock = SystemClock{}
	}
	return &Service{repo: repo, clock: clock, flags: flags, calendars: []CalendarProvider{NewStaticCalendarProvider()}, metrics: &temporalMetrics{}}
}

func (s *Service) SetScheduleProvider(provider ScheduleProvider) { s.schedule = provider }

func (s *Service) FeatureFlags() FeatureFlags                         { return s.flags }
func (s *Service) SetCalendarProviders(providers ...CalendarProvider) { s.calendars = providers }

func (s *Service) InitSchema() error { return s.repo.InitSchema() }

func (s *Service) CharacterOwnedBy(characterID, spaceID string) (bool, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return true, nil
	}
	owner, err := s.repo.CharacterOwner(characterID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	requested := requestidentity.NormalizeSpaceID(spaceID)
	owner = strings.TrimSpace(owner)
	if owner == requested && requested != "" {
		return true, nil
	}
	return owner != "" && owner == requested, nil
}

func defaultProfile(ownerID string, now time.Time) *Profile {
	return &Profile{
		ID: uuid.NewString(), OwnerType: OwnerSpace, OwnerID: ownerID, Locale: "zh-CN",
		CalendarSystem: "gregorian", WeekStart: 1, Hemisphere: "unknown",
		DaypartConfigJSON: "{}", QuietHoursJSON: `{"enabled":true,"start":"23:00","end":"07:00"}`,
		Enabled: true, HolidayAwareness: true, DaypartAwareness: true,
		MemoryResonance: true, AllowSharedDateMention: true, Version: 1,
		CreatedAtUTC: utc(now), UpdatedAtUTC: utc(now),
	}
}

func normalizeSpaceID(spaceID string) string {
	return requestidentity.NormalizeSpaceID(spaceID)
}

func (s *Service) GetProfile(ctx context.Context, ownerType, ownerID string) (*Profile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if ownerType != OwnerSpace || ownerID == "" {
		return nil, ErrInvalidOwner
	}
	ownerID = normalizeSpaceID(ownerID)
	profile, err := s.repo.GetProfile(ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	if profile != nil {
		return profile, nil
	}
	return defaultProfile(ownerID, s.clock.Now()), nil
}

func (s *Service) SaveProfile(ctx context.Context, ownerType, ownerID string, input Profile) (*Profile, error) {
	if ownerType != OwnerSpace {
		return nil, ErrInvalidOwner
	}
	ownerID = normalizeSpaceID(strings.TrimSpace(ownerID))
	if ownerID == "" {
		return nil, ErrInvalidOwner
	}
	current, err := s.GetProfile(ctx, ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	input.ID = current.ID
	input.OwnerType = ownerType
	input.OwnerID = ownerID
	input.CreatedAtUTC = current.CreatedAtUTC
	input.UpdatedAtUTC = utc(s.clock.Now())
	input.Version = current.Version + 1
	if input.Locale == "" {
		input.Locale = current.Locale
	}
	if input.CalendarSystem == "" {
		input.CalendarSystem = "gregorian"
	}
	if err := validateTemporalProfile(&input); err != nil {
		return nil, err
	}
	if err := s.repo.SaveProfile(&input); err != nil {
		return nil, err
	}
	return &input, nil
}

func (s *Service) PatchProfile(ctx context.Context, ownerType, ownerID string, patch ProfilePatch) (*Profile, error) {
	current, err := s.GetProfile(ctx, ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	if patch.Locale != nil {
		current.Locale = *patch.Locale
	}
	if patch.CalendarSystem != nil {
		current.CalendarSystem = *patch.CalendarSystem
	}
	if patch.WeekStart != nil {
		current.WeekStart = *patch.WeekStart
	}
	if patch.HolidayRegion != nil {
		current.HolidayRegion = *patch.HolidayRegion
	}
	if patch.Hemisphere != nil {
		current.Hemisphere = *patch.Hemisphere
	}
	if patch.DaypartConfigJSON != nil {
		current.DaypartConfigJSON = *patch.DaypartConfigJSON
	}
	if patch.QuietHoursJSON != nil {
		current.QuietHoursJSON = *patch.QuietHoursJSON
	}
	if patch.Enabled != nil {
		current.Enabled = *patch.Enabled
	}
	if patch.HolidayAwareness != nil {
		current.HolidayAwareness = *patch.HolidayAwareness
	}
	if patch.DaypartAwareness != nil {
		current.DaypartAwareness = *patch.DaypartAwareness
	}
	if patch.MemoryResonance != nil {
		current.MemoryResonance = *patch.MemoryResonance
	}
	if patch.AllowSharedDateMention != nil {
		current.AllowSharedDateMention = *patch.AllowSharedDateMention
	}
	return s.SaveProfile(ctx, ownerType, ownerID, *current)
}

func (s *Service) ResolveSnapshot(ctx context.Context, input SnapshotInput) (snapshot Snapshot, err error) {
	started := s.clock.Now()
	defer func() { s.metrics.recordSnapshot(s.clock.Since(started), err) }()
	return s.resolveSnapshot(ctx, input)
}

func (s *Service) resolveSnapshot(ctx context.Context, input SnapshotInput) (Snapshot, error) {
	now := utc(s.clock.Now())
	input.SpaceID = normalizeSpaceID(input.SpaceID)
	if !s.flags.TemporalCoreEnabled {
		fallback := civilSnapshot(now, time.Local, "", "unknown")
		return Snapshot{Version: SnapshotVersion, NowUTC: now, UserTime: fallback, CharacterTime: fallback, Policy: TemporalBehaviorPolicy{MentionTime: "none", AllowProactive: true}, GeneratedAt: now}, nil
	}
	profile, err := s.GetProfile(ctx, OwnerSpace, input.SpaceID)
	if err != nil {
		return Snapshot{}, err
	}
	location := time.Local
	userCivil := civilSnapshot(now, location, profile.DaypartConfigJSON, profile.Hemisphere)
	characterCivil := civilSnapshot(now, location, profile.DaypartConfigJSON, profile.Hemisphere)
	if !profile.DaypartAwareness {
		userCivil.Daypart = ""
		characterCivil.Daypart = ""
	}
	schedule := ScheduleTemporalSnapshot{}
	if s.schedule != nil && input.CharacterID != "" {
		schedule, _ = s.schedule.CurrentState(input.CharacterID, now)
	}
	quiet := inQuietHours(userCivil.LocalTime, profile.QuietHoursJSON)
	calendarEvents := s.resolveCalendarEvents(ctx, *profile, userCivil.LocalTime)
	policy := TemporalBehaviorPolicy{MentionTime: "subtle", AllowProactive: profile.Enabled && !quiet, MaxTemporalMentions: 1}
	if !profile.Enabled {
		policy.MentionTime = "none"
	}
	return Snapshot{
		Version: SnapshotVersion, NowUTC: now, UserTime: userCivil, CharacterTime: characterCivil,
		Schedule: schedule, CalendarEvents: calendarEvents,
		Signals: TemporalSignals{QuietHours: quiet},
		Policy:  policy, GeneratedAt: now,
	}, nil
}

func (s *Service) RenderSnapshot(snapshot Snapshot) string {
	return RenderSnapshot(snapshot)
}

func RenderSnapshot(snapshot Snapshot) string {
	if snapshot.Policy.MentionTime == "none" {
		return ""
	}
	userTimeLine := fmt.Sprintf("系统本地时间：%s，%s，%s", snapshot.UserTime.LocalTime.Format("2006-01-02 15:04"), weekdayCN(snapshot.UserTime.LocalTime.Weekday()), daypartCN(snapshot.UserTime.Daypart))
	lines := []string{"【当前时间上下文】", userTimeLine, fmt.Sprintf("角色当地时间：%s，%s，%s", snapshot.CharacterTime.LocalTime.Format("2006-01-02 15:04"), weekdayCN(snapshot.CharacterTime.LocalTime.Weekday()), daypartCN(snapshot.CharacterTime.Daypart))}
	if snapshot.Schedule.CurrentState != "" {
		lines = append(lines, "当前角色状态："+snapshot.Schedule.CurrentState)
	}
	lines = append(lines, "表达策略：仅在相关时自然使用时间事实；不要臆测用户正在睡觉、工作或吃饭")
	return strings.Join(lines, "\n")
}

func civilSnapshot(now time.Time, location *time.Location, rawConfig, hemisphere string) CivilTimeSnapshot {
	local := now.In(location)
	_, offset := local.Zone()
	weekend := local.Weekday() == time.Saturday || local.Weekday() == time.Sunday
	return CivilTimeSnapshot{Timezone: location.String(), LocalTime: local, Weekday: local.Weekday().String(), Daypart: resolveDaypart(local, rawConfig), Season: resolveSeason(local, hemisphere), OffsetSeconds: offset, IsWeekend: weekend, IsWorkday: !weekend}
}

func resolveDaypart(local time.Time, rawConfig string) string {
	minutes := local.Hour()*60 + local.Minute()
	boundaries := []struct {
		name       string
		start, end int
	}{{"dawn", 300, 420}, {"morning", 420, 690}, {"noon", 690, 810}, {"afternoon", 810, 1080}, {"evening", 1080, 1350}, {"late_night", 1350, 120}, {"deep_night", 120, 300}}
	overridden := map[string]bool{}
	var overrides map[string]struct {
		Start string `json:"start"`
		End   string `json:"end"`
	}
	if json.Unmarshal([]byte(rawConfig), &overrides) == nil {
		for index, item := range boundaries {
			override, exists := overrides[item.name]
			if !exists {
				continue
			}
			start, startOK := clockMinutes(override.Start)
			end, endOK := clockMinutes(override.End)
			if startOK && endOK {
				boundaries[index].start, boundaries[index].end = start, end
				overridden[item.name] = true
			}
		}
	}
	for _, item := range boundaries {
		if overridden[item.name] && (item.start < item.end && minutes >= item.start && minutes < item.end || item.start > item.end && (minutes >= item.start || minutes < item.end)) {
			return item.name
		}
	}
	for _, item := range boundaries {
		if item.start < item.end && minutes >= item.start && minutes < item.end || item.start > item.end && (minutes >= item.start || minutes < item.end) {
			return item.name
		}
	}
	return "unknown"
}

func resolveSeason(local time.Time, hemisphere string) string {
	month := int(local.Month())
	season := "winter"
	switch {
	case month >= 3 && month <= 5:
		season = "spring"
	case month >= 6 && month <= 8:
		season = "summer"
	case month >= 9 && month <= 11:
		season = "autumn"
	}
	if hemisphere == "south" {
		opposite := map[string]string{"spring": "autumn", "summer": "winter", "autumn": "spring", "winter": "summer"}
		return opposite[season]
	}
	if hemisphere == "unknown" {
		return "unknown"
	}
	return season
}

func inQuietHours(local time.Time, raw string) bool {
	var config struct {
		Enabled bool   `json:"enabled"`
		Start   string `json:"start"`
		End     string `json:"end"`
	}
	if json.Unmarshal([]byte(raw), &config) != nil || !config.Enabled {
		return false
	}
	start, okStart := clockMinutes(config.Start)
	end, okEnd := clockMinutes(config.End)
	if !okStart || !okEnd {
		return false
	}
	now := local.Hour()*60 + local.Minute()
	if start < end {
		return now >= start && now < end
	}
	return now >= start || now < end
}

func clockMinutes(value string) (int, bool) {
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return 0, false
	}
	hour, errHour := strconv.Atoi(parts[0])
	minute, errMinute := strconv.Atoi(parts[1])
	if errHour != nil || errMinute != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, false
	}
	return hour*60 + minute, true
}

func weekdayCN(day time.Weekday) string {
	names := []string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	return names[int(day)]
}
func daypartCN(value string) string {
	names := map[string]string{"dawn": "黎明", "morning": "早晨", "noon": "中午", "afternoon": "下午", "evening": "傍晚", "late_night": "深夜", "deep_night": "凌晨"}
	if result := names[value]; result != "" {
		return result
	}
	return value
}
