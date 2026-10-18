import type { SupportThread } from './types';
import { supportStatuses } from './types';

export function Conversation({ thread }: { thread: SupportThread }) {
  return (
    <>
      <p className="muted">
        Обращение №{thread.id} · {supportStatuses[thread.status]}
        <br />
        {thread.address || 'Общий вопрос'} · Доступно до{' '}
        {new Date(thread.expires_at).toLocaleDateString('ru-RU', { timeZone: 'Europe/Moscow' })}
      </p>
      <ol className="support-messages" aria-label="Переписка">
        {thread.messages?.map((m) => (
          <li key={m.id} className={'support-message support-message--' + m.sender}>
            <strong>{m.sender === 'owner' ? 'Владелец' : 'Гость'}</strong>
            <p>{m.body}</p>
            <time dateTime={m.created_at}>
              {new Date(m.created_at).toLocaleString('ru-RU', {
                timeZone: 'Europe/Moscow',
                dateStyle: 'short',
                timeStyle: 'short',
              })}{' '}
              МСК
            </time>
          </li>
        ))}
      </ol>
    </>
  );
}
