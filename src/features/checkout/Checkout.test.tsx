import { beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { api } from '@/shared/api/client';
import { type Menu } from '@/shared/api/types';
import { type Attempt, persist } from './checkoutAttempt';
import { Checkout } from './Checkout';

const state = vi.hoisted(() => ({ telegram: false, clear: vi.fn() }));
vi.mock('@/shared/api/client', async (original) => ({
  ...(await original<typeof import('@/shared/api/client')>()),
  api: vi.fn(),
}));
vi.mock('@/features/cart/cart', async (original) => ({
  ...(await original<typeof import('@/features/cart/cart')>()),
  useCart: () => ({
    lines: [{ product_id: 1, quantity: 1 }],
    clear: state.clear,
    setQuantity: vi.fn(),
  }),
}));
vi.mock('@/features/catalog/MenuProvider', () => ({
  useMenu: () => ({ data: menu, refresh: vi.fn() }),
  useShopPath: () => '/s/test-store',
}));
vi.mock('@/shared/hooks/usePolling', () => ({
  usePolling: () => ({
    data: { id: 7, policy: 'Published policy', consent: 'Optional consent' },
    refresh: vi.fn(),
  }),
}));
vi.mock('@/features/telegram/telegram', () => ({
  inTelegramEntry: () => state.telegram,
  telegramClosingConfirmation: vi.fn(),
  telegramApp: () => undefined,
  telegramHeaders: vi.fn(),
  telegramApi: vi.fn(),
  requestTelegramMessages: vi.fn(),
  invalidateTelegramSession: vi.fn(),
}));

const menu: Menu = {
  products: [
    {
      id: 1,
      name: 'Тестовая шаверма',
      price: 330,
      available: true,
      options: [],
      description: '',
      image: '/images/placeholder.svg',
      weight: '',
      category: 'Шаверма',
      sort_order: 1,
      ingredients: '',
      allergens: '',
    },
  ],
  settings: {
    shop_name: 'Тестовая точка',
    address: 'Тестовый адрес',
    city: '',
    phone: '',
    map_url: '',
    hours_note: '',
    opening_hours: [],
    schedule_enabled: false,
    demo_mode: false,
    paused: false,
    prep_minutes: 10,
    pause_message: '',
  },
  accepting_orders: true,
  intake_message: '',
  estimated_minutes: 10,
};
function mount() {
  render(
    <MemoryRouter>
      <Checkout />
    </MemoryRouter>,
  );
}
function submit() {
  fireEvent.click(screen.getByRole('button', { name: /Заказать ·|Повторить отправку ·/ }));
}
function payload() {
  return JSON.parse(vi.mocked(api).mock.calls[0][1]!.body as string);
}

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
  vi.clearAllMocks();
  state.telegram = false;
  vi.mocked(api).mockResolvedValue({
    token: 'x'.repeat(43),
    number: 103,
    created_at: '2026-10-20T12:00:00Z',
  });
});

it.each([false, true])(
  'orders by number without asking for a name, Telegram=%s',
  async (telegram) => {
    state.telegram = telegram;
    mount();
    expect(screen.queryByLabelText(/Ваше имя/)).not.toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: /Даю отдельное/ })).not.toBeChecked();
    submit();
    await waitFor(() => expect(api).toHaveBeenCalledOnce());
    expect(payload().name).toBe('');
    expect(payload().note).toBe('');
    expect(payload().privacy.accepted).toBe(false);
  },
);

it('keeps an unconsented preparation comment visible and requires separate consent', async () => {
  mount();
  fireEvent.change(screen.getByLabelText(/Комментарий к заказу/), {
    target: { value: 'Без лука' },
  });
  submit();
  expect(api).not.toHaveBeenCalled();
  expect(
    screen.getByText('Для комментария отметьте отдельное согласие или оставьте его пустым.'),
  ).toBeVisible();
  expect(screen.getByLabelText(/Комментарий к заказу/)).toHaveValue('Без лука');
  fireEvent.click(screen.getByRole('checkbox', { name: /Даю отдельное/ }));
  submit();
  await waitFor(() => expect(api).toHaveBeenCalledOnce());
  expect(payload().name).toBe('');
  expect(payload().note).toBe('Без лука');
  expect(payload().privacy).toEqual({ notice_version: 7, consent_version: 7, accepted: true });
});

it('retries a pre-existing named checkout without changing its frozen payload', async () => {
  const attempt: Attempt = {
    key: 'a'.repeat(48),
    payload: {
      store_id: 1,
      name: 'Сохранённый гость',
      note: 'Без лука',
      items: [{ product_id: 1, quantity: 1, expected_price: 330 }],
      privacy: { notice_version: 7, consent_version: 7, accepted: true },
    },
  };
  persist(attempt, 1);
  mount();
  expect(screen.queryByLabelText(/Ваше имя/)).not.toBeInTheDocument();
  expect(screen.getByLabelText(/Комментарий к заказу/)).toBeDisabled();
  submit();
  await waitFor(() => expect(api).toHaveBeenCalledOnce());
  expect(payload()).toEqual({ ...attempt.payload, request_key: attempt.key });
});
