import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawn, spawnSync } from "node:child_process";
import { createInterface } from "node:readline";
import test from "node:test";

const hostDist = process.env.AMITIA_TEST_PLUGIN_HOST_DIST;

test("restricted plugin cannot use module createRequire", { skip: !hostDist }, () => {
  const root = mkdtempSync(join(tmpdir(), "amitia-module-probe-"));
  try {
    for (const name of ["module", "node:module"]) {
      const entry = join(root, "index.js");
      writeFileSync(entry, `exports.activate = () => require(${JSON.stringify(name)}).createRequire(__filename)("fs");`);
      const source = `const {loadExtension}=require(process.argv[1]); try {loadExtension(process.argv[2],{filesystemDisabled:true,networkDisabled:true,processDisabled:true}).activate(); process.exit(2)} catch (e) {if (!String(e).includes("Forbidden module in extension sandbox")) {process.stderr.write(String(e)); process.exit(3)}}`;
      const result = spawnSync(process.execPath, ["-e", source, join(hostDist, "module-loader.js"), entry], { encoding: "utf8" });
      assert.equal(result.status, 0, result.stderr);
    }
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("dynamic import is rejected for each restricted host resource", { skip: !hostDist }, () => {
  const root = mkdtempSync(join(tmpdir(), "amitia-import-probe-"));
  try {
    const entry = join(root, "index.js");
    writeFileSync(entry, `exports.activate = async () => import("node:fs");`);
    const source = `const {loadExtension}=require(process.argv[1]); try {loadExtension(process.argv[2],JSON.parse(process.argv[3])); process.exit(2)} catch (e) {if (!String(e).includes("Dynamic import is not allowed when host access is restricted")) {process.stderr.write(String(e)); process.exit(3)}}`;
    for (const option of ["filesystemDisabled", "networkDisabled", "processDisabled"]) {
      const result = spawnSync(process.execPath, ["-e", source, join(hostDist, "module-loader.js"), entry, JSON.stringify({ [option]: true })], { encoding: "utf8" });
      assert.equal(result.status, 0, result.stderr);
    }
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("restricted builtin policy removes process escape hatches", { skip: !hostDist }, () => {
  const source = `const {applyRestrictedBuiltinPolicy}=require(process.argv[1]); applyRestrictedBuiltinPolicy(); for (const key of ["getBuiltinModule","binding","_linkedBinding","dlopen","mainModule"]) {if (process[key] !== undefined) {process.stderr.write(key); process.exit(2)}}`;
  const result = spawnSync(process.execPath, ["-e", source, join(hostDist, "network-policy.js")], { encoding: "utf8" });
  assert.equal(result.status, 0, result.stderr);
});

test("restriction setup preserves the original property error", { skip: !hostDist }, () => {
  const source = `const {applyRestrictedBuiltinPolicy}=require(process.argv[1]); Object.defineProperty(process,"_linkedBinding",{value:process._linkedBinding,configurable:false}); try {applyRestrictedBuiltinPolicy(); process.exit(2)} catch (error) {if (!String(error).includes("Cannot redefine property: _linkedBinding")) {process.stderr.write(String(error)); process.exit(3)}}`;
  const result = spawnSync(process.execPath, ["-e", source, join(hostDist, "network-policy.js")], { encoding: "utf8" });
  assert.equal(result.status, 0, result.stderr);
});

test("host applies builtin restrictions when only filesystem access is disabled", { skip: !hostDist }, async () => {
  const root = mkdtempSync(join(tmpdir(), "amitia-policy-host-"));
  const entry = join(root, "index.js");
  writeFileSync(entry, `exports.activate = async (ctx) => ctx.handlers.bindTool("probe", async () => ({ builtin: typeof process.getBuiltinModule, network: typeof fetch }));`);
  const child = spawn(process.execPath, [join(hostDist, "index.js")], {
    env: { ...process.env, AMITIA_NETWORK_DISABLED: "0", AMITIA_HOST_FILESYSTEM_MODE: "none", AMITIA_HOST_PROCESS_MODE: "direct" },
    stdio: ["pipe", "pipe", "pipe"],
  });
  const lines = createInterface({ input: child.stdout });
  try {
    const result = await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error("plugin host timeout")), 10000);
      child.once("error", reject);
      child.once("exit", (code) => reject(new Error(`plugin host exited: ${code}`)));
      lines.on("line", (line) => {
        const message = JSON.parse(line);
        if (message.id === "init" && message.result) {
          child.stdin.write(JSON.stringify({ jsonrpc: "2.0", id: "call", method: "runtime.invoke", params: { contributionId: "probe", input: {} } }) + "\n");
        }
        if (message.id === "init" && message.error) {
          clearTimeout(timer);
          reject(new Error(message.error.message));
        }
        if (message.id === "call") {
          clearTimeout(timer);
          resolve(message);
        }
      });
      child.stdin.write(JSON.stringify({ jsonrpc: "2.0", id: "init", method: "runtime.initialize", params: { entry, extensionId: "com.example/probe", moduleId: "main", generation: 1 } }) + "\n");
    });
    assert.deepEqual(result.result, { builtin: "undefined", network: "function" });
  } finally {
    child.kill("SIGTERM");
    lines.close();
    rmSync(root, { recursive: true, force: true });
  }
});
