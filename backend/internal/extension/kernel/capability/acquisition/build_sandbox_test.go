//go:build rsi_artifact && rsi_build

package acquisition

import (
	"errors"
	"fmt"
	"testing"
)

func buildRequest() BuildRequest {
	return BuildRequest{
		SourcePath:   "plugins-code/demo",
		Env:          map[string]string{"CI": "1"},
		Dependencies: []string{"left-pad@1.3.0"},
		Scripts:      []string{"install", "build"},
	}
}

func TestBuildPlanValid(t *testing.T) {
	plan, err := PlanIsolatedBuild(buildRequest(), DependencyAllowlist{"left-pad": true})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.SourcePath != "plugins-code/demo" || len(plan.Steps) != 2 || plan.Steps[0].Name != "install" || plan.OutputLimit != 16<<20 {
		t.Fatalf("plan=%+v", plan)
	}
	fmt.Printf("m08-s03 plan steps=2 output_limit=16MiB\n")
}

func TestBuildDeniesNetwork(t *testing.T) {
	request := buildRequest()
	request.Network = true
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true}); !errors.Is(err, ErrBuildDenied) {
		t.Fatalf("network err=%v", err)
	}
	fmt.Printf("m08-s03 network denied=true\n")
}

func TestBuildDeniesSecretEnv(t *testing.T) {
	request := buildRequest()
	request.Env["NPM_TOKEN"] = "secret"
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true}); !errors.Is(err, ErrBuildDenied) {
		t.Fatalf("secret err=%v", err)
	}
	fmt.Printf("m08-s03 secret_env denied=true\n")
}

func TestBuildDeniesUnknownEnv(t *testing.T) {
	request := buildRequest()
	request.Env["HOME"] = "/Users/x"
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true}); !errors.Is(err, ErrBuildDenied) {
		t.Fatalf("env err=%v", err)
	}
	fmt.Printf("m08-s03 unknown_env denied=true\n")
}

func TestBuildDeniesUnknownDependency(t *testing.T) {
	if _, err := PlanIsolatedBuild(buildRequest(), DependencyAllowlist{}); !errors.Is(err, ErrBuildDenied) {
		t.Fatalf("dep err=%v", err)
	}
	fmt.Printf("m08-s03 unknown_dependency denied=true\n")
}

func TestBuildAllowsScopedDependency(t *testing.T) {
	request := buildRequest()
	request.Dependencies = []string{"@amitia/sdk@1.0.0"}
	plan, err := PlanIsolatedBuild(request, DependencyAllowlist{"@amitia/sdk": true})
	if err != nil {
		t.Fatalf("scoped: %v", err)
	}
	if len(plan.Dependencies) != 1 || plan.Dependencies[0] != "@amitia/sdk" {
		t.Fatalf("deps=%v", plan.Dependencies)
	}
	fmt.Printf("m08-s03 scoped allowed=true\n")
}

func TestBuildRejectsTraversalDependency(t *testing.T) {
	request := buildRequest()
	request.Dependencies = []string{"../evil"}
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"../evil": true}); !errors.Is(err, ErrBuildInvalid) {
		t.Fatalf("traversal err=%v", err)
	}
	fmt.Printf("m08-s03 traversal_dependency rejected=true\n")
}

func TestBuildDeniesUnknownScript(t *testing.T) {
	request := buildRequest()
	request.Scripts = []string{"install", "postinstall"}
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true}); !errors.Is(err, ErrBuildDenied) {
		t.Fatalf("script err=%v", err)
	}
	fmt.Printf("m08-s03 postinstall denied=true\n")
}

func TestBuildRequiresScript(t *testing.T) {
	request := buildRequest()
	request.Scripts = nil
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true}); !errors.Is(err, ErrBuildInvalid) {
		t.Fatalf("scripts err=%v", err)
	}
	fmt.Printf("m08-s03 empty_scripts rejected=true\n")
}

func TestBuildOutputLimitBounds(t *testing.T) {
	request := buildRequest()
	request.MaxOutputBytes = 257 << 20
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true}); !errors.Is(err, ErrBuildInvalid) {
		t.Fatalf("limit err=%v", err)
	}
	request.MaxOutputBytes = -1
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true}); !errors.Is(err, ErrBuildInvalid) {
		t.Fatalf("negative limit err=%v", err)
	}
	fmt.Printf("m08-s03 output_limit rejected=true\n")
}

func TestBuildDeduplicates(t *testing.T) {
	request := buildRequest()
	request.Dependencies = []string{"left-pad@1.3.0", "left-pad@1.3.0"}
	request.Scripts = []string{"install", "build", "build"}
	plan, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true})
	if err != nil {
		t.Fatalf("dedupe: %v", err)
	}
	if len(plan.Dependencies) != 1 || len(plan.Steps) != 2 {
		t.Fatalf("plan=%+v", plan)
	}
	fmt.Printf("m08-s03 dedupe deps=1 steps=2\n")
}

func TestBuildRejectsOutsideSource(t *testing.T) {
	request := buildRequest()
	request.SourcePath = "backend/tools/demo"
	if _, err := PlanIsolatedBuild(request, DependencyAllowlist{"left-pad": true}); !errors.Is(err, ErrArtifactSourceDenied) {
		t.Fatalf("source err=%v", err)
	}
	fmt.Printf("m08-s03 outside_source denied=true\n")
}
