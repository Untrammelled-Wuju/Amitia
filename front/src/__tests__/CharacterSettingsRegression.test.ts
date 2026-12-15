import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { validateDocument, type SchemaUIDocument } from "@/components/extension/schema-ui-utils";
import basicSettingsSource from "../views/character/components/CharacterBasicSettings.vue?raw";
import characterViewSource from "../views/character/CharacterView.vue?raw";
import teamsViewSource from "../views/character/CharacterTeamsView.vue?raw";

describe("角色信息设置回归", () => {
  it("使用现行角色基础设定接口完成保存与默认切换", () => {
    expect(basicSettingsSource).not.toContain("/api/ai/character");
    expect(basicSettingsSource).not.toContain("/api/companion/role-profile");
    expect(basicSettingsSource).toContain("/api/characters/${charId.value}");
    expect(basicSettingsSource).toContain("{ isDefault: nextDefault }");
    expect(basicSettingsSource).not.toContain("RoleGenderSection");
    expect(basicSettingsSource).not.toContain("PersonalitySlidersSection");
    expect(basicSettingsSource).not.toContain("RelationshipTimeSection");
  });

  it("按解包后的接口响应读取音色与配置列表", () => {
    expect(characterViewSource).toContain("Array.isArray(data) ? data : []");
    expect(characterViewSource).not.toContain("r.data?.data || []");
  });

  it("一级角色入口不自动选择角色", () => {
    expect(characterViewSource).not.toContain("selectDefaultChar");
    expect(characterViewSource).not.toContain("selectDefaultChar(characters.value[0])");
  });

  it("生活设置、人设性格与关系时间不再硬编码在宿主角色详情中并改由扩展标签承载", () => {
    expect(characterViewSource).not.toContain("AiCharacterSettingsView");
    expect(characterViewSource).not.toContain('name="life-rules"');
    expect(characterViewSource).toContain('name="basic"');
    expect(characterViewSource).toContain('slot-id="character.detail.tab"');
  });

  it("角色详情不再提供记忆、时间线、主动任务和团队职责入口", () => {
    expect(characterViewSource).not.toContain('label="记忆" name="memory"');
    expect(characterViewSource).not.toContain('label="时间线" name="timeline"');
    expect(characterViewSource).not.toContain('label="主动任务"');
    expect(characterViewSource).not.toContain("团队职责");
  });

  it("角色和团队不再提供技术运行配置", () => {
    expect(characterViewSource).not.toContain('label="运行配置" name="runtime"');
    expect(characterViewSource).not.toContain("CharacterRuntimeConfig");
    expect(characterViewSource).not.toContain('endsWith("/runtime")');
    expect(teamsViewSource).not.toContain("团队预算");
    expect(teamsViewSource).not.toContain("新增预算");
  });

  it("人设与性格、关系时间扩展包的桌面与移动端 Schema UI 通过校验", () => {
    const schemaPaths = [
      "../../../plugins-code/character-persona/ui/schema/desktop.json",
      "../../../plugins-code/character-persona/ui/schema/mobile.json",
      "../../../plugins-code/relationship-time/ui/schema/desktop.json",
      "../../../plugins-code/relationship-time/ui/schema/mobile.json",
    ];
    for (const relPath of schemaPaths) {
      const doc = JSON.parse(readFileSync(resolve(__dirname, relPath), "utf8")) as SchemaUIDocument;
      const result = validateDocument(doc);
      expect(result, `${relPath}: ${result.errors.join("; ")}`).toMatchObject({ valid: true, errors: [] });
    }
  });
});
