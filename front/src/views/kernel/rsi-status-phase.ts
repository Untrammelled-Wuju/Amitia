export type RSIAuthorityStatus =
  | "queued"
  | "running"
  | "waiting_device"
  | "waiting_approval"
  | "evaluated"
  | "applied"
  | "applied_unverified"
  | "verified"
  | "failed"
  | "cancelled"
  | "unknown"
  | "rolled_back"
  | "not_applied";

export interface RSIPhasePresentation {
  status: string;
  label: string;
  tagType: "success" | "warning" | "danger" | "info" | "primary";
  isTerminalSuccess: boolean;
  canRetry: boolean;
  canCancel: boolean;
}

const PHASE_MAP: Record<string, RSIPhasePresentation> = {
  queued: { status: "queued", label: "排队中", tagType: "info", isTerminalSuccess: false, canRetry: false, canCancel: true },
  running: { status: "running", label: "执行中", tagType: "primary", isTerminalSuccess: false, canRetry: false, canCancel: true },
  waiting_device: { status: "waiting_device", label: "等待设备", tagType: "warning", isTerminalSuccess: false, canRetry: false, canCancel: true },
  waiting_approval: { status: "waiting_approval", label: "待审批", tagType: "warning", isTerminalSuccess: false, canRetry: true, canCancel: true },
  evaluated: { status: "evaluated", label: "已评估未生效", tagType: "info", isTerminalSuccess: false, canRetry: false, canCancel: true },
  applied_unverified: { status: "applied_unverified", label: "已写入待核验", tagType: "warning", isTerminalSuccess: false, canRetry: true, canCancel: false },
  applied: { status: "applied", label: "已应用待确认", tagType: "info", isTerminalSuccess: false, canRetry: false, canCancel: false },
  verified: { status: "verified", label: "已生效已核验", tagType: "success", isTerminalSuccess: true, canRetry: false, canCancel: false },
  failed: { status: "failed", label: "执行失败", tagType: "danger", isTerminalSuccess: false, canRetry: true, canCancel: false },
  cancelled: { status: "cancelled", label: "已取消", tagType: "info", isTerminalSuccess: false, canRetry: true, canCancel: false },
  unknown: { status: "unknown", label: "结果未知（停止重试）", tagType: "danger", isTerminalSuccess: false, canRetry: false, canCancel: false },
  rolled_back: { status: "rolled_back", label: "已回滚", tagType: "warning", isTerminalSuccess: false, canRetry: true, canCancel: false },
  not_applied: { status: "not_applied", label: "未执行", tagType: "info", isTerminalSuccess: false, canRetry: true, canCancel: false },
  proposed: { status: "queued", label: "已立项排队", tagType: "info", isTerminalSuccess: false, canRetry: false, canCancel: true },
  paused: { status: "paused", label: "已暂停", tagType: "warning", isTerminalSuccess: false, canRetry: false, canCancel: true },
  snapshot: { status: "running", label: "快照已生成", tagType: "primary", isTerminalSuccess: false, canRetry: false, canCancel: true },
  trial: { status: "running", label: "试验运行中", tagType: "primary", isTerminalSuccess: false, canRetry: false, canCancel: true },
  completed: { status: "verified", label: "已生效已核验", tagType: "success", isTerminalSuccess: true, canRetry: false, canCancel: false },
  promoted: { status: "verified", label: "已晋升生效", tagType: "success", isTerminalSuccess: true, canRetry: false, canCancel: false },
  rejected: { status: "failed", label: "已拒绝", tagType: "danger", isTerminalSuccess: false, canRetry: true, canCancel: false },
  abandoned: { status: "cancelled", label: "已取消", tagType: "info", isTerminalSuccess: false, canRetry: false, canCancel: false },
  accepted: { status: "queued", label: "已入队", tagType: "info", isTerminalSuccess: false, canRetry: false, canCancel: true },
  auto_evolve_disabled: { status: "paused", label: "自动进化已关闭（排队中）", tagType: "warning", isTerminalSuccess: false, canRetry: false, canCancel: true },
  pending_target: { status: "waiting_device", label: "待解析目标", tagType: "warning", isTerminalSuccess: false, canRetry: false, canCancel: true },
  capability_reused: { status: "evaluated", label: "已复用现有能力", tagType: "info", isTerminalSuccess: false, canRetry: false, canCancel: true },
};

export function presentRSIPhase(rawStatus: string | undefined | null): RSIPhasePresentation {
  const key = (rawStatus || "").trim().toLowerCase();
  if (key && PHASE_MAP[key]) {
    return PHASE_MAP[key];
  }
  return {
    status: key || "unknown",
    label: key ? `状态: ${key}` : "状态未知",
    tagType: "warning",
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: false,
  };
}

export type RSINoticeKind = "success" | "warning" | "error" | "info";

export function noticeKindForRSIStatus(
  rawStatus: string | undefined | null,
): RSINoticeKind {
  const phase = presentRSIPhase(rawStatus);
  if (phase.isTerminalSuccess) {
    return "success";
  }
  switch (phase.status) {
    case "failed":
      return "error";
    case "applied":
    case "applied_unverified":
    case "rolled_back":
    case "cancelled":
      return "warning";
    default:
      return "info";
  }
}

export interface RSINotice {
  type: RSINoticeKind;
  message: string;
}

export function campaignControlNotice(
  status: string | undefined | null,
): RSINotice {
  if ((status || "").trim().toLowerCase() === "unknown") {
    return { type: "warning", message: "操作已记录，执行结果仍需核实" };
  }
  return {
    type: noticeKindForRSIStatus(status),
    message: `任务状态：${presentRSIPhase(status).label}`,
  };
}

export function shouldShowRetryAction(
  status: string | undefined | null,
): boolean {
  const normalized = String(status ?? "").trim().toLowerCase();
  return normalized === "failed" || normalized === "unknown";
}

export interface CampaignControlDecision {
  silent: boolean;
  notice?: RSINotice;
}

export function campaignControlDecision(
  action: string,
  status: string | undefined | null,
): CampaignControlDecision {
  const normalizedAction = String(action ?? "").trim().toLowerCase();
  const normalizedStatus = String(status ?? "").trim().toLowerCase();
  if (normalizedAction === "retry" && normalizedStatus === "queued") {
    return { silent: true };
  }
  return { silent: false, notice: campaignControlNotice(status) };
}
