import assert from "node:assert/strict";
import { test } from "node:test";

let extension;
globalThis.defineExtension = entry => { extension = entry; };
await import("../src/runtime/index.mjs");
delete globalThis.defineExtension;

const CONFIG_KEY = "v1/config/";
const DISPATCH_KEY = "v1/dispatched/";

const defaultRole = { id: "default", displayName: "默认角色", isDefault: true, enabled: true, initiative: 0.5 };
const otherRole = { id: "other", displayName: "其他角色", isDefault: false, enabled: true, initiative: 0.8 };

function seed(store, config) {
  store.set(CONFIG_KEY, { found: true, value: config, version: 1 });
}

async function start({ roles = [defaultRole], config } = {}) {
  const store = new Map();
  const created = [];
  const cancelled = [];
  const histories = new Map();
  if (config) seed(store, config);
  const host = {
    async call(method, input) {
      if (method === "host.state.get") {
        const row = store.get(input.key);
        return row ? structuredClone(row) : { found: false, version: 0 };
      }
      if (method === "host.state.cas") {
        const row = store.get(input.key);
        const version = row?.version || 0;
        if (version !== input.expectedVersion) return { swapped: false, version };
        store.set(input.key, { found: true, value: structuredClone(input.newValue), version: version + 1 });
        return { swapped: true, version: version + 1 };
      }
      if (method === "host.character.list") return { items: roles };
      if (method === "host.proactive_task.create") { created.push(input); return { id: "task-1", created: true }; }
      if (method === "host.proactive_task.list") return { items: [{ id: "task-1", generation: 3 }, { id: "task-2", generation: 4 }] };
      if (method === "host.proactive_task.history") return { total: histories.get(input.id) ?? 0 };
      if (method === "host.proactive_task.cancel") { cancelled.push(input); return { cancelled: true }; }
      throw new Error("unexpected host call " + method);
    },
  };
  const warnings = [];
  await extension.activate({ host, log: { warn: message => warnings.push(message) }, handlers: { bindTool(name, fn) { host.tool = host.tool || {}; host.tool[name] = fn; } } });
  return { host, store, created, cancelled, warnings, histories };
}

test("未启用或未授权时不产生候选", async () => {
  const disabled = await start({ config: { ...extension._internals.defaultConfig(), enabled: false, authorized: false } });
  assert.equal((await disabled.host.tool.evaluate({ eventType: "workflow.completed" })).reason, "extension_disabled");
  const unauthorized = await start({ config: { ...extension._internals.defaultConfig(), enabled: true, authorized: false } });
  assert.equal((await unauthorized.host.tool.evaluate({ eventType: "workflow.completed" })).reason, "not_authorized");
});

test("仅默认角色模式只选唯一默认角色", async () => {
  const { host } = await start({ config: { ...extension._internals.defaultConfig(), enabled: true, authorized: true, mode: "default" } });
  const result = await host.tool.evaluate({ eventType: "conversation.created", payload: { title: "新会话" } });
  assert.equal(result.reason, "selected");
  assert.equal(result.candidate.senderRoleId, "default");
  const noDefault = await start({ roles: [{ ...defaultRole, isDefault: false }, otherRole], config: { ...extension._internals.defaultConfig(), enabled: true, authorized: true } });
  assert.equal((await noDefault.host.tool.evaluate({ eventType: "conversation.created" })).reason, "no_unique_default_role");
  const twoDefaults = await start({ roles: [defaultRole, { ...otherRole, isDefault: true }], config: { ...extension._internals.defaultConfig(), enabled: true, authorized: true } });
  assert.equal((await twoDefaults.host.tool.evaluate({ eventType: "conversation.created" })).reason, "no_unique_default_role");
});

test("多角色模式按主动性在全部启用角色中选择一个且不广播", async () => {
  const third = { id: "third", displayName: "第三角色", isDefault: false, enabled: true, initiative: 0.6 };
  const off = { id: "off", displayName: "已停用角色", isDefault: false, enabled: false, initiative: 1 };
  const { host, created } = await start({ roles: [defaultRole, otherRole, third, off], config: { ...extension._internals.defaultConfig(), enabled: true, authorized: true, mode: "roles" } });
  const result = await host.tool.evaluate({ eventType: "workflow.completed", payload: { title: "任务完成" } });
  assert.equal(result.candidate.senderRoleId, "other");
  assert.equal(result.candidate.mode, "roles");
  const dispatch = await extension._internals.dispatchEvent(host, { warn() {} }, { eventId: "evt-1", eventTypeId: "workflow.completed", occurredAt: new Date().toISOString(), payload: { title: "任务完成" } });
  assert.equal(dispatch.dispatched, "evt-1");
  assert.equal(created.length, 1);
  assert.equal(created[0].kind, "proactive_task");
  assert.equal(created[0].requestId, "proactive-initiative/workflow.completed/evt-1");
  assert.equal(created[0].characterId, "other");
});

test("无可用启用角色时不多角色发送", async () => {
  const { host } = await start({ roles: [{ ...defaultRole, enabled: false }, { ...otherRole, enabled: false }], config: { ...extension._internals.defaultConfig(), enabled: true, authorized: true, mode: "roles" } });
  assert.equal((await host.tool.evaluate({ eventType: "character.updated" })).reason, "no_authorized_role");
});

test("同一事件只提交一次，重启后配置与去重状态保留", async () => {
  const store = new Map();
  const config = { ...extension._internals.defaultConfig(), enabled: true, authorized: true, mode: "default" };
  seed(store, config);
  const roles = [defaultRole];
  const created = [];
  const makeHost = () => ({
    async call(method, input) {
      if (method === "host.state.get") { const row = store.get(input.key); return row ? structuredClone(row) : { found: false, version: 0 }; }
      if (method === "host.state.cas") {
        const row = store.get(input.key); const version = row?.version || 0;
        if (version !== input.expectedVersion) return { swapped: false, version };
        store.set(input.key, { found: true, value: structuredClone(input.newValue), version: version + 1 });
        return { swapped: true, version: version + 1 };
      }
      if (method === "host.character.list") return { items: roles };
      if (method === "host.proactive_task.create") { created.push(input); return { id: "task-1", created: true }; }
      throw new Error("unexpected host call " + method);
    },
  });
  const first = makeHost();
  await extension._internals.dispatchEvent(first, { warn() {} }, { eventId: "evt-9", eventTypeId: "conversation.created", occurredAt: new Date().toISOString(), payload: { title: "你好" } });
  await extension._internals.dispatchEvent(first, { warn() {} }, { eventId: "evt-9", eventTypeId: "conversation.created", occurredAt: new Date().toISOString(), payload: { title: "你好" } });
  assert.equal(created.length, 1);
  const second = makeHost();
  const loaded = await extension._internals.loadConfig(second);
  assert.equal(loaded.config.mode, "default");
  assert.equal(loaded.config.enabled, true);
  await extension._internals.dispatchEvent(second, { warn() {} }, { eventId: "evt-9", eventTypeId: "conversation.created", occurredAt: new Date().toISOString(), payload: { title: "你好" } });
  assert.equal(created.length, 1);
});

test("提交主动任务使用未来时间、策略并关闭系统通知", async () => {
  const { host, created } = await start({ config: { ...extension._internals.defaultConfig(), enabled: true, authorized: true, mode: "default" } });
  const before = Date.now();
  await extension._internals.dispatchEvent(host, { warn() {} }, { eventId: "evt-2", eventTypeId: "workflow.completed", occurredAt: new Date(before - 60000).toISOString(), payload: { title: "完成" } });
  assert.equal(created.length, 1);
  const task = created[0];
  assert.ok(Date.parse(task.remindAt) > before, "remindAt must be in the future");
  assert.deepEqual(task.policy, { enabled: true, ruleType: "none" });
  assert.equal(task.systemNotification, false);
});

test("配置工具读写并拒绝非法发送范围与非布尔状态", async () => {
  const { host } = await start();
  const initial = await host.tool.config({ action: "get" });
  assert.equal(initial.enabled, false);
  assert.ok(Array.isArray(initial.summary));
  await host.tool.config({ action: "set", config: { enabled: true, authorized: true, mode: "roles" } });
  const saved = await host.tool.config({ action: "get" });
  assert.equal(saved.mode, "roles");
  assert.equal(saved.enabled, true);
  await assert.rejects(host.tool.config({ action: "set", config: { mode: "broadcast" } }), /发送范围/);
  await assert.rejects(host.tool.config({ action: "set", config: { enabled: "yes" } }), /布尔/);
});

test("停用时撤销未开始候选但保留已开始任务", async () => {
  const { host, cancelled, histories } = await start({ config: { ...extension._internals.defaultConfig(), enabled: true, authorized: true } });
  histories.set("task-2", 1);
  await extension.deactivate({ host, log: { warn() {} } });
  assert.deepEqual(cancelled.map(item => item.id), ["task-1"]);
});

test("不支持的事件类型不产生候选", async () => {
  const { host } = await start({ config: { ...extension._internals.defaultConfig(), enabled: true, authorized: true } });
  const result = await host.tool.evaluate({ eventType: "gamehost.notification" });
  assert.equal(result.reason, "unsupported_event");
  assert.equal(result.candidate, null);
});

test("角色目录不可用时评估返回原始错误原因", async () => {
  const store = new Map();
  const host = {
    async call(method, input) {
      if (method === "host.state.get") { const row = store.get(input.key); return row ? structuredClone(row) : { found: false, version: 0 }; }
      if (method === "host.state.cas") {
        const row = store.get(input.key); const version = row?.version || 0;
        if (version !== input.expectedVersion) return { swapped: false };
        store.set(input.key, { found: true, value: structuredClone(input.newValue), version: version + 1 });
        return { swapped: true };
      }
      if (method === "host.character.list") throw new Error("character.read denied");
      throw new Error("unexpected host call " + method);
    },
  };
  await extension.activate({ host, log: { warn() {} }, handlers: { bindTool(name, fn) { host.tool = host.tool || {}; host.tool[name] = fn; } } });
  const result = await host.tool.evaluate({ eventType: "workflow.completed" });
  assert.equal(result.reason, "role_catalog_unavailable");
  assert.match(result.message, /character\.read denied/);
});
