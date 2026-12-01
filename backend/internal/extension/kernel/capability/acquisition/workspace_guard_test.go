//go:build rsi_workspace

package acquisition

import (
	"errors"
	"fmt"
	"testing"
)

func workspacePolicy() WorkspacePolicy {
	return WorkspacePolicy{}
}

func TestWorkspaceResolveValid(t *testing.T) {
	path, err := ResolveGeneratedPath(workspacePolicy(), "plugin-a/src/index.ts")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != "AmitiaData/workspaces/generated/plugin-a/src/index.ts" {
		t.Fatalf("path=%q", path)
	}
	fmt.Printf("m08-s03 valid path=true\n")
}

func TestWorkspaceRejectsTraversal(t *testing.T) {
	if _, err := ResolveGeneratedPath(workspacePolicy(), "../escape.ts"); !errors.Is(err, ErrWorkspaceDenied) {
		t.Fatalf("traversal err=%v", err)
	}
	fmt.Printf("m08-s03 traversal denied=true\n")
}

func TestWorkspaceRejectsAbsolute(t *testing.T) {
	if _, err := ResolveGeneratedPath(workspacePolicy(), "/tmp/escape.ts"); !errors.Is(err, ErrWorkspaceInvalid) {
		t.Fatalf("absolute err=%v", err)
	}
	fmt.Printf("m08-s03 absolute denied=true\n")
}

func TestWorkspaceRejectsRootOutside(t *testing.T) {
	policy := WorkspacePolicy{Root: "backend/generated"}
	if _, err := ResolveGeneratedPath(policy, "a.ts"); !errors.Is(err, ErrWorkspaceDenied) {
		t.Fatalf("root err=%v", err)
	}
	fmt.Printf("m08-s03 root_outside denied=true\n")
}

func TestWorkspaceRejectsEmpty(t *testing.T) {
	if _, err := ResolveGeneratedPath(workspacePolicy(), "  "); !errors.Is(err, ErrWorkspaceInvalid) {
		t.Fatalf("empty err=%v", err)
	}
	fmt.Printf("m08-s03 empty rejected=true\n")
}

func TestWorkspaceRejectsBackslash(t *testing.T) {
	if _, err := ResolveGeneratedPath(workspacePolicy(), `a\b.ts`); !errors.Is(err, ErrWorkspaceInvalid) {
		t.Fatalf("backslash err=%v", err)
	}
	fmt.Printf("m08-s03 backslash denied=true\n")
}

func TestWorkspaceSealDefaultsUnsigned(t *testing.T) {
	artifact, err := SealGeneratedArtifact(workspacePolicy(), "plugin-a/index.ts", GeneratedArtifact{})
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if artifact.Signed || artifact.Registered || artifact.Published {
		t.Fatalf("artifact=%+v", artifact)
	}
	if err := VerifyGeneratedArtifactUnsigned(artifact); err != nil {
		t.Fatalf("verify: %v", err)
	}
	fmt.Printf("m08-s03 seal unsigned=true\n")
}

func TestWorkspaceDeniesSigningByDefault(t *testing.T) {
	if _, err := SealGeneratedArtifact(workspacePolicy(), "plugin-a/index.ts", GeneratedArtifact{Signed: true}); !errors.Is(err, ErrWorkspaceSealed) {
		t.Fatalf("signing err=%v", err)
	}
	fmt.Printf("m08-s03 signing denied=true\n")
}

func TestWorkspaceDeniesRegistrationByDefault(t *testing.T) {
	if _, err := SealGeneratedArtifact(workspacePolicy(), "plugin-a/index.ts", GeneratedArtifact{Registered: true}); !errors.Is(err, ErrWorkspaceSealed) {
		t.Fatalf("registration err=%v", err)
	}
	fmt.Printf("m08-s03 registration denied=true\n")
}

func TestWorkspaceDeniesPublishingByDefault(t *testing.T) {
	if _, err := SealGeneratedArtifact(workspacePolicy(), "plugin-a/index.ts", GeneratedArtifact{Published: true}); !errors.Is(err, ErrWorkspaceSealed) {
		t.Fatalf("publishing err=%v", err)
	}
	fmt.Printf("m08-s03 publishing denied=true\n")
}

func TestWorkspaceAllowsSigningWithPolicy(t *testing.T) {
	artifact, err := SealGeneratedArtifact(WorkspacePolicy{AllowSigning: true}, "plugin-a/index.ts", GeneratedArtifact{Signed: true})
	if err != nil {
		t.Fatalf("signed: %v", err)
	}
	if !artifact.Signed || artifact.Registered {
		t.Fatalf("artifact=%+v", artifact)
	}
	fmt.Printf("m08-s03 signing allowed=true\n")
}

func TestWorkspaceVerifyRejectsSignedArtifact(t *testing.T) {
	if err := VerifyGeneratedArtifactUnsigned(GeneratedArtifact{Path: "x", Signed: true}); !errors.Is(err, ErrWorkspaceSealed) {
		t.Fatalf("verify err=%v", err)
	}
	fmt.Printf("m08-s03 verify_signed rejected=true\n")
}
