package app

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
)

// Called before starting either worker on server startup. This conservatively
// pauses sends until queued /stop and block events have been reconciled.
func (a *API) ResetTelegramReceiver(ctx context.Context) error {
	if !a.Config.Telegram.configured() || a.Config.Telegram.UpdateMode != "long_polling" {
		return nil
	}
	_, err := a.Store.DB.ExecContext(ctx, "UPDATE telegram_polling SET caught_up=false WHERE id=1")
	return err
}

// One database lease owns the outstanding getUpdates request. No database
// connection or transaction is held while waiting on Telegram.
func (a *API) RunTelegramUpdates(ctx context.Context) {
	if !a.Config.Telegram.configured() || a.Config.Telegram.UpdateMode != "long_polling" {
		return
	}
	prepared, failures := false, 0
	var lastLog time.Time
	for ctx.Err() == nil {
		claimed, err := a.pollTelegramCycle(ctx, &prepared, failures)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			failures = min(failures+1, 5)
			if time.Since(lastLog) > time.Minute {
				log.Printf("Telegram update polling unavailable (%T)", err)
				lastLog = time.Now()
			}
		} else if claimed {
			failures = 0
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// Before removing a webhook, verify the bot and refuse to take over another
// environment's endpoint. Pending updates are explicitly preserved.
func (a *API) prepareTelegramPolling(ctx context.Context) (int, time.Duration, error) {
	bot, code, retry, err := a.telegramRequest(ctx, "getMe", map[string]any{})
	if err != nil {
		return code, retry, err
	}
	if !bot.Result.IsBot || bot.Result.ID < 1 || !strings.EqualFold(bot.Result.Username, a.Config.Telegram.BotUsername) {
		return 0, 0, errors.New("telegram polling bot identity mismatch")
	}
	var webhook struct {
		URL string `json:"url"`
	}
	code, retry, err = a.telegramJSON(ctx, "getWebhookInfo", map[string]any{}, &webhook, 2*time.Second, 64<<10)
	if err != nil {
		return code, retry, err
	}
	if webhook.URL == "" {
		return code, 0, nil
	}
	if webhook.URL != a.Config.Origin+"/api/telegram/webhook" {
		return 0, 0, errors.New("telegram polling refuses another environment's webhook")
	}
	var removed bool
	code, retry, err = a.telegramJSON(ctx, "deleteWebhook", map[string]any{"drop_pending_updates": false}, &removed, 2*time.Second, 64<<10)
	if err == nil && !removed {
		err = errors.New("telegram webhook removal not confirmed")
	}
	return code, retry, err
}

func (a *API) pollTelegramCycle(parent context.Context, prepared *bool, failures int) (claimed bool, err error) {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	lease := randomToken()
	var offset int64
	var caughtUp bool
	err = a.Store.DB.QueryRowContext(ctx, `UPDATE telegram_polling SET lease=$1,lease_until=now()+interval '60 seconds'
 WHERE id=1 AND next_attempt_at<=now() AND (lease_until IS NULL OR lease_until<now()) RETURNING next_offset,caught_up`, lease).Scan(&offset, &caughtUp)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	claimed = true
	var code int
	var retry time.Duration
	defer func() {
		finish, done := context.WithTimeout(context.Background(), 2*time.Second)
		defer done()
		if err != nil && parent.Err() == nil {
			delay := time.Duration(1<<min(max(failures, 0), 5))*time.Second + time.Duration(rand.IntN(1000))*time.Millisecond
			delay = max(delay, retry)
			label := "poll_unavailable"
			if code == 429 {
				label = "poll_429"
			}
			if code == 409 {
				label = "poll_conflict"
				*prepared = false
			}
			_, _ = a.Store.DB.ExecContext(finish, `UPDATE telegram_polling SET lease=NULL,lease_until=NULL,error_code=$2,caught_up=false,
 next_attempt_at=now()+$3*interval '1 second' WHERE id=1 AND lease=$1`, lease, label, delay.Seconds())
		} else {
			_, _ = a.Store.DB.ExecContext(finish, `UPDATE telegram_polling SET lease=NULL,lease_until=NULL WHERE id=1 AND lease=$1`, lease)
		}
	}()
	if !*prepared {
		code, retry, err = a.prepareTelegramPolling(ctx)
		if err != nil {
			return claimed, err
		}
		*prepared = true
	}
	var updates []telegramIncomingUpdate
	wait := 25
	if !caughtUp {
		wait = 0
	} // Bounded startup/recovery drain before ordinary long polling.
	code, retry, err = a.telegramJSON(ctx, "getUpdates", map[string]any{
		"offset": offset, "limit": 20, "timeout": wait, "allowed_updates": []string{"message", "my_chat_member"},
	}, &updates, 30*time.Second, 1<<20)
	if err != nil {
		return claimed, err
	}
	if len(updates) > 20 {
		return claimed, errors.New("telegram update batch exceeds limit")
	}
	for _, update := range updates {
		if update.ID < 1 || update.ID == math.MaxInt64 {
			return claimed, errors.New("invalid telegram polling update")
		}
	}
	sort.Slice(updates, func(i, j int) bool { return updates[i].ID < updates[j].ID })
	for _, update := range updates {
		if err = a.processTelegramUpdate(ctx, update, lease); err != nil {
			return claimed, err
		}
	}
	_, err = a.Store.DB.ExecContext(ctx, `UPDATE telegram_polling SET last_success_at=now(),error_code='',next_attempt_at=now(),caught_up=caught_up OR $2
 WHERE id=1 AND lease=$1 AND lease_until>now()`, lease, len(updates) == 0)
	if err == nil && len(updates) == 0 {
		a.wakeTelegram()
	}
	return claimed, err
}
