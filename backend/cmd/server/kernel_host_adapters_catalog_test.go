package main

import (
	"encoding/json"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

func TestCharacterCatalogItemsExposeDefaultAndInitiative(t *testing.T) {
	roles := []coordination.Role{
		{ID: "role-default", Name: "默认角色", IsDefault: true, Profile: json.RawMessage(`{"personalityConfig":{"initiative":80}}`)},
		{ID: "role-other", Name: "其他角色", Profile: json.RawMessage(`{"personalityConfig":{"initiative":0.6}}`)},
		{ID: "role-off", Name: "停用角色", Disabled: true},
	}
	items, err := characterCatalogItems(roles)
	if err != nil {
		t.Fatalf("characterCatalogItems: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	parsed := make([]map[string]any, 0, len(items))
	for _, item := range items {
		var row map[string]any
		if err := json.Unmarshal(item, &row); err != nil {
			t.Fatalf("unmarshal catalog item: %v", err)
		}
		parsed = append(parsed, row)
	}
	if parsed[0]["isDefault"] != true || parsed[0]["initiative"] != float64(0.8) {
		t.Fatalf("unexpected default catalog item: %+v", parsed[0])
	}
	if parsed[1]["isDefault"] != false || parsed[1]["initiative"] != float64(0.6) {
		t.Fatalf("unexpected other catalog item: %+v", parsed[1])
	}
	if parsed[2]["enabled"] != false || parsed[2]["initiative"] != float64(0.5) {
		t.Fatalf("unexpected disabled catalog item: %+v", parsed[2])
	}
}
