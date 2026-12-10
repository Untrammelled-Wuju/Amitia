package acquisition

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeWorkspaceSkillPort struct {
	called   bool
	spaceID  string
	source   string
	name     string
	hash     string
	extendID string
	err      error
}

func (f *fakeWorkspaceSkillPort) ImportSkillForSpace(_ context.Context, spaceID, sourceURI, skillName, hash string) (string, error) {
	f.called = true
	f.spaceID = spaceID
	f.source = sourceURI
	f.name = skillName
	f.hash = hash
	return f.extendID, f.err
}

func (f *fakeWorkspaceSkillPort) RemoveSkillForSpace(context.Context, string, string) error {
	return nil
}

func TestMaterializeWorkspaceSkillStripsArtifactPrefixAndPreservesMetadata(t *testing.T) {
	files := map[string][]byte{
		"artifacts/rsi/m15-s05/skill/cand-1/SKILL.md":            []byte("---\nname: demo\ndescription: demo\nmetadata:\n  version: 2.1.0\n---\n\nBody.\n"),
		"artifacts/rsi/m15-s05/skill/cand-1/references/guide.md": []byte("# Guide\n"),
		"artifacts/rsi/m15-s05/skill/cand-1/scripts/run.sh":      []byte("printf ok\n"),
	}
	materialized, err := MaterializeWorkspaceSkill(files)
	if err != nil {
		t.Fatal(err)
	}
	defer materialized.Cleanup()
	if materialized.Name != "demo" {
		t.Fatalf("name=%q", materialized.Name)
	}
	for _, relative := range []string{"SKILL.md", filepath.Join("references", "guide.md"), filepath.Join("scripts", "run.sh")} {
		if _, err := os.Stat(filepath.Join(materialized.Dir, relative)); err != nil {
			t.Fatalf("missing %s: %v", relative, err)
		}
	}
	if _, err := os.Stat(filepath.Join(materialized.Dir, "artifacts")); !os.IsNotExist(err) {
		t.Fatalf("artifact prefix was not stripped: err=%v", err)
	}
	if entries, err := os.ReadDir(materialized.Root); err != nil || len(entries) != 1 || entries[0].Name() != "demo" {
		t.Fatalf("root layout entries=%v err=%v", entries, err)
	}
}

func TestMaterializeWorkspaceSkillRejectsInvalidPaths(t *testing.T) {
	if _, err := MaterializeWorkspaceSkill(nil); err == nil {
		t.Fatal("expected empty files to fail")
	}
	if _, err := MaterializeWorkspaceSkill(map[string][]byte{"../SKILL.md": []byte("---\nname: demo\n---\n\nx\n")}); err == nil {
		t.Fatal("expected escaping path to fail")
	}
	if _, err := MaterializeWorkspaceSkill(map[string][]byte{"dir/SKILL.md": []byte("---\nname: Bad_Name\ndescription: x\n---\n\nx\n")}); err == nil {
		t.Fatal("expected invalid name to fail")
	}
}

func TestInstallWorkspaceSkillUsesExistingScopedPort(t *testing.T) {
	port := &fakeWorkspaceSkillPort{extendID: "local.agentskill/abc-demo"}
	files := map[string][]byte{
		"artifacts/rsi/m15-s05/skill/cand-2/SKILL.md": []byte("---\nname: demo\ndescription: demo\n---\n\nBody.\n"),
	}
	extensionID, err := InstallWorkspaceSkill(context.Background(), port, "space-a", files)
	if err != nil {
		t.Fatal(err)
	}
	if extensionID != "local.agentskill/abc-demo" || !port.called {
		t.Fatalf("extensionID=%q called=%t", extensionID, port.called)
	}
	if port.spaceID != "space-a" || port.name != "" || port.hash != "" {
		t.Fatalf("port args space=%q name=%q hash=%q", port.spaceID, port.name, port.hash)
	}
	if filepath.Base(port.source) != "demo" {
		t.Fatalf("source dir must be named after the skill, got %q", port.source)
	}
	if _, err := os.Stat(port.source); !os.IsNotExist(err) {
		t.Fatalf("materialized directory must be cleaned up: err=%v", err)
	}
}

func TestInstallWorkspaceSkillPropagatesOriginalError(t *testing.T) {
	original := errors.New("kernel: preview session expired")
	port := &fakeWorkspaceSkillPort{err: original}
	_, err := InstallWorkspaceSkill(context.Background(), port, "space-a", map[string][]byte{
		"SKILL.md": []byte("---\nname: demo\ndescription: demo\n---\n\nBody.\n"),
	})
	if !errors.Is(err, original) || !strings.Contains(err.Error(), "preview session expired") {
		t.Fatalf("error must be passed through unchanged, got %v", err)
	}
}

func TestInstallWorkspaceSkillRequiresPortAndSpace(t *testing.T) {
	files := map[string][]byte{"SKILL.md": []byte("---\nname: demo\ndescription: demo\n---\n\nBody.\n")}
	if _, err := InstallWorkspaceSkill(context.Background(), nil, "space-a", files); err == nil {
		t.Fatal("expected missing port to fail")
	}
	if _, err := InstallWorkspaceSkill(context.Background(), &fakeWorkspaceSkillPort{}, " ", files); err == nil {
		t.Fatal("expected missing space to fail")
	}
}
