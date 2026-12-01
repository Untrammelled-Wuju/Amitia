//go:build rsi_artifact

package acquisition

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	ErrArtifactInvalid      = errors.New("acquisition: artifact identity invalid")
	ErrArtifactSourceDenied = errors.New("acquisition: artifact source denied")
	ErrArtifactHashMismatch = errors.New("acquisition: artifact hash mismatch")
	ErrArtifactLineage      = errors.New("acquisition: artifact lineage invalid")
)

var (
	artifactNamePattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
	artifactVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

type ArtifactSpec struct {
	Namespace    string
	Name         string
	Version      string
	Parent       string
	SourcePath   string
	ExpectedHash string
}

type ArtifactIdentity struct {
	Namespace    string
	Name         string
	Version      string
	Parent       string
	ArtifactHash string
	SourcePath   string
}

func parseArtifactVersion(version string) (int, int, int, error) {
	if !artifactVersionPattern.MatchString(version) {
		return 0, 0, 0, fmt.Errorf("%w: version=%q", ErrArtifactInvalid, version)
	}
	parts := strings.Split(version, ".")
	major, _ := strconv.Atoi(parts[0])
	minor, _ := strconv.Atoi(parts[1])
	patch, _ := strconv.Atoi(parts[2])
	return major, minor, patch, nil
}

func compareArtifactVersion(left, right string) (int, error) {
	leftMajor, leftMinor, leftPatch, err := parseArtifactVersion(left)
	if err != nil {
		return 0, err
	}
	rightMajor, rightMinor, rightPatch, err := parseArtifactVersion(right)
	if err != nil {
		return 0, err
	}
	switch {
	case leftMajor != rightMajor:
		return leftMajor - rightMajor, nil
	case leftMinor != rightMinor:
		return leftMinor - rightMinor, nil
	default:
		return leftPatch - rightPatch, nil
	}
}

func ValidateArtifactSource(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty source path", ErrArtifactSourceDenied)
	}
	if filepath.IsAbs(trimmed) || strings.Contains(trimmed, `\`) {
		return "", fmt.Errorf("%w: path=%q must be relative", ErrArtifactSourceDenied, path)
	}
	parts := strings.Split(filepath.ToSlash(trimmed), "/")
	for _, part := range parts {
		if part == ".." {
			return "", fmt.Errorf("%w: path=%q escapes root", ErrArtifactSourceDenied, path)
		}
	}
	cleaned := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(trimmed)), "./")
	if cleaned == "plugins-code" {
		return "", fmt.Errorf("%w: path=%q names only the root", ErrArtifactSourceDenied, path)
	}
	if !strings.HasPrefix(cleaned, "plugins-code/") {
		return "", fmt.Errorf("%w: path=%q outside plugins-code", ErrArtifactSourceDenied, path)
	}
	return cleaned, nil
}

func ComputeArtifactHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func AssignArtifactIdentity(spec ArtifactSpec, content []byte) (ArtifactIdentity, error) {
	if !artifactNamePattern.MatchString(spec.Namespace) {
		return ArtifactIdentity{}, fmt.Errorf("%w: namespace=%q", ErrArtifactInvalid, spec.Namespace)
	}
	if !artifactNamePattern.MatchString(spec.Name) {
		return ArtifactIdentity{}, fmt.Errorf("%w: name=%q", ErrArtifactInvalid, spec.Name)
	}
	if _, _, _, err := parseArtifactVersion(spec.Version); err != nil {
		return ArtifactIdentity{}, err
	}
	if spec.Parent != "" {
		if _, _, _, err := parseArtifactVersion(spec.Parent); err != nil {
			return ArtifactIdentity{}, fmt.Errorf("%w: parent=%q", ErrArtifactInvalid, spec.Parent)
		}
		order, err := compareArtifactVersion(spec.Version, spec.Parent)
		if err != nil {
			return ArtifactIdentity{}, err
		}
		if order <= 0 {
			return ArtifactIdentity{}, fmt.Errorf("%w: version=%s must exceed parent=%s", ErrArtifactLineage, spec.Version, spec.Parent)
		}
	}
	source, err := ValidateArtifactSource(spec.SourcePath)
	if err != nil {
		return ArtifactIdentity{}, err
	}
	hash := ComputeArtifactHash(content)
	if spec.ExpectedHash != "" && !strings.EqualFold(spec.ExpectedHash, hash) {
		return ArtifactIdentity{}, fmt.Errorf("%w: want=%s got=%s", ErrArtifactHashMismatch, spec.ExpectedHash, hash)
	}
	return ArtifactIdentity{
		Namespace:    spec.Namespace,
		Name:         spec.Name,
		Version:      spec.Version,
		Parent:       spec.Parent,
		ArtifactHash: hash,
		SourcePath:   source,
	}, nil
}

func (i ArtifactIdentity) IdentityDigest() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{i.Namespace, i.Name, i.Version, i.Parent, i.ArtifactHash}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func CheckArtifactLineage(parent, child ArtifactIdentity) error {
	if parent.Namespace != child.Namespace || parent.Name != child.Name {
		return fmt.Errorf("%w: namespace/name mismatch", ErrArtifactLineage)
	}
	if parent.ArtifactHash == "" || child.ArtifactHash == "" {
		return fmt.Errorf("%w: artifact hash required", ErrArtifactInvalid)
	}
	if child.Parent != parent.Version {
		return fmt.Errorf("%w: child parent=%q want=%q", ErrArtifactLineage, child.Parent, parent.Version)
	}
	order, err := compareArtifactVersion(child.Version, parent.Version)
	if err != nil {
		return err
	}
	if order <= 0 {
		return fmt.Errorf("%w: child version=%s not newer than parent=%s", ErrArtifactLineage, child.Version, parent.Version)
	}
	return nil
}
