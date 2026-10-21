package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"
)

// Opt-in measurements use the same ten-store fixture before/after optimizations.
// They deliberately make no assertions about host-dependent wall-clock latency.
func TestReadCostMeasurement(t *testing.T) {
	if os.Getenv("PERF_MEASURE") != "true" {
		t.Skip("Set PERF_MEASURE=true on the isolated review database")
	}
	s := testStore(t)
	ctx := context.WithValue(context.Background(), accountKey{}, Account{ID: 1, Owner: true, AccountType: "person"})
	for i := 2; i <= 10; i++ {
		if _, e := s.DB.Exec("INSERT INTO stores(id,slug,published) VALUES($1::bigint,'measurement-'||$1::bigint,true)", i); e != nil {
			t.Fatal(e)
		}
		if _, e := s.DB.Exec("INSERT INTO settings SELECT (jsonb_populate_record(NULL::settings,to_jsonb(settings)||jsonb_build_object('id',$1::bigint))).* FROM settings WHERE id=1", i); e != nil {
			t.Fatal(e)
		}
	}
	for _, public := range []bool{true, false} {
		times := []float64{}
		for n := 0; n < 40; n++ {
			start := time.Now()
			rows, e := s.Shops(ctx, public)
			if e != nil {
				t.Fatal(e)
			}
			if len(rows) != 10 {
				t.Fatal(len(rows))
			}
			times = append(times, float64(time.Since(start).Microseconds())/1000)
		}
		sort.Float64s(times)
		t.Logf("ten_stores public=%v samples=%d median_ms=%.3f p95_ms=%.3f", public, len(times), times[20], times[37])
	}
	p, e := s.Products(shopContext(ctx, 1))
	if e != nil {
		t.Fatal(e)
	}
	body, _ := json.Marshal(p)
	t.Logf("catalogue products=%d bytes=%d", len(p), len(body))
	if _, e = s.DB.Exec(`INSERT INTO orders(token_hash,request_key,request_hash,customer_name,status,total,items,created_at,updated_at,estimated_ready_at,store_id)
 SELECT md5('synthetic-'||n),md5('key-'||n),md5('fingerprint-'||n),'',
 CASE WHEN n%100=0 THEN 'new' ELSE 'completed' END,300,'[]',now()-interval '1 hour',now(),now()-interval '1 minute',1
 FROM generate_series(1,10000) n`); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("ANALYZE orders"); e != nil {
		t.Fatal(e)
	}
	for _, active := range []bool{false, true} {
		start := time.Now()
		orders, e := s.queueOrders(shopContext(ctx, 1), active)
		if e != nil {
			t.Fatal(e)
		}
		raw, _ := json.Marshal(orders)
		t.Logf("queue active=%v rows=%d bytes=%d duration_ms=%.3f", active, len(orders), len(raw), float64(time.Since(start).Microseconds())/1000)
	}
	plans, e := s.DB.Query(`EXPLAIN (ANALYZE,BUFFERS) SELECT id FROM orders WHERE store_id=1 AND status IN ('new','preparing','ready') ORDER BY created_at DESC`)
	if e != nil {
		t.Fatal(e)
	}
	defer plans.Close()
	for plans.Next() {
		var line string
		if e = plans.Scan(&line); e != nil {
			t.Fatal(e)
		}
		t.Log(line)
	}
}

func TestNextIntakeChange(t *testing.T) {
	now := time.Date(2026, 10, 20, 18, 59, 50, 0, time.UTC) // Tuesday 21:59:50 MSK.
	s := Settings{ScheduleEnabled: true, OpeningHours: []OpeningHours{{Day: 2, Open: "11:00", Close: "22:00"}}}
	next := s.nextIntakeChange(now)
	if next == nil || !next.Equal(time.Date(2026, 10, 20, 19, 0, 0, 0, time.UTC)) {
		t.Fatalf("closing boundary: %v", next)
	}
	s.OpeningHours = []OpeningHours{{Day: 2, Open: "22:00", Close: "02:00"}}
	next = s.nextIntakeChange(now.Add(20 * time.Second))
	if next == nil || !next.Equal(time.Date(2026, 10, 20, 23, 0, 0, 0, time.UTC)) {
		t.Fatalf("overnight boundary: %v", next)
	}
	s.ScheduleEnabled = false
	if s.nextIntakeChange(now) != nil {
		t.Fatal("disabled schedule needs no timer")
	}
}

func TestPollingRevisionsAndQueueIsolation(t *testing.T) {
	s, a, owner := accessFixture(t)
	ctx := context.Background()
	state := call(t, a, "GET", "/api/stores/belorusskaya-4/menu/state", nil, nil, "")
	mustStatus(t, state, 200)
	var initial map[string]any
	if e := json.Unmarshal(state.Body.Bytes(), &initial); e != nil {
		t.Fatal(e)
	}
	if _, exists := initial["products"]; exists {
		t.Fatal("metadata contains full catalogue")
	}
	revision := initial["menu_revision"]
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec("UPDATE products SET available=NOT available WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	if e = tx.Rollback(); e != nil {
		t.Fatal(e)
	}
	same := call(t, a, "GET", "/api/menu/state", nil, nil, "")
	mustStatus(t, same, 200)
	var after map[string]any
	_ = json.Unmarshal(same.Body.Bytes(), &after)
	if after["menu_revision"] != revision {
		t.Fatal("rolled-back mutation advanced revision")
	}
	if _, e = s.DB.Exec("UPDATE products SET available=NOT available WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	changed := call(t, a, "GET", "/api/menu/state", nil, nil, "")
	_ = json.Unmarshal(changed.Body.Bytes(), &after)
	if after["menu_revision"] == revision {
		t.Fatal("availability mutation lost")
	}
	if _, e = s.DB.Exec("UPDATE products SET available=true WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	c := checkout()
	c.RequestKey = "measure-queue-order-key-0001"
	o, e := s.CreateOrder(ctx, c, "review-private-order-token-000000000000000000")
	if e != nil {
		t.Fatal(e)
	}
	_, kitchen, _ := fixtureKitchenSession(t, s, 1)
	tokenResponse := call(t, a, "POST", "/api/kitchen-device/native-token", map[string]any{}, kitchen, a.Config.Origin)
	mustStatus(t, tokenResponse, 200)
	var credential struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(tokenResponse.Body.Bytes(), &credential)
	feed := alertCall(a, credential.Token, "GET", "/api/kitchen-device/alerts", nil)
	mustStatus(t, feed, 200)
	var beforeFeed map[string]any
	_ = json.Unmarshal(feed.Body.Bytes(), &beforeFeed)
	if beforeFeed["orders_revision"] == nil || beforeFeed["sync_protocol"] != float64(1) {
		t.Fatal("missing synchronization hints")
	}
	if _, e = s.DB.Exec("UPDATE orders SET status='completed',closed_at=now() WHERE id=$1", o.ID); e != nil {
		t.Fatal(e)
	}
	active := call(t, a, "GET", "/api/staff/stores/1/orders?scope=active", nil, kitchen, "")
	mustStatus(t, active, 200)
	var orders []Order
	_ = json.Unmarshal(active.Body.Bytes(), &orders)
	if len(orders) != 0 {
		t.Fatal("active queue includes closed orders")
	}
	legacy := call(t, a, "GET", "/api/staff/stores/1/orders", nil, kitchen, "")
	mustStatus(t, legacy, 200)
	_ = json.Unmarshal(legacy.Body.Bytes(), &orders)
	if len(orders) != 1 {
		t.Fatal("legacy history changed")
	}
	feed = alertCall(a, credential.Token, "GET", "/api/kitchen-device/alerts", nil)
	var afterFeed map[string]any
	_ = json.Unmarshal(feed.Body.Bytes(), &afterFeed)
	if afterFeed["orders_revision"] == beforeFeed["orders_revision"] {
		t.Fatal("completion did not advance revision")
	}
	mustStatus(t, alertCall(a, credential.Token, "GET", "/api/staff/stores/1/orders?scope=active", nil), 401)
	mustStatus(t, call(t, a, "GET", "/api/staff/stores/999/menu/state", nil, kitchen, ""), 403)
	mustStatus(t, call(t, a, "GET", "/api/staff/stores/1/orders?scope=all-stores", nil, owner, ""), 400)
	// Metadata re-evaluates the clock/privacy state even when content is unchanged.
	if _, e = s.DB.Exec("UPDATE privacy_settings SET current_version=NULL"); e != nil {
		t.Fatal(e)
	}
	paused := call(t, a, "GET", "/api/menu/state", nil, nil, "")
	_ = json.Unmarshal(paused.Body.Bytes(), &after)
	if after["accepting_orders"] != false {
		t.Fatal("metadata bypasses privacy pause")
	}
	t.Logf("metadata_bytes=%d legacy_queue_bytes=%d active_queue_bytes=%d order=%s", state.Body.Len(), legacy.Body.Len(), active.Body.Len(), fmt.Sprint(o.Number))
}
