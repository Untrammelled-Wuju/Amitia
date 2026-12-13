package amitiax

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/event"
	hostapi "github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/schema_ui"
)

const proactiveInitiativeManifestPath = "../../../../../plugins-code/proactive-initiative/amitia-extension.json"

func TestProactiveInitiativeSourceManifestContract(t *testing.T) {
	data, err := os.ReadFile(proactiveInitiativeManifestPath)
	if err != nil {
		t.Fatalf("read proactive-initiative manifest: %v", err)
	}
	manifest, err := plugincontract.Parse(data)
	if err != nil {
		t.Fatalf("parse proactive-initiative manifest: %v", err)
	}
	report := manifest.Validate()
	if report.HasErrors() {
		t.Fatalf("proactive-initiative manifest is invalid: %+v", report.Issues)
	}
	if manifest.Plugin.ID != "com.amitia/proactive-initiative" {
		t.Fatalf("unexpected plugin identity: %s", manifest.Plugin.ID)
	}

	registry := permission.NewPermissionDefinitionRegistry()
	hostapi.RegisterPermissionDefinitions(registry)
	declared := map[string]bool{}
	for _, perm := range manifest.Permissions {
		if !registry.Known(perm.Name) {
			t.Fatalf("unknown declared permission: %s", perm.Name)
		}
		declared[perm.Name] = true
	}
	uiPages := 0
	eventSubscriptions := 0
	for _, mod := range manifest.Modules {
		for _, contribution := range mod.Contributions {
			for _, permID := range contribution.RequiredPermissions {
				if !declared[permID] {
					t.Fatalf("contribution %s requires undeclared permission %s", contribution.ID, permID)
				}
			}
			switch contribution.Kind {
			case "ui_page":
				uiPages++
				spec := contribution.Spec
				if spec["kind"] != "schema_page" {
					t.Fatalf("ui contribution %s must be schema_page", contribution.ID)
				}
				if spec["slot"] == nil {
					t.Fatalf("ui contribution %s missing slot", contribution.ID)
				}
				entry, _ := spec["entry"].(map[string]any)
				if entry["type"] != "schema_renderer" {
					t.Fatalf("ui contribution %s must use schema_renderer", contribution.ID)
				}
			case "event_subscription":
				eventSubscriptions++
				if contribution.Adapter != string(domain.ContributionAdapterEvent) {
					t.Fatalf("event subscription %s must use event adapter", contribution.ID)
				}
				if contribution.Spec["entry"] != "evaluate" {
					t.Fatalf("event subscription %s must target evaluate handler", contribution.ID)
				}
				definitionData, err := json.Marshal(contribution.Spec)
				if err != nil {
					t.Fatalf("marshal event subscription %s: %v", contribution.ID, err)
				}
				var definition event.EventSubscriptionDefinition
				if err := json.Unmarshal(definitionData, &definition); err != nil {
					t.Fatalf("unmarshal event subscription %s: %v", contribution.ID, err)
				}
				definition.ContributionID = contribution.ID
				definition.ExtensionID = "com.amitia/proactive-initiative"
				definition.ModuleID = "proactive-initiative-runtime"
				if err := definition.Validate(); err != nil {
					t.Fatalf("event subscription %s invalid: %v", contribution.ID, err)
				}
			}
		}
	}
	if uiPages != 2 {
		t.Fatalf("expected 2 ui_page contributions, got %d", uiPages)
	}
	if eventSubscriptions != 3 {
		t.Fatalf("expected 3 event_subscription contributions, got %d", eventSubscriptions)
	}
}

func TestProactiveInitiativeArchiveContract(t *testing.T) {
	manifestData, err := os.ReadFile(proactiveInitiativeManifestPath)
	if err != nil {
		t.Fatalf("read proactive-initiative manifest: %v", err)
	}
	manifest, err := plugincontract.Parse(manifestData)
	if err != nil {
		t.Fatalf("parse proactive-initiative manifest: %v", err)
	}
	archivePath := filepath.Join(
		"../../../../../plugin/proactive-initiative",
		"amitia-proactive-initiative-"+manifest.Plugin.Version+".amitiax",
	)
	pkg, err := OpenArchive(archivePath)
	if os.IsNotExist(err) {
		t.Skip("proactive-initiative archive has not been generated")
	}
	if err != nil {
		t.Fatalf("open proactive-initiative archive: %v", err)
	}
	if err := VerifyIntegrity(pkg); err != nil {
		t.Fatalf("verify proactive-initiative integrity: %v", err)
	}
	if pkg.Manifest.Plugin.ID != "com.amitia/proactive-initiative" {
		t.Fatalf("unexpected packaged identity: %s", pkg.Manifest.Plugin.ID)
	}
	files := readArchiveFiles(t, archivePath)
	for _, required := range []string{
		"modules/proactive-initiative-runtime/dist/index.js",
		"modules/proactive-initiative-ui/desktop/schema.json",
		"modules/proactive-initiative-ui/mobile/schema.json",
	} {
		if _, ok := files[required]; !ok {
			t.Fatalf("archive missing %s", required)
		}
	}
	runtimeSource := string(files["modules/proactive-initiative-runtime/dist/index.js"])
	if !strings.Contains(runtimeSource, "defineExtension") || !strings.Contains(runtimeSource, "host.proactive_task.create") {
		t.Fatalf("packaged runtime is missing proactive task wiring")
	}

	desktop := decodeSchemaDocument(t, files["modules/proactive-initiative-ui/desktop/schema.json"])
	mobile := decodeSchemaDocument(t, files["modules/proactive-initiative-ui/mobile/schema.json"])
	desktopJSON, _ := json.Marshal(desktop)
	mobileJSON, _ := json.Marshal(mobile)
	if string(desktopJSON) == string(mobileJSON) {
		t.Fatalf("desktop and mobile schemas must differ")
	}
	for _, mod := range pkg.Manifest.Modules {
		for _, contribution := range mod.Contributions {
			if contribution.Kind != "ui_page" {
				continue
			}
			entry, _ := contribution.Spec["entry"].(map[string]any)
			schemaPath, _ := entry["schema_path"].(string)
			contentHash, _ := entry["content_hash"].(string)
			data, ok := files[schemaPath]
			if !ok {
				t.Fatalf("ui contribution %s schema %s missing from archive", contribution.ID, schemaPath)
			}
			sum := sha256.Sum256(data)
			expected := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
			if contentHash != expected {
				t.Fatalf("ui contribution %s content_hash %q does not match archive content %q", contribution.ID, contentHash, expected)
			}
		}
	}
}

func readArchiveFiles(t *testing.T, archivePath string) map[string][]byte {
	t.Helper()
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	defer reader.Close()
	files := make(map[string][]byte, len(reader.File))
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		handle, err := file.Open()
		if err != nil {
			t.Fatalf("open archive entry %s: %v", file.Name, err)
		}
		data, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			t.Fatalf("read archive entry %s: %v", file.Name, err)
		}
		files[file.Name] = data
	}
	return files
}

func decodeSchemaDocument(t *testing.T, data []byte) *schema_ui.SchemaUIDocument {
	t.Helper()
	var document schema_ui.SchemaUIDocument
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode schema document: %v", err)
	}
	result := schema_ui.NewValidator().Validate(&document)
	if !result.Valid {
		t.Fatalf("schema document invalid: %+v", result.Errors)
	}
	return &document
}
