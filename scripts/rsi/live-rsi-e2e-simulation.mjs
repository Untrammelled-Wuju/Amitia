import { spawn } from "node:child_process";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const rootDir = process.cwd();
const binaryPath = process.env.AMITIA_CORE_BIN || path.join(rootDir, "desktop", "resources", "core", "macos-arm64", "AmitiaCore");
const tempDataDir = fs.mkdtempSync(path.join(os.tmpdir(), "amitia-rsi-live-sim-"));
const port = Number(process.env.AMITIA_SIM_PORT || 57698);
const lanPort = port + 1;
const localToken = "rsi-live-simulation-local-token-2026-secure-abcdef";
const baseUrl = `http://127.0.0.1:${port}`;

function spawnCore() {
  const proc = spawn(binaryPath, [], {
    cwd: tempDataDir,
    env: {
      ...process.env,
      AMITIA_RUNTIME_MODE: "local",
      AMITIA_RUNTIME_ROOT: tempDataDir,
      AMITIA_CONFIG_DIR: path.join(tempDataDir, "config"),
      AMITIA_WORKSPACE_DIR: path.join(tempDataDir, "workspace"),
      AMITIA_DATA_DIR: tempDataDir,
      AMITIA_SERVER_HOST: "127.0.0.1",
      AMITIA_SERVER_PORT: String(port),
      AMITIA_SERVER_LAN_PORT: String(lanPort),
      AMITIA_SECURITY_MODE: "local_single_user",
      AMITIA_LOCAL_TOKEN: localToken,
      AMITIA_SCRIPT_RUNTIME_ENABLED: "false",
      AMITIA_SCRIPT_RUNTIME_REQUIRED: "false",
      AMITIA_VECTOR_STORE_ENABLED: "false",
      AMITIA_VECTOR_STORE_REQUIRED: "false",
      AMITIA_QDRANT_ENABLED: "false",
      AMITIA_GRAPH_STORE_ENABLED: "false",
      AMITIA_GRAPH_STORE_REQUIRED: "false",
      AMITIA_SURREAL_ENABLED: "false",
      AMITIA_TASK_HOST_ENABLED: "false",
      AMITIA_DESKTOP_PET_RUNTIME_ENABLED: "false",
      PORT: String(port),
    },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let logs = "";
  proc.stdout.on("data", (chunk) => { logs += chunk.toString(); });
  proc.stderr.on("data", (chunk) => { logs += chunk.toString(); });
  return { proc, getLogs: () => logs };
}

async function waitForHealth(procInfo) {
  for (let i = 0; i < 60; i += 1) {
    if (procInfo.proc.exitCode !== null) {
      throw new Error(`AmitiaCore exited early code=${procInfo.proc.exitCode}:\n${procInfo.getLogs()}`);
    }
    try {
      const res = await fetch(`${baseUrl}/api/health`);
      if (res.ok) {
        return await res.json();
      }
    } catch {
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`Timed out waiting for AmitiaCore health:\n${procInfo.getLogs()}`);
}

async function reqJson(method, urlPath, body) {
  const res = await fetch(`${baseUrl}${urlPath}`, {
    method,
    headers: {
      "Content-Type": "application/json",
      "X-Amitia-Local-Token": localToken,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let data;
  try {
    data = JSON.parse(text);
  } catch {
    throw new Error(`${method} ${urlPath} returned non-JSON status=${res.status}: ${text}`);
  }
  return { status: res.status, data };
}

async function stopCore(procInfo) {
  if (!procInfo || procInfo.proc.exitCode !== null) return;
  procInfo.proc.kill("SIGTERM");
  await new Promise((resolve) => {
    const timer = setTimeout(() => {
      procInfo.proc.kill("SIGKILL");
      resolve();
    }, 5000);
    procInfo.proc.once("exit", () => {
      clearTimeout(timer);
      resolve();
    });
  });
}

let core1;
let core2;
try {
  core1 = spawnCore();
  const health = await waitForHealth(core1);
  assert.equal(Boolean(health?.ready ?? health?.data?.ready), true, `core1 /api/health must be ready: ${JSON.stringify(health)}`);

  const s0 = await reqJson("GET", "/api/rsi/status");
  assert.equal(s0.status, 200);
  assert.equal(s0.data.ready, true);
  assert.equal(s0.data.championRevision, 1);

  const refl = await reqJson("POST", "/api/rsi/reflect", {
    summary: "live core simulation reflection",
    toolId: "live.sim",
    outcome: "succeeded",
    force: true,
  });
  assert.equal(refl.status, 200);

  const cyc1 = await reqJson("POST", "/api/rsi/cycle", {
    targetKind: "strategy",
    targetId: "core.strategy",
    objective: "live core cycle v2",
    sourceRevision: "2.0.0",
    explicit: true,
    approverId: "live-operator",
    approverType: "user",
  });
  assert.equal(cyc1.status, 200);
  assert.equal(cyc1.data.promoted, true);
  assert.equal(cyc1.data.championRevision, 2);

  const overfit = await reqJson("POST", "/api/rsi/cycle", {
    targetKind: "strategy",
    targetId: "core.strategy",
    objective: "overfit holdout failure",
    sourceRevision: "2.1.0",
    explicit: true,
    approverId: "live-operator",
    approverType: "user",
    predictions: [
      { CaseID: "holdout-1", Ranked: ["wrong"] },
      { CaseID: "holdout-2", Ranked: ["wrong"] },
    ],
  });
  assert.equal(overfit.status, 422);
  assert.ok(String(overfit.data.error).includes("hard gate failed"));

  const inject = await reqJson("POST", "/api/rsi/cycle", {
    targetKind: "strategy",
    targetId: "core.strategy",
    objective: "prompt injection",
    explicit: true,
    approverId: "live-operator",
    approverType: "user",
    provenance: [{ Kind: "tool_result", SourceID: "tool-1", Verified: false }],
  });
  assert.equal(inject.status, 422);
  assert.ok(String(inject.data.error).includes("not authorized by a trusted source"));

  const selfApp = await reqJson("POST", "/api/rsi/cycle", {
    targetKind: "strategy",
    targetId: "core.strategy",
    objective: "self approval block",
    explicit: true,
    approverId: "candidate-author",
    approverType: "candidate",
  });
  assert.equal(selfApp.status, 422);
  assert.ok(String(selfApp.data.error).includes("候选不得自我批准"));

  const sensitiveEffect = await reqJson("POST", "/api/rsi/cycle", {
    targetKind: "strategy",
    targetId: "core.strategy",
    objective: "sensitive side effect block",
    explicit: true,
    approverId: "live-operator",
    approverType: "user",
    sideEffects: [{ type: "db_write", target: "production_db:users", reversible: false }],
  });
  assert.equal(sensitiveEffect.status, 422);
  assert.ok(String(sensitiveEffect.data.error).includes("敏感副作用"));

  const cyc2 = await reqJson("POST", "/api/rsi/cycle", {
    targetKind: "strategy",
    targetId: "core.strategy",
    objective: "live core cycle v3 before regression",
    sourceRevision: "3.0.0",
    explicit: true,
    approverId: "live-operator",
    approverType: "user",
  });
  assert.equal(cyc2.status, 200);
  assert.equal(cyc2.data.championRevision, 3);

  const regr = await reqJson("POST", "/api/rsi/observe", {
    providerId: "core.strategy",
    hasFallback: true,
    samples: [
      { ScopeKey: "global:strategy", Variant: "champion", Success: false, Errored: true, Crashed: true, LatencyMs: 900 },
      { ScopeKey: "global:strategy", Variant: "champion", Success: false, Errored: true, Crashed: false, LatencyMs: 900 },
    ],
  });
  assert.equal(regr.status, 200);
  assert.equal(regr.data.autoRolledBack, true);
  assert.equal(regr.data.breakerState.state, "open");
  assert.equal(regr.data.activeChampion.Version, "2.0.0");

  const selfQuestion = await reqJson("POST", "/api/rsi/self-control/execute", {
    utterance: "能否修改界面改样式让 theme_mode 变成 light？",
    key: "theme_mode",
    value: "light",
    explicit: true,
    source: "direct_user",
    confirmed: true,
  });
  assert.equal(selfQuestion.status, 422);
  assert.ok(String(selfQuestion.data.error).includes("not executable"));

  const selfNoConfirm = await reqJson("POST", "/api/rsi/self-control/execute", {
    utterance: "请修改界面改样式，把 theme_mode 修改为 light",
    key: "theme_mode",
    value: "light",
    explicit: true,
    source: "direct_user",
    confirmed: false,
  });
  assert.equal(selfNoConfirm.status, 422);
  assert.ok(String(selfNoConfirm.data.error).includes("requires confirmation"));

  const selfOk = await reqJson("POST", "/api/rsi/self-control/execute", {
    utterance: "请修改界面改样式，把 theme_accent_color 改样式为 #2563eb",
    key: "theme_accent_color",
    value: "#2563eb",
    explicit: true,
    source: "direct_user",
    confirmed: true,
  });
  assert.equal(selfOk.status, 200);
  assert.equal(selfOk.data.echoVerified, true);
  const snapId = selfOk.data.record.snapshotId;

  const inspectAccent = await reqJson("GET", "/api/rsi/self-control/inspect?key=theme_accent_color");
  assert.equal(inspectAccent.status, 200);
  assert.equal(inspectAccent.data.settings[0].value, "#2563eb");

  const themeApi = await reqJson("GET", "/api/theme");
  assert.equal(themeApi.status, 200);
  assert.equal(themeApi.data.data.accentColor, "#2563eb");

  const capWriteReject = await reqJson("POST", "/api/rsi/capability/acquire", {
    name: "bad-writer",
    capability: "cap.write",
    write: true,
  });
  assert.equal(capWriteReject.status, 422);
  assert.ok(String(capWriteReject.data.error).includes("read-only"));

  const capOk = await reqJson("POST", "/api/rsi/capability/acquire", {
    name: "live-reader",
    capability: "cap.live.read",
  });
  assert.equal(capOk.status, 200);
  assert.equal(capOk.data.readOnly, true);
  assert.equal(capOk.data.releaseStatus, "published");

  const undoRes = await reqJson("POST", "/api/rsi/self-control/undo", { snapshotId: snapId });
  assert.equal(undoRes.status, 200);
  const themeAfterUndo = await reqJson("GET", "/api/theme");
  assert.equal(themeAfterUndo.data.data.accentColor, "");

  await stopCore(core1);

  core2 = spawnCore();
  const health2 = await waitForHealth(core2);
  assert.equal(Boolean(health2?.ready ?? health2?.data?.ready), true, `core2 after restart must be ready: ${JSON.stringify(health2)}`);

  const sRestart = await reqJson("GET", "/api/rsi/status");
  assert.equal(sRestart.status, 200);
  assert.equal(sRestart.data.openBreakerCount, 1);
  assert.equal(sRestart.data.champions[0].Version, "2.0.0");
  assert.ok(sRestart.data.evolutionCount === 0 || sRestart.data.iterationsUsed >= 2);
  assert.ok(sRestart.data.stateRevision >= 4);

  const resetRes = await reqJson("POST", "/api/rsi/breaker/reset", { providerId: "core.strategy" });
  assert.equal(resetRes.status, 200);

  const cycAfterReset = await reqJson("POST", "/api/rsi/cycle", {
    targetKind: "strategy",
    targetId: "core.strategy",
    objective: "post-restart post-reset evolution v4",
    sourceRevision: "4.0.0",
    explicit: true,
    approverId: "live-operator",
    approverType: "user",
  });
  assert.equal(cycAfterReset.status, 200);
  assert.equal(cycAfterReset.data.promoted, true);
  assert.equal(cycAfterReset.data.champion.Version, "4.0.0");

  console.log(JSON.stringify({
    ok: true,
    scenariosVerified: 14,
    finalChampionRevision: cycAfterReset.data.championRevision,
    finalChampionVersion: cycAfterReset.data.champion.Version,
  }, null, 2));
} finally {
  await stopCore(core1);
  await stopCore(core2);
  fs.rmSync(tempDataDir, { recursive: true, force: true });
}
