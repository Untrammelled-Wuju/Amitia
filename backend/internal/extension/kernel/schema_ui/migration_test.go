package schema_ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMigratedPluginSchemasValidate(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime caller unavailable")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "..", ".."))
	files := []string{
		"plugins-code/channels/qq-clawbot/ui/mobile/schema.json",
		"plugins-code/emote/ui/schema/desktop-index.json",
		"plugins-code/emote/ui/schema/mobile-index.json",
		"plugins-code/emote/ui/schema/desktop-composer.json",
		"plugins-code/emote/ui/schema/mobile-composer.json",
		"plugins-code/emote/ui/schema/desktop-message.json",
		"plugins-code/emote/ui/schema/mobile-message.json",
		"plugins-code/lifestyle/ui/schema/desktop.json",
		"plugins-code/lifestyle/ui/schema/mobile.json",
		"plugins-code/psyche/ui/schema/desktop.json",
		"plugins-code/psyche/ui/schema/mobile.json",
	}
	validator := NewValidator()
	for _, relative := range files {
		t.Run(relative, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
			if err != nil {
				t.Fatalf("read schema: %v", err)
			}
			var document SchemaUIDocument
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatalf("unmarshal schema: %v", err)
			}
			result := validator.Validate(&document)
			if !result.Valid {
				t.Fatalf("schema invalid: %v", result.Errors)
			}
		})
	}
}
