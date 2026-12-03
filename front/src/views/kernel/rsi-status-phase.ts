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
  snapshot: { status: "running", label: "快照已生成", tagType: "primary", isTerminalSuccess: false, canRetry: false, canCancel: true },
  trial: { status: "running", label: "试验运行中", tagType: "primary", isTerminalSuccess: false, canRetry: false, canCancel: true },
  promoted: { status: "verified", label: "已晋升生效", tagType: "success", isTerminalSuccess: true, canRetry: false, canCancel: false },
  rejected: { status: "failed", label: "已拒绝", tagType: "danger", isTerminalSuccess: false, canRetry: true, canCancel: false },
  abandoned: { status: "cancelled", label: "已取消", tagType: "info", isTerminalSuccess: false, canRetry: false, canCancel: false },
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
