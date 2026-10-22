import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/shared/api/client';
import { TelegramHealthPanel } from '@/features/owner/TelegramHealthPanel';

vi.mock('@/shared/api/client', async (load) => ({
  ...(await load<typeof import('@/shared/api/client')>()),
  api: vi.fn(),
}));
const health = {
  configured: true,
  bot_username: 'FixtureBot',
  pending: 3,
  failed: 2,
  oldest_pending_at: '2026-10-19T00:00:00Z',
  last_sent_at: null,
  paused_code: 'delivery_401',
  cooldown_until: null,
  error_code: 'delivery_401',
  last_error_at: null,
};
afterEach(() => {
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

describe('owner Telegram recovery', () => {
  it('shows incoming connection failures separately from outgoing delivery', async () => {
    vi.mocked(api).mockResolvedValue({
      ...health,
      paused_code: '',
      error_code: '',
      update_mode: 'long_polling',
      api_ip_override: true,
      last_poll_at: null,
      poll_error_code: 'poll_unavailable',
    });
    render(<TelegramHealthPanel run={vi.fn()} busy={false} />);
    await screen.findByText(/Получение команд Telegram прервано/);
    expect(screen.getByText(/Используется временный сетевой маршрут/)).toBeInTheDocument();
    expect(screen.getByText(/Ожидаем подключения/)).toBeInTheDocument();
  });
  it('delegates one confirmed recovery with the original retry choice to owner reauthentication', async () => {
    vi.mocked(api).mockResolvedValue(health);
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    const run = vi.fn().mockResolvedValue(undefined);
    render(<TelegramHealthPanel run={run} busy={false} />);
    await screen.findByText('@FixtureBot');
    expect(screen.getByText(/Отправка приостановлена/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('checkbox'));
    await userEvent.click(
      screen.getByRole('button', { name: 'Проверить подключение и возобновить' }),
    );
    expect(run).toHaveBeenCalledTimes(1);
    expect(run).toHaveBeenCalledWith(
      '/owner/telegram/recover',
      { method: 'POST', body: '{"retry_failed":true}' },
      expect.any(Function),
    );
    expect(screen.getByRole('checkbox')).toBeChecked();
    await act(() => run.mock.calls[0][2]());
    expect(screen.getByRole('checkbox')).not.toBeChecked();
    await waitFor(() => expect(api).toHaveBeenCalledTimes(2));
  });
  it('does not submit a cancelled confirmation or enable an unconfigured integration', async () => {
    vi.mocked(api).mockResolvedValue(health);
    vi.spyOn(window, 'confirm').mockReturnValue(false);
    const run = vi.fn();
    const view = render(<TelegramHealthPanel run={run} busy={false} />);
    await screen.findByText('@FixtureBot');
    await userEvent.click(
      screen.getByRole('button', { name: 'Проверить подключение и возобновить' }),
    );
    expect(run).not.toHaveBeenCalled();
    view.unmount();
    vi.mocked(api).mockResolvedValue({ ...health, configured: false });
    render(<TelegramHealthPanel run={run} busy={false} />);
    await screen.findByText('Интеграция не настроена или выключена.');
    expect(
      screen.getByRole('button', { name: 'Проверить подключение и возобновить' }),
    ).toBeDisabled();
  });
});
