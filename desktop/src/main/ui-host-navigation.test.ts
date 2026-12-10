import { beforeEach, expect, it, vi } from 'vitest';
import type { BrowserWindow } from 'electron';
import type { BusinessCoreClient } from './business-core-client';

const identityMock = vi.hoisted(() => vi.fn());
vi.mock('electron', () => ({
  Notification: class {},
  app: { getVersion: () => '26.2.0-beta.15', getLocale: () => 'zh-CN' },
  nativeTheme: { shouldUseDarkColors: false },
  dialog: { showMessageBox: vi.fn().mockResolvedValue({ response: 1 }) },
  shell: { openExternal: vi.fn() },
  BrowserWindow: class {},
}));
vi.mock('./device-mesh/local-agent-client', () => ({ getMeshIdentity: identityMock }));
vi.mock('./backend-session-client', () => ({ getBackendSessionClient: () => ({ invalidateSession: vi.fn() }) }));
import { UIHostSSE } from './ui-host-sse';

beforeEach(() => identityMock.mockReset());

function fixture() {
  const fetch = vi.fn().mockResolvedValue({ ok: true });
  const send = vi.fn();
  const win = { isDestroyed: () => false, webContents: { send } };
  const host = new UIHostSSE({
    businessCore: { fetch, fetchLocal: vi.fn() } as unknown as BusinessCoreClient,
    mainWindow: () => win as unknown as BrowserWindow,
  });
  const dispatchNavigate = (payload: Record<string, unknown>) =>
    (host as unknown as { parseAndDispatch(raw: string): void }).parseAndDispatch(
      'event: ui_navigate\ndata: ' + JSON.stringify({ requestId: payload.requestId ?? 'req-1', payload }),
    );
  return { fetch, send, dispatchNavigate };
}

it('ignores navigation addressed to another host and reports an ignored receipt', async () => {
  identityMock.mockResolvedValue({ deviceId: 'desktop-device' });
  const f = fixture();
  f.dispatchNavigate({ target: '/home', hostClientId: 'mobile-1', hostSessionId: 'session-mobile', requestId: 'req-other' });
  expect(f.send).not.toHaveBeenCalled();
  await vi.waitFor(() => expect(f.fetch).toHaveBeenCalledOnce());
  const [path, init] = f.fetch.mock.calls[0]!;
  expect(path).toContain('/api/devices/desktop-device/sessions/self/extensions/ui/navigation-response');
  expect(JSON.parse(init!.body as string)).toMatchObject({
    requestId: 'req-other',
    hostClientId: 'mobile-1',
    hostSessionId: 'session-mobile',
    error: 'ui_navigate_ignored: command targets another host',
  });
});

it('navigates and posts a target-side receipt when the envelope addresses this host', async () => {
  identityMock.mockResolvedValue({ deviceId: 'desktop-device' });
  const f = fixture();
  f.dispatchNavigate({ target: '/settings/general', hostClientId: 'electron-ui-host', requestId: 'req-local' });
  expect(f.send).toHaveBeenCalledWith('amitia:ui:navigate', '/settings/general');
  await vi.waitFor(() => expect(f.fetch).toHaveBeenCalledOnce());
  const body = JSON.parse(f.fetch.mock.calls[0]![1]!.body as string);
  expect(body).toMatchObject({ requestId: 'req-local', route: '/settings/general', hostClientId: 'electron-ui-host' });
  expect(body.error).toBeNull();
});
