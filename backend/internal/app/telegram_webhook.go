package app

import (
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func (a *API) telegramWebhook(w http.ResponseWriter, r *http.Request) {
	if len(a.Config.Telegram.WebhookSecret) < 32 || !hmac.Equal([]byte(r.Header.Get("X-Telegram-Bot-Api-Secret-Token")), []byte(a.Config.Telegram.WebhookSecret)) {
		fail(w, problem(403, "Недопустимый запрос."))
		return
	}
	var in struct {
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
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID < 1 {
		fail(w, problem(400, "Некорректное обновление."))
		return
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
	tx, e := a.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, e)
		return
	}
	defer tx.Rollback()
	// Only withdrawal needs the global replay/deletion lock. Ordinary commands do not block checkout.
	lock := "SELECT pg_advisory_xact_lock_shared(184020)"
	if recipient > 0 {
		lock = "SELECT pg_advisory_xact_lock(184020)"
	}
	if _, e = tx.ExecContext(r.Context(), lock); e != nil {
		fail(w, e)
		return
	}
	res, e := tx.ExecContext(r.Context(), "INSERT INTO telegram_updates(id) VALUES($1) ON CONFLICT DO NOTHING", in.ID)
	if e != nil {
		fail(w, e)
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		reply(w, 200, map[string]bool{"ok": true})
		return
	}
	if recipient > 0 {
		e = a.Store.eraseTelegramRecipientTx(r.Context(), tx, recipient, "telegram_stop")
	} else if a.Config.Telegram.Enabled && command != "" && in.Message != nil && in.Message.Chat.Type == "private" && in.Message.Chat.ID > 0 {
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
		if _, e = tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(hashtextextended($1,184023))", key); e != nil {
			fail(w, e)
			return
		}
		_, e = tx.ExecContext(r.Context(), `INSERT INTO telegram_outbox(reply_update_id,recipient,recipient_key,event,store_hint,expires_at)
   SELECT $1,$2,$3,$4,$5,now()+interval '1 hour' WHERE (SELECT count(*) FROM telegram_outbox WHERE recipient=$2 AND state='pending' AND expires_at>now())<5 ON CONFLICT DO NOTHING`, in.ID, in.Message.Chat.ID, key, event, hint)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		fail(w, e)
		return
	}
	a.wakeTelegram()
	reply(w, 200, map[string]bool{"ok": true})
}
