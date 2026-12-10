package acquisition

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
)

// MaterializedWorkspaceSkill 是已验证工作区 Skill 产物在临时目录中的物化结果。
// 目录布局保持 SKILL.md 位于 Skill 根、其余资源相对路径不变，供既有安装事务
// 通过 ScopedSkillInstallPort 读取并生成现有 Agent Skill 包。
type MaterializedWorkspaceSkill struct {
	Root string
	Dir  string
	Name string
}

// Cleanup 删除物化临时目录；安装事务完成后必须调用。
func (m *MaterializedWorkspaceSkill) Cleanup() {
	if m == nil || strings.TrimSpace(m.Root) == "" {
		return
	}
	_ = os.RemoveAll(m.Root)
}

// MaterializeWorkspaceSkill 将工作区 Skill 产物（允许带 artifacts/... 前缀）
// 物化为 <temp>/<name>/... 目录。名称来自 SKILL.md frontmatter，校验规则与
// 现有本地导入一致；文件内容原样写入，不改动入口、依赖或元数据。
func MaterializeWorkspaceSkill(files map[string][]byte) (*MaterializedWorkspaceSkill, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("workspace skill files are required")
	}
	entry := ""
	for rawPath := range files {
		cleaned := normalizeWorkspaceSkillPath(rawPath)
		if cleaned == "" {
			return nil, fmt.Errorf("workspace skill path is invalid: %s", rawPath)
		}
		if path.Base(cleaned) != "SKILL.md" {
			continue
		}
		if entry == "" || len(cleaned) < len(entry) {
			entry = cleaned
		}
	}
	if entry == "" {
		return nil, fmt.Errorf("workspace skill SKILL.md is required")
	}
	raw, ok := files[entry]
	if !ok || len(strings.TrimSpace(string(raw))) == 0 {
		return nil, fmt.Errorf("workspace skill SKILL.md is missing or empty")
	}
	parsed, err := agent_skill.NewSkillParser().Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse workspace skill: %w", err)
	}
	name := strings.TrimSpace(fmt.Sprint(parsed.Fields["name"]))
	if !validWorkspaceSkillName(name) {
		return nil, fmt.Errorf("workspace skill name is invalid")
	}
	root, err := os.MkdirTemp("", "rsi-workspace-skill-*")
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, name)
	prefix := path.Dir(entry)
	if prefix == "." {
		prefix = ""
	} else {
		prefix += "/"
	}
	written := 0
	for rawPath, content := range files {
		cleaned := normalizeWorkspaceSkillPath(rawPath)
		if cleaned == "" {
			_ = os.RemoveAll(root)
			return nil, fmt.Errorf("workspace skill path is invalid: %s", rawPath)
		}
		if prefix != "" {
			if !strings.HasPrefix(cleaned, prefix) {
				continue
			}
			cleaned = strings.TrimPrefix(cleaned, prefix)
		}
		target, err := safeWorkspaceSkillTarget(dir, cleaned)
		if err != nil {
			_ = os.RemoveAll(root)
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			_ = os.RemoveAll(root)
			return nil, err
		}
		if err := os.WriteFile(target, content, 0o640); err != nil {
			_ = os.RemoveAll(root)
			return nil, err
		}
		written++
	}
	if written == 0 {
		_ = os.RemoveAll(root)
		return nil, fmt.Errorf("workspace skill has no files under %s", entry)
	}
	return &MaterializedWorkspaceSkill{Root: root, Dir: dir, Name: name}, nil
}

// InstallWorkspaceSkill 通过既有 ScopedSkillInstallPort 的安装事务安装已验证
// 工作区 Skill，返回真实 ExtensionID。安装失败时错误原样透传，不做固定文案包装。
func InstallWorkspaceSkill(ctx context.Context, port ScopedSkillInstallPort, spaceID string, files map[string][]byte) (string, error) {
	if port == nil {
		return "", fmt.Errorf("workspace skill installer unavailable")
	}
	if strings.TrimSpace(spaceID) == "" {
		return "", fmt.Errorf("workspace skill install space is required")
	}
	materialized, err := MaterializeWorkspaceSkill(files)
	if err != nil {
		return "", err
	}
	defer materialized.Cleanup()
	extensionID, err := port.ImportSkillForSpace(ctx, spaceID, materialized.Dir, "", "")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(extensionID) == "" {
		return "", fmt.Errorf("workspace skill installer returned an empty extension id")
	}
	return extensionID, nil
}

func normalizeWorkspaceSkillPath(rawPath string) string {
	cleaned := path.Clean(strings.ReplaceAll(strings.TrimSpace(rawPath), "\\", "/"))
	if cleaned == "." || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return ""
	}
	return cleaned
}

func safeWorkspaceSkillTarget(dir, relative string) (string, error) {
	cleaned := normalizeWorkspaceSkillPath(relative)
	if cleaned == "" {
		return "", fmt.Errorf("workspace skill resource path is invalid: %s", relative)
	}
	target := filepath.Join(dir, filepath.FromSlash(cleaned))
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if absTarget != absDir && !strings.HasPrefix(absTarget, absDir+string(os.PathSeparator)) {
		return "", fmt.Errorf("workspace skill resource path escapes skill root: %s", relative)
	}
	return target, nil
}

func validWorkspaceSkillName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for index, char := range name {
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' {
			continue
		}
		if char == '-' && index > 0 && index < len(name)-1 {
			continue
		}
		return false
	}
	return true
}
