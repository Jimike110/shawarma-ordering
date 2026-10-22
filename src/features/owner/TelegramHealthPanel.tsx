import { useCallback, useEffect, useState } from 'react';
import { api, json } from '@/shared/api/client';
import { usePolling } from '@/shared/hooks/usePolling';
import { Notice } from '@/shared/ui/Feedback';
import { type Action } from '@/features/owner/OwnerForms';
import { OwnerLoading, RefreshStatus } from '@/features/owner/OwnerUi';

type Health = {
  configured: boolean;
  bot_username: string;
  pending: number;
  failed: number;
  oldest_pending_at: string | null;
  last_sent_at: string | null;
  paused_code: string;
  cooldown_until: string | null;
  error_code: string;
  last_error_at: string | null;
  update_mode?: 'webhook' | 'long_polling';
  api_ip_override?: boolean;
  last_poll_at?: string | null;
  poll_error_code?: string;
};

const moscowDate = (value: string) =>
  new Date(value).toLocaleString('ru-RU', { timeZone: 'Europe/Moscow' }) + ' МСК';

export function TelegramHealthPanel({ run, busy }: { run: Action; busy: boolean }) {
  const load = useCallback(
    (signal: AbortSignal) => api<Health>('/owner/telegram/health', { signal }),
    [],
  );
  const [visible, setVisible] = useState(document.visibilityState !== 'hidden');
  useEffect(() => {
    const changed = () => setVisible(document.visibilityState !== 'hidden');
    document.addEventListener('visibilitychange', changed);
    return () => document.removeEventListener('visibilitychange', changed);
  }, []);
  const q = usePolling(load, 60000, visible);
  const [retry, setRetry] = useState(false);
  const h = q.data;
  return (
    <section className="owner-section owner-telegram-health">
      <div className="owner-section-heading">
        <h2>Уведомления Telegram</h2>
        <small>Для всего бизнеса</small>
      </div>
      <RefreshStatus error={q.error} lastUpdated={q.lastUpdated} refresh={q.refresh} />
      {!h ? (
        q.loading && <OwnerLoading />
      ) : (
        <>
          <p>{h.configured ? '@' + h.bot_username : 'Интеграция не настроена или выключена.'}</p>
          {h.configured && h.update_mode === 'long_polling' && (
            <>
              <p>
                Команды бота: сервер получает обновления из Telegram.
                {h.last_poll_at
                  ? ' Последняя связь: ' + moscowDate(h.last_poll_at) + '.'
                  : ' Ожидаем подключения.'}
              </p>
              {(h.poll_error_code ||
                (h.last_poll_at && Date.now() - Date.parse(h.last_poll_at) > 75000)) && (
                <Notice>
                  Получение команд Telegram прервано. Сервер повторяет подключение; проверьте его
                  связь с Telegram.
                </Notice>
              )}
            </>
          )}
          {h.configured && h.api_ip_override && (
            <p className="fine-print">Используется временный сетевой маршрут к Telegram.</p>
          )}
          {h.paused_code && (
            <Notice>
              Отправка приостановлена:{' '}
              {h.paused_code === 'bot_changed'
                ? 'изменились реквизиты бота'
                : 'ошибка подключения бота'}
              . После исправления конфигурации проверьте подключение.
            </Notice>
          )}
          {h.cooldown_until && Date.parse(h.cooldown_until) > Date.now() && (
            <Notice>
              Telegram запросил паузу до {moscowDate(h.cooldown_until)}. Сообщения остаются в
              очереди.
            </Notice>
          )}
          <p>
            В очереди: <strong>{h.pending}</strong> · Не доставлено: <strong>{h.failed}</strong>
          </p>
          {h.oldest_pending_at && (
            <p>Самое раннее ожидающее сообщение: {moscowDate(h.oldest_pending_at)}.</p>
          )}
          <p>
            Последнее принято Telegram:{' '}
            {h.last_sent_at ? moscowDate(h.last_sent_at) : 'пока нет данных'}. Это не подтверждение
            прочтения.
          </p>
          {h.error_code && (
            <p>
              Последняя ошибка: {h.error_code}
              {h.last_error_at ? ' · ' + moscowDate(h.last_error_at) : ''}
            </p>
          )}
          <label className="check">
            <input
              type="checkbox"
              checked={retry}
              disabled={busy}
              onChange={(e) => setRetry(e.target.checked)}
            />{' '}
            Повторить актуальные сообщения с ошибкой после проверки
          </label>
          <p className="fine-print">
            При потере ответа Telegram повторная отправка иногда создаёт дубликат. Отключённые и
            просроченные подписки не восстанавливаются.
          </p>
          <button
            className="button secondary"
            disabled={busy || !h.configured}
            onClick={() => {
              if (
                !window.confirm(
                  retry
                    ? 'Проверить бота и повторить актуальные сообщения с ошибкой? Иногда возможны дубликаты.'
                    : 'Проверить бота и возобновить отправку?',
                )
              )
                return;
              void run(
                '/owner/telegram/recover',
                { method: 'POST', body: json({ retry_failed: retry }) },
                () => {
                  setRetry(false);
                  q.refresh();
                },
              );
            }}
          >
            Проверить подключение и возобновить
          </button>
        </>
      )}
    </section>
  );
}
