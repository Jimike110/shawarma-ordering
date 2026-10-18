import { useCallback, useContext, useEffect, useRef, useState } from 'react';
import {
  Link,
  NavLink,
  useBeforeUnload,
  useBlocker,
  useLocation,
  useSearchParams,
} from 'react-router-dom';
import { api, errorMessage } from '@/shared/api/client';
import { randomKey } from '@/shared/lib/requestKey';
import { usePolling } from '@/shared/hooks/usePolling';
import { Loading, Notice } from '@/shared/ui/Feedback';
import { useAuth } from '@/features/auth/authContext';
import { OwnerContext } from '@/features/owner/ownerContext';
import { BillingConfirm, type BillingAction } from '@/features/billing/BillingConfirm';
import { BillingRates } from '@/features/billing/BillingRates';
import { BillingOrders } from '@/features/billing/BillingOrders';
import { BillingSettlements } from '@/features/billing/BillingSettlements';
import {
  billingMoney,
  billingToday,
  type Activation,
  type BillingData,
  type BillingSection,
  type BillingSummary,
  type RunBilling,
  type Settlements,
} from '@/features/billing/billingTypes';
import './billing.css';

const tabs: [BillingSection, string][] = [
  ['summary', 'Обзор'],
  ['rates', 'Ставки'],
  ['orders', 'Заказы'],
  ['settlements', 'Расчёты'],
];
export function BillingPage({
  owner = false,
  section = 'summary',
}: {
  owner?: boolean;
  section?: BillingSection;
}) {
  const { user, logout } = useAuth();
  const ownerContext = useContext(OwnerContext);
  const [params, setParams] = useSearchParams(),
    location = useLocation();
  const selectedView = params.get('view') as BillingSection;
  const view = owner && tabs.some(([id]) => id === selectedView) ? selectedView : section;
  const prefix = owner ? '/owner/billing' : '/provider';
  const query = params.toString();
  const scope = `${user?.id}:${location.pathname}:${query}`;
  const [visible, setVisible] = useState(!document.hidden);
  const [action, setAction] = useState<BillingAction | null>(null),
    [message, setMessage] = useState(''),
    [actionError, setActionError] = useState('');
  const [dirtyKeys, setDirtyKeys] = useState<Set<string>>(new Set());
  const dirty = dirtyKeys.size > 0 || !!action;
  const dirtySymbol = useRef(Symbol());
  const setOwnerDirty = ownerContext?.setDirty;
  useEffect(() => {
    if (setOwnerDirty) {
      setOwnerDirty(dirtySymbol.current, dirty);
      return () => setOwnerDirty(dirtySymbol.current, false);
    }
  }, [dirty, setOwnerDirty]);
  useBeforeUnload(
    useCallback(
      (e: BeforeUnloadEvent) => {
        if (dirty) {
          e.preventDefault();
          e.returnValue = '';
        }
      },
      [dirty],
    ),
  );
  useEffect(() => {
    const changed = () => setVisible(!document.hidden);
    document.addEventListener('visibilitychange', changed);
    return () => document.removeEventListener('visibilitychange', changed);
  }, []);
  useEffect(() => {
    setMessage('');
    setAction(null);
    setDirtyKeys(new Set());
  }, [scope]);
  const setDirty = useCallback(
    (key: string, value: boolean) =>
      setDirtyKeys((old) => {
        if (old.has(key) === value) return old;
        const next = new Set(old);
        if (value) next.add(key);
        else next.delete(key);
        return next;
      }),
    [],
  );
  const load = useCallback(
    async (signal: AbortSignal) => {
      const summary = await api<BillingSummary>(prefix + '/summary?' + query, { signal });
      const [data, activation] = await Promise.all([
        view === 'summary'
          ? Promise.resolve({} as BillingData)
          : api<BillingData>(prefix + '/' + view + '?' + query, { signal }),
        !summary.enabled
          ? api<Activation>(prefix + '/activation', { signal })
          : Promise.resolve(null),
      ]);
      return { summary, data, activation };
    },
    [prefix, query, view, user?.id],
  );
  const q = usePolling(load, 30000, visible);
  const run: RunBilling = (path, payload, description, done) => {
    setMessage('');
    setAction({
      section: path,
      payload: { ...payload, key: randomKey(), confirm: true },
      description,
      done,
    });
  };
  function update(values: Record<string, string>) {
    const next = new URLSearchParams(params);
    next.delete('before');
    Object.entries(values).forEach(([k, v]) => (v ? next.set(k, v) : next.delete(k)));
    setParams(next);
  }
  function more(id: number | undefined) {
    if (id) {
      const next = new URLSearchParams(params);
      next.set('before', String(id));
      setParams(next);
    }
  }
  function navPath(id: BillingSection) {
    const next = new URLSearchParams(params);
    next.delete('before');
    next.delete('view');
    if (owner) next.set('view', id);
    return (
      (owner ? '/owner/billing' : id === 'summary' ? '/provider' : '/provider/' + id) +
      (next.size ? '?' + next : '')
    );
  }
  const summary = q.data?.summary,
    data = q.data?.data,
    activation = q.data?.activation;
  const contents = (
    <div className="billing-workspace" key={user?.id}>
      {!owner && (
        <header className="billing-header">
          <div>
            <small>Поставщик сервиса · Я@Ша</small>
            <h1>Мои расчёты</h1>
          </div>
          <div className="billing-actions">
            <Link to="/staff/account">Пароль</Link>
            <button
              className="button secondary"
              onClick={() => {
                if (dirty && !window.confirm('Есть несохранённые данные. Выйти?')) return;
                void logout().catch((e) => setActionError(errorMessage(e)));
              }}
            >
              Выйти
            </button>
          </div>
        </header>
      )}
      <nav className="billing-tabs" aria-label="Расчёты сервиса">
        {tabs.map(([id, label]) => (
          <NavLink className={view === id ? 'selected' : ''} key={id} to={navPath(id)}>
            {label}
          </NavLink>
        ))}
      </nav>
      <p className="billing-explanation">
        Вознаграждение по количеству выданных порций. Деньги принимает магазин при выдаче. Это не
        банковская выписка и не налоговый учёт.
      </p>
      {!owner && summary && (
        <label className="billing-store">
          Точка
          <select
            value={params.get('store_id') || ''}
            onChange={(e) => update({ store_id: e.target.value })}
          >
            <option value="">Все точки</option>
            {summary.stores.map((s) => (
              <option key={s.id} value={s.id}>
                {s.address}
                {s.archived ? ' · архив' : ''}
              </option>
            ))}
          </select>
        </label>
      )}
      {view !== 'rates' && (
        <div className="billing-filters">
          <label>
            С даты, МСК
            <input
              type="date"
              value={params.get('from') || ''}
              onChange={(e) => update({ from: e.target.value })}
            />
          </label>
          <label>
            По дату
            <input
              type="date"
              value={params.get('to') || ''}
              onChange={(e) => update({ to: e.target.value })}
            />
          </label>
          <button
            className="button secondary"
            onClick={() => update({ from: billingToday(), to: billingToday() })}
          >
            Сегодня
          </button>
          <button
            className="button secondary"
            onClick={() => {
              const d = new Date(billingToday() + 'T12:00:00Z');
              d.setUTCDate(d.getUTCDate() - 29);
              update({ from: d.toISOString().slice(0, 10), to: billingToday() });
            }}
          >
            30 дней
          </button>
          {view === 'orders' && (
            <label>
              Статус
              <select
                value={params.get('status') || ''}
                onChange={(e) => update({ status: e.target.value })}
              >
                <option value="">Все</option>
                <option value="new">Новые</option>
                <option value="preparing">Готовим</option>
                <option value="ready">Готовы</option>
                <option value="completed">Выданы</option>
                <option value="cancelled">Отменены</option>
              </select>
            </label>
          )}
        </div>
      )}
      {params.get('before') && (
        <button className="text-link" onClick={() => update({ before: '' })}>
          К последним записям
        </button>
      )}
      {(q.error || actionError) && (
        <Notice>
          {q.error || actionError}
          {q.lastUpdated &&
            ` Данные на ${q.lastUpdated.toLocaleTimeString('ru-RU')} могут быть устаревшими.`}
          <button className="text-link" onClick={q.refresh}>
            Повторить загрузку
          </button>
        </Notice>
      )}
      {q.error && params.get('store_id') && !owner && (
        <button className="button secondary" onClick={() => update({ store_id: '' })}>
          Вернуться ко всем точкам
        </button>
      )}
      {message && <Notice kind="success">{message}</Notice>}
      {!q.data && !q.error && <Loading />}
      {activation && !activation.enabled && (
        <section className="billing-panel">
          <h2>Расчёт сервиса ещё не включён</h2>
          <p>
            Активация один раз увеличит цены этих 20 блюд на 10 ₽ и установит ставку 10 ₽ за порцию.
            Напитки и отдельные добавки остаются без изменений. Существующие заказы не
            тарифицируются.
          </p>
          <p>
            Дальше поставщик сможет менять ставки в пределах цены блюда без отдельного согласования;
            цены для гостей от этого не меняются.
          </p>
          <details>
            <summary>Предпросмотр цен и ставок · {activation.items.length} блюд</summary>
            {activation.items.map((i) => (
              <p className="billing-row" key={i.id}>
                <span>{i.name}</span>
                <span>
                  {i.price} → {i.price + 10} ₽ · ставка 10 ₽
                </span>
              </p>
            ))}
          </details>
          <p>
            {activation.acknowledged
              ? 'Владелец подтвердил актуальные цены и условия.'
              : 'Ожидается подтверждение владельцем цен и условий.'}
          </p>
          {activation.items.length !== 20 && (
            <Notice>Сначала нужен импорт утверждённого меню с плаката.</Notice>
          )}
          {owner ? (
            <button
              className="button"
              disabled={activation.items.length !== 20 || activation.acknowledged}
              onClick={() =>
                run(
                  'acknowledge',
                  { hash: activation.hash },
                  'Подтверждаю однократное повышение показанных цен на 10 ₽ и право поставщика самостоятельно менять ставки в пределах цены позиции. Это ещё не активация.',
                )
              }
            >
              Подтвердить цены и условия
            </button>
          ) : (
            <button
              className="button"
              disabled={activation.items.length !== 20 || !activation.acknowledged}
              onClick={() =>
                run(
                  'activation',
                  { hash: activation.hash },
                  'Включить расчёт и один раз повысить цены 20 показанных блюд на 10 ₽? Новые заказы будут сохранять действующие ставки.',
                )
              }
            >
              Активировать
            </button>
          )}
        </section>
      )}
      {summary && view === 'summary' && (
        <section className="billing-panel">
          <h2>Начисления за выбранный период</h2>
          <p>По дате выдачи, МСК. Без фильтра дат показана текущая неделя с {summary.week}.</p>
          <dl className="billing-totals">
            <div>
              <dt>Начислено за выдачу</dt>
              <dd>{billingMoney(summary.totals.accrued)}</dd>
            </div>
            <div>
              <dt>Корректировки периода</dt>
              <dd>{billingMoney(summary.totals.adjusted)}</dd>
            </div>
            <div>
              <dt>Выданных заказов</dt>
              <dd>{summary.totals.completed_orders}</dd>
            </div>
            <div>
              <dt>Ожидается по активным заказам</dt>
              <dd>{billingMoney(summary.totals.expected)}</dd>
            </div>
          </dl>
          <h2>Расчёты за всё время · весь бизнес</h2>
          <dl className="billing-totals">
            <div>
              <dt>{summary.totals.outstanding < 0 ? 'Переплата' : 'Осталось получить'}</dt>
              <dd>{billingMoney(Math.abs(summary.totals.outstanding))}</dd>
            </div>
            <div>
              <dt>Подтверждено полученных переводов</dt>
              <dd>{billingMoney(summary.totals.received)}</dd>
            </div>
            <div>
              <dt>Заявлено, но не подтверждено</dt>
              <dd>{billingMoney(summary.totals.reported)}</dd>
            </div>
          </dl>
          <p>
            Итог расчётов общий для бизнеса и не ограничивается выбранной точкой. Неподтверждённые
            переводы долг не уменьшают.
          </p>
        </section>
      )}
      {data && view === 'rates' && (
        <BillingRates
          items={data.items || []}
          history={data.history || []}
          owner={owner || !summary?.enabled}
          run={run}
          dirty={setDirty}
          more={() => more(data.history?.at(-1)?.id)}
        />
      )}
      {data && view === 'orders' && (
        <BillingOrders
          orders={data.orders || []}
          run={run}
          dirty={setDirty}
          more={() => more(data.orders?.at(-1)?.id)}
        />
      )}
      {data && summary?.enabled && view === 'settlements' && (
        <BillingSettlements
          data={data as Settlements}
          owner={owner}
          run={run}
          prefix={prefix}
          stores={summary.stores}
          dirty={setDirty}
          more={() => more(data.entries?.at(-1)?.id)}
        />
      )}
      {action && (
        <BillingConfirm
          action={action}
          prefix={prefix}
          close={() => setAction(null)}
          saved={() => {
            setAction(null);
            setMessage('Действие сохранено.');
            q.refresh();
          }}
        />
      )}
      {!owner && <ProviderLeaveGuard dirty={dirty} />}
    </div>
  );
  return contents;
}
function ProviderLeaveGuard({ dirty }: { dirty: boolean }) {
  const blocker = useBlocker(() => dirty);
  useEffect(() => {
    if (blocker.state === 'blocked') {
      if (window.confirm('Есть несохранённые данные. Покинуть раздел?')) blocker.proceed();
      else blocker.reset();
    }
  }, [blocker]);
  return null;
}
