package interaction

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestP03PersistentEvolutionArtifactSurvivesRestart(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "artifacts.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prepareEvolutionTestDatabase(t, db)
	ws, err := NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := CandidateSnapshot{Target: ToolRankingStrategyTarget, Revision: "v1", Payload: map[string]string{"kind": "strategy", "lexical": "1", "domain": "0", "usage": "0", "explicit": "0"}}
	candidate, err := NewEvolutionStrategyBuilder(ws).Build(EvolutionProposal{ID: "proposal", Kind: EvolutionTargetKindStrategy, Target: ToolRankingStrategyTarget}, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvolutionStrategyBuilder(ws).Build(EvolutionProposal{ID: "proposal", Kind: EvolutionTargetKindStrategy, Target: ToolRankingStrategyTarget}, snapshot); err != nil {
		t.Fatalf("identical content must be idempotent: %v", err)
	}
	if err := ws.Write(candidate.ArtifactRef, []byte("different")); err == nil {
		t.Fatal("different content must not replace an artifact")
	}
	reloaded, err := NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadToolRankingCandidate(reloaded, candidate); err != nil {
		t.Fatalf("candidate must remain readable after restart: %v", err)
	}
	if err := db.Model(&evolutionArtifactRecord{}).Where("path = ?", candidate.ArtifactRef).Update("data", []byte("corrupted")).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := NewPersistentEvolutionBuildWorkspace(db); err == nil || !strings.Contains(err.Error(), candidate.ArtifactRef) {
		t.Fatalf("corrupted artifact must fail startup with path: %v", err)
	}
}

func TestP03PersistentEvolutionArtifactReturnsDatabaseError(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "artifacts.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prepareEvolutionTestDatabase(t, db)
	ws, err := NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&evolutionArtifactRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := ws.Write(EvolutionBuildArtifactsPrefix+"strategy/example.json", []byte("content")); err == nil || !strings.Contains(err.Error(), "rsi_evolution_artifacts") {
		t.Fatalf("database error must reach caller: %v", err)
	}
	if len(ws.Files()) != 0 {
		t.Fatal("failed write must not appear in workspace")
	}
}

func TestP03PersistentEvolutionArtifactPreservesEmptyFile(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "empty-artifact.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prepareEvolutionTestDatabase(t, db)
	ws, err := NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	file := EvolutionBuildArtifactsPrefix + "skill/example/empty.txt"
	if err := ws.Write(file, []byte{}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	if data, ok := reloaded.Read(file); !ok || len(data) != 0 {
		t.Fatalf("empty file not preserved: %q present=%t", data, ok)
	}
}

func TestP03PersistentEvolutionArtifactBatchRollsBackOnConflict(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "batch-artifact.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prepareEvolutionTestDatabase(t, db)
	ws, err := NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	base := EvolutionBuildArtifactsPrefix + "skill/batch/"
	if err := ws.Write(base+"z-existing", []byte("original")); err != nil {
		t.Fatal(err)
	}
	err = ws.WriteBatch(map[string][]byte{base + "a-new": []byte("new"), base + "z-existing": []byte("conflict")})
	if !errors.Is(err, ErrEvolutionDomain) || !strings.Contains(err.Error(), "z-existing") {
		t.Fatalf("original conflict not preserved: %v", err)
	}
	if _, ok := ws.Read(base + "a-new"); ok {
		t.Fatal("failed batch changed in-memory workspace")
	}
	reloaded, err := NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reloaded.Read(base + "a-new"); ok {
		t.Fatal("failed batch was partially persisted")
	}
	if data, ok := reloaded.Read(base + "z-existing"); !ok || string(data) != "original" {
		t.Fatalf("existing file changed: %q present=%t", data, ok)
	}
	if err := ws.WriteBatch(map[string][]byte{base + "a-new": []byte("new"), base + "z-existing": []byte("original")}); err != nil {
		t.Fatalf("valid batch with identical existing file failed: %v", err)
	}
}

func TestP03ArtifactSnapshotBindsGeneratedContent(t *testing.T) {
	for _, tc := range []struct{ kind, target, key, first, second string }{
		{"strategy", "memory.ranker", "vectorWeight", "0.3", "0.7"},
		{"skill", "skill.digest", "skillMarkdown", "---\nname: skill.digest\ndescription: notes\n---\nRead notes and write a summary.", "---\nname: skill.digest\ndescription: notes\n---\nRead notes and list the actions."},
		{"plugin", "plugin.demo", "entryCode", "export function run() { return 1; }", "export function run() { return 2; }"},
	} {
		a := CandidateSnapshot{Target: tc.target, Revision: "r1", Payload: map[string]string{"kind": tc.kind, tc.key: tc.first}}
		b := CandidateSnapshot{Target: tc.target, Revision: "r1", Payload: map[string]string{"kind": tc.kind, tc.key: tc.second}}
		if a.ComputeSnapshotHash() == b.ComputeSnapshotHash() {
			t.Fatalf("%s content changes must alter snapshot hash", tc.kind)
		}
	}
}

func TestP03SkillArtifactDigestBindsAllCandidateFiles(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	base := EvolutionBuildArtifactsPrefix + "skill/integrity/"
	for name, data := range map[string]string{"SKILL.md": "skill instructions", "run.sh": "initial script", "lib/helper.js": "helper"} {
		if err := ws.Write(base+name, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	digest, err := ws.SkillArtifactDigest(base + "SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	candidate := EvolutionCandidate{ID: "integrity", TargetKind: EvolutionTargetKindSkill, ArtifactRef: base + "SKILL.md", ArtifactDigest: digest}
	if err := ValidateCandidateArtifact(ws, candidate); err != nil {
		t.Fatal(err)
	}
	if err := ws.Write(EvolutionBuildArtifactsPrefix+"skill/other/unrelated", []byte("unrelated")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCandidateArtifact(ws, candidate); err != nil {
		t.Fatalf("unrelated candidate changed digest: %v", err)
	}
	if err := ws.Write(base+"run.sh", []byte("modified script")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCandidateArtifact(ws, candidate); err == nil {
		t.Fatal("modified entry must fail integrity validation")
	}
	if err := ws.Write(base+"run.sh", []byte("initial script")); err != nil {
		t.Fatal(err)
	}
	if err := ws.Write(base+"lib/extra.js", []byte("added file")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCandidateArtifact(ws, candidate); err == nil {
		t.Fatal("added file must fail integrity validation")
	}
	missing := NewEvolutionBuildWorkspace()
	if err := missing.Write(base+"SKILL.md", []byte("skill instructions")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCandidateArtifact(missing, candidate); err == nil {
		t.Fatal("missing candidate files must fail integrity validation")
	}
}

func TestP03SkillBuilderIncludesDeclaredSourceFiles(t *testing.T) {
	markdown := "---\nname: skill.demo\ndescription: normalize text\nentry: scripts/run.sh\n---\n\nRead input and normalize text.\n"
	proposal := EvolutionProposal{ID: "skill-proposal", Kind: EvolutionTargetKindSkill, Target: "skill.demo"}
	for _, tc := range []struct {
		name, files, want string
	}{
		{"valid", `{"scripts/run.sh":"printf output","lib/helper.js":"export default 1"}`, ""},
		{"missing entry", `{"other.sh":"printf output"}`, "missing or empty"},
		{"empty entry", `{"scripts/run.sh":""}`, "missing or empty"},
		{"traversal", `{"../run.sh":"bad"}`, "invalid skill file path"},
		{"reserved", `{"SKILL.md":"overwrite"}`, "invalid skill file path"},
		{"duplicate", `{"scripts/run.sh":"one","scripts/run.sh":"two"}`, "duplicate skill file"},
		{"trailing", `{"scripts/run.sh":"one"} {}`, "trailing skill files"},
		{"invalid json", `{`, "EOF"},
		{"null source", `{"scripts/run.sh":null}`, "must be text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := NewEvolutionBuildWorkspace()
			snapshot := CandidateSnapshot{Target: "skill.demo", Revision: "v1", Payload: map[string]string{"kind": "skill", "skillMarkdown": markdown, "skillFiles": tc.files}}
			cand, err := NewEvolutionSkillBuilder(ws).Build(proposal, snapshot)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("wanted %q, got %v", tc.want, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := ValidateCandidateArtifact(ws, cand); err != nil {
				t.Fatal(err)
			}
			dir := strings.TrimSuffix(cand.ArtifactRef, "SKILL.md")
			if data, ok := ws.Read(dir + "scripts/run.sh"); !ok || string(data) != "printf output" {
				t.Fatalf("candidate entry not preserved: %q", data)
			}
		})
	}
}
