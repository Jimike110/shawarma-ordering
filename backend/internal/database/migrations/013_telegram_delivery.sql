-- Does not enable Telegram, publish documents or reactivate failed messages.
ALTER TABLE telegram_health ADD COLUMN cooldown_until timestamptz;
ALTER TABLE telegram_health ADD COLUMN next_send_at timestamptz;
ALTER TABLE telegram_health ADD COLUMN paused_code text NOT NULL DEFAULT '';
ALTER TABLE telegram_health ADD COLUMN bot_fingerprint text NOT NULL DEFAULT '';
ALTER TABLE telegram_health ADD COLUMN last_error_at timestamptz;
ALTER TABLE telegram_outbox ALTER COLUMN order_id DROP NOT NULL;
ALTER TABLE telegram_outbox DROP CONSTRAINT telegram_outbox_event_check;
ALTER TABLE telegram_outbox ADD COLUMN reply_update_id bigint UNIQUE REFERENCES telegram_updates(id) ON DELETE CASCADE;
ALTER TABLE telegram_outbox ADD COLUMN recipient bigint;
ALTER TABLE telegram_outbox ADD COLUMN recipient_key text;
ALTER TABLE telegram_outbox ADD COLUMN store_hint bigint;
ALTER TABLE telegram_outbox ADD COLUMN expires_at timestamptz;
ALTER TABLE telegram_outbox ADD COLUMN last_error text NOT NULL DEFAULT '';
ALTER TABLE telegram_outbox ADD CONSTRAINT telegram_outbox_kind CHECK (
 (order_id IS NOT NULL AND reply_update_id IS NULL AND recipient IS NULL AND event IN ('accepted','ready','cancelled')) OR
 (order_id IS NULL AND reply_update_id IS NOT NULL AND recipient IS NOT NULL AND recipient>0 AND expires_at IS NOT NULL AND event IN ('start','help','reply'))
);
CREATE INDEX telegram_outbox_reply_expiry ON telegram_outbox(expires_at) WHERE reply_update_id IS NOT NULL;
CREATE INDEX telegram_outbox_reply_recipient ON telegram_outbox(recipient) WHERE reply_update_id IS NOT NULL;
CREATE TABLE telegram_chat_limits (
 key text PRIMARY KEY, next_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '23 hours'
);
