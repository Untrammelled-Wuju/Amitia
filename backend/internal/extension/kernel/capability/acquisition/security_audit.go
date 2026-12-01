//go:build rsi_audit

package acquisition

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

type SecurityStatus string

const (
	SecurityPass SecurityStatus = "pass"
	SecurityFail SecurityStatus = "fail"
)

type SecurityCheck struct {
	Code    string
	Status  SecurityStatus
	Message string
}

type SecurityReport struct {
	PluginID string
	Checks   []SecurityCheck
	Verdict  SecurityStatus
}

func (r SecurityReport) Failed() []string {
	codes := make([]string, 0, len(r.Checks))
	for _, check := range r.Checks {
		if check.Status == SecurityFail {
			codes = append(codes, check.Code)
		}
	}
	sort.Strings(codes)
	return codes
}

type ManifestAuditInput struct {
	PluginID     string
	Version      string
	Permissions  []string
	Licenses     []string
	Dependencies []string
	HostAccess   []string
	Files        []string
	Signed       bool
}

var auditVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

var allowedPermissions = map[string]bool{
	"memory.read":   true,
	"memory.write":  true,
	"fs.read":       true,
	"fs.write":      true,
	"net.http":      true,
	"notification":  true,
}

var allowedLicenses = map[string]bool{
	"MIT":          true,
	"Apache-2.0":   true,
	"BSD-3-Clause": true,
	"ISC":          true,
}

var dangerousHostAccess = map[string]bool{
	"process.spawn": true,
	"native.exec":   true,
	"fs.root":       true,
	"network.raw":   true,
	"kernel.module": true,
}

func auditCheck(code string, ok bool, message string) SecurityCheck {
	status := SecurityPass
	if !ok {
		status = SecurityFail
		message = strings.TrimSpace(message)
		if message == "" {
			message = code + " failed"
		}
	}
	return SecurityCheck{Code: code, Status: status, Message: message}
}

func AuditManifest(input ManifestAuditInput) SecurityReport {
	report := SecurityReport{PluginID: strings.TrimSpace(input.PluginID)}
	report.Checks = append(report.Checks, auditCheck("identity", report.PluginID != "", "plugin id required"))
	report.Checks = append(report.Checks, auditCheck("version", auditVersionPattern.MatchString(input.Version), fmt.Sprintf("version=%q", input.Version)))

	permissionsOK := true
	for _, permission := range input.Permissions {
		if !allowedPermissions[permission] {
			permissionsOK = false
		}
	}
	report.Checks = append(report.Checks, auditCheck("permissions", permissionsOK, "unknown permission"))

	dangerous := make([]string, 0, len(input.HostAccess))
	for _, access := range input.HostAccess {
		if dangerousHostAccess[access] {
			dangerous = append(dangerous, access)
		}
	}
	sort.Strings(dangerous)
	report.Checks = append(report.Checks, auditCheck("host_access", len(dangerous) == 0, "dangerous host access: "+strings.Join(dangerous, ",")))

	licenseOK := len(input.Licenses) > 0
	for _, license := range input.Licenses {
		if !allowedLicenses[license] {
			licenseOK = false
		}
	}
	report.Checks = append(report.Checks, auditCheck("license", licenseOK, "license missing or not allowlisted"))

	depsOK := true
	for _, dependency := range input.Dependencies {
		if !strings.Contains(dependency, "@") || strings.HasPrefix(strings.TrimSpace(dependency), "@") {
			depsOK = false
		}
	}
	report.Checks = append(report.Checks, auditCheck("dependency_pins", depsOK, "dependencies must be pinned"))

	filesOK := len(input.Files) > 0
	for _, file := range input.Files {
		if file == "" || strings.HasPrefix(file, "/") || strings.Contains(file, "..") || strings.Contains(file, `\`) {
			filesOK = false
		}
	}
	report.Checks = append(report.Checks, auditCheck("file_paths", filesOK, "file paths must be relative without traversal"))

	report.Checks = append(report.Checks, auditCheck("signature", input.Signed, "signature required before registration"))

	failed := 0
	for _, check := range report.Checks {
		if check.Status == SecurityFail {
			failed++
		}
	}
	report.Verdict = SecurityPass
	if failed > 0 {
		report.Verdict = SecurityFail
	}
	return report
}
