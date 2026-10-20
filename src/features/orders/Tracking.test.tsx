import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { api } from '@/shared/api/client';
import { type Order, type Settings } from '@/shared/api/types';
import { Tracking } from './Tracking';

vi.mock('@/shared/api/client', async (original) => ({
  ...(await original<typeof import('@/shared/api/client')>()),
  api: vi.fn(),
}));
vi.mock('@/features/telegram/telegram', () => ({
  telegramHeaders: async () => ({}),
  telegramApi: (...args: Parameters<typeof api>) => api(...args),
  resetTelegramSession: vi.fn(),
}));
// A different point may be selected in the surrounding customer layout.
vi.mock('@/features/catalog/MenuProvider', () => ({
  useMenu: () => ({
    data: { settings: { address: 'Другая точка', phone: '+7 (000) 000-00-02' } },
  }),
}));

const shop: Settings = {
  shop_name: 'Тестовая точка',
  address: 'Адрес заказа',
  city: 'Санкт-Петербург',
  phone: '+7 (000) 000-00-01',
  hours_note: '',
  map_url: '',
  opening_hours: [],
  paused: false,
  prep_minutes: 15,
  pause_message: '',
  schedule_enabled: false,
  demo_mode: true,
};
const order: Order = {
  number: 102,
  status: 'completed',
  total: 0,
  items: [],
  shop,
  store_id: 1,
  store_slug: 'ordered-point',
  created_at: '2026-10-18T09:00:00Z',
  updated_at: '2026-10-18T09:15:00Z',
  estimated_ready_at: '2026-10-18T09:15:00Z',
};
const token = 'a'.repeat(43);

function mount(telegram = false) {
  render(
    <MemoryRouter initialEntries={['/track#' + token]}>
      <Tracking {...(telegram ? { telegramHandle: token } : {})} />
    </MemoryRouter>,
  );
}

beforeEach(() => vi.mocked(api).mockReset());

describe('order pickup contact', () => {
  it.each([false, true])('shows the ordered point, including Telegram=%s', async (telegram) => {
    vi.mocked(api).mockResolvedValue(order);
    mount(telegram);
    const pickup = await screen.findByRole('region', { name: 'Точка получения заказа' });
    expect(within(pickup).getByText(shop.address)).toBeVisible();
    expect(within(pickup).getByRole('link', { name: shop.phone })).toHaveAttribute(
      'href',
      'tel:+70000000001',
    );
    expect(screen.queryByText('Другая точка')).not.toBeInTheDocument();
  });

  it('omits the call link when the ordered point has no phone', async () => {
    vi.mocked(api).mockResolvedValue({ ...order, shop: { ...shop, phone: '' } });
    mount();
    const pickup = await screen.findByRole('region', { name: 'Точка получения заказа' });
    expect(pickup.querySelector('a[href^="tel:"]')).toBeNull();
    expect(screen.queryByText('+7 (000) 000-00-02')).not.toBeInTheDocument();
  });

  it('never substitutes the selected point for a legacy receipt without shop details', async () => {
    vi.mocked(api).mockResolvedValue({ ...order, shop: undefined });
    mount();
    await screen.findByRole('heading', { name: 'ЗАКАЗ №102' });
    expect(screen.queryByRole('region', { name: 'Точка получения заказа' })).toBeNull();
    expect(screen.queryByText('Другая точка')).not.toBeInTheDocument();
    expect(document.querySelector('a[href^="tel:"]')).toBeNull();
  });
});
