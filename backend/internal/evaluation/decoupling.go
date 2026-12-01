//go:build rsi_bench

package evaluation

import (
	"fmt"
	"sort"
	"strings"
)

const (
	AllowedDomainImports   = "context,crypto/sha256,encoding/hex,errors,fmt,math,math/rand,sort,strconv,strings,time"
	ForbiddenKnowledgeHost = "internal/knowledge"
	ForbiddenInteractHost  = "internal/interaction"
	ForbiddenServerHost    = "cmd/server"
	DomainPortDeclaredIn   = "ports.go"
)

type domainImport struct {
	path   string
	reason string
}

func AllowedImports() map[string]struct{} {
	allowed := make(map[string]struct{})
	for _, item := range strings.Split(AllowedDomainImports, ",") {
		path := strings.TrimSpace(item)
		if path != "" {
			allowed[path] = struct{}{}
		}
	}
	return allowed
}

func ValidateDomainDecoupling(imports []string) error {
	allowed := AllowedImports()
	problems := make([]domainImport, 0, len(imports))
	for _, raw := range imports {
		path := strings.TrimSpace(raw)
		if path == "" {
			problems = append(problems, domainImport{path: "<empty>", reason: "空 import"})
			continue
		}
		if reason := forbiddenDomainImport(path); reason != "" {
			problems = append(problems, domainImport{path: path, reason: reason})
			continue
		}
		if _, ok := allowed[path]; !ok {
			problems = append(problems, domainImport{path: path, reason: "不在评估核心白名单"})
		}
	}
	if len(problems) == 0 {
		return nil
	}
	sort.SliceStable(problems, func(left, right int) bool {
		if problems[left].path != problems[right].path {
			return problems[left].path < problems[right].path
		}
		return problems[left].reason < problems[right].reason
	})
	details := make([]string, 0, len(problems))
	for _, item := range problems {
		details = append(details, fmt.Sprintf("%s（%s）", item.path, item.reason))
	}
	return fmt.Errorf("%w: %s", ErrEvalDecouple, strings.Join(details, "、"))
}

func forbiddenDomainImport(path string) string {
	normalized := strings.TrimSpace(path)
	for _, host := range []struct {
		fragment string
		reason   string
	}{
		{ForbiddenKnowledgeHost, "knowledge"},
		{ForbiddenInteractHost, "interaction"},
		{ForbiddenServerHost, "server"},
	} {
		if strings.Contains(normalized, host.fragment) {
			return host.reason
		}
	}
	return ""
}
