import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import {
  useNativeKitchen,
  nativeSyncAvailable,
  type NativeKitchenState,
} from '@/features/kitchen/nativeKitchen';

afterEach(() => {
  delete window.YashaKitchen;
});

it('deduplicates only a healthy, explicitly negotiated feed for the selected store', () => {
  const valid: NativeKitchenState = {
    monitoring: true,
    audio_ready: true,
    volume: 80,
    connection_ok: true,
    authenticated: true,
    error: '',
    sync_protocol: 1,
    store_id: 2,
    orders_revision: '4',
    menu_revision: '9',
  };
  expect(nativeSyncAvailable(valid, 2)).toBe(true);
  for (const change of [
    { sync_protocol: undefined },
    { store_id: 1 },
    { connection_ok: false },
    { monitoring: false },
    { authenticated: false },
    { revoked: true },
    { orders_revision: '' },
    { menu_revision: 'invalid' },
  ])
    expect(nativeSyncAvailable({ ...valid, ...change }, 2)).toBe(false);
});

it('starts automatically once the shared login is bound, without undoing a deliberate stop', () => {
  const postMessage = vi.fn();
  window.YashaKitchen = { postMessage };
  const hook = renderHook(() => useNativeKitchen());
  const state = (authenticated: boolean, monitoring: boolean) =>
    act(() => {
      window.YashaKitchen!.onmessage?.({
        data: JSON.stringify({ authenticated, monitoring, audio_ready: true }),
      } as MessageEvent<string>);
    });
  state(false, false);
  expect(
    postMessage.mock.calls.filter(([value]) => JSON.parse(value).action === 'start'),
  ).toHaveLength(0);
  state(true, false);
  state(true, true);
  state(true, false);
  expect(
    postMessage.mock.calls.filter(([value]) => JSON.parse(value).action === 'start'),
  ).toHaveLength(1);
  hook.unmount();
  renderHook(() => useNativeKitchen());
  state(true, false);
  expect(
    postMessage.mock.calls.filter(([value]) => JSON.parse(value).action === 'start'),
  ).toHaveLength(2);
});
