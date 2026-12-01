package authority

import (
	"fmt"
	"strings"
	"testing"
)

func TestTrustedRootMatrixValid(t *testing.T) {
	if err := ValidateTrust(); err != nil {
		t.Fatalf("trusted root matrix invalid: %v", err)
	}
}

func TestTrustedRootMatrixCoversTwelveDomains(t *testing.T) {
	matrix := TrustedRootMatrix()
	if len(matrix) != 12 {
		t.Fatalf("expected 12 trusted root entries, got %d", len(matrix))
	}
	for index, entry := range matrix {
		want := fmt.Sprintf("T%02d", index+1)
		if entry.CardID != want {
			t.Fatalf("entry %d card id = %s, want %s", index, entry.CardID, want)
		}
		if !entry.TrustedRoot {
			t.Fatalf("entry %s must be TRUSTED_ROOT", entry.CardID)
		}
		if _, ok := Canonical(entry.Canonical); !ok {
			t.Fatalf("entry %s references unknown canonical domain %s", entry.CardID, entry.Canonical)
		}
		if len(entry.ApprovalRequired) == 0 {
			t.Fatalf("entry %s must declare approval requirements", entry.CardID)
		}
		if len(entry.ExtensionPoints) == 0 {
			t.Fatalf("entry %s must declare extension points", entry.CardID)
		}
	}
}

func TestTrustedRootLookupIsCopy(t *testing.T) {
	entry, ok := TrustedRootEntryFor("T03")
	if !ok {
		t.Fatal("T03 missing from matrix")
	}
	entry.ExtensionPoints[0] = "backend/tampered.go"
	fresh, ok := TrustedRootEntryFor("T03")
	if !ok {
		t.Fatal("T03 missing from matrix after mutation")
	}
	if fresh.ExtensionPoints[0] == "backend/tampered.go" {
		t.Fatal("TrustedRootEntryFor must return a defensive copy")
	}
	if _, ok := TrustedRootFor(TrustDomainPluginHost); !ok {
		t.Fatal("TrustDomainPluginHost missing from matrix")
	}
}

func validEntry() TrustedRootEntry {
	entry, _ := TrustedRootEntryFor("T05")
	return entry
}

func TestTrustedRootRejectsExtensionCollapsingIntoRoot(t *testing.T) {
	entry := validEntry()
	entry.ExtensionPoints = append(entry.ExtensionPoints, "backend/internal/extension/kernel/capability/resolver.go:Resolve")
	entry.CannotTakeOver = append(entry.CannotTakeOver, "Resolve")
	if err := validateTrustedRootEntry(entry); err == nil {
		t.Fatal("extension point reusing a cannot-take-over symbol must be rejected")
	} else if !strings.Contains(err.Error(), "cannot-take-over") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestTrustedRootRejectsUnmarkedEntry(t *testing.T) {
	entry := validEntry()
	entry.TrustedRoot = false
	if err := validateTrustedRootEntry(entry); err == nil {
		t.Fatal("entry without TrustedRoot must be rejected")
	}
}

func TestTrustedRootRejectsUnknownCanonicalDomain(t *testing.T) {
	entry := validEntry()
	entry.Canonical = Domain("unknown")
	if err := validateTrustedRootEntry(entry); err == nil {
		t.Fatal("entry referencing unknown canonical domain must be rejected")
	}
}

func TestTrustedRootRejectsMissingEvidenceField(t *testing.T) {
	entry := validEntry()
	entry.EvidenceRequired = []string{"cardId", "domain", "trustedRoot"}
	if err := validateTrustedRootEntry(entry); err == nil {
		t.Fatal("entry missing evidence fields must be rejected")
	}
}

func TestTrustedRootRejectsEntryReusedAsExtension(t *testing.T) {
	entry := validEntry()
	entry.ExtensionPoints = append(entry.ExtensionPoints, entry.EntryPoints[0])
	if err := validateTrustedRootEntry(entry); err == nil {
		t.Fatal("entry point reused as extension point must be rejected")
	}
}
