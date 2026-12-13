export type TemporalOwnerType = "space";

export interface TemporalProfile {
  id: string;
  ownerType: TemporalOwnerType;
  ownerId: string;
  locale: string;
  calendarSystem: string;
  weekStart: number;
  holidayRegion: string;
  hemisphere: "north" | "south" | "unknown";
  daypartConfigJson: string;
  quietHoursJson: string;
  enabled: boolean;
  holidayAwareness: boolean;
  daypartAwareness: boolean;
  memoryResonance: boolean;
  allowSharedDateMention: boolean;
  version: number;
  createdAtUtc: string;
  updatedAtUtc: string;
}

export interface CivilTimeSnapshot {
  timezone: string;
  localTime: string;
  weekday: string;
  daypart: string;
  season: string;
  offsetSeconds: number;
  isWeekend: boolean;
  isWorkday: boolean;
}

export interface CalendarEvent {
  id: string;
  name: string;
  localDate: string;
  kind: string;
  region?: string;
  source: string;
}

export interface TemporalSnapshot {
  version: string;
  nowUtc: string;
  userTime: CivilTimeSnapshot;
  characterTime: CivilTimeSnapshot;
  relationshipTime?:
    | RelationshipTimeContext
    | SnapshotField<RelationshipTimeContext>
    | null;
  schedule: { currentState?: string; busy: boolean };
  calendarEvents?: CalendarEvent[];
  signals: {
    quietHours: boolean;
  };
  policy: {
    mentionTime: string;
    allowProactive: boolean;
    maxTemporalMentions: number;
  };
  generatedAt: string;
}

export interface SnapshotField<T> {
  status?: "ready" | "unavailable" | "disabled" | "error" | string;
  value?: T;
  data?: T;
  source?: string;
  version?: string;
  error?: string;
}

export type RelationshipTimeSensitivity =
  | "conservative"
  | "balanced"
  | "expressive";
export type ReunionKind =
  | "global_return"
  | "relationship_reconnect"
  | "reply_to_recent_proactive"
  | string;
export type ReunionLevel =
  | "none"
  | "noticeable"
  | "long"
  | "extended"
  | "dormant"
  | string;
export type ReunionState =
  | "pending"
  | "claimed"
  | "handled"
  | "suppressed"
  | "expired"
  | string;

export interface RelationshipTimeSettings {
  characterId: string;
  enabled: boolean;
  reunionEnabled: boolean;
  sensitivity: RelationshipTimeSensitivity;
  allowMemoryRecall: boolean;
  allowRelationshipAge: boolean;
  allowReunionMention: boolean;
  allowProactiveReference: boolean;
  maxMentionSentences: number;
  updatedAt?: string;
}

export interface ReunionContext {
  episodeId: string;
  kind: ReunionKind;
  level: ReunionLevel;
  state: ReunionState;
  relationshipGapSeconds: number;
  globalGapSeconds: number;
  expectedGapSeconds: number;
  normalizedGap: number;
  claimedByInteractionId?: string;
  claimExpiresAt?: string;
  shouldExpress: boolean;
}

export interface RelationshipTimeContext {
  version: string;
  spaceId: string;
  characterId: string;
  nowUtc: string;
  firstInteractionAt?: string;
  globalLastCommittedAt?: string;
  relationshipLastCommittedAt?: string;
  lastSuccessfulExchangeAt?: string;
  lastAssistantContactAt?: string;
  globalGapSeconds: number;
  relationshipGapSeconds: number;
  expectedGapSeconds: number;
  gapDeviationScore: number;
  normalizedGap: number;
  relationshipAgeDays: number;
  interactionCount: number;
  sessionCount: number;
  reunion?: ReunionContext;
  continuityScore: number;
  reacclimationTurnsLeft: number;
  effectiveTension: number;
  storedTension: number;
  hasRecentAssistantContact: boolean;
  diagnostics?: string[];
}

export interface ReunionEpisode {
  id: string;
  spaceId: string;
  characterId: string;
  reunionKind: ReunionKind;
  reunionLevel: ReunionLevel;
  status: ReunionState;
  previousRelationshipInteractionAtUtc?: string;
  previousGlobalInteractionAtUtc?: string;
  detectedAtUtc: string;
  relationshipGapSeconds: number;
  globalGapSeconds: number;
  expectedGapSeconds: number;
  normalizedGap: number;
  deviationScore: number;
  continuityBefore: number;
  claimInteractionId?: string;
  claimExpiresAtUtc?: string;
  handledInteractionId?: string;
  handledAtUtc?: string;
  suppressionReason?: string;
  createdAtUtc?: string;
  updatedAtUtc?: string;
}

export interface RelationshipTimeDiagnostics {
  available?: boolean;
  enabled?: boolean;
  state?: RelationshipTimeContext;
  relationshipTime?:
    | RelationshipTimeContext
    | SnapshotField<RelationshipTimeContext>
    | null;
  episodes?: ReunionEpisode[];
  diagnostics?: string[];
  [key: string]: unknown;
}
