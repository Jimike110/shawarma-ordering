import { useEffect, useRef, useState } from 'react';
import {
  billingDate,
  billingMoney,
  type BillingItem,
  type RateHistory,
  type RunBilling,
} from '@/features/billing/billingTypes';
export function BillingRates({
  items,
  history,
  owner,
  run,
  dirty,
  more,
}: {
  items: BillingItem[];
  history: RateHistory[];
  owner: boolean;
  run: RunBilling;
  dirty: (key: string, value: boolean) => void;
  more: () => void;
}) {
  const [search, setSearch] = useState('');
  return (
    <>
      <section className="billing-panel">
        <h2>Ставки на единицу</h2>
        <p>
          Для всех точек. Изменение ставки не меняет цену для гостя. Добавки внутри блюда не
          считаются отдельной порцией.
        </p>
        <label>
          Поиск по меню
          <input type="search" value={search} onChange={(e) => setSearch(e.target.value)} />
        </label>
        {items
          .filter((p) => p.name.toLocaleLowerCase('ru').includes(search.toLocaleLowerCase('ru')))
          .map((p) => (
            <RateRow key={p.kind + p.id} item={p} owner={owner} run={run} dirty={dirty} />
          ))}
        {!items.length && <p>Меню пока пусто. Новые позиции получают нулевую ставку.</p>}
      </section>
      <section className="billing-panel">
        <h2>История ставок</h2>
        {history.map((h) => (
          <p className="billing-row" key={h.id}>
            <span>
              {h.name}
              <small>
                {billingDate(h.created_at)} МСК · версия {h.id}
              </small>
            </span>
            <strong>{billingMoney(h.rate * 100)}</strong>
          </p>
        ))}
        {!history.length && <p>Ставки ещё не установлены.</p>}
        {history.length === 100 && (
          <button className="button secondary" onClick={more}>
            Более ранние ставки
          </button>
        )}
      </section>
    </>
  );
}
function RateRow({
  item: p,
  owner,
  run,
  dirty,
}: {
  item: BillingItem;
  owner: boolean;
  run: RunBilling;
  dirty: (key: string, value: boolean) => void;
}) {
  const key = 'rate:' + p.kind + p.id;
  const [value, setValue] = useState(String(p.rate));
  const baseline = useRef(p.rate);
  const changed = value !== String(p.rate);
  useEffect(() => {
    dirty(key, changed);
    return () => dirty(key, false);
  }, [key, changed, dirty]);
  // A poll may update the baseline, but never overwrite an unsaved input.
  useEffect(() => {
    if (p.rate !== baseline.current) {
      const previous = baseline.current;
      setValue((old) => (old === String(previous) ? String(p.rate) : old));
      baseline.current = p.rate;
    }
  }, [p.rate]);
  return (
    <form
      className="billing-row"
      onSubmit={(e) => {
        e.preventDefault();
        run(
          'rates',
          { id: p.id, kind: p.kind, rate: Number(value), version: p.version },
          `«${p.name}»: ${p.rate} → ${value} ₽ за порцию. Цена для гостя остаётся ${p.price} ₽.`,
          () => dirty(key, false),
        );
      }}
    >
      <span>
        {p.name}
        <small>
          Цена {billingMoney(p.price * 100)} ·{' '}
          {p.kind === 'topping' ? 'отдельная добавка' : 'позиция меню'}
        </small>
      </span>
      {owner ? (
        <strong>{billingMoney(p.rate * 100)} / шт.</strong>
      ) : (
        <div className="billing-actions">
          <label>
            Ставка, ₽
            <input
              aria-label={'Ставка: ' + p.name}
              type="number"
              min="0"
              max={p.price}
              step="1"
              required
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
          </label>
          <button className="button secondary" disabled={!changed}>
            Сохранить
          </button>
        </div>
      )}
    </form>
  );
}
