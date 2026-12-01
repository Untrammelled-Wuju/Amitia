export type PromotionPhase =
  | "idle"
  | "proposed"
  | "shadow"
  | "canary"
  | "limited"
  | "expanded"
  | "full"
  | "rolled_back"
  | "rejected"
  | "unknown";

export interface PromotionEventInput {
  sequence?: number | null;
  stage?: string | null;
  state?: string | null;
  digest?: string | null;
  percentage?: number | null;
  detail?: string | null;
}

export interface PromotionSnapshotInput {
  goal?: string | null;
  targetMode?: string | null;
  capabilityId?: string | null;
  version?: string | null;
  submitterId?: string | null;
  publisherId?: string | null;
  approverId?: string | null;
  evidenceDigest?: string | null;
  receiptCount?: number | null;
  candidateId?: string | null;
  candidateVersion?: string | null;
  championId?: string | null;
  championVersion?: string | null;
  rolledBack?: boolean | null;
  rollbackDigest?: string | null;
  events?: Array<PromotionEventInput | null> | null;
}

export interface PromotionTimelineItem {
  sequence: number;
  stage: string;
  state: string;
  label: string;
  percentage: number;
}

export interface PromotionPairView {
  submitter: string;
  publisher: string;
  approver: string;
  separated: boolean;
  ready: boolean;
}

export interface PromotionRollbackView {
  state: string;
  verified: boolean;
  digest: string;
}

export interface PromotionStatusView {
  phase: PromotionPhase;
  phaseLabel: string;
  goal: string;
  entry: string;
  evidence: string;
  candidate: string;
  champion: string;
  pair: PromotionPairView;
  rollback: PromotionRollbackView;
  percentage: number;
  receiptCount: number;
  timeline: PromotionTimelineItem[];
  warnings: string[];
}

const PHASE_LABELS: Record<PromotionPhase, string> = {
  idle: "未开始",
  proposed: "已决策",
  shadow: "影子",
  canary: "灰度",
  limited: "受限",
  expanded: "扩容",
  full: "全量",
  rolled_back: "已回滚",
  rejected: "已拒绝",
  unknown: "未知阶段",
};

const STATE_PHASES: Record<string, PromotionPhase> = {
  proposed: "proposed",
  decision: "proposed",
  shadow: "shadow",
  canary: "canary",
  limited: "limited",
  expanded: "expanded",
  full: "full",
  aborting: "limited",
  demote: "limited",
  rollback: "rolled_back",
  rolled_back: "rolled_back",
  rejected: "rejected",
};

const STAGE_PHASES: Record<string, PromotionPhase> = {
  decision: "proposed",
  shadow: "shadow",
  "canary-10": "canary",
  "canary-50": "canary",
  canary: "canary",
  full: "full",
  observe: "full",
  regress: "full",
  demote: "limited",
  rollback: "rolled_back",
  verify: "rolled_back",
};

function text(value: string | null | undefined, fallback = "未提供"): string {
  const trimmed = typeof value === "string" ? value.trim() : "";
  return trimmed === "" ? fallback : trimmed;
}

function finiteNumber(value: number | null | undefined): number | null {
  if (value === null || value === undefined) return null;
  return Number.isFinite(value) ? value : null;
}

function clampPercentage(value: number): number {
  if (value < 0) return 0;
  if (value > 100) return 100;
  return Math.round(value);
}

export function phaseFor(state: string | null | undefined, stage: string | null | undefined): PromotionPhase {
  const key = typeof state === "string" ? state.trim().toLowerCase() : "";
  if (key !== "") {
    return STATE_PHASES[key] ?? "unknown";
  }
  const stageKey = typeof stage === "string" ? stage.trim().toLowerCase() : "";
  if (stageKey !== "") {
    return STAGE_PHASES[stageKey] ?? "unknown";
  }
  return "idle";
}

export function phaseLabel(phase: PromotionPhase): string {
  return PHASE_LABELS[phase] ?? PHASE_LABELS.unknown;
}

interface OrderedEvent {
  index: number;
  sequence: number;
  stage: string;
  state: string;
  digest: string;
  detail: string;
  percentage: number | null;
}

export function normalizeEvents(events: Array<PromotionEventInput | null> | null | undefined): OrderedEvent[] {
  const list = Array.isArray(events) ? events : [];
  const ordered: OrderedEvent[] = [];
  list.forEach((event, index) => {
    if (!event || typeof event !== "object") return;
    const rawSequence = finiteNumber(event.sequence);
    const sequence = rawSequence === null ? index : rawSequence;
    ordered.push({
      index,
      sequence,
      stage: text(event.stage, ""),
      state: text(event.state, ""),
      digest: text(event.digest, ""),
      detail: text(event.detail, ""),
      percentage: finiteNumber(event.percentage),
    });
  });
  return ordered.sort((left, right) => left.sequence - right.sequence || left.index - right.index);
}

export function projectPromotionStatus(input?: PromotionSnapshotInput | null): PromotionStatusView {
  const source = input ?? {};
  const events = normalizeEvents(source.events);
  const warnings: string[] = [];

  let latest: OrderedEvent | null = null;
  for (const event of events) {
    if (event.state === "" && event.stage === "") continue;
    latest = event;
  }

  let phase: PromotionPhase = latest ? phaseFor(latest.state, latest.stage) : "idle";
  if (phase === "idle" && source.rolledBack === true) phase = "rolled_back";
  if (phase === "unknown") warnings.push("未识别的晋升状态");

  const submitter = text(source.submitterId, "");
  const publisher = text(source.publisherId, "");
  const approver = text(source.approverId, "");
  const evidenceDigest = text(source.evidenceDigest, "");
  const separated = submitter !== "" && publisher !== "" && submitter !== publisher;
  if (submitter !== "" && submitter === publisher) warnings.push("提交主体与发布主体兼任");
  if (approver === "") warnings.push("缺少审批主体");
  if (evidenceDigest === "") warnings.push("缺少密封证据摘要");
  const ready = separated && approver !== "" && evidenceDigest !== "" && phase !== "rolled_back" && phase !== "rejected";
  if (!ready && phase !== "idle") warnings.push("发布授权未就绪");

  const rolledBack = source.rolledBack === true;
  const rollbackDigest = text(source.rollbackDigest, "");
  if (rolledBack && rollbackDigest === "") warnings.push("回滚缺少校验摘要");
  if (phase === "rolled_back" && !rolledBack) warnings.push("状态显示已回滚但回滚标记缺失");

  let percentage = 0;
  for (const event of events) {
    if (event.percentage !== null) percentage = clampPercentage(event.percentage);
  }

  const timeline: PromotionTimelineItem[] = events.map((event) => {
    const eventPhase = phaseFor(event.state, event.stage);
    const label = event.state !== "" ? event.state : event.stage !== "" ? event.stage : "事件";
    return {
      sequence: event.sequence,
      stage: event.stage,
      state: event.state,
      label: `${label} · ${phaseLabel(eventPhase)}`,
      percentage: event.percentage === null ? 0 : clampPercentage(event.percentage),
    };
  });

  const goalId = text(source.goal, "");
  if (goalId === "") warnings.push("未提供进化目标");

  return {
    phase,
    phaseLabel: phaseLabel(phase),
    goal: text(source.goal),
    entry: [text(source.targetMode), text(source.capabilityId), text(source.version)].join(" · "),
    evidence: evidenceDigest === "" ? "未密封" : evidenceDigest,
    candidate: [text(source.candidateId), text(source.candidateVersion)].join(" · "),
    champion: [text(source.championId), text(source.championVersion)].join(" · "),
    pair: {
      submitter: text(source.submitterId),
      publisher: text(source.publisherId),
      approver: text(source.approverId),
      separated,
      ready,
    },
    rollback: {
      state: rolledBack ? "已回滚" : phase === "rolled_back" ? "待确认回滚" : "未回滚",
      verified: rolledBack && rollbackDigest !== "",
      digest: rollbackDigest === "" ? "未提供" : rollbackDigest,
    },
    percentage,
    receiptCount: Math.max(0, Math.trunc(finiteNumber(source.receiptCount) ?? 0)),
    timeline,
    warnings,
  };
}
