package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func supportFixture(t *testing.T, s *Store) int64 {
	t.Helper()
	o := testOperator()
	o.Support = true
	policy, consent := privacyTexts(o)
	var id int64
	if e := s.DB.QueryRow("INSERT INTO privacy_versions(template_version,operator,policy,consent,support_consent) VALUES($1,$2,$3,$4,$5) RETURNING id", privacyTemplate, mustJSON(o), policy, consent, supportConsentText(o)).Scan(&id); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("UPDATE privacy_settings SET current_version=$1", id); e != nil {
		t.Fatal(e)
	}
	return id
}
func supportCall(t *testing.T, a *API, method, path, token string, in any) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(mustJSON(in)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", a.Config.Origin)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}
func TestSupportConsentPrivateAccessAndReplies(t *testing.T) {
	s := testStore(t)
	a, owner := privacyOwnerSession(t, s)
	token := randomToken()
	in := SupportInput{StoreID: 1, Topic: "order", Body: "Synthetic question", RequestKey: randomToken(), Version: 1, Accepted: true}
	mustStatus(t, supportCall(t, a, "POST", "/api/support/threads", token, in), 409)
	in.Version = supportFixture(t, s)
	in.Accepted = false
	mustStatus(t, supportCall(t, a, "POST", "/api/support/threads", token, in), 400)
	in.Accepted = true
	rr := supportCall(t, a, "POST", "/api/support/threads", token, in)
	mustStatus(t, rr, 201)
	var thread SupportThread
	if e := json.Unmarshal(rr.Body.Bytes(), &thread); e != nil {
		t.Fatal(e)
	}
	if len(thread.Messages) != 1 || thread.StoreID == nil || *thread.StoreID != 1 {
		t.Fatal("incomplete conversation")
	}
	if strings.Contains(rr.Body.String(), token) || strings.Contains(rr.Body.String(), Hash(token)) {
		t.Fatal("access credential leaked")
	}
	mustStatus(t, supportCall(t, a, "GET", "/api/support/thread", randomToken(), nil), 404)
	mustStatus(t, supportCall(t, a, "GET", "/api/owner/support", token, nil), 401)
	mustStatus(t, call(t, a, "GET", "/api/owner/support", nil, nil, ""), 401)
	fixtureAccount(t, s, "supportworker", []Membership{{1, "worker"}}, false)
	worker := loginAccount(t, a, "supportworker", testPassword)
	mustStatus(t, call(t, a, "GET", "/api/owner/support", nil, worker, ""), 403)
	fixtureAccount(t, s, "supportmanager", []Membership{{1, "manager"}}, false)
	manager := loginAccount(t, a, "supportmanager", testPassword)
	mustStatus(t, call(t, a, "POST", fmt.Sprintf("/api/owner/support/%d", thread.ID), map[string]string{"action": "reply", "body": "no", "request_key": randomToken()}, manager, a.Config.Origin), 403)
	reply := map[string]string{"action": "reply", "body": "Synthetic owner reply", "request_key": randomToken()}
	path := fmt.Sprintf("/api/owner/support/%d", thread.ID)
	mustStatus(t, call(t, a, "POST", path, reply, owner, a.Config.Origin), 200)
	mustStatus(t, call(t, a, "POST", path, reply, owner, a.Config.Origin), 200)
	got, e := s.supportThread(context.Background(), 0, Hash(token))
	if e != nil || len(got.Messages) != 2 || got.Status != "answered" {
		t.Fatal("reply deduplication/status", e)
	}
	rr = call(t, a, "GET", "/api/owner/support?store_id=2", nil, owner, "")
	mustStatus(t, rr, 200)
	if rr.Body.String() != "[]\n" {
		t.Fatal("store filter ignored")
	}
	mustStatus(t, call(t, a, "GET", "/api/owner/support?store_id=oops", nil, owner, ""), 400)
	_, _ = s.DB.Exec("UPDATE privacy_settings SET current_version=NULL")
	mustStatus(t, supportCall(t, a, "POST", "/api/support/threads", token, in), 201)
	// A reply retry cannot change sender/body or create another message.
	body := map[string]string{"body": "Follow up", "request_key": randomToken()}
	mustStatus(t, supportCall(t, a, "POST", "/api/support/messages", token, body), 200)
	mustStatus(t, supportCall(t, a, "POST", "/api/support/messages", token, body), 200)
	body["body"] = "Changed payload"
	mustStatus(t, supportCall(t, a, "POST", "/api/support/messages", token, body), 409)
	mustStatus(t, call(t, a, "DELETE", path, nil, owner, a.Config.Origin), 403)
	mustStatus(t, supportCall(t, a, "DELETE", "/api/support/thread", token, nil), 200)
	mustStatus(t, supportCall(t, a, "GET", "/api/support/thread", token, nil), 404)
	mustStatus(t, supportCall(t, a, "POST", "/api/support/threads", token, in), 409)
	var n int
	if e = s.DB.QueryRow("SELECT count(*) FROM support_messages").Scan(&n); e != nil || n != 0 {
		t.Fatal("erasure failed", e)
	}
	if e = s.DB.QueryRow("SELECT count(*) FROM audit_events WHERE details::text LIKE '%Synthetic%'").Scan(&n); e != nil || n != 0 {
		t.Fatal("message copied into audit", e)
	}
}
func TestSupportConcurrentRetryRetentionAndRestore(t *testing.T) {
	s := testStore(t)
	version := supportFixture(t, s)
	ctx := context.Background()
	token := randomToken()
	in := SupportInput{Topic: "technical", Body: "Synthetic support content", Accepted: true, Version: version, RequestKey: randomToken()}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := s.createSupport(ctx, Hash(token), in); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	thread, e := s.supportThread(ctx, 0, Hash(token))
	if e != nil || len(thread.Messages) != 1 {
		t.Fatal("concurrent create duplicated", e)
	}
	_, _ = s.DB.Exec("UPDATE support_threads SET expires_at=now()-interval '1 second'")
	_, e = s.supportThread(ctx, 0, Hash(token))
	problemStatus(t, e, 404)
	if _, e = s.PrivacyMaintenance(ctx, 10); e == nil {
		t.Fatal("cleanup activated implicitly")
	}
	p, e := s.RetentionPreview(ctx)
	if e != nil || p.SupportThreads != 1 {
		t.Fatal("preview", e)
	}
	_, _ = s.DB.Exec("UPDATE privacy_settings SET retention_enabled=true")
	n, e := s.PrivacyMaintenance(ctx, 10)
	if e != nil || n != 1 {
		t.Fatal("retention", n, e)
	}
	n, e = s.PrivacyMaintenance(ctx, 10)
	if e != nil || n != 0 {
		t.Fatal("repeated maintenance", n, e)
	}
	// Simulate a restored snapshot containing erased text; replay must delete it.
	_, _ = s.DB.Exec("DELETE FROM privacy_destructions WHERE target_kind='support'")
	_, _ = s.DB.Exec("UPDATE support_threads SET erased_at=NULL,status='waiting',expires_at=now()+interval '1 day'")
	_, _ = s.DB.Exec("INSERT INTO support_messages(thread_id,request_key,sender,body) VALUES($1,$2,'customer','Resurrected synthetic text')", thread.ID, randomToken())
	n, e = s.ReplayPrivacyJournal(ctx)
	if e != nil || n != 1 {
		t.Fatal("journal replay", n, e)
	}
	_, e = s.supportThread(ctx, 0, Hash(token))
	problemStatus(t, e, 404)
	var count int
	if e = s.DB.QueryRow("SELECT count(*) FROM support_messages").Scan(&count); e != nil || count != 0 {
		t.Fatal("restored text survived", e)
	}
}
func TestSupportInputAndBotHelp(t *testing.T) {
	if supportMessageValid(strings.Repeat("x", 2001), randomToken()) || supportMessageValid("   ", randomToken()) || supportMessageValid("\x00", randomToken()) {
		t.Fatal("invalid message accepted")
	}
	a, _, sent := telegramTestAPI(t)
	// Use the real webhook secret header, never the Telegram customer session.
	r := httptest.NewRequest("POST", "/api/telegram/webhook", strings.NewReader(`{"update_id":716,"message":{"text":"/help","chat":{"id":123,"type":"private"}}}`))
	r.Header.Set("X-Telegram-Bot-Api-Secret-Token", a.Config.Telegram.WebhookSecret)
	rr := httptest.NewRecorder()
	a.ServeHTTP(rr, r)
	mustStatus(t, rr, 200)
	if _, e := a.DispatchTelegram(context.Background(), 1); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(mustJSON(*sent)), "/tg/help") {
		t.Fatal("missing help button")
	}
}
