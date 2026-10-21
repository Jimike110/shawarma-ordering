import { useOwnerWorkspace } from '@/features/owner/ownerContext';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { ArrowRight, Plus } from 'lucide-react';
import { api, ApiError, errorMessage, json } from '@/shared/api/client';
import { Notice } from '@/shared/ui/Feedback';
import { ActionMenu } from '@/features/owner/OwnerUi';
import { type Store } from '@/shared/api/types';
import { AnalyticsPanel } from '@/features/analytics/AnalyticsPanel';
import { ActivityPanel } from '@/features/analytics/ActivityPanel';
import { HistoryPanel } from '@/features/analytics/HistoryPanel';
import { TodaySummary } from '@/features/analytics/TodaySummary';
import { NewStore, StoreLifecycle, type Action } from '@/features/owner/OwnerForms';
import { Modal } from '@/features/owner/Modal';
import { KitchenAccessPanel } from '@/features/devices/KitchenAccess';
import { TelegramHealthPanel } from '@/features/owner/TelegramHealthPanel';
import { StoreRow, Attention, SearchField, Empty, Subnav } from '@/features/owner/OwnerViews';

export function Owner({
  section = 'overview',
}: {
  section?: 'overview' | 'stores' | 'staff' | 'analytics';
}) {
  const { stores, visible, selected, href, refresh, selectStore } = useOwnerWorkspace();
  const [params, setParams] = useSearchParams();
  const [error, setError] = useState(''),
    [message, setMessage] = useState(''),
    [busy, setBusy] = useState(false);
  const running = useRef(false);
  type Pending = { path: string; options: RequestInit; done?: (r: any) => void };
  const [pending, setPending] = useState<Pending | null>(null),
    [confirm, setConfirm] = useState('');
  const [creating, setCreating] = useState(false);
  const [lifecycle, setLifecycle] = useState<{ store: Store; kind: 'stop' | 'archive' } | null>(
    null,
  );
  const search = params.get('q') ?? '',
    filter = params.get('filter') ?? (selected && visible[0]?.archived ? 'archive' : 'active');
  function query(key: string, value: string, replace = false) {
    const p = new URLSearchParams(params);
    if (value) p.set(key, value);
    else p.delete(key);
    p.delete('before');
    setParams(p, { replace });
  }
  const setSearch = (v: string) => query('q', v, true),
    setFilter = (v: string) => query('filter', v);
  useEffect(() => {
    setError('');
    setMessage('');
  }, [section]);
  function completed(result: any, done?: Pending['done']) {
    done?.(result);
    refresh();
    setMessage('Изменения сохранены.');
  }
  const run: Action = async (path, options, done) => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError('');
    setMessage('');
    try {
      completed(await api(path, options), done);
    } catch (e) {
      if (e instanceof ApiError && e.code === 'reauthentication_required') {
        setConfirm('');
        setPending({ path, options, done });
      } else setError(errorMessage(e));
    } finally {
      running.current = false;
      setBusy(false);
    }
  };
  async function reauth(e: FormEvent) {
    e.preventDefault();
    if (!pending || running.current) return;
    running.current = true;
    setBusy(true);
    setError('');
    try {
      await api('/auth/reauthenticate', { method: 'POST', body: json({ password: confirm }) });
      const action = pending;
      setConfirm('');
      setPending(null);
      completed(await api(action.path, action.options), action.done);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      running.current = false;
      setBusy(false);
    }
  }
  const active = visible.filter((s) => !s.archived),
    term = search.toLocaleLowerCase('ru').trim();
  const storeRows = visible.filter(
    (s) =>
      (filter === 'archive' ? s.archived : !s.archived) &&
      (filter !== 'open' || s.accepting_orders) &&
      (filter !== 'closed' || !s.accepting_orders) &&
      (filter !== 'draft' || !s.published) &&
      (!term ||
        (s.settings.shop_name + ' ' + s.settings.address).toLocaleLowerCase('ru').includes(term)),
  );
  const storeActions = (s: Store) => (
    <ActionMenu label="Действия">
      {!s.archived ? (
        <>
          <Link to={'/s/' + s.slug} target="_blank" rel="noreferrer">
            Страница для гостей ↗
          </Link>
          <Link to={'/staff/stores/' + s.id}>Стоп-лист и настройки</Link>
          <button
            disabled={busy}
            onClick={() => {
              if (
                window.confirm(
                  (s.published ? 'Скрыть' : 'Опубликовать') +
                    ' точку «' +
                    s.settings.address +
                    '»?',
                )
              )
                void run('/owner/stores/' + s.id, {
                  method: 'PATCH',
                  body: json({ published: !s.published }),
                });
            }}
          >
            {s.published ? 'Скрыть из списка' : 'Опубликовать'}
          </button>
          <button
            disabled={busy}
            onClick={() =>
              s.owner_stopped
                ? void run('/owner/stores/' + s.id, {
                    method: 'PATCH',
                    body: json({ owner_stopped: false, reason: '' }),
                  })
                : setLifecycle({ store: s, kind: 'stop' })
            }
          >
            {s.owner_stopped ? 'Снять стоп' : 'Остановить приём'}
          </button>
          <button
            className="owner-danger"
            disabled={busy}
            onClick={() => setLifecycle({ store: s, kind: 'archive' })}
          >
            В архив
          </button>
        </>
      ) : (
        <button
          disabled={busy}
          onClick={() =>
            void run('/owner/stores/' + s.id, {
              method: 'PATCH',
              body: json({ archived: false }),
            })
          }
        >
          Вернуть в черновики
        </button>
      )}
    </ActionMenu>
  );
  return (
    <div className="owner-page">
      <div className="owner-page-heading">
        <div>
          <h1>
            {section === 'overview'
              ? 'Управление бизнесом'
              : section === 'stores'
                ? 'Точки'
                : section === 'staff'
                  ? 'Доступ'
                  : 'Аналитика'}
          </h1>
          <p>
            {section === 'overview'
              ? 'Состояние точек и заказы прямо сейчас'
              : section === 'stores'
                ? 'Приём заказов, меню и доступность точек'
                : section === 'staff'
                  ? 'Общие логины точек и подтверждённые устройства'
                  : 'Результаты, история заказов и действия кухни'}
          </p>
        </div>
        {section === 'stores' && (
          <button className="button small" onClick={() => setCreating(true)}>
            <Plus size={17} />
            Добавить точку
          </button>
        )}
      </div>
      {error && !pending && <Notice>{error}</Notice>}
      {message && (
        <p className="owner-success" role="status">
          {message}
        </p>
      )}
      {section === 'overview' && (
        <>
          <Attention stores={active} />
          <KitchenAccessPanel overview />
          <section className="owner-section">
            <div className="owner-section-heading">
              <h2>Точки сейчас</h2>
              <Link to={href('/owner/stores')}>
                Все точки <ArrowRight size={15} />
              </Link>
            </div>
            <div className="owner-store-list">
              {active.map((s) => (
                <StoreRow key={s.id} store={s} actions={storeActions(s)} />
              ))}
            </div>
            {!active.length && (
              <Empty
                text={
                  visible.length
                    ? 'Точка в архиве. История и отчёты доступны в аналитике.'
                    : 'Пока нет точек. Добавьте первую, чтобы начать работу.'
                }
              />
            )}
          </section>
          <TodaySummary storeId={selected} />
          <TelegramHealthPanel run={run} busy={busy} />
          <div className="owner-recent-grid">
            <section className="owner-section">
              <div className="owner-section-heading">
                <h2>Последние отмены</h2>
                <Link to={href('/owner/analytics', { view: 'orders', status: 'cancelled' })}>
                  Все отмены <ArrowRight size={15} />
                </Link>
              </div>
              <HistoryPanel
                key={selected + ':recent'}
                endpoint="/owner/orders"
                storeId={selected}
                initialStatus="cancelled"
                compact
                hideHeading
              />
            </section>
            <section className="owner-section">
              <div className="owner-section-heading">
                <h2>Последние действия</h2>
                <Link to={href('/owner/analytics', { view: 'activity' })}>
                  Все действия <ArrowRight size={15} />
                </Link>
              </div>
              <ActivityPanel
                key={selected + ':recent'}
                endpoint="/owner/activity"
                stores={stores ?? []}
                storeId={selected}
                compact
                hideHeading
              />
            </section>
          </div>
        </>
      )}
      {section === 'stores' && (
        <>
          <div className="owner-filters">
            <SearchField
              value={search}
              change={setSearch}
              label="Найти точку"
              placeholder="Название или адрес"
            />
            <label>
              Состояние
              <select value={filter} onChange={(e) => setFilter(e.target.value)}>
                <option value="active">Все действующие</option>
                <option value="open">Принимают</option>
                <option value="closed">Не принимают</option>
                <option value="draft">Черновики</option>
                <option value="archive">Архив</option>
              </select>
            </label>
          </div>
          <p className="owner-list-count">Точек: {storeRows.length}</p>
          <div className="owner-store-list">
            {storeRows.map((s) => (
              <StoreRow key={s.id} store={s} actions={storeActions(s)} details />
            ))}
          </div>
          {!storeRows.length && (
            <Empty text="Точек с такими условиями нет. Измените поиск или фильтр." />
          )}
        </>
      )}
      {section === 'staff' && <KitchenAccessPanel action={run} busy={busy} />}
      {section === 'analytics' && (
        <>
          <Subnav
            values={[
              ['summary', 'Показатели'],
              ['orders', 'История заказов'],
              ['activity', 'Действия'],
            ]}
            value={params.get('view') ?? 'summary'}
            change={(v) => {
              const p = new URLSearchParams(params);
              p.set('view', v);
              p.delete('before');
              setParams(p);
            }}
          />
          {(!params.get('view') || !['orders', 'activity'].includes(params.get('view')!)) && (
            <AnalyticsPanel endpoint="/owner/analytics" stores={stores ?? []} owner />
          )}
          {params.get('view') === 'orders' && (
            <HistoryPanel
              key={selected + ':history'}
              endpoint="/owner/orders"
              storeId={selected}
              owner
            />
          )}
          {params.get('view') === 'activity' && (
            <ActivityPanel
              key={selected + ':activity'}
              endpoint="/owner/activity"
              storeId={selected}
              stores={stores ?? []}
              owner
            />
          )}
        </>
      )}
      {pending && (
        <Modal
          title="Подтвердите пароль"
          busy={busy}
          close={() => {
            setPending(null);
            setConfirm('');
          }}
        >
          <form onSubmit={reauth}>
            <p>Изменение будет применено к ранее выбранной точке или учётной записи.</p>
            <label>
              Ваш пароль
              <input
                autoFocus
                type="password"
                autoComplete="current-password"
                required
                value={confirm}
                maxLength={128}
                onChange={(e) => setConfirm(e.target.value)}
              />
            </label>
            {error && <Notice>{error}</Notice>}
            <button className="button" disabled={busy}>
              Подтвердить
            </button>
          </form>
        </Modal>
      )}
      {creating && (
        <Modal title="Новая точка" guard busy={busy} close={() => setCreating(false)}>
          {error && <Notice>{error}</Notice>}
          <NewStore
            run={run}
            busy={busy}
            done={(r?: any) => {
              setCreating(false);
              selectStore(String(r.id), true);
            }}
          />
        </Modal>
      )}
      {lifecycle && (
        <Modal
          title={lifecycle.kind === 'stop' ? 'Остановить приём заказов' : 'Архивировать точку'}
          guard
          busy={busy}
          close={() => setLifecycle(null)}
        >
          {error && <Notice>{error}</Notice>}
          <StoreLifecycle
            store={lifecycle.store}
            kind={lifecycle.kind}
            busy={busy}
            run={run}
            done={() => setLifecycle(null)}
          />
        </Modal>
      )}
    </div>
  );
}
