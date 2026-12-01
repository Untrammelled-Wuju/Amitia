//go:build rsi_artifact

package acquisition

import (
	"errors"
	"fmt"
	"testing"
)

func artifactSpec(version, parent string) ArtifactSpec {
	return ArtifactSpec{
		Namespace:  "com.amitia",
		Name:       "demo",
		Version:    version,
		Parent:     parent,
		SourcePath: "plugins-code/demo",
	}
}

func TestArtifactAssignValid(t *testing.T) {
	identity, err := AssignArtifactIdentity(artifactSpec("1.0.1", "1.0.0"), []byte("content"))
	if err != nil {
		t.Fatalf("assign: %v", err)
	}
	if len(identity.ArtifactHash) != 64 || identity.SourcePath != "plugins-code/demo" || identity.Parent != "1.0.0" {
		t.Fatalf("identity=%+v", identity)
	}
	fmt.Printf("m08-s02 valid hash_len=64\n")
}

func TestArtifactHashDeterministic(t *testing.T) {
	first, err := AssignArtifactIdentity(artifactSpec("1.0.1", "1.0.0"), []byte("same"))
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := AssignArtifactIdentity(artifactSpec("1.0.1", "1.0.0"), []byte("same"))
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first.ArtifactHash != second.ArtifactHash || first.IdentityDigest() != second.IdentityDigest() {
		t.Fatalf("hashes differ")
	}
	fmt.Printf("m08-s02 deterministic equal=true\n")
}

func TestArtifactHashChangesWithContent(t *testing.T) {
	first, _ := AssignArtifactIdentity(artifactSpec("1.0.1", "1.0.0"), []byte("a"))
	second, _ := AssignArtifactIdentity(artifactSpec("1.0.1", "1.0.0"), []byte("b"))
	if first.ArtifactHash == second.ArtifactHash {
		t.Fatalf("hash did not change")
	}
	fmt.Printf("m08-s02 different=true\n")
}

func TestArtifactRejectsNamespace(t *testing.T) {
	spec := artifactSpec("1.0.1", "")
	spec.Namespace = "Com.Amitia"
	if _, err := AssignArtifactIdentity(spec, []byte("x")); !errors.Is(err, ErrArtifactInvalid) {
		t.Fatalf("namespace err=%v", err)
	}
	fmt.Printf("m08-s02 namespace rejected=true\n")
}

func TestArtifactRejectsName(t *testing.T) {
	spec := artifactSpec("1.0.1", "")
	spec.Name = "Demo Plugin"
	if _, err := AssignArtifactIdentity(spec, []byte("x")); !errors.Is(err, ErrArtifactInvalid) {
		t.Fatalf("name err=%v", err)
	}
	fmt.Printf("m08-s02 name rejected=true\n")
}

func TestArtifactRejectsVersion(t *testing.T) {
	spec := artifactSpec("1.0", "")
	if _, err := AssignArtifactIdentity(spec, []byte("x")); !errors.Is(err, ErrArtifactInvalid) {
		t.Fatalf("version err=%v", err)
	}
	fmt.Printf("m08-s02 version rejected=true\n")
}

func TestArtifactRejectsParentOrder(t *testing.T) {
	if _, err := AssignArtifactIdentity(artifactSpec("1.0.0", "1.0.0"), []byte("x")); !errors.Is(err, ErrArtifactLineage) {
		t.Fatalf("parent err=%v", err)
	}
	if _, err := AssignArtifactIdentity(artifactSpec("1.0.0", "1.0.1"), []byte("x")); !errors.Is(err, ErrArtifactLineage) {
		t.Fatalf("parent err=%v", err)
	}
	fmt.Printf("m08-s02 parent_order rejected=true\n")
}

func TestArtifactRejectsParentInvalid(t *testing.T) {
	if _, err := AssignArtifactIdentity(artifactSpec("1.0.1", "one"), []byte("x")); !errors.Is(err, ErrArtifactInvalid) {
		t.Fatalf("parent invalid err=%v", err)
	}
	fmt.Printf("m08-s02 parent_invalid rejected=true\n")
}

func TestArtifactRejectsOutsideSource(t *testing.T) {
	spec := artifactSpec("1.0.1", "")
	spec.SourcePath = "backend/plugins/demo"
	if _, err := AssignArtifactIdentity(spec, []byte("x")); !errors.Is(err, ErrArtifactSourceDenied) {
		t.Fatalf("outside err=%v", err)
	}
	fmt.Printf("m08-s02 outside denied=true\n")
}

func TestArtifactRejectsTraversal(t *testing.T) {
	spec := artifactSpec("1.0.1", "")
	spec.SourcePath = "plugins-code/../secrets"
	if _, err := AssignArtifactIdentity(spec, []byte("x")); !errors.Is(err, ErrArtifactSourceDenied) {
		t.Fatalf("traversal err=%v", err)
	}
	fmt.Printf("m08-s02 traversal denied=true\n")
}

func TestArtifactRejectsAbsolute(t *testing.T) {
	spec := artifactSpec("1.0.1", "")
	spec.SourcePath = "/tmp/plugin"
	if _, err := AssignArtifactIdentity(spec, []byte("x")); !errors.Is(err, ErrArtifactSourceDenied) {
		t.Fatalf("absolute err=%v", err)
	}
	fmt.Printf("m08-s02 absolute denied=true\n")
}

func TestArtifactRejectsHashMismatch(t *testing.T) {
	spec := artifactSpec("1.0.1", "")
	spec.ExpectedHash = "deadbeef"
	if _, err := AssignArtifactIdentity(spec, []byte("x")); !errors.Is(err, ErrArtifactHashMismatch) {
		t.Fatalf("hash err=%v", err)
	}
	fmt.Printf("m08-s02 hash_mismatch rejected=true\n")
}

func TestArtifactLineageValid(t *testing.T) {
	parent, err := AssignArtifactIdentity(artifactSpec("1.0.0", ""), []byte("parent"))
	if err != nil {
		t.Fatalf("parent: %v", err)
	}
	child, err := AssignArtifactIdentity(artifactSpec("1.0.1", "1.0.0"), []byte("child"))
	if err != nil {
		t.Fatalf("child: %v", err)
	}
	if err := CheckArtifactLineage(parent, child); err != nil {
		t.Fatalf("lineage: %v", err)
	}
	fmt.Printf("m08-s02 lineage ok=true\n")
}

func TestArtifactLineageRejectsNamespaceMismatch(t *testing.T) {
	parent, _ := AssignArtifactIdentity(artifactSpec("1.0.0", ""), []byte("parent"))
	child, _ := AssignArtifactIdentity(artifactSpec("1.0.1", "1.0.0"), []byte("child"))
	child.Namespace = "com.other"
	if err := CheckArtifactLineage(parent, child); !errors.Is(err, ErrArtifactLineage) {
		t.Fatalf("lineage err=%v", err)
	}
	fmt.Printf("m08-s02 lineage ns_mismatch=true\n")
}
