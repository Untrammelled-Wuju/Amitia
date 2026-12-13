package temporal

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

func validateTemporalProfile(profile *Profile) error {
	if profile.WeekStart < 0 || profile.WeekStart > 6 {
		return fmt.Errorf("%w: weekStart 必须在 0 到 6 之间", ErrInvalidConfig)
	}
	switch profile.Hemisphere {
	case "north", "south", "unknown":
	default:
		return fmt.Errorf("%w: hemisphere %q 无效", ErrInvalidConfig, profile.Hemisphere)
	}
	if profile.CalendarSystem != "gregorian" {
		return fmt.Errorf("%w: calendarSystem %q 无效", ErrInvalidConfig, profile.CalendarSystem)
	}
	if profile.Locale == "" || len(profile.Locale) > 64 || strings.ContainsAny(profile.Locale, "\x00\r\n") {
		return fmt.Errorf("%w: locale 无效", ErrInvalidConfig)
	}
	if profile.DaypartConfigJSON == "" {
		profile.DaypartConfigJSON = "{}"
	}
	if err := validateDaypartConfig(profile.DaypartConfigJSON); err != nil {
		return err
	}
	if profile.QuietHoursJSON == "" {
		profile.QuietHoursJSON = "{}"
	}
	if err := validateQuietHours(profile.QuietHoursJSON); err != nil {
		return err
	}
	return nil
}

func validateDaypartConfig(raw string) error {
	var values map[string]struct {
		Start string `json:"start"`
		End   string `json:"end"`
	}
	if err := decodeStrictJSON(raw, &values); err != nil {
		return fmt.Errorf("%w: daypartConfigJson: %v", ErrInvalidConfig, err)
	}
	allowed := map[string]bool{"dawn": true, "morning": true, "noon": true, "afternoon": true, "evening": true, "late_night": true, "deep_night": true}
	for name, value := range values {
		if !allowed[name] {
			return fmt.Errorf("%w: daypartConfigJson 包含未知时段 %q", ErrInvalidConfig, name)
		}
		start, startOK := clockMinutes(value.Start)
		end, endOK := clockMinutes(value.End)
		if !startOK || !endOK || start == end {
			return fmt.Errorf("%w: 时段 %s 的起止时间无效", ErrInvalidConfig, name)
		}
	}
	return nil
}

func validateQuietHours(raw string) error {
	var value struct {
		Enabled bool   `json:"enabled"`
		Start   string `json:"start"`
		End     string `json:"end"`
	}
	if err := decodeStrictJSON(raw, &value); err != nil {
		return fmt.Errorf("%w: quietHoursJson: %v", ErrInvalidConfig, err)
	}
	if !value.Enabled && value.Start == "" && value.End == "" {
		return nil
	}
	if _, startOK := clockMinutes(value.Start); !startOK {
		return fmt.Errorf("%w: quietHoursJson.start 无效", ErrInvalidConfig)
	}
	if _, endOK := clockMinutes(value.End); !endOK {
		return fmt.Errorf("%w: quietHoursJson.end 无效", ErrInvalidConfig)
	}
	return nil
}

func decodeStrictJSON(raw string, target any) error {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("包含额外内容")
		}
		return err
	}
	return nil
}
