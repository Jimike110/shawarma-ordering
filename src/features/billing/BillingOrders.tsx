import { useState } from 'react';
import {
  billingDate,
  billingMoney,
  type BillingOrder,
  type RunBilling,
} from '@/features/billing/billingTypes';
import { statusLabels } from '@/shared/lib/format';
export function BillingOrders({
  orders,
  run,
  more,
  dirty,
}: {
  orders: BillingOrder[];
  run: RunBilling;
  more: () => void;
  dirty: (key: string, value: boolean) => void;
}) {
  return (
    <section className="billing-panel">
      <h2>Заказы и зафиксированные ставки</h2>
      <p>
        Выданные заказы отбираются по дате выдачи, остальные — по дате создания. Выдача отмечается
        кухней; оплата кассой не проверяется.
      </p>
      {!orders.length && (
        <p>
          За выбранный период нет заказов с расчётом сервиса. Заказы до активации не тарифицируются.
        </p>
      )}
      {orders.map((o) => (
        <article className="billing-order" key={o.id}>
          <header className="billing-row">
            <span>
              <strong>№{o.number}</strong> · {statusLabels[o.status as keyof typeof statusLabels]}
              <small>
                {o.address} · {billingDate(o.completed_at || o.created_at)} МСК
              </small>
            </span>
            <strong>
              {billingMoney(o.status === 'cancelled' ? 0 : o.expected)}
              <small>
                {o.status === 'completed'
                  ? 'Начислено до корректировок'
                  : o.status === 'cancelled'
                    ? 'Не начисляется'
                    : 'Ожидается после выдачи'}
              </small>
            </strong>
          </header>
          {o.items.map((i, index) => (
            <p className="billing-row" key={index}>
              <span>
                {i.quantity} × {i.name}
                <small>Версия ставки {i.rate_version || 'не задана'}</small>
              </span>
              <span>
                {i.quantity} × {i.rate} ₽ = {billingMoney(i.quantity * i.rate * 100)}
              </span>
            </p>
          ))}
          {o.status === 'completed' && (
            <details>
              <summary>Запросить корректировку порций</summary>
              <OrderAdjustment order={o} run={run} dirty={dirty} />
            </details>
          )}
        </article>
      ))}
      {orders.length === 100 && (
        <button className="button secondary" onClick={more}>
          Более ранние заказы
        </button>
      )}
    </section>
  );
}
function OrderAdjustment({
  order: o,
  run,
  dirty,
}: {
  order: BillingOrder;
  run: RunBilling;
  dirty: (key: string, value: boolean) => void;
}) {
  const [line, setLine] = useState('0'),
    [quantity, setQuantity] = useState('1');
  const key = 'order:' + o.id;
  return (
    <form
      className="billing-form"
      onChange={() => dirty(key, true)}
      onSubmit={(e) => {
        e.preventDefault();
        run(
          'adjustments',
          {
            action: 'request',
            billing_order_id: o.id,
            line: Number(line),
            quantity: Number(quantity),
            reason: 'refund',
          },
          `Запросить уменьшение начисления по заказу №${o.number}: ${quantity} порц. «${o.items[Number(line)].name}». Решение принимает поставщик.`,
          () => dirty(key, false),
        );
      }}
    >
      <label>
        Позиция
        <select value={line} onChange={(e) => setLine(e.target.value)}>
          {o.items.map((i, n) => (
            <option value={n} key={n}>
              {i.name} · ставка {i.rate} ₽
            </option>
          ))}
        </select>
      </label>
      <label>
        Количество возвращённых / ошибочно выданных порций
        <input
          type="number"
          min="1"
          max={o.items[Number(line)]?.quantity}
          required
          value={quantity}
          onChange={(e) => setQuantity(e.target.value)}
        />
      </label>
      <button className="button secondary">Отправить запрос</button>
    </form>
  );
}
