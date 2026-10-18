import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { MessageCircle, X } from 'lucide-react';
import { Faq } from './Faq';
import './support.css';

export function SupportWidget({ storeId }: { storeId?: number }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDialogElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    ref.current?.showModal();
    return () => {
      ref.current?.close();
      trigger.current?.focus();
    };
  }, [open]);
  return (
    <>
      <button
        ref={trigger}
        className="support-launcher"
        onClick={() => setOpen(true)}
        aria-haspopup="dialog"
      >
        <MessageCircle size={19} />
        Помощь
      </button>
      {open && (
        <dialog
          ref={ref}
          className="support-dialog"
          aria-labelledby="support-title"
          onCancel={() => setOpen(false)}
        >
          <div className="section-top">
            <h2 id="support-title">Чем помочь?</h2>
            <button
              className="icon-button"
              aria-label="Закрыть помощь"
              onClick={() => setOpen(false)}
            >
              <X size={22} />
            </button>
          </div>
          <p className="muted">Ответы на частые вопросы</p>
          <Faq />
          <Link
            to={'/help' + (storeId ? '?store_id=' + storeId : '')}
            className="button"
            onClick={() => setOpen(false)}
          >
            Написать владельцу
          </Link>
          <p className="fine-print">
            Ответ появится на странице обращения. Срочный вопрос о заказе решайте с точкой.
          </p>
        </dialog>
      )}
    </>
  );
}
