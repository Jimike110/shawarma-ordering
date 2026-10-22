package app

import (
	"database/sql"
	"net/http"
	"strings"
	"time"
)

func (a *API) telegramHealth(w http.ResponseWriter, r *http.Request) {
	var pending, failed int
	var oldest, last, sent, cooldown, lastError *time.Time
	var code, pause string
	e := a.Store.DB.QueryRowContext(r.Context(), `WITH eligible AS (
 SELECT b.* FROM telegram_outbox b LEFT JOIN orders o ON o.id=b.order_id
 WHERE (b.reply_update_id IS NOT NULL AND b.expires_at>now()) OR (b.order_id IS NOT NULL AND (o.closed_at IS NULL OR o.closed_at>now()-interval '7 days')))
 SELECT (SELECT count(*) FROM eligible WHERE state='pending'),(SELECT count(*) FROM eligible WHERE state='failed'),
 (SELECT min(created_at) FROM eligible WHERE state='pending'),last_dispatch,last_sent,error_code,paused_code,cooldown_until,last_error_at FROM telegram_health WHERE id=1`).Scan(&pending, &failed, &oldest, &last, &sent, &code, &pause, &cooldown, &lastError)
	if e != nil {
		fail(w, e)
		return
	}
	var pollSuccess *time.Time
	var pollError string
	if e = a.Store.DB.QueryRowContext(r.Context(), "SELECT last_success_at,error_code FROM telegram_polling WHERE id=1").Scan(&pollSuccess, &pollError); e != nil {
		fail(w, e)
		return
	}
	mode := a.Config.Telegram.UpdateMode
	if mode == "" {
		mode = "webhook"
	}
	reply(w, 200, map[string]any{"configured": a.Store.Telegram.configured(), "bot_username": a.Config.Telegram.BotUsername, "pending": pending, "failed": failed, "oldest_pending_at": oldest, "last_dispatch_at": last, "last_sent_at": sent, "error_code": code, "paused_code": pause, "cooldown_until": cooldown, "last_error_at": lastError, "update_mode": mode, "api_ip_override": a.Config.Telegram.APIIPv4 != "", "last_poll_at": pollSuccess, "poll_error_code": pollError})
}

func (a *API) telegramRecover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Retry bool `json:"retry_failed"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !a.Store.Telegram.configured() {
		fail(w, problem(409, "Настройте Telegram на сервере перед проверкой подключения."))
		return
	}
	var cooldown *time.Time
	if e := a.Store.DB.QueryRowContext(r.Context(), "SELECT cooldown_until FROM telegram_health WHERE id=1").Scan(&cooldown); e != nil {
		fail(w, e)
		return
	}
	if cooldown != nil && cooldown.After(time.Now()) {
		fail(w, problem(409, "Telegram запросил паузу. Дождитесь её завершения."))
		return
	}
	out, code, retry, e := a.telegramRequest(r.Context(), "getMe", map[string]any{})
	if code == 429 {
		_, err := a.Store.DB.ExecContext(r.Context(), `UPDATE telegram_health SET cooldown_until=GREATEST(COALESCE(cooldown_until,now()),now()+$1*interval '1 second'),error_code='delivery_429',last_error_at=now() WHERE id=1`, max(retry, time.Second).Seconds())
		if err != nil {
			fail(w, err)
			return
		}
		fail(w, problem(409, "Telegram запросил паузу. Дождитесь её завершения."))
		return
	}
	if e != nil || !out.Result.IsBot || out.Result.ID < 1 || !strings.EqualFold(out.Result.Username, a.Config.Telegram.BotUsername) {
		fail(w, problem(502, "Проверка Telegram не пройдена. Проверьте токен и имя бота в конфигурации сервера."))
		return
	}
	tx, e := a.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, e)
		return
	}
	defer tx.Rollback()
	var active sql.NullTime
	if e = tx.QueryRowContext(r.Context(), "SELECT lease_until,cooldown_until FROM telegram_health WHERE id=1 FOR UPDATE").Scan(&active, &cooldown); e != nil {
		fail(w, e)
		return
	}
	if (active.Valid && active.Time.After(time.Now())) || (cooldown != nil && cooldown.After(time.Now())) {
		fail(w, problem(409, "Отправка или пауза ещё выполняется. Повторите проверку чуть позже."))
		return
	}
	var n int64
	if in.Retry {
		res, err := tx.ExecContext(r.Context(), `UPDATE telegram_outbox b SET state='pending',attempts=0,next_at=now(),last_error='',lease=NULL,lease_until=NULL
   WHERE state='failed' AND ((reply_update_id IS NOT NULL AND expires_at>now()) OR EXISTS(SELECT 1 FROM orders o JOIN telegram_subscriptions t ON t.order_id=o.id WHERE o.id=b.order_id AND (o.closed_at IS NULL OR o.closed_at>now()-interval '7 days')))`)
		if err != nil {
			fail(w, err)
			return
		}
		n, _ = res.RowsAffected()
	}
	_, e = tx.ExecContext(r.Context(), "UPDATE telegram_health SET paused_code='',error_code='',bot_fingerprint=$1 WHERE id=1", a.Store.privacyDigest("telegram-bot", a.Config.Telegram.BotToken))
	if e == nil {
		e = auditDetails(r.Context(), tx, "telegram.recover", "business", mustJSON(map[string]any{"retried": n}))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		fail(w, e)
		return
	}
	a.wakeTelegram()
	reply(w, 200, map[string]any{"ok": true, "retried": n})
}
