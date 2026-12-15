import { mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import OverlayScrollbar from "../components/OverlayScrollbar.vue";

function createScrollTarget(scrollHeight: number, clientHeight: number) {
  const el = document.createElement("div");
  Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => scrollHeight });
  Object.defineProperty(el, "clientHeight", { configurable: true, get: () => clientHeight });
  let scrollTop = 0;
  Object.defineProperty(el, "scrollTop", {
    configurable: true,
    get: () => scrollTop,
    set: (value: number) => {
      scrollTop = value;
    },
  });
  return el;
}

describe("OverlayScrollbar", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("hides when idle, shows on scroll, and fades out after 900ms", async () => {
    const target = createScrollTarget(1000, 400);
    const wrapper = mount(OverlayScrollbar, { props: { target } });

    const bar = wrapper.find(".overlay-scrollbar");
    expect(bar.exists()).toBe(true);
    expect(bar.classes()).not.toContain("is-visible");

    target.scrollTop = 120;
    target.dispatchEvent(new Event("scroll"));
    await wrapper.vm.$nextTick();

    expect(wrapper.find(".overlay-scrollbar").classes()).toContain("is-visible");

    vi.advanceTimersByTime(899);
    await wrapper.vm.$nextTick();
    expect(wrapper.find(".overlay-scrollbar").classes()).toContain("is-visible");

    vi.advanceTimersByTime(1);
    await wrapper.vm.$nextTick();
    expect(wrapper.find(".overlay-scrollbar").classes()).not.toContain("is-visible");
  });

  it("does not render when content does not overflow", () => {
    const target = createScrollTarget(400, 400);
    const wrapper = mount(OverlayScrollbar, { props: { target } });

    target.dispatchEvent(new Event("scroll"));
    expect(wrapper.find(".overlay-scrollbar").exists()).toBe(false);
  });
});
