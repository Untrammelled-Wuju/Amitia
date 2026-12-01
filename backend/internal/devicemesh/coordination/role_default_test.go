package coordination

import (
	"encoding/json"
	"testing"
)

func TestRoleCarriesDefaultFlag(t *testing.T) {
	encoded, err := json.Marshal(Role{ID: "role-a", Name: "A", IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	var decoded Role
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.IsDefault {
		t.Fatalf("isDefault lost in round trip: %s", encoded)
	}
}

func TestRoleOmitsDefaultWhenFalse(t *testing.T) {
	encoded, err := json.Marshal(Role{ID: "role-b", Name: "B"})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["isDefault"]; exists {
		t.Fatalf("false default should be omitted: %s", encoded)
	}
}
