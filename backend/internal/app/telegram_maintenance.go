package app

import (
	"context"
	"database/sql"
)

func (s *Store) eraseTelegramRecipient(ctx context.Context, recipient int64, reason string) error {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(184020)"); e != nil {
		return e
	}
	if e = s.eraseTelegramRecipientTx(ctx, tx, recipient, reason); e != nil {
		return e
	}
	return tx.Commit()
}

func (s *Store) eraseTelegramRecipientTx(ctx context.Context, tx *sql.Tx, recipient int64, reason string) error {
	rows, e := tx.QueryContext(ctx, "SELECT order_id FROM telegram_subscriptions WHERE recipient=$1", recipient)
	if e != nil {
		return e
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			break
		}
		ids = append(ids, id)
	}
	if e == nil {
		e = rows.Err()
	}
	rows.Close()
	if e != nil {
		return e
	}
	// Journal command identifiers too, including withdrawals before any order exists.
	replies, e := tx.QueryContext(ctx, "SELECT reply_update_id FROM telegram_outbox WHERE recipient=$1", recipient)
	if e != nil {
		return e
	}
	updates := []int64{}
	for replies.Next() {
		var id int64
		if e = replies.Scan(&id); e != nil {
			break
		}
		updates = append(updates, id)
	}
	if e == nil {
		e = replies.Err()
	}
	replies.Close()
	if e != nil {
		return e
	}
	for _, id := range updates {
		entry, err := s.journalEntry(ctx, tx, "telegram_reply", id, "erase", reason)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM telegram_outbox WHERE reply_update_id=$1", id); err != nil {
			return err
		}
		if err = recordDestruction(ctx, tx, entry); err != nil {
			return err
		}
	}
	for _, id := range ids {
		entry, err := s.journalEntry(ctx, tx, "telegram_order", id, "erase", reason)
		if err != nil {
			return err
		}
		if err = eraseTelegram(ctx, tx, id); err != nil {
			return err
		}
		if err = recordDestruction(ctx, tx, entry); err != nil {
			return err
		}
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM telegram_sessions WHERE recipient=$1", recipient); e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "DELETE FROM telegram_intents WHERE recipient=$1", recipient)
	return e
}

func telegramSecurityCleanup(ctx context.Context, tx *sql.Tx) error {
	for _, q := range []string{
		"DELETE FROM telegram_outbox WHERE id IN (SELECT id FROM telegram_outbox WHERE reply_update_id IS NOT NULL AND expires_at<=now() LIMIT 1000)",
		"DELETE FROM telegram_chat_limits WHERE key IN (SELECT key FROM telegram_chat_limits WHERE expires_at<=now() LIMIT 1000)",
		"DELETE FROM telegram_sessions WHERE token_hash IN (SELECT token_hash FROM telegram_sessions WHERE expires_at<=now() LIMIT 1000)",
		"DELETE FROM telegram_intents WHERE id IN (SELECT id FROM telegram_intents WHERE expires_at<=now() OR used LIMIT 1000)",
		"DELETE FROM telegram_updates WHERE id IN (SELECT id FROM telegram_updates WHERE expires_at<=now() LIMIT 1000)",
	} {
		if _, e := tx.ExecContext(ctx, q); e != nil {
			return e
		}
	}
	return nil
}

// Explicit privacy maintenance remains the only automatic erasure of order mappings.
func (s *Store) telegramRetention(ctx context.Context, tx *sql.Tx, batch int) (int, error) {
	rows, e := tx.QueryContext(ctx, `SELECT t.order_id FROM telegram_subscriptions t JOIN orders o ON o.id=t.order_id WHERE o.status IN ('completed','cancelled') AND o.closed_at<=now()-interval '7 days' ORDER BY o.closed_at LIMIT $1`, batch)
	if e != nil {
		return 0, e
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			break
		}
		ids = append(ids, id)
	}
	if e == nil {
		e = rows.Err()
	}
	rows.Close()
	if e != nil {
		return 0, e
	}
	for _, id := range ids {
		entry, err := s.journalEntry(ctx, tx, "telegram_order", id, "erase", "retention")
		if err != nil {
			return 0, err
		}
		if e = eraseTelegram(ctx, tx, id); e != nil {
			return 0, e
		}
		if e = recordDestruction(ctx, tx, entry); e != nil {
			return 0, e
		}
	}
	return len(ids), nil
}
