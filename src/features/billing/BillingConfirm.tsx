import { useEffect, useRef, useState } from 'react';
import { api, ApiError, errorMessage, json } from '@/shared/api/client';
import { Notice } from '@/shared/ui/Feedback';

export type BillingAction = {
  section: string;
  payload: Record<string, unknown>;
  description: string;
  done?: () => void;
};
export function BillingConfirm({
  action,
  prefix,
  close,
  saved,
}: {
  action: BillingAction;
  prefix: string;
  close: () => void;
  saved: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [password, setPassword] = useState(''),
    [reauth, setReauth] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState('');
  useEffect(() => {
    const trigger = document.activeElement as HTMLElement;
    dialog.current?.showModal();
    return () => {
      dialog.current?.close();
      trigger?.focus();
    };
  }, []);
  async function submit() {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      if (reauth) {
        await api('/auth/reauthenticate', { method: 'POST', body: json({ password }) });
        setPassword('');
      }
      await api(prefix + '/' + action.section, { method: 'POST', body: json(action.payload) });
      action.done?.();
      saved();
    } catch (e) {
      if (e instanceof ApiError && e.code === 'reauthentication_required') setReauth(true);
      else setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <dialog
      className="billing-confirm"
      ref={dialog}
      aria-labelledby="billing-confirm-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <h2 id="billing-confirm-title">Подтверждение действия</h2>
        <p>{action.description}</p>
        {reauth && (
          <label>
            Ваш пароль
            <input
              autoFocus
              type="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </label>
        )}
        {error && <Notice>{error} Повтор использует тот же ключ действия.</Notice>}
        <div className="billing-actions">
          <button className="button secondary" type="button" disabled={busy} onClick={close}>
            Отмена
          </button>
          <button className="button" disabled={busy}>
            {busy ? 'Сохраняем…' : reauth ? 'Подтвердить пароль и продолжить' : 'Подтвердить'}
          </button>
        </div>
      </form>
    </dialog>
  );
}
