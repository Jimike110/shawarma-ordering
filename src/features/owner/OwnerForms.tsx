import { useState } from 'react';
import { json } from '@/shared/api/client';
import { type Store } from '@/shared/api/types';

export type Action = (
  path: string,
  options: RequestInit,
  done?: (result: any) => void,
) => Promise<void>;

export function NewStore({
  run,
  busy,
  done,
}: {
  run: Action;
  busy: boolean;
  done: (result: Store) => void;
}) {
  const [name, setName] = useState(''),
    [address, setAddress] = useState(''),
    [slug, setSlug] = useState('');
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void run('/owner/stores', { method: 'POST', body: json({ name, address, slug }) }, done);
      }}
    >
      <label>
        Название
        <input required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />
      </label>
      <label>
        Адрес
        <input
          required
          maxLength={200}
          value={address}
          onChange={(e) => setAddress(e.target.value)}
        />
      </label>
      <label>
        Адрес ссылки
        <input
          required
          pattern="[a-z0-9][a-z0-9-]{2,59}"
          value={slug}
          onChange={(e) => setSlug(e.target.value)}
          placeholder="lenskaya-18"
        />
      </label>
      <p className="fine-print">
        Латинские буквы, цифры и дефис. Ссылка останется постоянной. Точка создаётся
        неопубликованной.
      </p>
      <button className="button" disabled={busy}>
        Создать точку
      </button>
    </form>
  );
}

export function StoreLifecycle({
  store,
  kind,
  run,
  busy,
  done,
}: {
  store: Store;
  kind: 'stop' | 'archive';
  run: Action;
  busy: boolean;
  done: () => void;
}) {
  const [reason, setReason] = useState('');
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void run(
          '/owner/stores/' + store.id,
          {
            method: 'PATCH',
            body: json(kind === 'stop' ? { owner_stopped: true, reason } : { archived: true }),
          },
          done,
        );
      }}
    >
      <p>{store.settings.address}</p>
      {kind === 'stop' ? (
        <>
          <p>Только владелец сможет снять этот стоп. Активные заказы остаются в работе.</p>
          <label>
            Причина остановки
            <textarea
              required
              maxLength={300}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </label>
        </>
      ) : (
        <p>
          Точка исчезнет из списка для гостей. Заказы и отчёты сохранятся. Сначала нужно завершить
          активные заказы.
        </p>
      )}
      <button className="button" disabled={busy}>
        {kind === 'stop' ? 'Остановить приём' : 'В архив'}
      </button>
    </form>
  );
}
