package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pollingResponse(value any) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(mustJSON(map[string]any{"ok": true, "result": value}))))}
}

func pollingClient(a *API, updates func(*http.Request) (*http.Response, error)) *http.Client {
	return &http.Client{Transport: telegramTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			return pollingResponse(map[string]any{"id": 123, "is_bot": true, "username": a.Config.Telegram.BotUsername}), nil
		case strings.HasSuffix(r.URL.Path, "/getWebhookInfo"):
			return pollingResponse(map[string]string{"url": ""}), nil
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			return updates(r)
		default:
			return nil, errors.New("unexpected polling API method")
		}
	})}
}

func TestTelegramPollingCursorAndReplay(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	var offsets []int64
	a.Config.Telegram.Client = pollingClient(a, func(r *http.Request) (*http.Response, error) {
		var body struct {
			Offset         int64
			Timeout, Limit int
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Timeout != 0 || body.Limit != 20 {
			t.Fatal("unbounded or short polling")
		}
		offsets = append(offsets, body.Offset)
		return pollingResponse([]any{
			map[string]any{"update_id": 1000, "message": map[string]any{"text": "/start", "from": map[string]string{"first_name": "NEVER STORE"}, "chat": map[string]any{"id": 123, "type": "private"}}},
		}), nil
	})
	prepared := false
	for i := 0; i < 2; i++ {
		// Simulate process restart and a replay after a lost response.
		prepared = false
		claimed, err := a.pollTelegramCycle(context.Background(), &prepared, 0)
		if !claimed || err != nil {
			t.Fatalf("cycle %d: claimed=%v err=%v", i, claimed, err)
		}
	}
	if len(offsets) != 2 || offsets[0] != 0 || offsets[1] != 1001 {
		t.Fatalf("cursor not durable: %v", offsets)
	}
	var count int
	var raw string
	if err := s.DB.QueryRow("SELECT count(*),COALESCE(string_agg(row_to_json(b)::text,''),'') FROM telegram_outbox b").Scan(&count, &raw); err != nil {
		t.Fatal(err)
	}
	if count != 1 || strings.Contains(raw, "NEVER STORE") {
		t.Fatal("duplicate reply or profile retained")
	}
}

func TestTelegramPollingFailedCommitDoesNotAcknowledge(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	if _, err := s.DB.Exec("ALTER TABLE telegram_outbox ADD CONSTRAINT synthetic_poll_failure CHECK(false)"); err != nil {
		t.Fatal(err)
	}
	a.Config.Telegram.Client = pollingClient(a, func(*http.Request) (*http.Response, error) {
		return pollingResponse([]any{map[string]any{"update_id": 2000, "message": map[string]any{"text": "/start", "chat": map[string]any{"id": 123, "type": "private"}}}}), nil
	})
	prepared := false
	if _, err := a.pollTelegramCycle(context.Background(), &prepared, 0); err == nil {
		t.Fatal("expected storage failure")
	}
	var offset int64
	var count int
	if err := s.DB.QueryRow("SELECT next_offset,(SELECT count(*) FROM telegram_updates) FROM telegram_polling").Scan(&offset, &count); err != nil {
		t.Fatal(err)
	}
	if offset != 0 || count != 0 {
		t.Fatal("failed command was acknowledged")
	}
	if _, err := s.DB.Exec("ALTER TABLE telegram_outbox DROP CONSTRAINT synthetic_poll_failure; UPDATE telegram_polling SET next_attempt_at=now()"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.pollTelegramCycle(context.Background(), &prepared, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow("SELECT next_offset FROM telegram_polling").Scan(&offset); err != nil || offset != 2001 {
		t.Fatalf("retry did not recover: %d %v", offset, err)
	}
}

func TestTelegramPollingSingleReaderAndCancellation(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	entered := make(chan struct{})
	a.Config.Telegram.Client = pollingClient(a, func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { prepared := false; _, err := a.pollTelegramCycle(ctx, &prepared, 0); done <- err }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("reader did not start")
	}
	prepared := false
	if claimed, err := a.pollTelegramCycle(context.Background(), &prepared, 0); claimed || err != nil {
		t.Fatal("second reader bypassed lease")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("poll did not cancel")
	}
	var released bool
	if err := s.DB.QueryRow("SELECT lease IS NULL FROM telegram_polling").Scan(&released); err != nil || !released {
		t.Fatal("lease not released on cancellation")
	}
}

func TestTelegramPollingFloodWaitSharedAndExpiredLease(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	var calls atomic.Int32
	a.Config.Telegram.Client = pollingClient(a, func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: 429, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"ok":false,"error_code":429,"parameters":{"retry_after":600}}`))}, nil
	})
	prepared := false
	if _, err := a.pollTelegramCycle(context.Background(), &prepared, 0); err == nil {
		t.Fatal("expected flood wait")
	}
	var respected bool
	if err := s.DB.QueryRow("SELECT next_attempt_at>now()+interval '590 seconds' AND error_code='poll_429' FROM telegram_polling").Scan(&respected); err != nil || !respected {
		t.Fatal("flood wait not persisted")
	}
	if claimed, err := a.pollTelegramCycle(context.Background(), &prepared, 0); claimed || err != nil || calls.Load() != 1 {
		t.Fatal("another reader bypassed flood wait")
	}
	if _, err := s.DB.Exec("UPDATE telegram_polling SET lease='expired',lease_until=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	if err := a.processTelegramUpdate(context.Background(), telegramIncomingUpdate{ID: 1000}, "expired"); err == nil {
		t.Fatal("expired lease updated cursor")
	}
}

func TestTelegramPollingInitializationSafety(t *testing.T) {
	for _, other := range []bool{false, true} {
		a := &API{Config: Config{Origin: "https://shop.example", Telegram: TelegramConfig{BotUsername: "SyntheticTestBot"}}}
		deleted := false
		a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(r *http.Request) (*http.Response, error) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/getMe"):
				return pollingResponse(map[string]any{"id": 123, "is_bot": true, "username": "SyntheticTestBot"}), nil
			case strings.HasSuffix(r.URL.Path, "/getWebhookInfo"):
				url := a.Config.Origin + "/api/telegram/webhook"
				if other {
					url = "https://another.example/api/telegram/webhook"
				}
				return pollingResponse(map[string]string{"url": url}), nil
			case strings.HasSuffix(r.URL.Path, "/deleteWebhook"):
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if drop, ok := body["drop_pending_updates"].(bool); !ok || drop {
					t.Fatal("pending updates would be dropped")
				}
				deleted = true
				return pollingResponse(true), nil
			}
			return nil, errors.New("unexpected method")
		})}
		_, _, err := a.prepareTelegramPolling(context.Background())
		if (err != nil) != other || deleted == other {
			t.Fatal("unsafe webhook takeover")
		}
	}
}

func TestTelegramPollingReconcilesWithdrawalBeforeSending(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	a.Config.Telegram.UpdateMode = "long_polling"
	session := telegramTestSession(t, a, 123)
	_, _ = telegramTestQueuedCheckout(t, a, s, session)
	var polled, sends int
	a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			return pollingResponse(map[string]any{"id": 123, "is_bot": true, "username": a.Config.Telegram.BotUsername}), nil
		case strings.HasSuffix(r.URL.Path, "/getWebhookInfo"):
			return pollingResponse(map[string]string{"url": ""}), nil
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			polled++
			var body struct{ Timeout int }
			_ = json.NewDecoder(r.Body).Decode(&body)
			if polled <= 2 && body.Timeout != 0 {
				t.Fatal("startup did not drain queued events")
			}
			if polled == 3 && body.Timeout != 25 {
				t.Fatal("healthy receiver did not use long polling")
			}
			if polled == 1 {
				return pollingResponse([]any{map[string]any{"update_id": 3000, "message": map[string]any{"text": "/stop", "chat": map[string]any{"id": 123, "type": "private"}}}}), nil
			}
			return pollingResponse([]any{}), nil
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			sends++
			return pollingResponse(map[string]int{"message_id": 1}), nil
		}
		return nil, errors.New("unexpected method")
	})}
	if err := a.ResetTelegramReceiver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, err := a.DispatchTelegram(context.Background(), 1); err != nil || n != 0 {
		t.Fatal("sent before withdrawal reconciliation")
	}
	prepared := false
	for i := 0; i < 3; i++ {
		if _, err := a.pollTelegramCycle(context.Background(), &prepared, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.DispatchTelegram(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.DB.QueryRow("SELECT count(*) FROM telegram_subscriptions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if sends != 0 || count != 0 {
		t.Fatal("queued withdrawal did not prevent notification")
	}
}

func TestTelegramPollingRejectsWrongBotAndMalformedResponse(t *testing.T) {
	a := &API{Config: Config{Telegram: TelegramConfig{BotUsername: "ExpectedBot"}}}
	a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) {
		return pollingResponse(map[string]any{"id": 1, "is_bot": true, "username": "WrongBot"}), nil
	})}
	if _, _, err := a.prepareTelegramPolling(context.Background()); err == nil {
		t.Fatal("wrong bot accepted")
	}
	for _, body := range []string{`{"ok":true}`, `{"ok":true,"result":null}`, `{"ok":true,"result":{}}`, strings.Repeat("x", 200)} {
		a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})}
		var updates []telegramIncomingUpdate
		if _, _, err := a.telegramJSON(context.Background(), "getUpdates", map[string]any{}, &updates, time.Second, 100); err == nil {
			t.Fatal("malformed or oversized updates accepted")
		}
	}
}

func TestTelegramRouteValidationAndSanitizedErrors(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "example.com", "::1", "149.154.167.220:443"} {
		config := TelegramConfig{APIIPv4: ip}
		if err := config.prepareTransport(); err == nil {
			t.Fatalf("unsafe override accepted: %s", ip)
		}
	}
	config := TelegramConfig{APIIPv4: "149.154.167.220", UpdateMode: "long_polling"}
	if err := config.prepareTransport(); err != nil {
		t.Fatal(err)
	}
	transport := config.Client.Transport.(*http.Transport)
	if transport.Proxy != nil || (transport.TLSClientConfig != nil && transport.TLSClientConfig.InsecureSkipVerify) {
		t.Fatal("unsafe TLS or proxy")
	}
	if conn, err := transport.DialContext(context.Background(), "tcp", "another.example:443"); err == nil {
		conn.Close()
		t.Fatal("override permits another destination")
	}
	a := &API{Config: Config{Telegram: TelegramConfig{BotToken: "DO_NOT_LEAK", Client: &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("DO_NOT_LEAK") })}}}}
	_, _, err := a.telegramJSON(context.Background(), "getUpdates", map[string]any{}, nil, time.Second, 100)
	if err == nil || strings.Contains(err.Error(), "DO_NOT_LEAK") {
		t.Fatal("transport error exposes credentials")
	}
}
