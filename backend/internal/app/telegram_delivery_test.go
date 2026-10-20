package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Regression tests for shared cooldowns, recoverable failures and status feedback.
func TestTelegramRegression429MustPauseAllSends(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	token := telegramTestSession(t, a, 123)
	_, _ = telegramTestCheckout(t, a, s, token)
	_, _ = telegramTestCheckout(t, a, s, token)
	_, err := s.DB.Exec("UPDATE telegram_outbox SET state='pending',next_at=now(),lease=NULL,lease_until=NULL")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec("UPDATE telegram_health SET last_dispatch=NULL,next_send_at=NULL")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	telegramDispatchNow(t, s)
	a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{"ok":false,"error_code":429,"parameters":{"retry_after":600}}`)), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: make(http.Header)}, nil
	})}
	if _, err = a.DispatchTelegram(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected initial throttled attempt; got %d", calls)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err = a.DispatchTelegram(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("Telegram asked for a 600-second pause, but another send occurred after 1.1 seconds: calls=%d", calls)
	}
}

func telegramUpdate(t *testing.T, a *API, id, recipient int64, text string) {
	t.Helper()
	raw := mustJSON(map[string]any{"update_id": id, "message": map[string]any{"chat": map[string]any{"id": recipient, "type": "private"}, "text": text}})
	r := httptest.NewRequest("POST", "/api/telegram/webhook", bytes.NewReader(raw))
	r.Header.Set("X-Telegram-Bot-Api-Secret-Token", a.Config.Telegram.WebhookSecret)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	mustStatus(t, w, 200)
	if strings.Contains(w.Body.String(), "sendMessage") {
		t.Fatal("webhook bypassed durable sender")
	}
}

func TestTelegramQueuedCommandsAndChatPacing(t *testing.T) {
	a, s, sent := telegramTestAPI(t)
	telegramUpdate(t, a, 100, 123, "/start s_1")
	telegramUpdate(t, a, 100, 123, "/start s_1")
	telegramUpdate(t, a, 101, 123, "/help")
	telegramUpdate(t, a, 102, 456, "PRIVATE INCOMING TEXT")
	var n int
	var raw string
	if e := s.DB.QueryRow("SELECT count(*),string_agg(row_to_json(b)::text,'') FROM telegram_outbox b").Scan(&n, &raw); e != nil {
		t.Fatal(e)
	}
	if n != 3 || strings.Contains(raw, "PRIVATE INCOMING TEXT") {
		t.Fatal("command deduplication or minimization failed")
	}
	if _, e := a.DispatchTelegram(context.Background(), 50); e != nil {
		t.Fatal(e)
	}
	if len(*sent) != 2 {
		t.Fatalf("expected one send per eligible chat, got %d", len(*sent))
	}
	time.Sleep(1150 * time.Millisecond)
	if _, e := a.DispatchTelegram(context.Background(), 50); e != nil {
		t.Fatal(e)
	}
	if len(*sent) != 3 || !strings.Contains(string(mustJSON(*sent)), "/tg/help") {
		t.Fatal("queued reply not recovered")
	}
}

func TestTelegramCheckoutDoesNotWaitForDeliveryAndWorkerRecovers(t *testing.T) {
	a, s, sent := telegramTestAPI(t)
	token := telegramTestSession(t, a, 123)
	_, order := telegramTestQueuedCheckout(t, a, s, token)
	if len(*sent) != 0 {
		t.Fatal("checkout synchronously sent a Telegram request")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); a.RunTelegramWorker(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		var state string
		if e := s.DB.QueryRow("SELECT state FROM telegram_outbox WHERE order_id=$1", order.ID).Scan(&state); e != nil {
			t.Fatal(e)
		}
		if state == "sent" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("worker did not deliver startup queue")
}

func TestTelegramOwnerRecoveryAndRoleBoundaries(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	token := telegramTestSession(t, a, 123)
	_, order := telegramTestQueuedCheckout(t, a, s, token)
	if e := s.BootstrapOwner(context.Background(), "owner", "Owner", testPassword); e != nil {
		t.Fatal(e)
	}
	owner := loginAccount(t, a, "owner", testPassword)
	fixtureAccount(t, s, "worker", []Membership{{1, "worker"}}, false)
	worker := loginAccount(t, a, "worker", testPassword)
	path := "/api/owner/telegram/recover"
	body := map[string]bool{"retry_failed": true}
	mustStatus(t, call(t, a, "POST", path, body, nil, a.Config.Origin), 401)
	mustStatus(t, call(t, a, "POST", path, body, worker, a.Config.Origin), 403)
	if _, e := s.DB.Exec("UPDATE sessions SET confirmed_at=now()-interval '6 minutes'"); e != nil {
		t.Fatal(e)
	}
	mustStatus(t, call(t, a, "POST", path, body, owner, a.Config.Origin), 403)
	mustStatus(t, call(t, a, "POST", "/api/auth/reauthenticate", map[string]string{"password": testPassword}, owner, a.Config.Origin), 200)
	if _, e := s.DB.Exec("UPDATE telegram_health SET paused_code='delivery_401'"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("UPDATE telegram_outbox SET state='failed',attempts=12 WHERE order_id=$1", order.ID); e != nil {
		t.Fatal(e)
	}
	a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{"id":1,"is_bot":true,"username":"WrongBot"}}`)), Header: make(http.Header)}, nil
	})}
	mustStatus(t, call(t, a, "POST", path, body, owner, a.Config.Origin), 502)
	a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{"id":1,"is_bot":true,"username":"SyntheticTestBot"}}`)), Header: make(http.Header)}, nil
	})}
	mustStatus(t, call(t, a, "POST", path, body, owner, a.Config.Origin), 200)
	mustStatus(t, call(t, a, "POST", path, body, owner, a.Config.Origin), 200)
	var state, pause string
	var attempts int
	if e := s.DB.QueryRow("SELECT state,attempts,(SELECT paused_code FROM telegram_health) FROM telegram_outbox WHERE order_id=$1", order.ID).Scan(&state, &attempts, &pause); e != nil {
		t.Fatal(e)
	}
	if state != "pending" || attempts != 0 || pause != "" {
		t.Fatal("recovery did not preserve/requeue job")
	}
	if _, e := s.DB.Exec("UPDATE telegram_health SET cooldown_until=now()+interval '10 minutes'"); e != nil {
		t.Fatal(e)
	}
	mustStatus(t, call(t, a, "POST", path, body, owner, a.Config.Origin), 409)
}

func TestTelegramReplyWithdrawalReplayAndExpiry(t *testing.T) {
	a, s, sent := telegramTestAPI(t)
	telegramUpdate(t, a, 200, 123, "/help")
	telegramUpdate(t, a, 201, 123, "/stop")
	var n int
	if e := s.DB.QueryRow("SELECT count(*) FROM telegram_outbox").Scan(&n); e != nil || n != 0 {
		t.Fatal("stop retained command recipient", e)
	}
	if _, e := s.DB.Exec("INSERT INTO telegram_outbox(reply_update_id,recipient,event,expires_at) VALUES(200,123,'help',now()+interval '1 hour')"); e != nil {
		t.Fatal(e)
	}
	// An older restored snapshot also lacks the newer destruction evidence.
	if _, e := s.DB.Exec("DELETE FROM privacy_destructions WHERE target_kind='telegram_reply'"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.ReplayPrivacyJournal(context.Background()); e != nil {
		t.Fatal(e)
	}
	if e := s.DB.QueryRow("SELECT count(*) FROM telegram_outbox").Scan(&n); e != nil || n != 0 {
		t.Fatal("journal restored withdrawn reply", e)
	}
	telegramUpdate(t, a, 202, 123, "/start")
	if _, e := s.DB.Exec("UPDATE telegram_outbox SET expires_at=now()-interval '1 second'"); e != nil {
		t.Fatal(e)
	}
	if _, e := a.DispatchTelegram(context.Background(), 10); e != nil {
		t.Fatal(e)
	}
	if len(*sent) != 0 {
		t.Fatal("expired command delivered")
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	if e = telegramSecurityCleanup(context.Background(), tx); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if e = s.DB.QueryRow("SELECT count(*) FROM telegram_outbox").Scan(&n); e != nil || n != 0 {
		t.Fatal("expired reply retained", e)
	}
}

func TestTelegramRegression401MustPreserveRecoverableJob(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	token := telegramTestSession(t, a, 123)
	_, order := telegramTestCheckout(t, a, s, token)
	if _, err := s.DB.Exec("UPDATE telegram_outbox SET state='pending',next_at=now() WHERE order_id=$1", order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("UPDATE telegram_health SET last_dispatch=NULL,next_send_at=NULL"); err != nil {
		t.Fatal(err)
	}
	telegramDispatchNow(t, s)
	a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader(`{"ok":false,"error_code":401}`)), Header: make(http.Header)}, nil
	})}
	if _, err := a.DispatchTelegram(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := s.DB.QueryRow("SELECT state FROM telegram_outbox WHERE order_id=$1", order.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending" {
		t.Fatalf("temporary token configuration problem made the job permanently %q", state)
	}
}

func TestTelegramRegression429MustNotExhaustDeliveryAttempts(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	token := telegramTestSession(t, a, 123)
	_, order := telegramTestCheckout(t, a, s, token)
	if _, err := s.DB.Exec("UPDATE telegram_outbox SET state='pending',next_at=now(),attempts=11 WHERE order_id=$1", order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("UPDATE telegram_health SET last_dispatch=NULL,next_send_at=NULL"); err != nil {
		t.Fatal(err)
	}
	telegramDispatchNow(t, s)
	a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{"ok":false,"error_code":429,"parameters":{"retry_after":600}}`)), Header: make(http.Header)}, nil
	})}
	if _, err := a.DispatchTelegram(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := s.DB.QueryRow("SELECT state FROM telegram_outbox WHERE order_id=$1", order.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending" {
		t.Fatalf("rate-limited notification was permanently %q instead of waiting for retry_after", state)
	}
}

func TestTelegramRegressionDeliveryMustDescribeCurrentStatus(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	token := telegramTestSession(t, a, 123)
	_, order := telegramTestCheckout(t, a, s, token)
	ctx := shopContext(context.Background(), 1)
	if _, err := s.UpdateOrder(ctx, order.ID, OrderUpdate{Status: "preparing"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateOrder(ctx, order.ID, OrderUpdate{Status: "ready"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("UPDATE telegram_outbox SET state=CASE WHEN event='accepted' THEN 'failed' ELSE 'sent' END WHERE order_id=$1", order.ID); err != nil {
		t.Fatal(err)
	}
	w := telegramCall(t, a, "GET", "/api/telegram/orders/"+order.TelegramHandle, nil, token)
	mustStatus(t, w, 200)
	var body struct {
		Delivery string `json:"telegram_delivery"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Delivery != "sent" {
		t.Fatalf("ready was delivered, but an old failed accepted event makes current delivery read %q", body.Delivery)
	}
	if _, err := s.UpdateOrder(ctx, order.ID, OrderUpdate{Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("UPDATE telegram_outbox SET state='pending' WHERE order_id=$1 AND event='ready'", order.ID); err != nil {
		t.Fatal(err)
	}
	w = telegramCall(t, a, "GET", "/api/telegram/orders/"+order.TelegramHandle, nil, token)
	mustStatus(t, w, 200)
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Delivery != "skipped" {
		t.Fatal("collected order incorrectly promised another readiness message")
	}
}

func TestTelegramSharedPacingAcrossDispatchers(t *testing.T) {
	a, _, _ := telegramTestAPI(t)
	for i := int64(1); i <= 12; i++ {
		telegramUpdate(t, a, 800+i, 900+i, "/help")
	}
	var mu sync.Mutex
	var attempts []time.Time
	a.Config.Telegram.Client = &http.Client{Transport: telegramTransport(func(*http.Request) (*http.Response, error) {
		mu.Lock()
		attempts = append(attempts, time.Now())
		mu.Unlock()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: make(http.Header)}, nil
	})}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.DispatchTelegram(context.Background(), 50); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(attempts) != 12 {
		t.Fatalf("expected 12 distinct queued replies, got %d", len(attempts))
	}
	for i := 1; i < len(attempts); i++ {
		if attempts[i].Sub(attempts[i-1]) < telegramSendGap {
			t.Fatal("parallel dispatch bypassed the bot-wide pace")
		}
	}
}

func TestTelegramTokenChangePausesWithoutSending(t *testing.T) {
	a, s, sent := telegramTestAPI(t)
	telegramUpdate(t, a, 900, 123, "/help")
	if _, err := a.DispatchTelegram(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	telegramDispatchNow(t, s)
	telegramUpdate(t, a, 901, 456, "/help")
	a.Config.Telegram.BotToken = "456:replacement-synthetic"
	if _, err := a.DispatchTelegram(context.Background(), 50); err != nil {
		t.Fatal(err)
	}
	var pause string
	if err := s.DB.QueryRow("SELECT paused_code FROM telegram_health").Scan(&pause); err != nil {
		t.Fatal(err)
	}
	if pause != "bot_changed" || len(*sent) != 1 {
		t.Fatal("changed credentials bypassed owner identity verification")
	}
}
