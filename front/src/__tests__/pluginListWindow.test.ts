import { describe, expect, it, vi } from "vitest";
import {
  PluginListChannel,
  PluginListWindow,
  PluginListWindowError,
  PluginPageBinding,
} from "../ui-runtime/pluginListWindow";

function windowOf(total: number, options: { pageSize?: number; windowSize?: number; overscan?: number } = {}) {
  const value = new PluginListWindow({ pageSize: options.pageSize ?? 20, windowSize: options.windowSize ?? 20, overscan: options.overscan });
  value.setTotal(total);
  return value;
}

describe("插件列表窗口与增量事件", () => {
  it("2000 条插件只渲染一页窗口", () => {
    const value = windowOf(2000);
    expect(value.pageCount()).toBe(100);
    expect(value.slice()).toEqual({ page: 0, pageCount: 100, start: 0, end: 20, offset: 0, total: 2000 });
  });

  it("翻页只移动窗口", () => {
    const value = windowOf(2000);
    value.setPage(50);
    expect(value.slice()).toMatchObject({ page: 50, start: 1000, end: 1020 });
  });

  it("页码越界自动收敛到最后一页", () => {
    const value = windowOf(50);
    value.setPage(999);
    expect(value.page()).toBe(2);
    expect(value.slice().start).toBe(40);
  });

  it("总数缩小时页码一起收敛", () => {
    const value = windowOf(2000);
    value.setPage(50);
    value.setTotal(30);
    expect(value.page()).toBe(1);
    expect(value.slice()).toMatchObject({ start: 20, end: 30, total: 30 });
  });

  it("窗口小于页大小时只渲染窗口", () => {
    const value = windowOf(2000, { pageSize: 20, windowSize: 10 });
    value.setPage(1);
    expect(value.slice()).toMatchObject({ start: 20, end: 30 });
  });

  it("overscan 提供提前渲染余量", () => {
    const value = windowOf(2000, { overscan: 2 });
    value.setPage(2);
    expect(value.slice().offset).toBe(38);
    expect(value.slice().start).toBe(40);
  });

  it("空列表不产生负区间", () => {
    expect(windowOf(0).slice()).toMatchObject({ start: 0, end: 0, pageCount: 0, total: 0 });
  });

  it("非法窗口参数被拒绝", () => {
    expect(() => new PluginListWindow({ pageSize: 0, windowSize: 10 })).toThrow(PluginListWindowError);
    expect(() => new PluginListWindow({ pageSize: 10, windowSize: 20 })).toThrow(/windowSize must not exceed pageSize/);
    expect(() => windowOf(10).setTotal(-1)).toThrow(/non-negative/);
    expect(() => windowOf(10).setPage(-1)).toThrow(/non-negative/);
  });

  it("页面事件只送到受影响页面", () => {
    const channel = new PluginListChannel();
    const pageA = vi.fn();
    const pageB = vi.fn();
    channel.subscribe("plugins-page-a", pageA);
    channel.subscribe("plugins-page-b", pageB);
    const delivered = channel.publish({ pageIds: ["plugins-page-a"], pluginIds: ["com.amitia/emote"], kind: "installed" });
    expect(delivered).toBe(1);
    expect(pageA).toHaveBeenCalledTimes(1);
    expect(pageB).not.toHaveBeenCalled();
  });

  it("增量补丁不是整页替换", () => {
    const channel = new PluginListChannel();
    const listener = vi.fn();
    channel.subscribe("plugins-page-a", listener);
    channel.publish({ pageIds: ["plugins-page-a"], pluginIds: ["emote"], kind: "updated" });
    const patch = listener.mock.calls[0][1];
    expect(patch).toEqual({ pageId: "plugins-page-a", pluginIds: ["emote"], kind: "updated", full: false });
  });

  it("全局事件才广播到所有页面", () => {
    const channel = new PluginListChannel();
    const pageA = vi.fn();
    const pageB = vi.fn();
    channel.subscribe("a", pageA);
    channel.subscribe("b", pageB);
    expect(channel.publish({ kind: "registry-reloaded" })).toBe(2);
    expect(pageA).toHaveBeenCalledTimes(1);
    expect(pageB).toHaveBeenCalledTimes(1);
  });

  it("退订后不再收到事件", () => {
    const channel = new PluginListChannel();
    const listener = vi.fn();
    const release = channel.subscribe("a", listener);
    release();
    expect(channel.listenerCount("a")).toBe(0);
    channel.publish({ pageIds: ["a"] });
    expect(listener).not.toHaveBeenCalled();
  });

  it("离开页面释放全部订阅", () => {
    const channel = new PluginListChannel();
    const binding = new PluginPageBinding(channel);
    binding.bind("plugins-page-a", vi.fn());
    expect(binding.active()).toBe(true);
    binding.leave();
    expect(binding.active()).toBe(false);
    expect(channel.listenerCount()).toBe(0);
  });

  it("切换页面先释放旧订阅", () => {
    const channel = new PluginListChannel();
    const binding = new PluginPageBinding(channel);
    binding.bind("a", vi.fn());
    binding.bind("b", vi.fn());
    expect(channel.listenerCount("a")).toBe(0);
    expect(channel.listenerCount("b")).toBe(1);
  });

  it("同一事件重复页面只投递一次", () => {
    const channel = new PluginListChannel();
    const listener = vi.fn();
    channel.subscribe("a", listener);
    expect(channel.publish({ pageIds: ["a", "a"] })).toBe(1);
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("未知页面事件被忽略", () => {
    const channel = new PluginListChannel();
    channel.subscribe("a", vi.fn());
    expect(channel.publish({ pageIds: ["missing"] })).toBe(0);
    expect(channel.listenerCount()).toBe(1);
  });

  it("单个监听器抛错不影响其他监听器", async () => {
    const channel = new PluginListChannel();
    const boom = vi.fn(() => {
      throw new Error("listener crashed");
    });
    const healthy = vi.fn();
    const spy = vi.spyOn(console, "error").mockImplementation(() => undefined);
    channel.subscribe("a", boom);
    channel.subscribe("a", healthy);
    expect(channel.publish({ pageIds: ["a"] })).toBe(1);
    expect(healthy).toHaveBeenCalledTimes(1);
    await Promise.resolve();
    expect(spy).toHaveBeenCalledWith("[original-error]", expect.any(Error));
    spy.mockRestore();
  });

  it("disposeAll 后订阅清零", () => {
    const channel = new PluginListChannel();
    channel.subscribe("a", vi.fn());
    channel.subscribe("b", vi.fn());
    channel.disposeAll();
    expect(channel.listenerCount()).toBe(0);
    expect(channel.publish({})).toBe(0);
  });

  it("空 pageId 或非函数监听器被拒绝", () => {
    const channel = new PluginListChannel();
    expect(() => channel.subscribe(" ", vi.fn())).toThrow(/pageId is empty/);
    expect(() => channel.subscribe("a", null as never)).toThrow(/listener must be a function/);
  });
});
