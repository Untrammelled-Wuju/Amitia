import type { Router } from "vue-router";
import { originalErrorMessage } from "../runtime/original-error";
import { navigateAndConfirm } from "./navigationCommand";

export const DEFAULT_NAVIGATION_ROUTE = "/chat";

export interface HostCommandAddress {
  hostClientId: string;
  hostSessionId: string;
}

export function normalizeHostAddress(value: Record<string, unknown> | undefined): HostCommandAddress {
  return {
    hostClientId: typeof value?.hostClientId === "string" ? value.hostClientId.trim() : "",
    hostSessionId: typeof value?.hostSessionId === "string" ? value.hostSessionId.trim() : "",
  };
}

export function isHostCommandForLocal(address: HostCommandAddress, localHost: HostCommandAddress): boolean {
  if (address.hostClientId && (!localHost.hostClientId || address.hostClientId !== localHost.hostClientId)) return false;
  if (address.hostSessionId && (!localHost.hostSessionId || address.hostSessionId !== localHost.hostSessionId)) return false;
  return true;
}

export interface NavigationJournalEntry {
  requestId: string;
  target: string;
  fromRoute: string;
  attemptedAt: number;
  route: string;
  revision: number;
  restoredRoute: string;
  error: string;
}

function createJournalEntry(requestId: string, target: string, fromRoute: string): NavigationJournalEntry {
  return {
    requestId,
    target,
    fromRoute,
    attemptedAt: Date.now(),
    route: "",
    revision: 0,
    restoredRoute: "",
    error: "",
  };
}

export class UINavigationJournal {
  private readonly history: NavigationJournalEntry[] = [];

  constructor(private readonly router: Router) {}

  begin(requestId: string, target: string): NavigationJournalEntry {
    return createJournalEntry(requestId, target, this.currentRoute());
  }

  commit(entry: NavigationJournalEntry, route: string, revision: number): NavigationJournalEntry {
    entry.route = route;
    entry.revision = revision;
    this.history.push(entry);
    return entry;
  }

  async rollback(entry: NavigationJournalEntry, revision: number): Promise<string> {
    const fallback = entry.fromRoute || DEFAULT_NAVIGATION_ROUTE;
    entry.restoredRoute = fallback;
    entry.revision = revision;
    if (this.currentRoute() !== fallback) await this.router.push(fallback);
    this.history.push(entry);
    return this.currentRoute() || fallback;
  }

  last(): NavigationJournalEntry | null {
    return this.history.at(-1) ?? null;
  }

  entries(): NavigationJournalEntry[] {
    return [...this.history];
  }

  private currentRoute(): string {
    return this.router.currentRoute.value.fullPath || DEFAULT_NAVIGATION_ROUTE;
  }
}

export interface TargetedNavigationRequest {
  requestId: string;
  target: string;
  address: HostCommandAddress;
  localHost: HostCommandAddress;
  revision: number;
}

export type TargetedNavigationResult =
  | { status: "ignored"; reason: "other_host"; route: string; revision: number; entry: null }
  | { status: "navigated"; route: string; revision: number; entry: NavigationJournalEntry }
  | { status: "failed"; error: string; route: string; restoredRoute: string; revision: number; entry: NavigationJournalEntry };

export async function performTargetedNavigation(
  router: Router,
  request: TargetedNavigationRequest,
  journal: UINavigationJournal = new UINavigationJournal(router),
  navigate: typeof navigateAndConfirm = navigateAndConfirm,
): Promise<TargetedNavigationResult> {
  if (!isHostCommandForLocal(request.address, request.localHost)) {
    return { status: "ignored", reason: "other_host", route: "", revision: request.revision, entry: null };
  }
  const entry = journal.begin(request.requestId, request.target);
  try {
    const route = await navigate(router, request.target);
    journal.commit(entry, route, request.revision);
    return { status: "navigated", route, revision: request.revision, entry };
  } catch (error) {
    const message = originalErrorMessage(error);
    entry.error = message;
    const restoredRoute = await journal.rollback(entry, request.revision);
    return { status: "failed", error: message, route: restoredRoute, restoredRoute, revision: request.revision, entry };
  }
}
