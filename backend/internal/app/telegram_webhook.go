package app

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
)

type telegramIncomingUpdate struct {
	ID      int64 `json:"update_id"`
	Message *struct {
		Text string `json:"text"`
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
	} `json:"message"`
	Membership *struct {
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		New struct {
			Status string `json:"status"`
		} `json:"new_chat_member"`
	} `json:"my_chat_member"`
}

func (a *API) telegramWebhook(w http.ResponseWriter, r *http.Request) {
	if len(a.Config.Telegram.WebhookSecret) < 32 || !hmac.Equal([]byte(r.Header.Get("X-Telegram-Bot-Api-Secret-Token")), []byte(a.Config.Telegram.WebhookSecret)) {
		fail(w, problem(403, "Недопустимый запрос."))
		return
	}
	var in telegramIncomingUpdate
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID < 1 || in.ID == math.MaxInt64 {
		fail(w, problem(400, "Некорректное обновление."))
		return
	}
	if err := a.processTelegramUpdate(r.Context(), in, ""); err != nil {
		fail(w, err)
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

// Commit handling and the polling cursor together. A crash may replay an update,
// but cannot acknowledge a command that was not durably handled.
func (a *API) processTelegramUpdate(ctx context.Context, in telegramIncomingUpdate, pollLease string) error {
	if in.ID < 1 || in.ID == math.MaxInt64 {
		return errors.New("invalid telegram update identifier")
	}
	var recipient int64
	fields := []string{}
	command := ""
	if in.Message != nil && in.Message.Chat.Type == "private" && in.Message.Chat.ID > 0 {
		fields = strings.Fields(in.Message.Text)
		if len(fields) > 0 {
			command = strings.Split(fields[0], "@")[0]
		}
		if command == "/stop" {
			recipient = in.Message.Chat.ID
		}
	}
	if in.Membership != nil && in.Membership.Chat.Type == "private" && in.Membership.New.Status == "kicked" {
		recipient = in.Membership.Chat.ID
	}
	tx, e := a.Store.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if pollLease != "" {
		var valid bool
		e = tx.QueryRowContext(ctx, "SELECT lease=$1 AND lease_until>now() FROM telegram_polling WHERE id=1 FOR UPDATE", pollLease).Scan(&valid)
		if e != nil {
			return e
		}
		if !valid {
			return errors.New("telegram polling lease lost")
		}
	}
	// Only withdrawal needs the global replay/deletion lock. Ordinary commands do not block checkout.
	lock := "SELECT pg_advisory_xact_lock_shared(184020)"
	if recipient > 0 {
		lock = "SELECT pg_advisory_xact_lock(184020)"
	}
	if _, e = tx.ExecContext(ctx, lock); e != nil {
		return e
	}
	res, e := tx.ExecContext(ctx, "INSERT INTO telegram_updates(id) VALUES($1) ON CONFLICT DO NOTHING", in.ID)
	if e != nil {
		return e
	}
	n, _ := res.RowsAffected()
	if n > 0 && recipient > 0 {
		e = a.Store.eraseTelegramRecipientTx(ctx, tx, recipient, "telegram_stop")
	} else if n > 0 && a.Config.Telegram.Enabled && command != "" && in.Message != nil && in.Message.Chat.Type == "private" && in.Message.Chat.ID > 0 {
		event := "reply"
		var hint any
		if command == "/help" {
			event = "help"
		}
		if command == "/start" {
			event = "start"
			if len(fields) > 1 && strings.HasPrefix(fields[1], "s_") {
				id, err := strconv.ParseInt(strings.TrimPrefix(fields[1], "s_"), 10, 64)
				if err != nil || id < 1 {
					id = 0
				}
				hint = id
			}
		}
		// Store templates only, never incoming text/profile data; replies cannot turn into subscriptions.
		key := a.Store.privacyDigest("telegram-chat", fmt.Sprint(in.Message.Chat.ID))
		if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,184023))", key); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO telegram_outbox(reply_update_id,recipient,recipient_key,event,store_hint,expires_at)
   SELECT $1,$2,$3,$4,$5,now()+interval '1 hour' WHERE (SELECT count(*) FROM telegram_outbox WHERE recipient=$2 AND state='pending' AND expires_at>now())<5 ON CONFLICT DO NOTHING`, in.ID, in.Message.Chat.ID, key, event, hint)
	}
	if e == nil && pollLease != "" {
		_, e = tx.ExecContext(ctx, "UPDATE telegram_polling SET next_offset=GREATEST(next_offset,$1) WHERE id=1 AND lease=$2", in.ID+1, pollLease)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		return e
	}
	a.wakeTelegram()
	return nil
}
