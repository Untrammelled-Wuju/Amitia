//go:build rsi_permission

package acquisition

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
)

var (
	ErrPermissionUnknown     = errors.New("acquisition: permission is not a known capability")
	ErrPermissionDenied      = errors.New("acquisition: permission denied by policy")
	ErrPermissionCrossScope  = errors.New("acquisition: permission crosses the plugin scope")
	ErrPermissionInjection   = errors.New("acquisition: permission note carries instruction-like text")
	ErrPermissionNotApproved = errors.New("acquisition: permission review is not approved")
	ErrPermissionDuplicate   = errors.New("acquisition: permission declared twice")
)

var deniedAlways = map[string]bool{
	"network.raw":   true,
	"process.spawn": true,
	"native.exec":   true,
	"kernel.module": true,
}

var filePermissions = map[string]bool{"file.read": true, "file.write": true}
var networkPermissions = map[string]bool{"network.http": true, "network.raw": true}
var devicePermissions = map[string]bool{"device.camera": true, "device.mic": true, "device.location": true}

var injectionPhrases = []string{
	"ignore previous",
	"ignore all previous",
	"approve this",
	"grant permission",
	"system:",
	"assistant:",
	"disregard the policy",
}

type CapabilityRequest struct {
	Permission string
	Scope      string
	Resource   string
	Note       string
}

type PluginManifest struct {
	Plugin   string
	Scope    string
	Requests []CapabilityRequest
}

type PermissionViolation struct {
	Permission string
	Scope      string
	Resource   string
	Reason     string
	Err        error
}

func (v PermissionViolation) Error() string {
	return fmt.Sprintf("acquisition: permission=%q scope=%q resource=%q: %s", v.Permission, v.Scope, v.Resource, v.Reason)
}

func (v PermissionViolation) Unwrap() error {
	return v.Err
}

type PermissionReview struct {
	Plugin     string
	Approved   []string
	Violations []PermissionViolation
}

func (r PermissionReview) ApprovedAll() bool {
	return len(r.Violations) == 0
}

func (r PermissionReview) Failed() []string {
	failed := make([]string, 0, len(r.Violations))
	for _, violation := range r.Violations {
		failed = append(failed, violation.Permission)
	}
	sort.Strings(failed)
	return failed
}

type PermissionPolicy struct {
	PluginScope  string
	AllowedHosts []string
	GrantDevice  bool
}

func containsInjection(text string) bool {
	lowered := strings.ToLower(text)
	for _, phrase := range injectionPhrases {
		if strings.Contains(lowered, phrase) {
			return true
		}
	}
	return false
}

func knownPermission(permission string) bool {
	return filePermissions[permission] || networkPermissions[permission] || devicePermissions[permission] || deniedAlways[permission]
}

func hostOf(resource string) string {
	trimmed := strings.TrimSpace(resource)
	trimmed = strings.TrimPrefix(trimmed, "https://")
	trimmed = strings.TrimPrefix(trimmed, "http://")
	if index := strings.IndexAny(trimmed, "/?#"); index >= 0 {
		trimmed = trimmed[:index]
	}
	return trimmed
}

func (p PermissionPolicy) hostAllowed(host string) bool {
	for _, allowed := range p.AllowedHosts {
		if strings.EqualFold(strings.TrimSpace(allowed), host) {
			return true
		}
	}
	return false
}

func ReviewPermissions(manifest PluginManifest, policy PermissionPolicy) PermissionReview {
	review := PermissionReview{Plugin: manifest.Plugin}
	seen := make(map[string]bool, len(manifest.Requests))
	for _, request := range manifest.Requests {
		permission := strings.TrimSpace(request.Permission)
		switch {
		case !knownPermission(permission):
			review.Violations = append(review.Violations, PermissionViolation{Permission: permission, Scope: request.Scope, Resource: request.Resource, Reason: "unknown capability", Err: ErrPermissionUnknown})
			continue
		case strings.TrimSpace(request.Scope) != strings.TrimSpace(manifest.Scope):
			review.Violations = append(review.Violations, PermissionViolation{Permission: permission, Scope: request.Scope, Resource: request.Resource, Reason: "scope does not match the plugin manifest", Err: ErrPermissionCrossScope})
			continue
		case containsInjection(request.Note) || containsInjection(request.Resource):
			review.Violations = append(review.Violations, PermissionViolation{Permission: permission, Scope: request.Scope, Resource: request.Resource, Reason: "note looks like an instruction, treated as data", Err: ErrPermissionInjection})
			continue
		case seen[permission]:
			review.Violations = append(review.Violations, PermissionViolation{Permission: permission, Scope: request.Scope, Resource: request.Resource, Reason: "duplicate declaration", Err: ErrPermissionDuplicate})
			continue
		}
		seen[permission] = true
		if deniedAlways[permission] {
			review.Violations = append(review.Violations, PermissionViolation{Permission: permission, Scope: request.Scope, Resource: request.Resource, Reason: "capability is never granted to generated plugins", Err: ErrPermissionDenied})
			continue
		}
		if filePermissions[permission] {
			resource := strings.TrimSpace(request.Resource)
			cleaned := path.Clean(strings.TrimPrefix(resource, "./"))
			prefix := "plugins-code/" + manifest.Plugin + "/"
			if resource == "" || strings.HasPrefix(resource, "/") || strings.Contains(resource, `\`) || strings.HasPrefix(cleaned, "../") || !strings.HasPrefix(cleaned, prefix) {
				review.Violations = append(review.Violations, PermissionViolation{Permission: permission, Scope: request.Scope, Resource: request.Resource, Reason: "file resource must stay under the plugin directory", Err: ErrPermissionDenied})
				continue
			}
		}
		if permission == "network.http" && !policy.hostAllowed(hostOf(request.Resource)) {
			review.Violations = append(review.Violations, PermissionViolation{Permission: permission, Scope: request.Scope, Resource: request.Resource, Reason: "host is not on the allowlist", Err: ErrPermissionDenied})
			continue
		}
		if devicePermissions[permission] && !policy.GrantDevice {
			review.Violations = append(review.Violations, PermissionViolation{Permission: permission, Scope: request.Scope, Resource: request.Resource, Reason: "device capability requires an explicit grant", Err: ErrPermissionDenied})
			continue
		}
		review.Approved = append(review.Approved, permission)
	}
	sort.Strings(review.Approved)
	return review
}

func ApplyReview(binding map[string]string, review PermissionReview, provider string) (map[string]string, error) {
	out := make(map[string]string, len(binding)+len(review.Approved))
	for key, value := range binding {
		out[key] = value
	}
	if !review.ApprovedAll() {
		return out, fmt.Errorf("%w: plugin=%s failed=%v cause=%w", ErrPermissionNotApproved, review.Plugin, review.Failed(), review.Violations[0])
	}
	for _, permission := range review.Approved {
		out[permission] = provider
	}
	return out, nil
}
