import { useCallback, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { api, errorMessage, json } from '@/shared/api/client';
import { usePolling } from '@/shared/hooks/usePolling';
import { useOwnerDraft, useOwnerWorkspace } from '@/features/owner/ownerContext';
import { Modal } from '@/features/owner/Modal';
import { Notice, Loading } from '@/shared/ui/Feedback';
import { Conversation } from './Conversation';
import { SupportComposer } from './SupportComposer';
import { supportStatuses, supportTopics, type SupportThread } from './types';
import { useSupportVisible } from './useSupportVisible';
import './support.css';

export function OwnerSupport() {
  const { selected } = useOwnerWorkspace();
  const [params, setParams] = useSearchParams();
  const threadId = params.get('thread') ?? '',
    status = params.get('status') ?? 'waiting',
    before = params.get('before') ?? '';
  const [dirty, setDirty] = useState(false),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false);
  const [erase, setErase] = useState(false),
    [password, setPassword] = useState('');
  useOwnerDraft(dirty);
  const visible = useSupportVisible();
  const load = useCallback(
    (signal: AbortSignal) => {
      const q = new URLSearchParams();
      if (selected) q.set('store_id', selected);
      if (status && status !== 'all') q.set('status', status);
      if (before) q.set('before', before);
      return api<SupportThread[]>('/owner/support?' + q, { signal });
    },
    [selected, status, before],
  );
  const inbox = usePolling(load, 30000, visible);
  const loadThread = useCallback(
    (signal: AbortSignal) =>
      api<SupportThread>('/owner/support/' + encodeURIComponent(threadId), { signal }),
    [threadId],
  );
  const conversation = usePolling(loadThread, 30000, !!threadId && visible);
  function change(key: string, value: string) {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    if (key === 'status') {
      next.delete('before');
      next.delete('thread');
    }
    setParams(next);
    setError('');
  }
  return (
    <>
      <div className="section-top">
        <div>
          <h1>Сообщения гостей</h1>
          <p className="muted">
            Обращения с сайта и Telegram-приложения. Ответы видны по личной ссылке, без
            автоматической рассылки.
          </p>
        </div>
      </div>
      <div className={'support-inbox' + (threadId ? ' support-inbox--selected' : '')}>
        <section className="panel">
          <label>
            Статус
            <select value={status} onChange={(e) => change('status', e.target.value)}>
              <option value="all">Все</option>
              {Object.entries(supportStatuses).map(([k, v]) => (
                <option key={k} value={k}>
                  {v}
                </option>
              ))}
            </select>
          </label>
          {inbox.error && (
            <Notice>
              {inbox.error}
              {inbox.data && ' Показан предыдущий список.'}
            </Notice>
          )}
          {!inbox.data && inbox.loading && <Loading />}
          {inbox.data?.length === 0 && <p>Обращений с такими условиями нет.</p>}
          <ul className="support-inbox-list">
            {inbox.data?.map((t) => (
              <li key={t.id}>
                <button
                  aria-pressed={threadId === String(t.id)}
                  onClick={() => change('thread', String(t.id))}
                >
                  <strong>
                    №{t.id} · {supportTopics[t.topic]}
                  </strong>
                  <span>{t.address || 'Общий вопрос'}</span>
                  <small>
                    {supportStatuses[t.status]} ·{' '}
                    {new Date(t.updated_at).toLocaleString('ru-RU', {
                      timeZone: 'Europe/Moscow',
                      dateStyle: 'short',
                      timeStyle: 'short',
                    })}
                  </small>
                </button>
              </li>
            ))}
          </ul>
          <div className="support-actions">
            <button className="button secondary" onClick={inbox.refresh}>
              Обновить
            </button>
            {inbox.data?.length === 50 && (
              <button
                className="button secondary"
                onClick={() => {
                  const next = new URLSearchParams(params);
                  next.set('before', String(inbox.data!.at(-1)!.id));
                  next.delete('thread');
                  setParams(next);
                }}
              >
                Раньше
              </button>
            )}
            {before && (
              <button className="text-link" onClick={() => change('before', '')}>
                К новым
              </button>
            )}
          </div>
        </section>
        <section className="panel support-thread" key={threadId || 'none'}>
          {threadId && (
            <button className="text-link support-inbox-back" onClick={() => change('thread', '')}>
              ← Все обращения
            </button>
          )}
          <h2>{threadId ? 'Переписка' : 'Выберите обращение'}</h2>
          {conversation.error && (
            <Notice>
              {conversation.error}
              {conversation.data && ' Показана последняя загруженная переписка.'}
            </Notice>
          )}
          {threadId && !conversation.data && conversation.loading && <Loading />}
          {threadId && conversation.data && (
            <>
              <Conversation thread={conversation.data} />
              <p className="fine-print">
                Не запрашивайте платёжные данные, сведения о здоровье или документы. Ответ здесь не
                меняет заказ.
              </p>
              <SupportComposer
                dirty={setDirty}
                label="Ответ гостю"
                send={async (body, key) => {
                  await api('/owner/support/' + threadId, {
                    method: 'POST',
                    body: json({ action: 'reply', body, request_key: key }),
                  });
                  conversation.refresh();
                  inbox.refresh();
                }}
              />
              <div className="support-actions">
                <button
                  className="button secondary"
                  disabled={busy || conversation.data.status === 'closed'}
                  onClick={async () => {
                    setBusy(true);
                    setError('');
                    try {
                      await api('/owner/support/' + threadId, {
                        method: 'POST',
                        body: json({ action: 'close' }),
                      });
                      conversation.refresh();
                      inbox.refresh();
                    } catch (e) {
                      setError(errorMessage(e));
                    } finally {
                      setBusy(false);
                    }
                  }}
                >
                  Завершить обращение
                </button>
                <button
                  className="text-link"
                  onClick={() => {
                    setErase(true);
                    setError('');
                  }}
                >
                  Удалить переписку
                </button>
              </div>
            </>
          )}
          {error && !erase && <Notice>{error}</Notice>}
        </section>
      </div>
      {erase && (
        <Modal
          title={'Удалить обращение №' + threadId + '?'}
          close={() => {
            setErase(false);
            setPassword('');
          }}
          busy={busy}
        >
          <p>
            Удалятся сообщения и доступ гостя. Заказ не изменится. Выполняйте по проверенному
            запросу гостя или утверждённому порядку оператора.
          </p>
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              if (busy) return;
              setBusy(true);
              setError('');
              const target = threadId;
              try {
                await api('/auth/reauthenticate', { method: 'POST', body: json({ password }) });
                setPassword('');
                await api('/owner/support/' + target, { method: 'DELETE' });
                setErase(false);
                setDirty(false);
                change('thread', '');
                inbox.refresh();
              } catch (e) {
                setPassword('');
                setError(errorMessage(e));
              } finally {
                setBusy(false);
              }
            }}
          >
            <label>
              Пароль владельца
              <input
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                maxLength={512}
              />
            </label>
            {error && <Notice>{error}</Notice>}
            <button className="button danger" disabled={busy}>
              Подтвердить удаление
            </button>
          </form>
        </Modal>
      )}
    </>
  );
}
