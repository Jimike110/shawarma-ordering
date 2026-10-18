import { useState } from 'react';
import {
  billingDate,
  billingMoney,
  billingToday,
  moneyInput,
  type BillingSummary,
  type RunBilling,
  type Settlements,
} from '@/features/billing/billingTypes';
const states: Record<string, string> = {
  reported: 'Ожидает подтверждения',
  confirmed: 'Получение подтверждено',
  reversed: 'Подтверждение отменено',
  rejected: 'Отклонён',
  pending: 'Ожидает решения',
  approved: 'Одобрена',
};
const reasons: Record<string, string> = {
  refund: 'Возврат',
  mistake: 'Ошибка',
  test: 'Тестовый заказ',
  other: 'Другая финансовая причина',
};
export function BillingSettlements({
  data,
  owner,
  run,
  prefix,
  stores,
  dirty,
  more,
}: {
  data: Settlements;
  owner: boolean;
  run: RunBilling;
  prefix: string;
  stores: BillingSummary['stores'];
  dirty: (key: string, value: boolean) => void;
  more: () => void;
}) {
  const [week, setWeek] = useState('');
  return (
    <>
      <section className="billing-panel">
        <h2>Недельные ведомости · весь бизнес</h2>
        <p>
          Понедельник–воскресенье, МСК. Выданная ведомость неизменна; последующие корректировки
          попадают в новую неделю. Переводы распределяются по старым ведомостям в первую очередь;
          переплата учитывается в общем балансе.
        </p>
        {!owner && (
          <form
            className="billing-form"
            onSubmit={(e) => {
              e.preventDefault();
              run(
                'statements',
                { week },
                `Закрыть завершённую неделю с ${week}. Итог будет зафиксирован.`,
                () => {
                  setWeek('');
                  dirty('week', false);
                },
              );
            }}
          >
            <label>
              Понедельник завершённой недели
              <input
                type="date"
                required
                value={week}
                onChange={(e) => {
                  setWeek(e.target.value);
                  dirty('week', !!e.target.value);
                }}
              />
            </label>
            <button className="button secondary">Сформировать ведомость</button>
          </form>
        )}
        {data.statements.map((s) => (
          <div className="billing-row" key={s.id}>
            <span>
              Неделя с {billingDate(s.week)}
              <small>
                Начислено {billingMoney(s.total)} · распределено переводов{' '}
                {billingMoney(s.allocated)}
              </small>
            </span>
            <a className="button secondary" href={'/api' + prefix + '/statement.csv?id=' + s.id}>
              Скачать CSV
            </a>
          </div>
        ))}
        {!data.statements.length && (
          <p>Закрытых ведомостей за период нет. Текущие начисления видны в журнале ниже.</p>
        )}
      </section>
      <section className="billing-panel">
        <h2>Переводы · весь бизнес</h2>
        <p>
          Запись о переводе не проверяется банком. Баланс уменьшается только после подтверждения
          поставщиком. Не указывайте данные карты, ФИО или телефон в референсе.
        </p>
        <PaymentForm owner={owner} run={run} dirty={dirty} />
        {data.payments.map((p) => (
          <div className="billing-row" key={p.id}>
            <span>
              #{p.id} · {billingMoney(p.amount)} · {billingDate(p.paid_on)}
              <small>
                {states[p.state]} · {p.reference || 'без референса'} · распределено{' '}
                {billingMoney(p.allocated)}
              </small>
            </span>
            {!owner && (
              <div className="billing-actions">
                {p.state === 'reported' && (
                  <>
                    <button
                      className="button secondary"
                      onClick={() =>
                        run(
                          'payments',
                          { action: 'confirm', id: p.id },
                          `Подтверждаю фактическое получение ${billingMoney(p.amount)}, перевод #${p.id}.`,
                        )
                      }
                    >
                      Деньги получены
                    </button>
                    <button
                      className="button secondary"
                      onClick={() =>
                        run(
                          'payments',
                          { action: 'reject', id: p.id },
                          `Отклонить неподтверждённый перевод #${p.id}?`,
                        )
                      }
                    >
                      Отклонить
                    </button>
                  </>
                )}
                {p.state === 'confirmed' && (
                  <button
                    className="button secondary"
                    onClick={() =>
                      run(
                        'payments',
                        { action: 'reverse', id: p.id },
                        `Отменить подтверждение перевода #${p.id}. Будет создана обратная запись; долг увеличится на ${billingMoney(p.amount)}.`,
                      )
                    }
                  >
                    Сторнировать
                  </button>
                )}
              </div>
            )}
          </div>
        ))}
        {!data.payments.length && <p>Переводов за период нет.</p>}
      </section>
      <section className="billing-panel">
        <h2>Корректировки</h2>
        <p>
          Запрос не меняет долг до решения поставщика. Для возврата конкретных порций откройте
          нужный заказ. Денежная корректировка ниже не меняет квитанцию покупателя.
        </p>
        <AdjustmentForm run={run} stores={stores} statements={data.statements} dirty={dirty} />
        {data.adjustments.map((a) => (
          <div className="billing-row" key={a.id}>
            <span>
              #{a.id} · {billingMoney(a.amount)} · точка {a.store_id}
              <small>
                {reasons[a.reason]} · {states[a.state]}
                {a.quantity ? ` · ${a.quantity} порц.` : ''}
              </small>
            </span>
            {!owner && a.state === 'pending' && (
              <div className="billing-actions">
                <button
                  className="button secondary"
                  onClick={() =>
                    run(
                      'adjustments',
                      { action: 'approve', id: a.id },
                      `Провести корректировку #${a.id} на ${billingMoney(a.amount)}? Отрицательная сумма уменьшает долг.`,
                    )
                  }
                >
                  Одобрить
                </button>
                <button
                  className="button secondary"
                  onClick={() =>
                    run(
                      'adjustments',
                      { action: 'reject', id: a.id },
                      `Отклонить корректировку #${a.id}?`,
                    )
                  }
                >
                  Отклонить
                </button>
              </div>
            )}
          </div>
        ))}
        {!data.adjustments.length && <p>Запросов на корректировку за период нет.</p>}
      </section>
      <section className="billing-panel">
        <h2>Журнал начислений и расчётов</h2>
        <p>
          Записи ниже учитывают выбранную точку. Ведомости и переводы выше относятся ко всему
          бизнесу.
        </p>
        {data.entries.map((e) => (
          <div className="billing-row" key={e.id}>
            <span>
              #{e.id} ·{' '}
              {
                (
                  {
                    accrual: 'Начисление',
                    adjustment: 'Корректировка',
                    payment: 'Получение перевода',
                    reversal: 'Сторно перевода',
                  } as Record<string, string>
                )[e.kind]
              }
              {e.number ? ` · заказ №${e.number}` : ''}
              <small>
                {billingDate(e.posted_at)} МСК ·{' '}
                {e.store_id ? `точка ${e.store_id}` : 'весь бизнес'}
              </small>
            </span>
            <strong>{billingMoney(e.amount)}</strong>
          </div>
        ))}
        {!data.entries.length && <p>Финансовых записей за период нет.</p>}
        {data.entries.length === 100 && (
          <button className="button secondary" onClick={more}>
            Более ранние записи
          </button>
        )}
      </section>
    </>
  );
}
function PaymentForm({
  owner,
  run,
  dirty,
}: {
  owner: boolean;
  run: RunBilling;
  dirty: (key: string, value: boolean) => void;
}) {
  const [amount, setAmount] = useState(''),
    [date, setDate] = useState(billingToday()),
    [reference, setReference] = useState(''),
    [error, setError] = useState('');
  return (
    <form
      className="billing-form"
      onChange={() => dirty('payment', true)}
      onSubmit={(e) => {
        e.preventDefault();
        const value = moneyInput(amount);
        if (value === null || value <= 0) {
          setError('Укажите положительную сумму, до двух знаков после запятой.');
          return;
        }
        setError('');
        run(
          'payments',
          { action: owner ? 'report' : 'receive', amount: value, paid_on: date, reference },
          `${owner ? 'Сообщить о переводе' : 'Подтвердить фактическое получение'} ${billingMoney(value)} от ${billingDate(date)}? Убедитесь, что перевод ещё не записан.`,
          () => {
            setAmount('');
            setReference('');
            dirty('payment', false);
          },
        );
      }}
    >
      <label>
        Сумма, ₽
        <input
          inputMode="decimal"
          value={amount}
          required
          onChange={(e) => setAmount(e.target.value)}
        />
      </label>
      <label>
        Дата перевода
        <input
          type="date"
          max={billingToday()}
          required
          value={date}
          onChange={(e) => setDate(e.target.value)}
        />
      </label>
      <label>
        Референс / номер операции (необязательно)
        <input maxLength={100} value={reference} onChange={(e) => setReference(e.target.value)} />
      </label>
      {error && <p role="alert">{error}</p>}
      <button className="button secondary">
        {owner ? 'Сообщить о переводе' : 'Записать полученный перевод'}
      </button>
    </form>
  );
}
function AdjustmentForm({
  run,
  stores,
  statements,
  dirty,
}: {
  run: RunBilling;
  stores: BillingSummary['stores'];
  statements: Settlements['statements'];
  dirty: (key: string, value: boolean) => void;
}) {
  const [amount, setAmount] = useState(''),
    [store, setStore] = useState(''),
    [reason, setReason] = useState('refund'),
    [statement, setStatement] = useState(''),
    [error, setError] = useState('');
  return (
    <form
      className="billing-form"
      onChange={() => dirty('adjustment', true)}
      onSubmit={(e) => {
        e.preventDefault();
        const value = moneyInput(amount);
        if (value === null || value === 0) {
          setError('Укажите ненулевую сумму. Минус уменьшает долг.');
          return;
        }
        setError('');
        run(
          'adjustments',
          {
            action: 'request',
            amount: value,
            store_id: Number(store),
            statement_id: Number(statement),
            reason,
          },
          `Запросить денежную корректировку ${billingMoney(value)} для точки ${store}? Она вступит в силу только после одобрения поставщиком.`,
          () => {
            setAmount('');
            dirty('adjustment', false);
          },
        );
      }}
    >
      <label>
        Точка
        <select required value={store} onChange={(e) => setStore(e.target.value)}>
          <option value="">Выберите точку</option>
          {stores.map((s) => (
            <option key={s.id} value={s.id}>
              {s.address}
            </option>
          ))}
        </select>
      </label>
      <label>
        Сумма корректировки, ₽
        <input
          inputMode="decimal"
          required
          value={amount}
          onChange={(e) => setAmount(e.target.value)}
        />
      </label>
      <label>
        Причина
        <select value={reason} onChange={(e) => setReason(e.target.value)}>
          {Object.entries(reasons).map(([key, label]) => (
            <option key={key} value={key}>
              {label}
            </option>
          ))}
        </select>
      </label>
      <label>
        Связанная ведомость
        <select value={statement} onChange={(e) => setStatement(e.target.value)}>
          <option value="">Без ссылки на ведомость</option>
          {statements.map((s) => (
            <option key={s.id} value={s.id}>
              Неделя с {s.week}
            </option>
          ))}
        </select>
      </label>
      {error && <p role="alert">{error}</p>}
      <button className="button secondary">Запросить корректировку</button>
    </form>
  );
}
