const DISABLED_GLOBALS = ["fetch", "WebSocket", "EventSource", "navigator"];
const DISABLED_PROCESS_MEMBERS = ["getBuiltinModule", "binding", "_linkedBinding", "dlopen", "mainModule"];

function disableProperty(target: Record<string, unknown>, property: string): void {
  Object.defineProperty(target, property, {
    value: undefined,
    configurable: false,
    enumerable: false,
    writable: false,
  });
}

export function applyNetworkDisabledPolicy(): void {
  for (const property of DISABLED_GLOBALS) {
    disableProperty(globalThis as unknown as Record<string, unknown>, property);
  }
}

export function applyRestrictedBuiltinPolicy(): void {
  for (const property of DISABLED_PROCESS_MEMBERS) {
    disableProperty(process as unknown as Record<string, unknown>, property);
  }
}
