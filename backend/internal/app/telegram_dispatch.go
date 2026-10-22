package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// All messages share <=10 attempts/s and >=1.1s between attempts to one chat.
// Telegram's retry_after always takes precedence over these conservative defaults.
const telegramSendGap = 100 * time.Millisecond

type telegramResponse struct {
	OK         bool `json:"ok"`
	Code       int  `json:"error_code"`
	Parameters struct {
		Retry int64 `json:"retry_after"`
	} `json:"parameters"`
	Result struct {
		ID       int64  `json:"id"`
		IsBot    bool   `json:"is_bot"`
		Username string `json:"username"`
	} `json:"result"`
}

func (a *API) telegramRequest(ctx context.Context, method string, payload any) (telegramResponse, int, time.Duration, error) {
	var out telegramResponse
	var result any
	if method == "getMe" {
		result = &out.Result
	}
	code, retry, err := a.telegramJSON(ctx, method, payload, result, 2*time.Second, 64<<10)
	out.OK, out.Code = err == nil, code
	return out, code, retry, err
}

// Network errors deliberately omit the request URL: it contains the bot token.
func (a *API) telegramJSON(ctx context.Context, method string, payload, result any, timeout time.Duration, limit int64) (int, time.Duration, error) {
	var out struct {
		OK         bool `json:"ok"`
		Code       int  `json:"error_code"`
		Parameters struct {
			Retry int64 `json:"retry_after"`
		} `json:"parameters"`
		Result json.RawMessage `json:"result"`
	}
	sendCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, e := http.NewRequestWithContext(sendCtx, "POST", "https://api.telegram.org/bot"+a.Config.Telegram.BotToken+"/"+method, strings.NewReader(string(mustJSON(payload))))
	if e != nil {
		return 0, 0, errors.New("telegram request configuration")
	}
	req.Header.Set("Content-Type", "application/json")
	client := a.Config.Telegram.Client
	if client == nil {
		client = &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, e := client.Do(req)
	if e != nil {
		return 0, 0, errors.New("telegram transport unavailable")
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit || json.Unmarshal(data, &out) != nil {
		return res.StatusCode, 0, errors.New("telegram invalid response")
	}
	if out.OK && res.StatusCode == 200 {
		if result != nil && (len(out.Result) == 0 || string(out.Result) == "null" || json.Unmarshal(out.Result, result) != nil) {
			return 200, 0, errors.New("telegram invalid result")
		}
		return 200, 0, nil
	}
	code := out.Code
	if code == 0 {
		code = res.StatusCode
	}
	// Leave room for the cooldown safety margin even for an invalid huge response.
	retry := time.Duration(min(max(out.Parameters.Retry, 0), int64((1<<63-1-int64(time.Second))/int64(time.Second)))) * time.Second
	return code, retry, errors.New("telegram delivery rejected")
}

type telegramJob struct {
	ID, OrderID, Recipient, UpdateID, StoreHint int64
	Event, Key                                  string
	Attempts                                    int
}

func (a *API) telegramPayload(ctx context.Context, j telegramJob) (map[string]any, bool, error) {
	entry := a.Config.Origin + "/tg/"
	text := ""
	buttons := [][]any{}
	button := func(label, path string) any {
		return map[string]any{"text": label, "web_app": map[string]string{"url": path}}
	}
	if j.OrderID != 0 {
		var number int64
		var status, handle, address string
		e := a.Store.DB.QueryRowContext(ctx, `SELECT o.number,o.status,t.handle,COALESCE(o.shop->>'address','') FROM telegram_subscriptions t JOIN orders o ON o.id=t.order_id WHERE t.order_id=$1 AND t.recipient=$2 AND (o.closed_at IS NULL OR o.closed_at>now()-interval '7 days')`, j.OrderID, j.Recipient).Scan(&number, &status, &handle, &address)
		if e == sql.ErrNoRows {
			return nil, false, nil
		}
		if e != nil {
			return nil, false, e
		}
		if status == "completed" || (status == "cancelled" && j.Event != "cancelled") || (j.Event == "ready" && status != "ready") || (j.Event == "accepted" && status == "ready") {
			return nil, false, nil
		}
		label := map[string]string{"accepted": "Заказ принят", "ready": "Заказ готов — можно забирать", "cancelled": "Заказ отменён"}[j.Event]
		text = fmt.Sprintf("Заказ №%d\n%s\n%s", number, address, label)
		buttons = [][]any{{button("Статус заказа", entry+"order/"+handle)}}
	} else {
		var valid bool
		if e := a.Store.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM telegram_outbox WHERE id=$1 AND recipient=$2 AND expires_at>now())", j.ID, j.Recipient).Scan(&valid); e != nil {
			return nil, false, e
		}
		if !valid {
			return nil, false, nil
		}
		switch j.Event {
		case "start":
			if j.StoreHint >= 0 {
				var slug string
				e := a.Store.DB.QueryRowContext(ctx, "SELECT slug FROM stores WHERE id=$1 AND published AND NOT archived", j.StoreHint).Scan(&slug)
				if e != nil && e != sql.ErrNoRows {
					return nil, false, e
				}
				if e == nil {
					entry += "s/" + url.PathEscape(slug)
				} else {
					entry += "locations"
				}
			}
			text = "Закажите заранее, заберите и оплатите на месте. Уведомления о конкретном заказе можно включить при оформлении; /stop отключает их. Вопросы и обращения — по кнопке «Помощь» или /help."
			buttons = append(buttons, []any{button("Заказать", entry)})
		case "help":
			text = "Ответы на вопросы и переписка с владельцем — в разделе помощи. Сообщения, отправленные прямо в бот, не передаются владельцу. Ответы проверяйте на странице обращения; срочные изменения заказа решайте с точкой."
		default:
			text = "Это сообщение не передано владельцу. Для вопроса или обращения откройте «Помощь»: там можно прочитать FAQ и получить личную ссылку на переписку."
		}
		buttons = append(buttons, []any{button("Помощь", a.Config.Origin+"/tg/help")})
	}
	return map[string]any{"chat_id": j.Recipient, "text": text, "reply_markup": map[string]any{"inline_keyboard": buttons}}, true, nil
}

func (a *API) claimTelegram(ctx context.Context, lease string) (*telegramJob, error) {
	tx, e := a.Store.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var j telegramJob
	e = tx.QueryRowContext(ctx, `SELECT b.id,COALESCE(b.order_id,0),COALESCE(t.recipient,b.recipient),b.event,b.attempts,COALESCE(b.reply_update_id,0),COALESCE(b.store_hint,-1)
 FROM telegram_outbox b LEFT JOIN telegram_subscriptions t ON t.order_id=b.order_id LEFT JOIN orders o ON o.id=b.order_id
 WHERE b.state='pending' AND b.next_at<=now() AND (b.lease_until IS NULL OR b.lease_until<now())
 AND ((b.order_id IS NOT NULL AND (o.closed_at IS NULL OR o.closed_at>now()-interval '7 days')) OR (b.reply_update_id IS NOT NULL AND b.expires_at>now()))
 AND NOT EXISTS(SELECT 1 FROM telegram_chat_limits l WHERE l.key=b.recipient_key AND l.next_at>now())
 ORDER BY CASE WHEN b.event IN ('ready','cancelled') THEN 0 ELSE 1 END,b.id FOR UPDATE OF b SKIP LOCKED LIMIT 1`).Scan(&j.ID, &j.OrderID, &j.Recipient, &j.Event, &j.Attempts, &j.UpdateID, &j.StoreHint)
	if e == sql.ErrNoRows {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	j.Key = a.Store.privacyDigest("telegram-chat", fmt.Sprint(j.Recipient))
	res, e := tx.ExecContext(ctx, `INSERT INTO telegram_chat_limits(key,next_at) VALUES($1,now()+interval '1.1 seconds') ON CONFLICT(key) DO UPDATE SET next_at=EXCLUDED.next_at,expires_at=now()+interval '23 hours' WHERE telegram_chat_limits.next_at<=now()`, j.Key)
	if e != nil {
		return nil, e
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		_, e = tx.ExecContext(ctx, "UPDATE telegram_outbox SET recipient_key=$1,next_at=(SELECT next_at FROM telegram_chat_limits WHERE key=$1) WHERE id=$2", j.Key, j.ID)
		if e != nil {
			return nil, e
		}
		return nil, tx.Commit()
	}
	res, e = tx.ExecContext(ctx, `UPDATE telegram_health SET next_send_at=now()+interval '0.1 seconds' WHERE id=1 AND lease=$1 AND paused_code='' AND (cooldown_until IS NULL OR cooldown_until<=now())`, lease)
	if e != nil {
		return nil, e
	}
	n, _ = res.RowsAffected()
	if n == 0 {
		return nil, nil
	}
	_, e = tx.ExecContext(ctx, "UPDATE telegram_outbox SET lease=$1,lease_until=now()+interval '30 seconds',recipient_key=$2,attempts=attempts+1 WHERE id=$3", lease, j.Key, j.ID)
	if e != nil {
		return nil, e
	}
	j.Attempts++
	return &j, tx.Commit()
}

func (a *API) finishTelegram(ctx context.Context, lease string, j telegramJob, code int, retry time.Duration, sendErr error) error {
	tx, e := a.Store.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	state, lastError := "sent", ""
	attempts := j.Attempts
	delay := time.Duration(1<<min(max(attempts-1, 0), 5))*time.Minute + time.Duration(rand.IntN(1000))*time.Millisecond
	pause := ""
	if sendErr != nil {
		state = "pending"
		lastError = fmt.Sprintf("delivery_%d", code)
		if code == 401 || code == 404 {
			pause = lastError
			attempts--
		}
		if code == 429 {
			attempts--
			retry = max(retry, time.Second)
			delay = max(delay, retry)
		}
		if (code >= 400 && code < 500 && code != 401 && code != 404 && code != 429) || (attempts >= 12 && code != 429 && pause == "") {
			state = "failed"
		}
	}
	_, e = tx.ExecContext(ctx, `UPDATE telegram_outbox SET state=$1,next_at=now()+$2::interval,lease=NULL,lease_until=NULL,attempts=$3,last_error=$4,sent_at=CASE WHEN $1='sent' THEN now() ELSE sent_at END WHERE id=$5 AND lease=$6`, state, fmt.Sprintf("%f seconds", delay.Seconds()), attempts, lastError, j.ID, lease)
	if e != nil {
		return e
	}
	cooldown := time.Duration(0)
	if code == 429 {
		cooldown = retry + 100*time.Millisecond
	}
	_, e = tx.ExecContext(ctx, `UPDATE telegram_health SET error_code=CASE WHEN $1<>'' THEN $1 ELSE error_code END,last_error_at=CASE WHEN $1<>'' THEN now() ELSE last_error_at END,last_sent=CASE WHEN $2 THEN now() ELSE last_sent END,paused_code=CASE WHEN $3<>'' THEN $3 ELSE paused_code END,cooldown_until=CASE WHEN $4::double precision>0 THEN GREATEST(COALESCE(cooldown_until,now()),now()+$4*interval '1 second') ELSE cooldown_until END WHERE id=1 AND lease=$5`, lastError, sendErr == nil, pause, cooldown.Seconds(), lease)
	if e != nil {
		return e
	}
	return tx.Commit()
}

// Leases coordinate every HTTP/CLI/worker sender. No transaction spans HTTP.
func (a *API) DispatchTelegram(ctx context.Context, batch int) (int, error) {
	if !a.Store.Telegram.configured() {
		return 0, nil
	}
	if a.Config.Telegram.UpdateMode == "long_polling" {
		var ready bool
		if err := a.Store.DB.QueryRowContext(ctx, "SELECT COALESCE(caught_up AND last_success_at>now()-interval '60 seconds',false) FROM telegram_polling WHERE id=1").Scan(&ready); err != nil {
			return 0, err
		}
		if !ready {
			return 0, nil
		}
	}
	if batch < 1 || batch > 50 {
		return 0, errors.New("invalid dispatch batch")
	}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	lease := randomToken()
	fingerprint := a.Store.privacyDigest("telegram-bot", a.Config.Telegram.BotToken)
	res, e := a.Store.DB.ExecContext(ctx, `UPDATE telegram_health SET last_dispatch=now(),lease=$1,lease_until=now()+interval '30 seconds',
 paused_code=CASE WHEN bot_fingerprint<>'' AND bot_fingerprint<>$2 THEN 'bot_changed' ELSE paused_code END,
 bot_fingerprint=CASE WHEN bot_fingerprint='' THEN $2 ELSE bot_fingerprint END
 WHERE id=1 AND (lease_until IS NULL OR lease_until<now()) AND paused_code=''
 AND (cooldown_until IS NULL OR cooldown_until<=now()) AND (next_send_at IS NULL OR next_send_at<=now())`, lease, fingerprint)
	if e != nil {
		return 0, e
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return 0, nil
	}
	defer func() {
		release, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, _ = a.Store.DB.ExecContext(release, "UPDATE telegram_health SET lease=NULL,lease_until=NULL WHERE id=1 AND lease=$1", lease)
	}()
	processed := 0
	for processed < batch && ctx.Err() == nil {
		j, e := a.claimTelegram(ctx, lease)
		if e != nil {
			return processed, e
		}
		if j == nil {
			break
		}
		payload, eligible, e := a.telegramPayload(ctx, *j)
		if e != nil {
			return processed, e
		}
		if !eligible {
			_, e = a.Store.DB.ExecContext(ctx, "UPDATE telegram_outbox SET state='skipped',lease=NULL,lease_until=NULL WHERE id=$1 AND lease=$2", j.ID, lease)
			if e != nil {
				return processed, e
			}
			processed++
			continue
		}
		_, code, retry, sendErr := a.telegramRequest(ctx, "sendMessage", payload)
		finish, done := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		e = a.finishTelegram(finish, lease, *j, code, retry, sendErr)
		done()
		if e != nil {
			return processed, e
		}
		processed++
		if code == 403 {
			if e = a.Store.eraseTelegramRecipient(ctx, j.Recipient, "telegram_blocked"); e != nil {
				return processed, e
			}
		}
		if code == 429 || code == 401 || code == 404 {
			break
		}
		if processed < batch {
			select {
			case <-ctx.Done():
				return processed, nil
			case <-time.After(telegramSendGap):
			}
		}
	}
	return processed, nil
}

func (a *API) wakeTelegram() {
	select {
	case a.telegramWake <- struct{}{}:
	default:
	}
}
func (a *API) RunTelegramWorker(ctx context.Context) {
	if !a.Config.Telegram.Enabled {
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var lastError time.Time
	for ctx.Err() == nil {
		n, e := a.DispatchTelegram(ctx, 50)
		if e != nil && ctx.Err() == nil && time.Since(lastError) > time.Minute {
			log.Printf("Telegram worker unavailable (%T)", e)
			lastError = time.Now()
		}
		if e == nil && n > 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-a.telegramWake:
		case <-ticker.C:
		}
	}
}
