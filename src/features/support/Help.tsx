import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { Link, useBeforeUnload, useBlocker, useLocation, useNavigate } from 'react-router-dom';
import { api, ApiError, errorMessage, json } from '@/shared/api/client';
import { randomKey as newRequestKey } from '@/shared/lib/requestKey';
import { usePolling } from '@/shared/hooks/usePolling';
import { Notice, Loading } from '@/shared/ui/Feedback';
import { preferredPickup, usePickupStores } from '@/features/locations/PickupStoresProvider';
import { Faq } from './Faq';
import { Conversation } from './Conversation';
import { SupportComposer } from './SupportComposer';
import { useSupportVisible } from './useSupportVisible';
import {
  forgetSupportLink,
  newSupportToken,
  saveSupportLink,
  supportLinks,
  validSupportToken,
} from './supportAccess';
import { supportTopics, type SupportConfig, type SupportThread } from './types';
import './support.css';

export function Help() {
  const location = useLocation(),
    navigate = useNavigate(),
    stores = usePickupStores();
  const token = validSupportToken(location.hash.slice(1)) ? location.hash.slice(1) : '';
  const [config, setConfig] = useState<SupportConfig | null>(null),
    [error, setError] = useState('');
  const [links, setLinks] = useState(supportLinks),
    [body, setBody] = useState(''),
    [topic, setTopic] = useState('order');
  const [store, setStore] = useState(() => String(preferredPickup(stores.data ?? [])?.id ?? ''));
  const storeInitialized = useRef(false);
  useEffect(() => {
    if (storeInitialized.current || !stores.data) return;
    storeInitialized.current = true;
    const requested = Number(new URLSearchParams(location.search).get('store_id'));
    const picked = stores.data.find((s) => s.id === requested) ?? preferredPickup(stores.data);
    setStore(picked ? String(picked.id) : '');
  }, [stores.data, location.search]);
  const [accepted, setAccepted] = useState(false),
    [busy, setBusy] = useState(false),
    [copied, setCopied] = useState(false);
  const [replyDirty, setReplyDirty] = useState(false);
  const [attempt, setAttempt] = useState<{ token: string; payload: object } | null>(null);
  const submitting = useRef(false);
  const allowNavigation = useRef(false);
  const blocker = useBlocker(() => !!(body || replyDirty || attempt) && !allowNavigation.current);
  useEffect(() => {
    if (blocker.state !== 'blocked') return;
    if (window.confirm('Есть неотправленное сообщение. Перейти без него?')) blocker.proceed();
    else blocker.reset();
  }, [blocker]);
  useEffect(() => {
    setBody('');
    setReplyDirty(false);
    setAttempt(null);
    setError('');
    setCopied(false);
    document.title = 'Помощь · Заказ с собой';
  }, [location.key]);
  function navigateSaved(to: string) {
    allowNavigation.current = true;
    navigate(to);
    allowNavigation.current = false;
  }
  const visible = useSupportVisible();
  useBeforeUnload(
    useCallback(
      (e) => {
        if (body || replyDirty || attempt) e.preventDefault();
      },
      [body, replyDirty, attempt],
    ),
  );
  useEffect(() => {
    const c = new AbortController();
    void api<SupportConfig>('/support/config', { signal: c.signal, credentials: 'omit' })
      .then(setConfig)
      .catch((e) => {
        if (!c.signal.aborted) setError(errorMessage(e));
      });
    return () => c.abort();
  }, []);
  const load = useCallback(
    (signal: AbortSignal) =>
      api<SupportThread>('/support/thread', {
        signal,
        credentials: 'omit',
        headers: { Authorization: 'Bearer ' + token },
      }),
    [token],
  );
  const q = usePolling(load, 30000, !!token && visible);
  async function create(e: FormEvent) {
    e.preventDefault();
    if (submitting.current || !config) return;
    const current = attempt ?? {
      token: newSupportToken(),
      payload: {
        store_id: Number(store),
        topic,
        body,
        accepted,
        consent_version: config.consent_version,
        request_key: newRequestKey(),
      },
    };
    submitting.current = true;
    setAttempt(current);
    setBusy(true);
    setError('');
    // Save only the private access key, never the message or consent fields.
    saveSupportLink(current.token);
    setLinks(supportLinks());
    try {
      await api<SupportThread>('/support/threads', {
        method: 'POST',
        credentials: 'omit',
        headers: { Authorization: 'Bearer ' + current.token },
        body: json(current.payload),
      });
      setBody('');
      setAttempt(null);
      setAccepted(false);
      navigateSaved('/help#' + current.token);
    } catch (e) {
      setError(errorMessage(e));
      if (e instanceof ApiError && [400, 409].includes(e.status)) {
        setAttempt(null);
        setAccepted(false);
        void api<SupportConfig>('/support/config', { credentials: 'omit' })
          .then(setConfig)
          .catch(() => {});
      }
    } finally {
      submitting.current = false;
      setBusy(false);
    }
  }
  function leave(to: string) {
    navigate(to);
  }
  return (
    <main className="container support-page">
      <Link className="back-link" to="/">
        ← В меню
      </Link>
      <h1>Помощь</h1>
      {!token && (
        <section className="panel">
          <h2>Частые вопросы</h2>
          <Faq />
        </section>
      )}
      <section className="panel support-thread" aria-labelledby="support-heading">
        <h2 id="support-heading">{token ? 'Ваше обращение' : 'Написать владельцу'}</h2>
        <p>
          Здесь отвечает владелец. Это не онлайн-чат: время ответа не гарантируется. Для срочного
          изменения заказа свяжитесь с точкой.
        </p>
        {token ? (
          <div key={token}>
            {q.error && (
              <Notice>
                {q.error} {q.data && 'Показана последняя загруженная переписка.'}
              </Notice>
            )}
            {!q.data ? (
              q.loading ? (
                <Loading />
              ) : (
                <button className="button secondary" onClick={q.refresh}>
                  Повторить
                </button>
              )
            ) : (
              <>
                <Conversation thread={q.data} />
                <SupportComposer
                  dirty={setReplyDirty}
                  send={async (body, key) => {
                    await api('/support/messages', {
                      method: 'POST',
                      credentials: 'omit',
                      headers: { Authorization: 'Bearer ' + token },
                      body: json({ body, request_key: key }),
                    });
                    q.refresh();
                  }}
                />
                <p className="fine-print">
                  Не отправляйте сведения о здоровье, банковские данные или данные других людей.
                  Ответы проверяйте здесь — автоматических уведомлений нет.
                </p>
                <details>
                  <summary>Ваши данные и личная ссылка</summary>
                  <p>
                    Доступ даёт эта ссылка. Не пересылайте её другим. Она сохраняется только в этом
                    браузере; текст сообщений в браузерном хранилище не сохраняется.
                  </p>
                  <button
                    className="button secondary"
                    onClick={() => {
                      void navigator.clipboard
                        .writeText(window.location.href)
                        .then(() => setCopied(true))
                        .catch(() => setError('Скопируйте адрес страницы из строки браузера.'));
                    }}
                  >
                    {copied ? 'Ссылка скопирована' : 'Скопировать ссылку'}
                  </button>
                  <button
                    className="button secondary"
                    onClick={() => {
                      const url = URL.createObjectURL(
                        new Blob([json(q.data)], { type: 'application/json' }),
                      );
                      const a = document.createElement('a');
                      a.href = url;
                      a.download = 'support-' + q.data!.id + '.json';
                      a.click();
                      setTimeout(() => URL.revokeObjectURL(url), 1000);
                    }}
                  >
                    Скачать переписку
                  </button>
                  <button
                    className="button danger"
                    disabled={busy}
                    onClick={async () => {
                      if (
                        !window.confirm(
                          'Удалить текст переписки и закрыть доступ? Это не отменит заказ.',
                        )
                      )
                        return;
                      setBusy(true);
                      setError('');
                      try {
                        await api('/support/thread', {
                          method: 'DELETE',
                          credentials: 'omit',
                          headers: { Authorization: 'Bearer ' + token },
                        });
                        forgetSupportLink(token);
                        setLinks(supportLinks());
                        setReplyDirty(false);
                        navigateSaved('/help');
                      } catch (e) {
                        setError(errorMessage(e));
                      } finally {
                        setBusy(false);
                      }
                    }}
                  >
                    Удалить переписку
                  </button>
                </details>
              </>
            )}
            {error && <Notice>{error}</Notice>}
            <button className="text-link" onClick={() => leave('/help')}>
              FAQ и новое обращение
            </button>
          </div>
        ) : (
          <>
            {!config ? (
              error ? (
                <Notice>{error}</Notice>
              ) : (
                <Loading />
              )
            ) : !config.ready ? (
              <p>Приём сообщений пока не подключён. FAQ и оформление заказа доступны.</p>
            ) : (
              <form onSubmit={(e) => void create(e)}>
                <fieldset disabled={busy || !!attempt} className="support-fields">
                  <label>
                    Точка
                    <select value={store} onChange={(e) => setStore(e.target.value)}>
                      <option value="">Общий вопрос</option>
                      {stores.data?.map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.settings.address || s.settings.shop_name}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    Тема
                    <select value={topic} onChange={(e) => setTopic(e.target.value)}>
                      {Object.entries(supportTopics).map(([k, v]) => (
                        <option key={k} value={k}>
                          {v}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    Сообщение
                    <textarea
                      required
                      maxLength={2000}
                      rows={5}
                      value={body}
                      onChange={(e) => setBody(e.target.value)}
                    />
                  </label>
                  <p className="fine-print">
                    Не указывайте сведения о здоровье, платёжные данные или чужие персональные
                    данные. Имя и телефон не нужны. Переписка доступна 30 дней с создания.
                  </p>
                  <label className="support-consent">
                    <input
                      type="checkbox"
                      checked={accepted}
                      onChange={(e) => setAccepted(e.target.checked)}
                      required
                    />
                    <span>
                      Даю отдельное согласие на обработку обращения. Заказывать и читать FAQ можно
                      без него.
                    </span>
                  </label>
                  <details>
                    <summary>
                      Согласие на обработку обращения · версия №{config.consent_version}
                    </summary>
                    <article className="privacy-document">{config.consent}</article>
                  </details>
                </fieldset>
                {error && (
                  <Notice>
                    {error}
                    {attempt &&
                      ' Сообщение сохранено в этой вкладке. Повторите отправку с теми же данными.'}
                  </Notice>
                )}
                <button
                  className="button"
                  disabled={busy || (!attempt && (!accepted || !body.trim()))}
                >
                  {busy ? 'Отправляем…' : attempt ? 'Повторить отправку' : 'Отправить обращение'}
                </button>
              </form>
            )}
            {!!links.length && (
              <details>
                <summary>Мои обращения в этом браузере</summary>
                <ul>
                  {links.map((t, i) => (
                    <li key={t}>
                      <button className="text-link" onClick={() => leave('/help#' + t)}>
                        Обращение {links.length - i}
                      </button>
                    </li>
                  ))}
                </ul>
              </details>
            )}
          </>
        )}
      </section>
    </main>
  );
}
