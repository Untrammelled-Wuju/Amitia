//go:build rsi_audit

package acquisition

import (
	"fmt"
	"testing"
)

func auditInput() ManifestAuditInput {
	return ManifestAuditInput{
		PluginID:     "com.amitia.demo",
		Version:      "1.0.0",
		Permissions:  []string{"memory.read", "fs.read"},
		Licenses:     []string{"MIT"},
		Dependencies: []string{"left-pad@1.3.0"},
		Files:        []string{"src/index.js", "manifest.json"},
		Signed:       true,
	}
}

func TestAuditManifestPasses(t *testing.T) {
	report := AuditManifest(auditInput())
	if report.Verdict != SecurityPass || len(report.Failed()) != 0 {
		t.Fatalf("report=%+v", report)
	}
	fmt.Printf("m08-s04 clean pass=true\n")
}

func TestAuditRejectsMissingIdentity(t *testing.T) {
	input := auditInput()
	input.PluginID = " "
	report := AuditManifest(input)
	if report.Verdict != SecurityFail || report.Failed()[0] != "identity" {
		t.Fatalf("failed=%v", report.Failed())
	}
	fmt.Printf("m08-s04 identity failed=true\n")
}

func TestAuditRejectsBadVersion(t *testing.T) {
	input := auditInput()
	input.Version = "1.0"
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "version" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 version failed=true\n")
}

func TestAuditRejectsUnknownPermission(t *testing.T) {
	input := auditInput()
	input.Permissions = append(input.Permissions, "device.control")
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "permissions" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 permissions failed=true\n")
}

func TestAuditRejectsDangerousHostAccess(t *testing.T) {
	input := auditInput()
	input.HostAccess = []string{"process.spawn", "notification"}
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "host_access" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 host_access failed=true\n")
}

func TestAuditRejectsMissingLicense(t *testing.T) {
	input := auditInput()
	input.Licenses = nil
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "license" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 license_missing failed=true\n")
}

func TestAuditRejectsDisallowedLicense(t *testing.T) {
	input := auditInput()
	input.Licenses = []string{"GPL-3.0"}
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "license" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 license_denied failed=true\n")
}

func TestAuditRejectsUnpinnedDependency(t *testing.T) {
	input := auditInput()
	input.Dependencies = []string{"left-pad"}
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "dependency_pins" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 dependency_unpinned failed=true\n")
}

func TestAuditRejectsTraversalFile(t *testing.T) {
	input := auditInput()
	input.Files = []string{"../escape.js"}
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "file_paths" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 traversal failed=true\n")
}

func TestAuditRejectsAbsoluteFile(t *testing.T) {
	input := auditInput()
	input.Files = []string{"/etc/passwd"}
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "file_paths" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 absolute failed=true\n")
}

func TestAuditRejectsUnsigned(t *testing.T) {
	input := auditInput()
	input.Signed = false
	if failed := AuditManifest(input).Failed(); len(failed) != 1 || failed[0] != "signature" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 unsigned failed=true\n")
}

func TestAuditListsAllFailuresSorted(t *testing.T) {
	input := ManifestAuditInput{PluginID: "", Version: "x", Permissions: []string{"bad"}, HostAccess: []string{"native.exec"}, Files: []string{"../x"}}
	failed := AuditManifest(input).Failed()
	if len(failed) < 5 || failed[0] != "file_paths" || failed[1] != "host_access" {
		t.Fatalf("failed=%v", failed)
	}
	fmt.Printf("m08-s04 multiple failed=%d sorted=true\n", len(failed))
}
