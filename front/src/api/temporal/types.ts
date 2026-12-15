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
