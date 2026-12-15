export type ConversationRuntimePhase = "listening" | "thinking" | "speaking" | "completed" | "failed";

export interface ConversationRuntimeEventDetail {
  eventType: string;
  phase: ConversationRuntimePhase;
  conversationId?: string;
  characterId?: string;
  turnId?: string;
  error?: string;
  timestamp: string;
}

const CONVERSATION_RUNTIME_EVENT_NAME = "amitia:conversation:runtime-event";

function phaseToEventType(phase: ConversationRuntimePhase): string {
  return `conversation.turn.${phase}`;
}

export function emitConversationRuntimeEvent(
  phase: ConversationRuntimePhase,
  context: {
    conversationId?: string;
    characterId?: string;
    turnId?: string;
    error?: string;
  } = {},
): void {
  if (typeof window === "undefined") return;
  const detail: ConversationRuntimeEventDetail = {
    eventType: phaseToEventType(phase),
    phase,
    conversationId: context.conversationId?.trim() || undefined,
    characterId: context.characterId?.trim() || undefined,
    turnId: context.turnId?.trim() || undefined,
    error: context.error?.trim() || undefined,
    timestamp: new Date().toISOString(),
  };
  window.dispatchEvent(new CustomEvent<ConversationRuntimeEventDetail>(CONVERSATION_RUNTIME_EVENT_NAME, { detail }));
  const desktopApi = window.amitiaDesktop;
  if (desktopApi?.emitConversationEvent) {
    void desktopApi.emitConversationEvent(detail).catch((err) => {
      console.error("[conversation-runtime-events] desktop emit failed", err);
    });
  }
}

export function onConversationRuntimeEvent(
  listener: (detail: ConversationRuntimeEventDetail) => void,
): () => void {
  if (typeof window === "undefined") return () => {};
  const handler = (event: Event) => {
    const customEvent = event as CustomEvent<ConversationRuntimeEventDetail>;
    if (customEvent.detail) {
      listener(customEvent.detail);
    }
  };
  window.addEventListener(CONVERSATION_RUNTIME_EVENT_NAME, handler);
  return () => {
    window.removeEventListener(CONVERSATION_RUNTIME_EVENT_NAME, handler);
  };
}
