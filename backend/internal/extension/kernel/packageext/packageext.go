package packageext

import (
	"path/filepath"
	"strings"
)

const (
	Canonical = ".amitiax"
)

var archiveExtensions = map[string]bool{
	Canonical: true,
}

func Normalize(value string) string {
	return strings.ToLower(strings.TrimSpace(filepath.Ext(value)))
}

func IsArchivePath(value string) bool {
	return archiveExtensions[Normalize(value)]
}

func SupportedExtensions() []string {
	return []string{Canonical}
}
