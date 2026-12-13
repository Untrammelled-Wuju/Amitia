import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { mount } from "@vue/test-utils";
import ElementPlus from "element-plus";
import { createPinia } from "pinia";
import { reactive } from "vue";
import { describe, expect, it } from "vitest";
import SchemaUINode from "../components/extension/SchemaUINode.vue";
import { validateDocument, type SchemaUIDocument, type SchemaUINode as SchemaUINodeType } from "../components/extension/schema-ui-utils";

const desktop = JSON.parse(readFileSync(resolve(__dirname, "../../../plugins-code/proactive-initiative/ui/schema/desktop.json"), "utf8")) as SchemaUIDocument;
const mobile = JSON.parse(readFileSync(resolve(__dirname, "../../../plugins-code/proactive-initiative/ui/schema/mobile.json"), "utf8")) as SchemaUIDocument;

function collectNodes(node: SchemaUINodeType, found: SchemaUINodeType[] = []): SchemaUINodeType[] {
  found.push(node);
  for (const child of node.children ?? []) collectNodes(child, found);
  return found;
}

describe("主动性扩展 Schema 页面", () => {
  it("桌面与移动端 schema 均通过校验且内容不同", () => {
    expect(validateDocument(desktop).valid).toBe(true);
    expect(validateDocument(mobile).valid).toBe(true);
    expect(JSON.stringify(desktop)).not.toBe(JSON.stringify(mobile));
  });

  it("挂载时读取配置并提供两种互斥模式操作", () => {
    const nodes = collectNodes(desktop.children![0]);
    const lifecycle = desktop.lifecycle?.onMount ?? [];
    expect(lifecycle).toHaveLength(1);
    expect(lifecycle[0].action_id).toBe("config");
    expect(lifecycle[0].statePath).toBe("config");
    const actions = nodes.flatMap(node => node.actions ?? []);
    const modes = actions.filter(action => action.input && (action.input as any).config?.mode);
    expect(modes.map(action => (action.input as any).config.mode).sort()).toEqual(["default", "roles"]);
    const enable = actions.find(action => (action.input as any).config?.enabled === true);
    const disable = actions.find(action => (action.input as any).config?.enabled === false);
    const authorize = actions.find(action => (action.input as any).config?.authorized === true);
    expect(enable && disable && authorize).toBeTruthy();
  });

  it("状态区渲染当前配置摘要", () => {
    const formState = reactive({});
    const context = {
      formState,
      localState: {
        config: {
          summary: [
            { label: "扩展状态", value: "已启用" },
            { label: "发送范围", value: "仅默认角色" },
          ],
        },
      },
    };
    const wrapper = mount(SchemaUINode, {
      props: {
        node: desktop.children![0],
        depth: 1,
        formState,
        context,
        sessionId: "s",
        extensionId: "com.amitia/proactive-initiative",
        contributionId: "proactive-settings-desktop",
      },
      global: { plugins: [createPinia(), ElementPlus] },
    });
    try {
      expect(wrapper.text()).toContain("已启用");
      expect(wrapper.text()).toContain("仅默认角色");
      expect(wrapper.findAll('[data-node-id="mode-default"], [data-node-id="mode-roles"]').length).toBe(2);
    } finally {
      wrapper.unmount();
    }
  });
});
