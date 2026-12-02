import { apiClient } from "@/composables/useApi";

const BASE = "/api/rsi";

export interface RSIChampion {
  ID: string;
  Version: string;
  Digest: string;
  Generation: string;
}

export interface RSIBreakerRecord {
  scopeKey: string;
  serviceId: string;
  providerId: string;
  state: string;
  reason?: string;
  opens: number;
}

export interface RSICycleRecord {
  cycleId: string;
  opportunityId: string;
  goalId: string;
  proposalId: string;
  candidateId: string;
  targetKind: string;
  targetId: string;
  artifactPath: string;
  evaluationDigest: string;
  hiddenHitRate: number;
  hiddenMrr: number;
  decisionId?: string;
  promoted: boolean;
  previousRevision: number;
  championRevision: number;
  champion?: RSIChampion;
  error?: string;
  recordedAt: string;
}

export interface RSIReflectionRecord {
  id: string;
  scopeKey: string;
  triggered: boolean;
  triggerKinds?: string[];
  suppressed: boolean;
  triggerReason?: string;
  candidateId?: string;
  significant: boolean;
  approved: boolean;
  escalated: boolean;
  outboxEventId?: string;
  error?: string;
  recordedAt: string;
}

export interface RSISelfSettingView {
  key: string;
  value: string;
  revision: number;
  present: boolean;
}

export interface RSISelfControlRecord {
  invocationId: string;
  snapshotId?: string;
  intentClass: string;
  key: string;
  previousValue: string;
  previousRevision: number;
  newValue: string;
  newRevision: number;
  changed: boolean;
  echoDigest: string;
  stageVerified: boolean;
  reverted: boolean;
  actorId: string;
  recordedAt: string;
}

export interface RSICapabilityRecord {
  pluginKey: string;
  capability: string;
  requestId: string;
  version: string;
  publisherId: string;
  recordedAt: string;
}

export interface RSIStatusResponse {
  ready: boolean;
  championRevision: number;
  champions: RSIChampion[];
  breakers: RSIBreakerRecord[];
  openBreakerCount: number;
  evolutionCount: number;
  iterationsUsed: number;
  baselineMetrics: {
    Samples: number;
    SuccessRate: number;
    ErrorRate: number;
    CrashCount: number;
    P95Latency: number;
  };
  cycleHistory: RSICycleRecord[];
  reflectionHistory: RSIReflectionRecord[];
  selfControlHistory: RSISelfControlRecord[];
  capabilities: RSICapabilityRecord[];
  selfSettings: RSISelfSettingView[];
  stateRevision: number;
  persistenceError?: string;
}

export function extractRawError(err: unknown): string {
  if (typeof err === "object" && err !== null) {
    const anyErr = err as { response?: { data?: { error?: unknown } }; message?: unknown };
    if (anyErr.response?.data?.error !== undefined && anyErr.response.data.error !== null) {
      return String(anyErr.response.data.error);
    }
    if (typeof anyErr.message === "string" && anyErr.message.length > 0) {
      return anyErr.message;
    }
  }
  return String(err);
}

export async function fetchRSIStatus(): Promise<RSIStatusResponse> {
  const res = await apiClient.get<RSIStatusResponse>(`${BASE}/status`);
  return res.data;
}

export async function triggerRSIReflection(payload: {
  summary: string;
  toolId?: string;
  outcome?: string;
  force?: boolean;
}): Promise<RSIReflectionRecord> {
  const res = await apiClient.post<RSIReflectionRecord>(`${BASE}/reflect`, payload);
  return res.data;
}

export async function runRSIEvolutionCycle(payload: {
  targetKind?: string;
  targetId?: string;
  objective?: string;
  explicit: boolean;
  approverId?: string;
  approverType?: string;
  sourceRevision?: string;
}): Promise<RSICycleRecord> {
  const res = await apiClient.post<RSICycleRecord>(`${BASE}/cycle`, payload);
  return res.data;
}

export async function observeRSIRuntime(payload: {
  providerId?: string;
  hasFallback?: boolean;
  samples: Array<{
    ScopeKey?: string;
    Variant?: string;
    Success: boolean;
    Errored: boolean;
    Crashed: boolean;
    LatencyMs: number;
  }>;
}): Promise<Record<string, unknown>> {
  const res = await apiClient.post<Record<string, unknown>>(`${BASE}/observe`, payload);
  return res.data;
}

export async function rollbackRSIChampion(payload: {
  targetId?: string;
  reason?: string;
}): Promise<Record<string, unknown>> {
  const res = await apiClient.post<Record<string, unknown>>(`${BASE}/rollback`, payload);
  return res.data;
}

export async function resetRSIBreaker(payload: {
  scopeKey?: string;
  serviceId?: string;
  providerId?: string;
}): Promise<Record<string, unknown>> {
  const res = await apiClient.post<Record<string, unknown>>(`${BASE}/breaker/reset`, payload);
  return res.data;
}

export async function executeSelfControl(payload: {
  utterance: string;
  key: string;
  value: string;
  explicit: boolean;
  source?: string;
  confirmed?: boolean;
}): Promise<{
  record: RSISelfControlRecord;
  settings: RSISelfSettingView[];
  echoVerified: boolean;
}> {
  const res = await apiClient.post(`${BASE}/self-control/execute`, payload);
  return res.data;
}

export async function undoSelfControl(payload: {
  snapshotId: string;
}): Promise<{
  snapshotId: string;
  restoredSettings: Record<string, string>;
  settings: RSISelfSettingView[];
}> {
  const res = await apiClient.post(`${BASE}/self-control/undo`, payload);
  return res.data;
}

export async function acquireRSICapability(payload: {
  namespace?: string;
  name: string;
  version?: string;
  capability: string;
  description?: string;
}): Promise<Record<string, unknown>> {
  const res = await apiClient.post<Record<string, unknown>>(`${BASE}/capability/acquire`, payload);
  return res.data;
}
