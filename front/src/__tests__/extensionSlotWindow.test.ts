import { mount } from "@vue/test-utils";
import { computed, ref } from "vue";
import { expect, it, vi } from "vitest";

const contributionsRef = ref<Array<Record<string, unknown>>>([]);

vi.mock("@/composables/useExtensionSlot", () => ({
  useExtensionSlot: () => ({
    contributions: contributionsRef,
    scopeReady: computed(() => true),
    fallback: computed(() => "default"),
    layout: computed(() => "stack"),
    buildContext: () => ({}),
  }),
}));

vi.mock("@/stores/extensionUI", () => ({
  useExtensionUIStore: () => ({ slotsById: new Map() }),
}));

vi.mock("@/ui-runtime/clientPluginRuntime", () => ({
  browserClientPluginRuntime: {
    slots: {
      revision: { value: 0 },
      getDefinition: () => null,
      dispatchContributions: () => [],
      assertRenderAuthority: () => undefined,
    },
  },
}));

vi.mock("@/ui-runtime/slotLedger", () => ({
  buildUnifiedSlotItems: (
    _contract: unknown,
    server: readonly Record<string, unknown>[],
  ) => server.map((item, index) => ({
    source: "server" as const,
    key: String(item.contributionId ?? index),
    ordering: index,
    priority: 0,
    contributionId: String(item.contributionId ?? index),
    entryKey: "*",
    entryKeyExplicit: false,
    cellId: String(item.contributionId ?? index),
    server: item,
  })),
}));

vi.mock("@/components/extension/ExtensionContributionRenderer.vue", () => ({
  default: {
    name: "ExtensionContributionRenderer",
    props: ["contribution", "context", "slotId"],
    template: "<span class=\"renderer-stub\">{{ contribution.contributionId }}</span>",
  },
}));

import ExtensionSlot from "@/components/extension/ExtensionSlot.vue";

function fixtures(count: number) {
  return Array.from({ length: count }, (_, index) => ({
    contributionId: `page-${index}`,
    extensionId: "com.bench/ext",
    title: `插件页面 ${index}`,
  }));
}

it("大列表窗口化：只有当前窗口内的贡献会被渲染", async () => {
  contributionsRef.value = fixtures(300);
  const wrapper = mount(ExtensionSlot, {
    props: { slotId: "extension.center.page.list", pageSize: 10, windowSize: 10 },
    slots: { default: "<div />" },
  });
  await wrapper.vm.$nextTick();

  let nodes = wrapper.findAll(".extension-slot__contribution");
  expect(nodes).toHaveLength(10);
  expect(nodes[0]!.attributes("data-contribution-id")).toBe("page-0");
  expect(nodes[9]!.attributes("data-contribution-id")).toBe("page-9");

  const vm = wrapper.vm as unknown as { setWindowPage(page: number): void };
  vm.setWindowPage(29);
  await wrapper.vm.$nextTick();

  nodes = wrapper.findAll(".extension-slot__contribution");
  expect(nodes).toHaveLength(10);
  expect(nodes[0]!.attributes("data-contribution-id")).toBe("page-290");
  expect(nodes[9]!.attributes("data-contribution-id")).toBe("page-299");

  wrapper.unmount();
});

it("未开启窗口时保持全量渲染，行为不变", async () => {
  contributionsRef.value = fixtures(25);
  const wrapper = mount(ExtensionSlot, {
    props: { slotId: "extension.center.page.list" },
  });
  await wrapper.vm.$nextTick();
  expect(wrapper.findAll(".extension-slot__contribution")).toHaveLength(25);
  wrapper.unmount();
});
