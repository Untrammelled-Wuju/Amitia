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
  waitingApproval?: boolean;
  approvalId?: string;
  promoted: boolean;
  strategyBound?: boolean;
  strategyVersion?: string;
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
  valueType?: string;
  scope?: string;
  risk?: string;
  writable?: boolean;
  owner?: string;
  consumer?: string;
  hasConsumer?: boolean;
  consumerState?: string;
  requiresRestart?: boolean;
  allowedValues?: string[];
  description?: string;
}

export interface RSIGoalRecord {
  id: string;
  opportunityId: string;
  originType?: string;
  spaceId?: string;
  sourceRequestId?: string;
  userMessageId?: string;
  targetKind?: string;
  targetId?: string;
  objective: string;
  scope: string;
  status: string;
  revision: number;
  createdAt: string;
  updatedAt?: string;
}

export interface RSIUnknownReconciliation {
  verdict: string;
  reason?: string;
  allowedActions?: string[];
  checkedAt?: string;
}

export interface RSICampaignRecord {
  id: string;
  goalId: string;
  spaceId?: string;
  targetKind?: string;
  targetId?: string;
  objective: string;
  phase: string;
  status: string;
  attempt: number;
  maxAttempts: number;
  consecutiveFailures?: number;
  lastCandidateId?: string;
  lastError?: string;
  unknownReconciliation?: RSIUnknownReconciliation | null;
  revision: number;
  createdAt?: string;
  updatedAt?: string;
}

export interface RSIEvolutionReceipt {
  goalId: string;
  goalStatus?: string;
  targetKind?: string;
  targetId?: string;
  campaignId?: string;
  campaignStatus?: string;
  status: string;
  queued?: boolean;
  created?: boolean;
  campaignCreated?: boolean;
  deferCode?: string;
  capabilityReused?: boolean;
  capabilityId?: string;
}

const EVOLUTION_RECEIPT_STATUSES = new Set([
  "accepted",
  "pending_target",
  "auto_evolve_disabled",
  "running",
  "failed",
  "waiting_approval",
  "applied",
  "paused",
  "cancelled",
  "unknown",
  "capability_reused",
]);

function optionalReceiptString(value: unknown, max_length = 256): string | undefined {
  if (typeof value !== "string") return undefined;
  const text = value.trim();
  if (!text || text.length > max_length) return undefined;
  return text;
}

export function parseEvolutionReceipt(value: unknown): RSIEvolutionReceipt | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const raw = value as Record<string, unknown>;
  const goalId = optionalReceiptString(raw.goalId, 128);
  const status = optionalReceiptString(raw.status, 64);
  if (!goalId || !status) return null;
  if (!EVOLUTION_RECEIPT_STATUSES.has(status)) return null;
  const campaignId = optionalReceiptString(raw.campaignId, 128);
  const campaignStatus = optionalReceiptString(raw.campaignStatus, 64);
  if (campaignId === "" || campaignStatus === "") return null;
  const booleanField = (key: string): boolean | undefined => {
    const field = raw[key];
    return typeof field === "boolean" ? field : undefined;
  };
  return {
    goalId,
    goalStatus: optionalReceiptString(raw.goalStatus, 64),
    targetKind: optionalReceiptString(raw.targetKind, 64),
    targetId: optionalReceiptString(raw.targetId, 256),
    campaignId,
    campaignStatus,
    status,
    queued: booleanField("queued"),
    created: booleanField("created"),
    campaignCreated: booleanField("campaignCreated"),
    deferCode: optionalReceiptString(raw.deferCode, 64),
    capabilityReused: booleanField("capabilityReused"),
    capabilityId: optionalReceiptString(raw.capabilityId, 256),
  };
}

export function parseOwnedChatExtensions(value: unknown): { evolutionReceipt?: RSIEvolutionReceipt } | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const raw = value as Record<string, unknown>;
  const keys = Object.keys(raw);
  if (keys.length === 0) return null;
  const extensions: { evolutionReceipt?: RSIEvolutionReceipt } = {};
  if (raw.evolutionReceipt !== undefined) {
    const receipt = parseEvolutionReceipt(raw.evolutionReceipt);
    if (!receipt) throw new Error("回复扩展字段无效：evolutionReceipt 缺少 goalId 或 status");
    extensions.evolutionReceipt = receipt;
  }
  for (const key of keys) {
    if (key !== "evolutionReceipt") throw new Error(`回复扩展字段无效：未知扩展 ${key}`);
  }
  return extensions;
}

export async function fetchRSICampaigns(limit: number, offset: number): Promise<{ campaigns: RSICampaignRecord[]; total: number; offset: number }> {
  const res = await apiClient.get<{ campaigns: RSICampaignRecord[]; total: number; offset: number }>(`${BASE}/campaigns`, { params: { limit, offset } });
  return res.data;
}

export async function controlRSICampaign(campaignId: string, action: "pause" | "resume" | "cancel" | "retry"): Promise<{ campaign: RSICampaignRecord }> {
  const res = await apiClient.post<{ campaign: RSICampaignRecord }>(`${BASE}/campaigns/control`, { campaignId, action });
  return res.data;
}

export interface RSIApprovalRecord {
  id: string;
  spaceId: string;
  action: string;
  target: string;
  summary?: string;
  requestedBy: string;
  status: string;
  resolvedBy?: string;
  consumed: boolean;
  expiresAt: string;
  createdAt: string;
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
  scopeLimitations?: string[];
  ready: boolean;
  championRevision: number;
  champions: RSIChampion[] | null;
  breakers: RSIBreakerRecord[] | null;
  openBreakerCount: number | null;
  evolutionCount: number;
  goals?: RSIGoalRecord[];
  autoReflectEnabled?: boolean;
  autoEvolveEnabled?: boolean;
  iterationsUsed: number | null;
  baselineMetrics: {
    Samples: number;
    SuccessRate: number;
    ErrorRate: number;
    CrashCount: number;
    P95Latency: number;
  } | null;
  cycleHistory: RSICycleRecord[];
  reflectionHistory: RSIReflectionRecord[];
  selfControlHistory: RSISelfControlRecord[] | null;
  capabilities: RSICapabilityRecord[] | null;
  selfSettings: RSISelfSettingView[];
  pendingApprovals?: RSIApprovalRecord[];
  rollbackStates?: RSIRollbackState[];
  stateRevision: number;
  persistenceError?: string;
}

export function extractRawError(err: unknown): string {
  if (typeof err === "object" && err !== null) {
    const anyErr = err as { response?: { data?: unknown }; message?: unknown; stack?: unknown };
    if (anyErr.response?.data !== undefined && anyErr.response.data !== null) {
      const details = typeof anyErr.response.data === "string"
        ? anyErr.response.data
        : JSON.stringify(anyErr.response.data, null, 2);
      return [anyErr.stack || anyErr.message, details].filter(Boolean).join("\n");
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
  expectedRevision?: number;
}): Promise<Record<string, unknown>> {
  const res = await apiClient.post<Record<string, unknown>>(`${BASE}/rollback`, payload);
  return res.data;
}

export interface RSIRollbackState {
  targetId: string;
  championVersion?: string;
  priorSnapshots: number;
  bindingModified: boolean;
  available: boolean;
}

export interface RSIHistoryRecord {
  seq: number;
  kind: string;
  spaceId?: string;
  goalId?: string;
  targetId?: string;
  refId: string;
  parentIds?: string[];
  approvalId?: string;
  preAuthId?: string;
  actorId?: string;
  championVersion?: string;
  championDigest?: string;
  payload?: Record<string, unknown>;
  createdAt: string;
}

export async function fetchRSIHistory(params: {
  kind: string;
  goalId?: string;
  targetId?: string;
  refId?: string;
  limit?: number;
  offset?: number;
}): Promise<{ history: RSIHistoryRecord[]; total: number; limit: number; offset: number }> {
  const res = await apiClient.get<{ history: RSIHistoryRecord[]; total: number; limit: number; offset: number }>(
    `${BASE}/history`,
    { params },
  );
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
  approvalId?: string;
  expectedRevision?: number;
}): Promise<{
  record: RSISelfControlRecord;
  settings: RSISelfSettingView[];
  echoVerified: boolean;
  writeStatus: string;
  approvalId?: string;
  consumerState?: string;
}> {
  const res = await apiClient.post(`${BASE}/self-control/execute`, payload);
  return res.data;
}

export async function resolveRSIApproval(
  approvalId: string,
  approved: boolean,
): Promise<{ approval: RSIApprovalRecord }> {
  const res = await apiClient.post<{ approval: RSIApprovalRecord }>(
    `${BASE}/approvals/${encodeURIComponent(approvalId)}/decision`,
    { approved },
  );
  return res.data;
}

export async function fetchRSIApprovals(): Promise<{ approvals: RSIApprovalRecord[] }> {
  const res = await apiClient.get<{ approvals: RSIApprovalRecord[] }>(`${BASE}/approvals`);
  return res.data;
}

export async function undoSelfControl(payload: {
  snapshotId: string;
}): Promise<{
  snapshotId: string;
  restoredSettings: Record<string, string>;
  settings: RSISelfSettingView[];
  writeStatus: string;
}> {
  const res = await apiClient.post(`${BASE}/self-control/undo`, payload);
  return res.data;
}

export interface RSITrialTrace {
  id: string;
  goalId: string;
  cycleId: string;
  candidateId: string;
  targetKind: string;
  targetId: string;
  evaluationDigest: string;
  hiddenHitRate: number;
  hiddenMrr: number;
  promoted: boolean;
  approved: boolean;
  error?: string;
  createdAt: string;
}

export async function fetchRSITrials(params?: {
  goalId?: string;
  limit?: number;
  offset?: number;
}): Promise<{ trials: RSITrialTrace[]; total: number; limit: number; offset: number }> {
  const res = await apiClient.get<{ trials: RSITrialTrace[]; total: number; limit: number; offset: number }>(`${BASE}/trials`, {
    params,
  });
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

export interface RSIBudgetScope {
  kind: string;
  key: string;
}

export interface RSIBudgetScopeView {
  scope: RSIBudgetScope;
  limit: number;
  used: number;
  reserved: number;
  remaining: number;
  revision: number;
  defaulted?: boolean;
}

export interface RSIBudgetSnapshot {
  global: RSIBudgetScopeView;
  user?: RSIBudgetScopeView;
  target?: RSIBudgetScopeView;
  round?: RSIBudgetScopeView;
  scopes: RSIBudgetScope[];
  settingKey?: string;
  settingValue?: string;
}

export interface RSIApplyResult {
  key: string;
  previousValue?: string;
  value?: string;
  revision?: number;
  changed?: boolean;
  writeStatus?: string;
  class?: string;
}

export interface RSIBudgetUpdateResult {
  writeStatus: string;
  account: RSIBudgetScopeView;
  applied: RSIApplyResult;
}

export async function fetchRSIBudget(params?: {
  targetKind?: string;
  targetId?: string;
  objective?: string;
  approverId?: string;
}): Promise<RSIBudgetSnapshot> {
  const res = await apiClient.get<RSIBudgetSnapshot>(`${BASE}/budget`, { params });
  return res.data;
}

export async function updateRSIGlobalBudgetLimit(
  limit: number,
  expectedRevision?: number,
): Promise<RSIBudgetUpdateResult> {
  const res = await apiClient.put<RSIBudgetUpdateResult>(`${BASE}/budget`, {
    limit,
    ...(expectedRevision === undefined ? {} : { expectedRevision }),
  });
  return res.data;
}

export interface RSIPreAuthorization {
  id: string;
  spaceId: string;
  targetKind?: string;
  target: string;
  permissions?: string[];
  maxBudget: number;
  scope: string;
  grantedBy: string;
  grantedByType: string;
  activatedAt: string;
  expiresAt: string;
  revoked?: boolean;
  revokedAt?: string;
  revokeReason?: string;
}

export async function fetchRSIPreAuthorizations(): Promise<{
  preAuthorizations: RSIPreAuthorization[];
}> {
  const res = await apiClient.get<{ preAuthorizations: RSIPreAuthorization[] }>(
    `${BASE}/pre-authorizations`,
  );
  return res.data;
}

export async function grantRSIPreAuthorization(payload: {
  target: string;
  targetKind?: string;
  permissions?: string[];
  maxBudget: number;
  scope: string;
  expiresAt: string;
}): Promise<{ preAuthorization: RSIPreAuthorization }> {
  const res = await apiClient.post<{ preAuthorization: RSIPreAuthorization }>(
    `${BASE}/pre-authorizations`,
    payload,
  );
  return res.data;
}

export async function revokeRSIPreAuthorization(
  preAuthId: string,
  reason?: string,
): Promise<{ preAuthorization: RSIPreAuthorization }> {
  const res = await apiClient.post<{ preAuthorization: RSIPreAuthorization }>(
    `${BASE}/pre-authorizations/revoke`,
    { preAuthId, ...(reason ? { reason } : {}) },
  );
  return res.data;
}


