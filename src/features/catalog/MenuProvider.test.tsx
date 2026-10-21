import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { type ReactNode } from 'react';
import { api } from '@/shared/api/client';
import { MenuProvider, useMenu } from './MenuProvider';

vi.mock('@/shared/api/client', async (original) => ({
  ...(await original<typeof import('@/shared/api/client')>()),
  api: vi.fn(),
}));
afterEach(() => {
  vi.useRealTimers();
  vi.mocked(api).mockReset();
});
const wrapper = ({ children }: { children: ReactNode }) => (
  <MenuProvider endpoint="/stores/test/menu">{children}</MenuProvider>
);
const flush = async () => {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
};

it('uses metadata while unchanged and fetches products only when the revision changes', async () => {
  vi.useFakeTimers();
  const first = {
    menu_revision: '1',
    products: [{ id: 1, name: 'first' }],
    accepting_orders: true,
  };
  vi.mocked(api)
    .mockResolvedValueOnce(first)
    .mockResolvedValueOnce({ menu_revision: '1', accepting_orders: false })
    .mockResolvedValueOnce({ menu_revision: '2', accepting_orders: true })
    .mockResolvedValueOnce({
      ...first,
      menu_revision: '2',
      products: [{ id: 1, name: 'updated' }],
    });
  const hook = renderHook(useMenu, { wrapper });
  await flush();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(30000);
  });
  expect(hook.result.current.data?.products[0].name).toBe('first');
  expect(hook.result.current.data?.accepting_orders).toBe(false);
  await act(async () => {
    await vi.advanceTimersByTimeAsync(30000);
  });
  expect(hook.result.current.data?.products[0].name).toBe('updated');
  expect(vi.mocked(api).mock.calls.map(([path]) => path)).toEqual([
    '/stores/test/menu',
    '/stores/test/menu/state',
    '/stores/test/menu/state',
    '/stores/test/menu',
  ]);
});

it('refreshes scheduled intake without periodic native menu requests', async () => {
  vi.useFakeTimers();
  vi.mocked(api)
    .mockResolvedValueOnce({
      menu_revision: '1',
      products: [],
      next_intake_change: new Date(Date.now() + 10000).toISOString(),
    })
    .mockResolvedValue({ menu_revision: '1', accepting_orders: false, next_intake_change: null });
  renderHook(useMenu, {
    wrapper: ({ children }) => (
      <MenuProvider endpoint="/staff/stores/1/menu" interval={null}>
        {children}
      </MenuProvider>
    ),
  });
  await flush();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(10500);
  });
  expect(vi.mocked(api).mock.calls.map(([path]) => path)).toEqual([
    '/staff/stores/1/menu',
    '/staff/stores/1/menu/state',
  ]);
});

it('neutral receipt layout never loads a catalogue', async () => {
  renderHook(useMenu, {
    wrapper: ({ children }) => <MenuProvider endpoint={null}>{children}</MenuProvider>,
  });
  await flush();
  expect(api).not.toHaveBeenCalled();
});
