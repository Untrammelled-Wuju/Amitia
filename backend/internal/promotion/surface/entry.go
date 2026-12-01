//go:build rsi_promote

package surface

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/u-ai/backend/internal/promotion/core"
)

type EntryMode string

const (
	EntryModeCore   EntryMode = "core"
	EntryModePlugin EntryMode = "plugin"
	EntryModeAuto   EntryMode = "auto"
)

type ResolvedMode string

const (
	ResolvedModeAuto       ResolvedMode = "auto"
	ResolvedModeCoreOnly   ResolvedMode = "core_only"
	ResolvedModePluginOnly ResolvedMode = "plugin_only"
)

type Target struct {
	ScopeKey     string
	Kind         EntryMode
	CapabilityID string
	Version      string
	Generation   string
	ServiceID    string
	ProviderID   string
	PluginID     string
}

type TargetRequest struct {
	Mode         EntryMode
	CapabilityID string
	Version      string
	Confirm      bool
}

type ResolvedEntry struct {
	Mode            ResolvedMode
	ScopeKey        string
	CapabilityID    string
	Version         string
	Generation      string
	ServiceID       string
	ProviderID      string
	PluginID        string
	CrossScope      bool
	RequiresConfirm bool
	Scopes          []string
}

func splitRequestTokens(text string) []string {
	replaced := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		switch r {
		case '，', '、', '；', '：', '。', ',', ';', ':', '(':
			return ' '
		}
		return r
	}, text)
	return strings.Fields(strings.ReplaceAll(replaced, ")", " "))
}

func modeWord(token string) (EntryMode, bool) {
	switch strings.ToLower(token) {
	case "core":
		return EntryModeCore, true
	case "plugin", "插件":
		return EntryModePlugin, true
	case "auto", "自动":
		return EntryModeAuto, true
	}
	return "", false
}

func versionToken(token string) (string, bool) {
	value := strings.TrimPrefix(token, "@")
	if value == "" || strings.HasPrefix(value, "@") {
		return "", false
	}
	trimmed := strings.TrimPrefix(value, "v")
	if trimmed == "" {
		return "", false
	}
	if trimmed[0] < '0' || trimmed[0] > '9' {
		return "", false
	}
	return trimmed, true
}

func capabilityToken(token string) (string, bool) {
	if !strings.Contains(token, ".") {
		return "", false
	}
	segs := strings.Split(token, ".")
	for _, seg := range segs {
		if seg == "" {
			return "", false
		}
		for _, r := range seg {
			alpha := r >= 'a' && r <= 'z'
			digit := r >= '0' && r <= '9'
			if !alpha && !digit && r != '-' && r != '_' {
				return "", false
			}
		}
	}
	first := segs[0][0]
	if first < 'a' || first > 'z' {
		return "", false
	}
	return token, true
}

func validateVersionChars(version string) error {
	value := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if value == "" {
		return fmt.Errorf("%w: 版本为空", core.ErrPromotionInput)
	}
	if strings.Count(value, "-") > 1 {
		return fmt.Errorf("%w: 版本 %q 含多个预发布分隔符", core.ErrPromotionInput, version)
	}
	numeric := value
	preRelease := ""
	if index := strings.Index(value, "-"); index >= 0 {
		numeric = value[:index]
		preRelease = value[index+1:]
		if preRelease == "" {
			return fmt.Errorf("%w: 版本 %q 预发布段为空", core.ErrPromotionInput, version)
		}
		for _, r := range preRelease {
			alpha := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
			digit := r >= '0' && r <= '9'
			if !alpha && !digit && r != '.' {
				return fmt.Errorf("%w: 版本 %q 预发布段非法字符 %q", core.ErrPromotionInput, version, r)
			}
		}
	}
	parts := strings.Split(numeric, ".")
	if len(parts) != 3 {
		return fmt.Errorf("%w: 版本 %q 必须为三段数字", core.ErrPromotionInput, version)
	}
	for _, part := range parts {
		if part == "" {
			return fmt.Errorf("%w: 版本 %q 存在空段", core.ErrPromotionInput, version)
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return fmt.Errorf("%w: 版本 %q 段 %q 非数字", core.ErrPromotionInput, version, part)
			}
		}
	}
	return nil
}

func ParseTargetRequest(text string) (TargetRequest, error) {
	tokens := splitRequestTokens(text)
	if len(tokens) == 0 {
		return TargetRequest{}, fmt.Errorf("%w: 目标请求为空", core.ErrPromotionInput)
	}
	request := TargetRequest{}
	hasMode := false
	for _, token := range tokens {
		if mode, ok := modeWord(token); ok {
			if hasMode && request.Mode != mode {
				return TargetRequest{}, fmt.Errorf("%w: 目标模式冲突 %s 与 %s", core.ErrPromotionInput, request.Mode, mode)
			}
			request.Mode = mode
			hasMode = true
			continue
		}
		if version, ok := versionToken(token); ok {
			if request.Version != "" && request.Version != version {
				return TargetRequest{}, fmt.Errorf("%w: 版本重复 %s 与 %s", core.ErrPromotionInput, request.Version, version)
			}
			request.Version = version
			continue
		}
		if capability, ok := capabilityToken(token); ok {
			if request.CapabilityID != "" && request.CapabilityID != capability {
				return TargetRequest{}, fmt.Errorf("%w: 能力重复 %s 与 %s", core.ErrPromotionInput, request.CapabilityID, capability)
			}
			request.CapabilityID = capability
			continue
		}
		return TargetRequest{}, fmt.Errorf("%w: 无法识别的目标词 %q", core.ErrPromotionInput, token)
	}
	if !hasMode {
		return TargetRequest{}, fmt.Errorf("%w: 缺少目标模式", core.ErrPromotionInput)
	}
	if request.Version != "" && request.CapabilityID == "" {
		return TargetRequest{}, fmt.Errorf("%w: 版本 %s 必须绑定能力 ID", core.ErrPromotionInput, request.Version)
	}
	if request.Version != "" {
		if err := validateVersionChars(request.Version); err != nil {
			return TargetRequest{}, err
		}
	}
	return request, nil
}

func resolveRequestMode(mode EntryMode) (ResolvedMode, error) {
	switch mode {
	case EntryModeCore:
		return ResolvedModeCoreOnly, nil
	case EntryModePlugin:
		return ResolvedModePluginOnly, nil
	case EntryModeAuto:
		return ResolvedModeAuto, nil
	}
	return "", fmt.Errorf("%w: 目标模式非法 %q", core.ErrPromotionInput, mode)
}

func targetMatches(request TargetRequest, target Target) bool {
	if target.Kind != EntryModeCore && target.Kind != EntryModePlugin {
		return false
	}
	if request.Mode == EntryModeCore && target.Kind != EntryModeCore {
		return false
	}
	if request.Mode == EntryModePlugin && target.Kind != EntryModePlugin {
		return false
	}
	if request.CapabilityID != "" && target.CapabilityID != request.CapabilityID {
		return false
	}
	if request.Version != "" && target.Version != request.Version {
		return false
	}
	return true
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func ResolveEntry(request TargetRequest, available []Target) (ResolvedEntry, error) {
	resolvedMode, err := resolveRequestMode(request.Mode)
	if err != nil {
		return ResolvedEntry{}, err
	}
	if request.Version != "" {
		if err := validateVersionChars(request.Version); err != nil {
			return ResolvedEntry{}, err
		}
	}
	matches := make([]Target, 0, len(available))
	for _, target := range available {
		if !targetMatches(request, target) {
			continue
		}
		if strings.TrimSpace(target.ScopeKey) == "" {
			return ResolvedEntry{}, fmt.Errorf("%w: 可用目标 %s 缺少 scope", core.ErrPromotionInput, target.CapabilityID)
		}
		if strings.TrimSpace(target.CapabilityID) == "" {
			return ResolvedEntry{}, fmt.Errorf("%w: 可用目标缺少能力 ID", core.ErrPromotionInput)
		}
		matches = append(matches, target)
	}
	if len(matches) == 0 {
		return ResolvedEntry{}, fmt.Errorf("%w: 没有可用的 %s 目标", core.ErrPromotionInput, request.Mode)
	}
	capabilities := make([]string, 0, len(matches))
	for _, target := range matches {
		capabilities = append(capabilities, target.CapabilityID)
	}
	distinct := uniqueSorted(capabilities)
	if request.CapabilityID == "" && len(distinct) > 1 {
		return ResolvedEntry{}, fmt.Errorf("%w: 可用目标含多个能力 %s，必须指定能力 ID", core.ErrPromotionInput, strings.Join(distinct, ","))
	}
	sort.SliceStable(matches, func(i, j int) bool {
		left := matches[i]
		right := matches[j]
		if left.ScopeKey != right.ScopeKey {
			return left.ScopeKey < right.ScopeKey
		}
		if left.Version != right.Version {
			return left.Version < right.Version
		}
		if left.CapabilityID != right.CapabilityID {
			return left.CapabilityID < right.CapabilityID
		}
		return left.Generation < right.Generation
	})
	scopes := make([]string, 0, len(matches))
	for _, target := range matches {
		scopes = append(scopes, target.ScopeKey)
	}
	entry := ResolvedEntry{
		Mode:         resolvedMode,
		ScopeKey:     matches[0].ScopeKey,
		CapabilityID: matches[0].CapabilityID,
		Version:      matches[0].Version,
		Generation:   matches[0].Generation,
		ServiceID:    matches[0].ServiceID,
		ProviderID:   matches[0].ProviderID,
		PluginID:     matches[0].PluginID,
		Scopes:       uniqueSorted(scopes),
	}
	entry.CrossScope = len(entry.Scopes) > 1
	entry.RequiresConfirm = entry.CrossScope
	if entry.CrossScope && !request.Confirm {
		return ResolvedEntry{}, fmt.Errorf("%w: 跨 scope 的 %s 入口需显式确认", core.ErrPromotionUnconfirmed, request.Mode)
	}
	return entry, nil
}
