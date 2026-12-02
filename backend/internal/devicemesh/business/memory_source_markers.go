package business

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

const (
	MemorySourceKey           = "source"
	MemorySourceRefKey        = "sourceRef"
	MemorySourceReflectionKey = "reflection"
	MemorySourceCorrectionKey = "userCorrection"
)

const (
	MemorySourceMarkerWriteDefault = true
	MemorySourceRefLimit           = 512
)

var memorySourceMarkerWrites atomic.Bool

func init() {
	memorySourceMarkerWrites.Store(MemorySourceMarkerWriteDefault)
}

type MemorySource string

const (
	MemorySourceManual         MemorySource = "manual"
	MemorySourceReviewed       MemorySource = "reviewed"
	MemorySourceReflection     MemorySource = "reflection"
	MemorySourceUserCorrection MemorySource = "user_correction"
	MemorySourceImport         MemorySource = "import"
)

var memorySources = map[MemorySource]bool{
	MemorySourceManual:         true,
	MemorySourceReviewed:       true,
	MemorySourceReflection:     true,
	MemorySourceUserCorrection: true,
	MemorySourceImport:         true,
}

var memorySourceMarkerKeys = []string{
	MemorySourceKey,
	MemorySourceRefKey,
	MemorySourceReflectionKey,
	MemorySourceCorrectionKey,
}

type MemorySourceMarkers struct {
	Source         MemorySource
	Ref            string
	Reflection     bool
	UserCorrection bool
}

func MemorySourceMarkerKeys() []string {
	return append([]string(nil), memorySourceMarkerKeys...)
}

func MemorySources() []MemorySource {
	return []MemorySource{
		MemorySourceManual,
		MemorySourceReviewed,
		MemorySourceReflection,
		MemorySourceUserCorrection,
		MemorySourceImport,
	}
}

func NewMemorySourceMarkers(source MemorySource, ref string) (MemorySourceMarkers, error) {
	if !memorySources[source] {
		return MemorySourceMarkers{}, fmt.Errorf("记忆来源标记无效: %q", string(source))
	}
	if utf8.RuneCountInString(ref) > MemorySourceRefLimit {
		return MemorySourceMarkers{}, fmt.Errorf("记忆来源引用超过 %d 字符", MemorySourceRefLimit)
	}
	if strings.ContainsRune(ref, 0) {
		return MemorySourceMarkers{}, errors.New("记忆来源引用包含非法字符")
	}
	return MemorySourceMarkers{
		Source:         source,
		Ref:            strings.TrimSpace(ref),
		Reflection:     source == MemorySourceReflection,
		UserCorrection: source == MemorySourceUserCorrection,
	}, nil
}

func (m MemorySourceMarkers) Content() map[string]any {
	if !memorySources[m.Source] {
		return nil
	}
	content := map[string]any{MemorySourceKey: string(m.Source)}
	if m.Ref != "" {
		content[MemorySourceRefKey] = m.Ref
	}
	if m.Reflection {
		content[MemorySourceReflectionKey] = true
	}
	if m.UserCorrection {
		content[MemorySourceCorrectionKey] = true
	}
	return content
}

func MemorySourceMarkerWritesEnabled() bool {
	return memorySourceMarkerWrites.Load()
}

func SetMemorySourceMarkerWrites(enabled bool) {
	memorySourceMarkerWrites.Store(enabled)
}
