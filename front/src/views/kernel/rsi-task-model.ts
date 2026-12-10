import type { RSICampaignRecord, RSIEvolutionReceipt, RSIUnknownReconciliation } from "./rsi-api";
import { presentRSIPhase, shouldShowRetryAction, type RSIPhasePresentation } from "./rsi-status-phase";

export type RSIRefCountMode = "none" | "retry" | "reconcile";

export interface RSIUnknownView {
  verdict: string;
  reason: string;
  allowedActions: string[];
  checkedAt: string;
}

export interface RSITaskCardModel {
  id: string;
  campaignId: string;
  goalId: string;
  objective: string;
  targetKind: string;
  targetId: string;
  phase: RSIPhasePresentation;
  rawStatus: string;
  attempt: number;
  maxAttempts: number;
  progress: number;
  lastError: string;
  unknown: RSIUnknownView | null;
  pendingApproval: boolean;
  verified: boolean;
  canInspect: boolean;
  canCancel: boolean;
  retryMode: RSIRefCountMode;
  retryDisabledReason: string;
  updatedAt: string;
}

const VERIFIED_STATUSES = new Set(["completed", "verified"]);

function normalized(value: unknown): string {
  return String(value ?? "").trim().toLowerCase();
}

function reconciliationView(campaign: RSICampaignRecord | null | undefined): RSIUnknownView | null {
  const raw: RSIUnknownReconciliation | null | undefined = campaign?.unknownReconciliation;
  if (!raw || typeof raw !== "object") return null;
  const verdict = normalized(raw.verdict);
  if (!verdict) return null;
  return {
    verdict,
    reason: String(raw.reason ?? "").trim(),
    allowedActions: Array.isArray(raw.allowedActions)
      ? raw.allowedActions.map((item) => normalized(item)).filter(Boolean)
      : [],
    checkedAt: String(raw.checkedAt ?? "").trim(),
  };
}

function allowsAction(unknown: RSIUnknownView | null, action: string): boolean {
  return !!unknown && unknown.allowedActions.includes(action);
}

function coarseProgress(status: string, attempt: number, maxAttempts: number): number {
  const phase = presentRSIPhase(status);
  if (phase.isTerminalSuccess) return 100;
  if (["failed", "cancelled", "unknown"].includes(phase.status)) return 0;
  if (["applied", "applied_unverified", "evaluated"].includes(phase.status)) return 80;
  if (phase.status === "running") return 50;
  if (maxAttempts > 0 && attempt > 0) {
    return Math.min(40, Math.round((attempt / maxAttempts) * 40));
  }
  return 0;
}

function resolveRetry(
  phase: RSIPhasePresentation,
  rawStatus: string,
  unknown: RSIUnknownView | null,
): { mode: RSIRefCountMode; reason: string } {
  if (phase.status === "failed") {
    return { mode: "retry", reason: "" };
  }
  if (phase.status === "unknown") {
    if (unknown?.verdict === "applied") {
      return { mode: "none", reason: "对账结论为已生效，无需重试" };
    }
    if (unknown?.verdict === "unverifiable") {
      return { mode: "none", reason: "无法核实真实副作用，仅可查看或取消" };
    }
    if (unknown?.verdict === "not_applied") {
      return allowsAction(unknown, "retry")
        ? { mode: "retry", reason: "" }
        : { mode: "none", reason: `对账仅允许：${unknown.allowedActions.join("、") || "无"}` };
    }
    if (unknown && !allowsAction(unknown, "retry") && !allowsAction(unknown, "reconcile")) {
      return { mode: "none", reason: `对账仅允许：${unknown.allowedActions.join("、") || "无"}` };
    }
    return { mode: "reconcile", reason: "尚未核实，重试前先对账真实绑定与副作用" };
  }
  if (!shouldShowRetryAction(rawStatus)) {
    if (phase.status === "waiting_approval") {
      return { mode: "none", reason: "待审批任务不开放重试" };
    }
    if (phase.status === "applied_unverified" || phase.status === "applied") {
      return { mode: "none", reason: "已应用待核验，不开放盲重试" };
    }
    return { mode: "none", reason: "" };
  }
  return { mode: "retry", reason: "" };
}

export function buildRSITaskCardModel(source: {
  receipt?: RSIEvolutionReceipt | null;
  campaign?: RSICampaignRecord | null;
}): RSITaskCardModel | null {
  const receipt = source.receipt ?? null;
  const campaign = source.campaign ?? null;
  const goalId = String(campaign?.goalId || receipt?.goalId || "").trim();
  if (!goalId) return null;

  const campaignStatus = String(campaign?.status ?? "").trim();
  const receiptCampaignStatus = String(receipt?.campaignStatus ?? "").trim();
  const receiptStatus = String(receipt?.status ?? "").trim();
  const rawStatus = campaignStatus || receiptCampaignStatus || receiptStatus;
  if (!rawStatus) return null;

  const verified = VERIFIED_STATUSES.has(normalized(campaignStatus)) || VERIFIED_STATUSES.has(normalized(receiptCampaignStatus));
  let phase = presentRSIPhase(rawStatus);
  if (!verified && phase.isTerminalSuccess) {
    phase = presentRSIPhase("applied_unverified");
  }
  const unknown = reconciliationView(campaign);
  const retry = resolveRetry(phase, rawStatus, unknown);
  const pendingApproval = phase.status === "waiting_approval" || receiptStatus === "waiting_approval";
  const campaignId = String(campaign?.id || receipt?.campaignId || "").trim();
  const canCancel = !!campaignId && (phase.canCancel || allowsAction(unknown, "cancel"));

  return {
    id: campaignId || `${goalId}:receipt`,
    campaignId,
    goalId,
    objective: String(campaign?.objective || receipt?.targetId || goalId),
    targetKind: String(campaign?.targetKind || receipt?.targetKind || ""),
    targetId: String(campaign?.targetId || receipt?.targetId || ""),
    phase,
    rawStatus,
    attempt: Number(campaign?.attempt ?? 0) || 0,
    maxAttempts: Number(campaign?.maxAttempts ?? 0) || 0,
    progress: coarseProgress(rawStatus, Number(campaign?.attempt ?? 0) || 0, Number(campaign?.maxAttempts ?? 0) || 0),
    lastError: String(campaign?.lastError ?? "").trim(),
    unknown,
    pendingApproval,
    verified,
    canInspect: true,
    canCancel,
    retryMode: retry.mode,
    retryDisabledReason: retry.reason,
    updatedAt: String(campaign?.updatedAt ?? "").trim(),
  };
}

export function describeUnknownVerdict(verdict: string): string {
  switch (normalized(verdict)) {
    case "applied":
      return "已生效（对账核实）";
    case "not_applied":
      return "未生效（可重试）";
    case "unverifiable":
      return "无法核实";
    default:
      return verdict ? `未知结论：${verdict}` : "尚未对账";
  }
}
