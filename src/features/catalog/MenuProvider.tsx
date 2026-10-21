import { createContext, useCallback, useContext, useEffect, useRef, type ReactNode } from 'react';
import { api } from '@/shared/api/client';
import { usePolling } from '@/shared/hooks/usePolling';
import { type Menu } from '@/shared/api/types';

const MenuContext = createContext<ReturnType<typeof usePolling<Menu>> | null>(null);

export function FrozenMenuProvider({ children, menu }: { children: ReactNode; menu: Menu }) {
  const current = useMenu();
  return <MenuContext.Provider value={{ ...current, data: menu }}>{children}</MenuContext.Provider>;
}

export function MenuProvider({
  children,
  endpoint = '/menu',
  interval = 30000,
}: {
  children: ReactNode;
  endpoint?: string | null;
  interval?: number | null;
}) {
  const cached = useRef<{ endpoint: string; menu: Menu } | null>(null);
  const load = useCallback(
    async (signal: AbortSignal) => {
      const path = endpoint ?? '/menu';
      const previous = cached.current?.endpoint === path ? cached.current.menu : null;
      if (previous?.menu_revision) {
        const state = await api<Omit<Menu, 'products'>>(path + '/state', { signal });
        if (state.menu_revision === previous.menu_revision) {
          const menu = { ...previous, ...state };
          if (!signal.aborted) cached.current = { endpoint: path, menu };
          return menu;
        }
      }
      const menu = await api<Menu>(path, { signal });
      if (!signal.aborted) cached.current = { endpoint: path, menu };
      return menu;
    },
    [endpoint],
  );
  const value = usePolling(load, interval, endpoint !== null, undefined, {
    retryInterval: endpoint?.startsWith('/staff/') ? 5000 : undefined,
  });
  useEffect(() => {
    const next = value.data?.next_intake_change;
    if (!next || endpoint === null) return;
    const delay = Date.parse(next) - Date.now() + 250;
    if (!Number.isFinite(delay)) return;
    const timer = setTimeout(value.refresh, Math.max(250, Math.min(delay, 2147483647)));
    return () => clearTimeout(timer);
  }, [value.data?.next_intake_change, value.refresh, endpoint]);
  return <MenuContext.Provider value={value}>{children}</MenuContext.Provider>;
}

export function useShopPath() {
  const { data } = useMenu();
  return data?.store ? '/s/' + data.store.slug : '';
}

export function useMenu() {
  const value = useContext(MenuContext);
  if (!value) throw new Error('MenuProvider is missing');
  return value;
}
