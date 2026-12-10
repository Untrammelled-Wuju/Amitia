package interaction

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

const pluginMultiFileManifest = `{"schemaVersion":1,"plugin":{"id":"com.example/multifile","name":{"default":"Multi"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Example"}},"compatibility":{"minHostVersion":"1.0.0"},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"count","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Count"},"spec":{"toolId":"count"}}]},{"id":"util","name":{"default":"Util"},"runtime":{"adapter":"amitia.javascript","entry":"src/util.js"}}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`

func TestPluginBuilderMaterializesAdditionalSourceFiles(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	proposal := EvolutionProposal{ID: "prop-multifile", Kind: EvolutionTargetKindPlugin, Target: "plugin.multifile"}
	snapshot := CandidateSnapshot{
		Target:   "plugin.multifile",
		Revision: "r1",
		Payload: map[string]string{
			"kind":         "plugin",
			"manifestJson": pluginMultiFileManifest,
			"entryCode":    `exports.activate = async (ctx) => { require("./src/util.js"); };`,
			"pluginFiles":  `{"src/util.js":"export const helper = 1;","lib/format.js":"export const format = (v) => String(v);"}`,
		},
	}
	candidate, err := NewEvolutionPluginBuilder(ws).Build(proposal, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	dir := strings.TrimSuffix(candidate.ArtifactRef, "manifest.json")
	for name, want := range map[string]string{
		"manifest.json": pluginMultiFileManifest + "\n",
		"index.js":      `exports.activate = async (ctx) => { require("./src/util.js"); };`,
		"src/util.js":   "export const helper = 1;",
		"lib/format.js": "export const format = (v) => String(v);",
	} {
		data, ok := ws.Read(dir + name)
		if !ok || string(data) != want {
			t.Fatalf("artifact %q missing or mismatched: %q present=%t", name, data, ok)
		}
	}
	if err := ValidateCandidateArtifact(ws, candidate); err != nil {
		t.Fatal(err)
	}
	snap, err := ws.SnapshotPluginCandidate(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Files()) != 4 {
		t.Fatalf("snapshot must include every plugin file: %v", snap.Files())
	}
	if err := ws.Write(dir+"src/util.js", []byte("export const helper = 2;")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCandidateArtifact(ws, candidate); err == nil {
		t.Fatal("modified additional source file must invalidate digest")
	}
}

func TestPluginBuilderRejectsUndeclaredOrInvalidExtraFiles(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	proposal := EvolutionProposal{ID: "prop-invalid-extra", Kind: EvolutionTargetKindPlugin, Target: "plugin.invalid"}
	for _, tc := range []struct {
		name     string
		manifest string
		files    string
		want     string
	}{
		{"missing module entry", pluginMultiFileManifest, `{"lib/format.js":"x"}`, "不在候选源码中"},
		{"reserved manifest", pluginMultiFileManifest, `{"manifest.json":"x"}`, "reserved"},
		{"reserved entry", pluginMultiFileManifest, `{"index.js":"x"}`, "reserved"},
		{"traversal", pluginMultiFileManifest, `{"../util.js":"x"}`, "invalid plugin file path"},
		{"duplicate", pluginMultiFileManifest, `{"src/util.js":"a","SRC/UTIL.JS":"b"}`, "duplicate plugin file"},
		{"trailing", pluginMultiFileManifest, `{"src/util.js":"a"} {}`, "trailing plugin files"},
		{"null", pluginMultiFileManifest, `{"src/util.js":null}`, "must be text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := map[string]string{"kind": "plugin", "manifestJson": tc.manifest, "entryCode": "code"}
			if tc.files != "" {
				payload["pluginFiles"] = tc.files
			}
			_, err := NewEvolutionPluginBuilder(ws).Build(proposal, CandidateSnapshot{Target: "plugin.invalid", Revision: "r1", Payload: payload})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted %q, got %v", tc.want, err)
			}
		})
	}
}

func TestPluginArtifactDigestKeepsLegacySingleFileAlgorithm(t *testing.T) {
	manifest := []byte(`{"schemaVersion":1}` + "\n")
	entry := []byte("exports.activate = async () => {};")
	legacy, err := json.Marshal(struct {
		Manifest []byte `json:"manifest"`
		Entry    []byte `json:"entry"`
	}{Manifest: manifest, Entry: entry})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(legacy)
	want := "sha256:" + hex.EncodeToString(sum[:])
	got, err := evolutionPluginArtifactDigest(manifest, entry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("single-file plugin digest changed: got %s want %s", got, want)
	}
}

func TestSnapshotHashBindsAdditionalCandidateFiles(t *testing.T) {
	base := map[string]string{"kind": "plugin", "manifestJson": pluginMultiFileManifest, "entryCode": "code"}
	withFiles := clonePluginPayload(base)
	withFiles["pluginFiles"] = `{"src/util.js":"export const helper = 1;"}`
	otherFiles := clonePluginPayload(base)
	otherFiles["pluginFiles"] = `{"src/util.js":"export const helper = 2;"}`
	first := CandidateSnapshot{Target: "plugin.multifile", Revision: "r1", Payload: withFiles}
	second := CandidateSnapshot{Target: "plugin.multifile", Revision: "r1", Payload: otherFiles}
	if first.ComputeSnapshotHash() == second.ComputeSnapshotHash() {
		t.Fatal("pluginFiles content must change the candidate snapshot hash")
	}
	legacy := CandidateSnapshot{Target: "plugin.multifile", Revision: "r1", Payload: base}
	if !strings.HasPrefix(legacy.ComputeSnapshotHash(), EvolutionSnapshotHashPrefix) {
		t.Fatalf("legacy plugin payload lost snapshot hash prefix: %q", legacy.ComputeSnapshotHash())
	}
}

func clonePluginPayload(payload map[string]string) map[string]string {
	out := make(map[string]string, len(payload))
	for key, value := range payload {
		out[key] = value
	}
	return out
}

func TestParsePluginCandidateFilesEnforcesLimits(t *testing.T) {
	if _, err := ParsePluginCandidateFiles(""); err != nil {
		t.Fatalf("empty pluginFiles must be accepted: %v", err)
	}
	big := `{"big.js":"` + strings.Repeat("x", 1<<20+1) + `"}`
	if _, err := ParsePluginCandidateFiles(big); err == nil || !strings.Contains(err.Error(), "exceed size or count limits") {
		t.Fatalf("oversized plugin file must be rejected: %v", err)
	}
	files := make(map[string]string, 64)
	for index := 0; index < 64; index++ {
		files["file"+string(rune('a'+index%26))+strings.Repeat("x", index/26)+".js"] = "x"
	}
	raw := `{`
	first := true
	for name, content := range files {
		if !first {
			raw += ","
		}
		first = false
		encoded := `"` + name + `":"` + content + `"`
		raw += encoded
	}
	raw += `}`
	if _, err := ParsePluginCandidateFiles(raw); err == nil || !strings.Contains(err.Error(), "exceed size or count limits") {
		t.Fatalf("too many plugin files must be rejected: %v", err)
	}
}
