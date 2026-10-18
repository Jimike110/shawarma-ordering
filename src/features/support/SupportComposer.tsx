import { useEffect, useRef, useState, type FormEvent } from 'react';
import { ApiError, errorMessage } from '@/shared/api/client';
import { randomKey as newRequestKey } from '@/shared/lib/requestKey';
import { Notice } from '@/shared/ui/Feedback';

export function SupportComposer({
  send,
  dirty,
  label = 'Сообщение',
}: {
  send: (body: string, key: string) => Promise<void>;
  dirty?: (value: boolean) => void;
  label?: string;
}) {
  const [body, setBody] = useState(''),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false);
  const frozen = useRef<{ body: string; key: string } | null>(null);
  useEffect(() => {
    dirty?.(!!body);
    return () => dirty?.(false);
  }, [body, dirty]);
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    frozen.current ??= { body, key: newRequestKey() };
    setBusy(true);
    setError('');
    try {
      await send(frozen.current.body, frozen.current.key);
      frozen.current = null;
      setBody('');
    } catch (e) {
      if (e instanceof ApiError && [400, 404, 409].includes(e.status)) frozen.current = null;
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <form onSubmit={(e) => void submit(e)} className="support-compose">
      <label>
        {label}
        <textarea
          value={body}
          onChange={(e) => setBody(e.target.value)}
          readOnly={busy || !!frozen.current}
          minLength={1}
          maxLength={2000}
          required
          rows={4}
        />
      </label>
      {error && (
        <Notice>
          {error}{' '}
          {frozen.current
            ? 'Текст сохранён в этой вкладке. Повтор отправит то же сообщение.'
            : 'Проверьте сообщение и повторите отправку.'}
        </Notice>
      )}
      <button className="button" disabled={busy || !body.trim()}>
        {busy ? 'Отправляем…' : frozen.current ? 'Повторить отправку' : 'Отправить'}
      </button>
    </form>
  );
}
