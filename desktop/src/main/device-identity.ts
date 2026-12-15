import { app } from "electron";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";

export function resolveSharedDeviceId(dataDir: string): string {
  const identityPath = join(dirname(dataDir), "device-mesh", "identity.json");
  const identity = JSON.parse(readFileSync(identityPath, "utf8")) as { deviceId?: unknown };
  if (typeof identity.deviceId !== "string" || !identity.deviceId.trim()) {
    throw new Error(`统筹中心设备身份缺少 deviceId: ${identityPath}`);
  }
  return identity.deviceId.trim();
}

export function getDeviceId(): string {
  return resolveSharedDeviceId(app.getPath("userData"));
}
