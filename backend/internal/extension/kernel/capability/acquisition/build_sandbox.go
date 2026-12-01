//go:build rsi_artifact && rsi_build

package acquisition

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	ErrBuildInvalid = errors.New("acquisition: build request invalid")
	ErrBuildDenied  = errors.New("acquisition: build denied")
)

type BuildRequest struct {
	SourcePath     string
	Network        bool
	Env            map[string]string
	Dependencies   []string
	Scripts        []string
	MaxOutputBytes int64
}

type BuildStep struct {
	Name    string
	Command string
	Args    []string
}

type BuildPlan struct {
	SourcePath   string
	Env          []string
	Dependencies []string
	Steps        []BuildStep
	OutputLimit  int64
}

type DependencyAllowlist map[string]bool

var allowedBuildEnv = map[string]bool{
	"CI":       true,
	"NODE_ENV": true,
	"PATH":     true,
	"TZ":       true,
}

var allowedBuildScripts = map[string]bool{
	"install": true,
	"build":   true,
	"test":    true,
}

func normalizeDependency(dependency string) (string, error) {
	value := strings.TrimSpace(dependency)
	if value == "" {
		return "", fmt.Errorf("%w: empty dependency", ErrBuildInvalid)
	}
	if strings.HasPrefix(value, "@") {
		slash := strings.Index(value, "/")
		if slash < 2 {
			return "", fmt.Errorf("%w: dependency=%q", ErrBuildInvalid, value)
		}
	}
	name := value
	if index := strings.LastIndex(value, "@"); index > 0 {
		name = value[:index]
	}
	if strings.ContainsAny(name, " \t\n\\") || strings.Contains(name, "..") {
		return "", fmt.Errorf("%w: dependency=%q", ErrBuildInvalid, value)
	}
	return name, nil
}

func PlanIsolatedBuild(request BuildRequest, allowlist DependencyAllowlist) (BuildPlan, error) {
	source, err := ValidateArtifactSource(request.SourcePath)
	if err != nil {
		return BuildPlan{}, err
	}
	if request.Network {
		return BuildPlan{}, fmt.Errorf("%w: network builds are not allowed", ErrBuildDenied)
	}
	env := make([]string, 0, len(request.Env))
	for key, value := range request.Env {
		upper := strings.ToUpper(key)
		if strings.Contains(upper, "SECRET") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "PASSWORD") || strings.Contains(upper, "KEY") {
			return BuildPlan{}, fmt.Errorf("%w: env=%q looks sensitive", ErrBuildDenied, key)
		}
		if !allowedBuildEnv[upper] {
			return BuildPlan{}, fmt.Errorf("%w: env=%q not allowlisted", ErrBuildDenied, key)
		}
		env = append(env, key+"="+value)
	}
	sort.Strings(env)
	dependencies := make([]string, 0, len(request.Dependencies))
	seen := map[string]bool{}
	for _, dependency := range request.Dependencies {
		name, err := normalizeDependency(dependency)
		if err != nil {
			return BuildPlan{}, err
		}
		if !allowlist[name] {
			return BuildPlan{}, fmt.Errorf("%w: dependency=%q not allowlisted", ErrBuildDenied, name)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		dependencies = append(dependencies, name)
	}
	sort.Strings(dependencies)
	if len(request.Scripts) == 0 {
		return BuildPlan{}, fmt.Errorf("%w: at least one script required", ErrBuildInvalid)
	}
	scripts := make([]string, 0, len(request.Scripts))
	seenScripts := map[string]bool{}
	for _, script := range request.Scripts {
		if !allowedBuildScripts[script] {
			return BuildPlan{}, fmt.Errorf("%w: script=%q not allowlisted", ErrBuildDenied, script)
		}
		if seenScripts[script] {
			continue
		}
		seenScripts[script] = true
		scripts = append(scripts, script)
	}
	limit := request.MaxOutputBytes
	if limit == 0 {
		limit = 16 << 20
	}
	if limit < 0 || limit > 256<<20 {
		return BuildPlan{}, fmt.Errorf("%w: maxOutputBytes=%d", ErrBuildInvalid, limit)
	}
	steps := []BuildStep{
		{Name: "install", Command: "npm", Args: []string{"ci", "--ignore-scripts", "--offline"}},
	}
	if seenScripts["build"] {
		steps = append(steps, BuildStep{Name: "build", Command: "npm", Args: []string{"run", "build"}})
	}
	if seenScripts["test"] {
		steps = append(steps, BuildStep{Name: "test", Command: "npm", Args: []string{"run", "test"}})
	}
	return BuildPlan{
		SourcePath:   source,
		Env:          env,
		Dependencies: dependencies,
		Steps:        steps,
		OutputLimit:  limit,
	}, nil
}
