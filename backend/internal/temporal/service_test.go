package temporal

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/requestidentity"
	"github.com/u-ai/backend/internal/spaceidentity"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func temporalTestService(t *testing.T, now time.Time) (*Service, *SQLiteRepository) {
	t.Helper()
	if _, err := spaceidentity.InitializeDefault(filepath.Join(t.TempDir(), "data")); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE characters (id TEXT PRIMARY KEY, name TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO characters (id, name) VALUES (?, ?)", "character-a", "A").Error; err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	service := NewServiceWithFlags(repo, NewFakeClock(now), FeatureFlags{TemporalCoreEnabled: true})
	if err := service.InitSchema(); err != nil {
		t.Fatal(err)
	}
	return service, repo
}

func saveTemporalProfile(t *testing.T, service *Service, ownerID string) {
	t.Helper()
	_, err := service.SaveProfile(context.Background(), OwnerSpace, ownerID, Profile{Locale: "zh-CN", CalendarSystem: "gregorian", Hemisphere: "north", DaypartConfigJSON: "{}", QuietHoursJSON: `{"enabled":true,"start":"23:00","end":"07:00"}`, Enabled: true, HolidayAwareness: true, DaypartAwareness: true, MemoryResonance: true, AllowSharedDateMention: true})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSystemLocationNameIsAvailable(t *testing.T) {
	if name := SystemLocationName(); strings.TrimSpace(name) == "" {
		t.Fatal("system location name is empty")
	}
	if SystemLocation() != time.Local {
		t.Fatal("system location must be the process local location")
	}
}

func TestSnapshotUsesSystemLocalTimeAsSoleSource(t *testing.T) {
	service, _ := temporalTestService(t, time.Date(2026, 7, 18, 16, 30, 0, 0, time.UTC))
	if _, err := service.SaveProfile(context.Background(), OwnerSpace, requestidentity.CanonicalSpaceID(), Profile{Locale: "zh-CN", CalendarSystem: "gregorian", QuietHoursJSON: `{"enabled":false}`, Hemisphere: "unknown", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := service.ResolveSnapshot(context.Background(), SnapshotInput{CharacterID: "character-a", Channel: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.UserTime.Timezone != time.Local.String() || snapshot.CharacterTime.Timezone != time.Local.String() {
		t.Fatalf("snapshot did not use system local timezone: %#v", snapshot)
	}
	if !snapshot.UserTime.LocalTime.Equal(snapshot.CharacterTime.LocalTime) || !snapshot.NowUTC.Equal(snapshot.UserTime.LocalTime.UTC()) {
		t.Fatalf("same snapshot used inconsistent instants: %#v", snapshot)
	}
	if snapshot.Signals.QuietHours || !snapshot.Policy.AllowProactive || snapshot.Policy.MentionTime != "subtle" {
		t.Fatalf("unexpected policy/signals %#v", snapshot)
	}
}

func TestSnapshotIsConsistentAcrossSameInstant(t *testing.T) {
	service, _ := temporalTestService(t, time.Date(2026, 7, 18, 16, 30, 0, 0, time.UTC))
	saveTemporalProfile(t, service, requestidentity.CanonicalSpaceID())
	first, err := service.ResolveSnapshot(context.Background(), SnapshotInput{CharacterID: "character-a"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.ResolveSnapshot(context.Background(), SnapshotInput{CharacterID: "character-a"})
	if err != nil {
		t.Fatal(err)
	}
	if !first.NowUTC.Equal(second.NowUTC) || first.UserTime != second.UserTime || first.CharacterTime != second.CharacterTime || first.GeneratedAt != second.GeneratedAt {
		t.Fatalf("same-instant snapshots diverged: %#v vs %#v", first, second)
	}
}

func TestSnapshotCrossMidnightUsesSameSnapshotInstant(t *testing.T) {
	local := time.Date(2026, 7, 18, 23, 30, 0, 0, time.Local)
	service, _ := temporalTestService(t, local)
	if _, err := service.SaveProfile(context.Background(), OwnerSpace, requestidentity.CanonicalSpaceID(), Profile{Locale: "zh-CN", CalendarSystem: "gregorian", QuietHoursJSON: `{"enabled":false}`, Hemisphere: "unknown", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	before, err := service.ResolveSnapshot(context.Background(), SnapshotInput{CharacterID: "character-a"})
	if err != nil {
		t.Fatal(err)
	}
	service.clock.(*FakeClock).Advance(2 * time.Hour)
	after, err := service.ResolveSnapshot(context.Background(), SnapshotInput{CharacterID: "character-a"})
	if err != nil {
		t.Fatal(err)
	}
	if before.UserTime.LocalTime.Format("2006-01-02") == after.UserTime.LocalTime.Format("2006-01-02") {
		t.Fatalf("local date did not advance across midnight: %s -> %s", before.UserTime.LocalTime, after.UserTime.LocalTime)
	}
	if after.NowUTC.Sub(before.NowUTC) != 2*time.Hour {
		t.Fatalf("clock advance not reflected: %s -> %s", before.NowUTC, after.NowUTC)
	}
}

func TestQuietHoursWrapAcrossMidnight(t *testing.T) {
	loc := time.Local
	cases := []struct {
		at    time.Time
		quiet bool
	}{
		{time.Date(2026, 7, 18, 23, 30, 0, 0, loc), true},
		{time.Date(2026, 7, 19, 3, 0, 0, 0, loc), true},
		{time.Date(2026, 7, 19, 7, 0, 0, 0, loc), false},
		{time.Date(2026, 7, 19, 12, 0, 0, 0, loc), false},
		{time.Date(2026, 7, 18, 22, 59, 0, 0, loc), false},
	}
	for _, test := range cases {
		if got := inQuietHours(test.at, `{"enabled":true,"start":"23:00","end":"07:00"}`); got != test.quiet {
			t.Fatalf("inQuietHours(%s)=%v want %v", test.at, got, test.quiet)
		}
	}
}

func TestQuietHoursGateUsesSystemLocalTime(t *testing.T) {
	service, _ := temporalTestService(t, time.Date(2026, 7, 18, 16, 0, 0, 0, time.UTC))
	_, err := service.SaveProfile(context.Background(), OwnerSpace, requestidentity.CanonicalSpaceID(), Profile{Locale: "zh-CN", CalendarSystem: "gregorian", Hemisphere: "unknown", QuietHoursJSON: `{"enabled":true,"start":"00:00","end":"23:59"}`, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := service.ResolveSnapshot(context.Background(), SnapshotInput{CharacterID: "character-a"})
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Signals.QuietHours || snapshot.Policy.AllowProactive {
		t.Fatalf("quiet hours gate failed %#v", snapshot.Policy)
	}
}

func TestPatchProfilePreservesOmittedBooleans(t *testing.T) {
	service, _ := temporalTestService(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	locale := "fr-FR"
	profile, err := service.PatchProfile(context.Background(), OwnerSpace, requestidentity.CanonicalSpaceID(), ProfilePatch{Locale: &locale})
	if err != nil {
		t.Fatal(err)
	}
	if !profile.Enabled || !profile.HolidayAwareness || !profile.MemoryResonance || profile.Locale != locale {
		t.Fatalf("patch erased omitted values %#v", profile)
	}
}

func TestPatchProfileCanDisableBoolean(t *testing.T) {
	service, _ := temporalTestService(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	disabled := false
	profile, err := service.PatchProfile(context.Background(), OwnerSpace, requestidentity.CanonicalSpaceID(), ProfilePatch{MemoryResonance: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	if profile.MemoryResonance {
		t.Fatalf("explicit false was ignored %#v", profile)
	}
}

func TestTemporalCoreDisabledUsesSystemLocalFallback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	service := NewServiceWithFlags(repo, NewFakeClock(time.Date(2026, 7, 18, 9, 0, 0, 0, time.UTC)), FeatureFlags{TemporalCoreEnabled: false})
	if err := service.InitSchema(); err != nil {
		t.Fatal(err)
	}
	snapshot, err := service.ResolveSnapshot(context.Background(), SnapshotInput{})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.UserTime.Timezone != time.Local.String() || snapshot.Policy.MentionTime != "none" || service.RenderSnapshot(snapshot) != "" {
		t.Fatalf("unexpected disabled fallback %#v", snapshot)
	}
}

func TestCustomDaypartAndSouthernSeason(t *testing.T) {
	location, _ := time.LoadLocation("Australia/Sydney")
	local := time.Date(2026, 7, 18, 6, 30, 0, 0, location)
	snapshot := civilSnapshot(local.UTC(), location, `{"morning":{"start":"06:00","end":"10:00"}}`, "south")
	if snapshot.Daypart != "morning" || snapshot.Season != "winter" {
		t.Fatalf("unexpected civil snapshot %#v", snapshot)
	}
}

func TestCivilSnapshotKeepsWallClockAcrossDST(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	before := civilSnapshot(time.Date(2026, 3, 8, 6, 30, 0, 0, time.UTC), location, "", "north")
	after := civilSnapshot(time.Date(2026, 3, 8, 7, 30, 0, 0, time.UTC), location, "", "north")
	if before.LocalTime.Format("15:04") != "01:30" || after.LocalTime.Format("15:04") != "03:30" {
		t.Fatalf("DST wall clock mismatch: %s -> %s", before.LocalTime, after.LocalTime)
	}
	if after.OffsetSeconds-before.OffsetSeconds != 3600 {
		t.Fatalf("DST offset not applied: %d -> %d", before.OffsetSeconds, after.OffsetSeconds)
	}
}

func TestTemporalProfileRejectsInvalidPersistedValues(t *testing.T) {
	service, _ := temporalTestService(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	invalidWeek := 99
	invalidHemisphere := "sideways"
	invalidDaypart := "{broken"
	invalidQuietHours := `{"enabled":true,"start":"25:99","end":"07:00"}`
	cases := []ProfilePatch{
		{WeekStart: &invalidWeek},
		{Hemisphere: &invalidHemisphere},
		{DaypartConfigJSON: &invalidDaypart},
		{QuietHoursJSON: &invalidQuietHours},
	}
	for index, patch := range cases {
		if _, err := service.PatchProfile(t.Context(), OwnerSpace, requestidentity.CanonicalSpaceID(), patch); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("case %d accepted invalid profile: %v", index, err)
		}
	}
	profile, err := service.GetProfile(t.Context(), OwnerSpace, requestidentity.CanonicalSpaceID())
	if err != nil {
		t.Fatal(err)
	}
	if profile.WeekStart != 1 || profile.Hemisphere != "unknown" {
		t.Fatalf("invalid profile leaked into storage: %#v", profile)
	}
}

func TestDefaultProfileHasQuietHoursDisabled(t *testing.T) {
	service, _ := temporalTestService(t, time.Date(2026, 7, 18, 23, 30, 0, 0, time.UTC))
	snapshot, err := service.ResolveSnapshot(context.Background(), SnapshotInput{SpaceID: "space-default-quiet"})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Signals.QuietHours {
		t.Fatal("默认 profile 不应默认启用免打扰")
	}
}
