export interface HostCommandAddress {
  hostClientId: string;
  hostSessionId: string;
}

export function normalizeHostAddress(value: Record<string, unknown> | undefined): HostCommandAddress {
  const hostClientId = value?.hostClientId ?? value?.['host_client_id'] ?? '';
  const hostSessionId = value?.hostSessionId ?? value?.['host_session_id'] ?? '';
  return {
    hostClientId: typeof hostClientId === 'string' ? hostClientId : '',
    hostSessionId: typeof hostSessionId === 'string' ? hostSessionId : '',
  };
}

export interface LocalHostIdentity {
  hostClientId: string;
  hostSessionId?: string;
}

/**
 * 信封目标是否属于本机宿主；空值不视为目标筛选。
 * hostSessionId 只在本地身份明确提供时参与比较，避免未注册会话误判为错投。
 */
export function isHostCommandForLocal(
  address: HostCommandAddress,
  local: LocalHostIdentity,
): boolean {
  if (!local) {
    return true;
  }
  const clientId = local.hostClientId || '';
  if (clientId && address.hostClientId && address.hostClientId !== clientId) {
    return false;
  }
  const sessionId = local.hostSessionId || '';
  if (sessionId && address.hostSessionId && address.hostSessionId !== sessionId) {
    return false;
  }
  return true;
}
