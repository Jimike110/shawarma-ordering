import { useEffect, useRef, useState } from 'react';

export interface NativeKitchenState {
  monitoring: boolean;
  audio_ready: boolean;
  volume: number;
  connection_ok: boolean;
  authenticated: boolean;
  revoked?: boolean;
  error: string;
  sync_protocol?: number;
  store_id?: number;
  orders_revision?: string;
  menu_revision?: string;
}

export function nativeSyncAvailable(state: NativeKitchenState, storeId: number) {
  return (
    state.sync_protocol === 1 &&
    state.store_id === storeId &&
    state.monitoring &&
    state.authenticated &&
    state.connection_ok &&
    !state.revoked &&
    typeof state.orders_revision === 'string' &&
    /^\d+$/.test(state.orders_revision) &&
    typeof state.menu_revision === 'string' &&
    /^\d+$/.test(state.menu_revision)
  );
}

declare global {
  interface Window {
    YashaKitchen?: {
      postMessage(message: string): void;
      onmessage?: (event: MessageEvent<string>) => void;
    };
  }
}

// The Android app exposes this message-only bridge solely on its pinned HTTPS
// origin. It never sends cookies or native credentials into JavaScript.
export const isNativeKitchen = () => !!window.YashaKitchen?.postMessage;

export function nativeKitchenAction(
  action: 'state' | 'start' | 'stop' | 'test' | 'settings' | 'logout' | 'session-changed',
) {
  window.YashaKitchen?.postMessage(JSON.stringify({ action }));
}

export function useNativeKitchen() {
  const native = isNativeKitchen();
  const started = useRef(false);
  const [state, setState] = useState<NativeKitchenState>({
    monitoring: false,
    audio_ready: false,
    volume: 0,
    connection_ok: false,
    authenticated: false,
    error: '',
  });
  useEffect(() => {
    const bridge = window.YashaKitchen;
    if (!bridge) return;
    bridge.onmessage = (event) => {
      try {
        const next = JSON.parse(event.data);
        if (next.revoked === true) window.dispatchEvent(new Event('staff-session-expired'));
        if (typeof next.monitoring === 'boolean' && typeof next.authenticated === 'boolean') {
          setState(next);
          // Start once when the restricted store credential is ready, including
          // older APKs that finish binding after the login response. A deliberate
          // stop later in this visit must stay stopped.
          if (next.authenticated && !next.revoked && !started.current) {
            started.current = true;
            if (!next.monitoring) nativeKitchenAction('start');
          }
        }
      } catch {
        /* Keep the last valid native health state. */
      }
    };
    const read = () => {
      if (document.visibilityState !== 'hidden') nativeKitchenAction('state');
    };
    read();
    const timer = setInterval(read, 3000);
    document.addEventListener('visibilitychange', read);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', read);
      bridge.onmessage = undefined;
    };
  }, []);
  return { native, state };
}
