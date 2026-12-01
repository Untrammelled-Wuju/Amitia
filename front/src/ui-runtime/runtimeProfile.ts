export type RuntimeProfile = "electron" | "web";

export interface RuntimeFacts {
  userAgent?: string;
  processType?: string;
  hasWebviewTag?: boolean;
  permissions?: readonly string[];
}

export interface ElectronWindowOptions {
  nodeIntegration: boolean;
  contextIsolation: boolean;
  sandbox: boolean;
  webviewTag: boolean;
}

export interface ContainmentResult {
  profile: RuntimeProfile;
  contained: boolean;
  hostAlive: boolean;
  error: unknown;
}

export function detectRuntimeProfile(facts: RuntimeFacts): RuntimeProfile {
  const agent = String(facts.userAgent ?? "");
  if (facts.processType === "renderer" || /Electron/i.test(agent) || facts.hasWebviewTag === true) return "electron";
  return "web";
}

export function electronWindowOptions(facts: RuntimeFacts): ElectronWindowOptions {
  return {
    nodeIntegration: false,
    contextIsolation: true,
    sandbox: true,
    webviewTag: facts.hasWebviewTag === true && (facts.permissions ?? []).includes("webview"),
  };
}

export function validateElectronOptions(options: ElectronWindowOptions): string[] {
  const problems: string[] = [];
  if (options.nodeIntegration !== false) problems.push("nodeIntegration must stay disabled");
  if (options.contextIsolation !== true) problems.push("contextIsolation must stay enabled");
  if (options.sandbox !== true) problems.push("sandbox must stay enabled");
  if (options.webviewTag !== true && options.webviewTag !== false) problems.push("webviewTag must be boolean");
  return problems;
}

export function containPluginFailure(profile: RuntimeProfile, error: unknown): ContainmentResult {
  return { profile, contained: true, hostAlive: true, error };
}

export function webviewAllowed(facts: RuntimeFacts): boolean {
  return detectRuntimeProfile(facts) === "electron" && facts.hasWebviewTag === true && (facts.permissions ?? []).includes("webview");
}

export function duplicateRuntimeRequest(seen: Set<string>, requestId: string): boolean {
  const key = String(requestId ?? "").trim();
  if (!key) throw new Error("runtime request id is empty");
  if (seen.has(key)) return true;
  seen.add(key);
  return false;
}

export function cancelledRuntimeRequest(requestId: string, cancelled: readonly string[]): boolean {
  return cancelled.includes(String(requestId ?? "").trim());
}
