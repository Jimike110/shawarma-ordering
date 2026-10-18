package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var billingTestKey atomic.Int64

func billingCall(t *testing.T, a *API, c *http.Cookie, path string, in billingMutation) *httptest.ResponseRecorder {
	t.Helper()
	if in.Key == "" {
		in.Key = fmt.Sprintf("billing-%032d", billingTestKey.Add(1))
	}
	in.Confirm = true
	return call(t, a, "POST", path, in, c, a.Config.Origin)
}
func billingFixture(t *testing.T) (*Store, *API, *http.Cookie, *http.Cookie) {
	t.Helper()
	s, a, owner := accessFixture(t)
	if e := s.ProvisionProvider(context.Background(), "provider", "Provider", testPassword, false); e != nil {
		t.Fatal(e)
	}
	provider := loginAccount(t, a, "provider", testPassword)
	raw, e := os.ReadFile("../../../config/menu-pickup.json")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ReplaceBusinessMenu(context.Background(), raw, 1, true); e != nil {
		t.Fatal(e)
	}
	return s, a, owner, provider
}
func activateBilling(t *testing.T, s *Store, a *API, owner, provider *http.Cookie) {
	t.Helper()
	preview, e := billingActivationPreview(context.Background(), s.DB)
	if e != nil {
		t.Fatal(e)
	}
	mustStatus(t, billingCall(t, a, owner, "/api/owner/billing/acknowledge", billingMutation{Hash: preview.Hash}), 200)
	mustStatus(t, billingCall(t, a, provider, "/api/provider/activation", billingMutation{Hash: preview.Hash}), 200)
}
func billingCheckout(t *testing.T, s *Store, a *API, quantity int) (Checkout, Order) {
	t.Helper()
	var id int64
	var price int
	if e := s.DB.QueryRow("UPDATE products SET available=true WHERE store_id=1 AND image='/images/menu/yandex-eats/3031538537.jpg' RETURNING id,price").Scan(&id, &price); e != nil {
		t.Fatal(e)
	}
	c := checkout()
	c.Name = "PRIVATE_CUSTOMER"
	c.Note = "PRIVATE_PREPARATION"
	c.RequestKey = fmt.Sprintf("order-%032d", billingTestKey.Add(1))
	c.Items = []CartItem{{ProductID: id, Quantity: quantity, ExpectedPrice: price}}
	o, e := s.CreateOrder(context.Background(), c, a.orderToken(c.RequestKey))
	if e != nil {
		t.Fatal(e)
	}
	return c, o
}
func completeBilling(t *testing.T, s *Store, o Order) {
	t.Helper()
	for _, status := range []string{"preparing", "ready", "completed"} {
		if _, e := s.UpdateOrder(context.Background(), o.ID, OrderUpdate{Status: status}); e != nil {
			t.Fatal(e)
		}
	}
}
func billingScalar(t *testing.T, s *Store, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if e := s.DB.QueryRow(q, args...).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}

func TestBillingPermissionsActivationPricesAndFrozenRates(t *testing.T) {
	s, a, owner, provider := billingFixture(t)
	fixtureAccount(t, s, "worker", []Membership{{StoreID: 1, Role: "worker"}}, false)
	worker := loginAccount(t, a, "worker", testPassword)
	for _, c := range []*http.Cookie{owner, worker} {
		mustStatus(t, call(t, a, "GET", "/api/provider/summary", nil, c, ""), 403)
	}
	for _, path := range []string{"/api/owner/stores", "/api/owner/privacy", "/api/owner/support", "/api/staff/stores/1/orders", "/api/kitchen/orders"} {
		mustStatus(t, call(t, a, "GET", path, nil, provider, ""), 403)
	}
	var uid int64
	s.DB.QueryRow("SELECT id FROM staff_accounts WHERE account_type='provider'").Scan(&uid)
	mustStatus(t, call(t, a, "POST", fmt.Sprintf("/api/owner/users/%d/reset-password", uid), nil, owner, a.Config.Origin), 400)
	mustStatus(t, call(t, a, "PUT", fmt.Sprintf("/api/owner/users/%d", uid), UserInput{Username: "provider", DisplayName: "No", Active: false}, owner, a.Config.Origin), 400)
	accounts, e := s.Accounts(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	for _, u := range accounts {
		if u.AccountType == "provider" {
			t.Fatal("provider leaked into staff editor")
		}
	}
	// Pre-activation orders never gain remuneration later.
	_, legacy := billingCheckout(t, s, a, 1)
	p, e := billingActivationPreview(context.Background(), s.DB)
	if e != nil || len(p.Items) != 20 {
		t.Fatal(e, len(p.Items))
	}
	original := p.Items[0].Price
	mustStatus(t, billingCall(t, a, provider, "/api/provider/activation", billingMutation{Hash: p.Hash}), 409)
	mustStatus(t, billingCall(t, a, owner, "/api/owner/billing/acknowledge", billingMutation{Hash: p.Hash}), 200)
	// Concurrent content edit invalidates the owner's approval.
	s.DB.Exec("UPDATE menu_products SET content=jsonb_set(content,'{description}','\"changed\"') WHERE id=$1", p.Items[0].ID)
	mustStatus(t, billingCall(t, a, provider, "/api/provider/activation", billingMutation{Hash: p.Hash}), 409)
	activateBilling(t, s, a, owner, provider)
	if got := billingScalar(t, s, "SELECT (content->>'price')::int FROM menu_products WHERE id=$1", p.Items[0].ID); got != int64(original+10) {
		t.Fatal("price uplift", got)
	}
	mustStatus(t, billingCall(t, a, provider, "/api/provider/activation", billingMutation{Hash: p.Hash}), 409)
	completeBilling(t, s, legacy)
	if billingScalar(t, s, "SELECT count(*) FROM billing_orders WHERE order_id=$1", legacy.ID) != 0 {
		t.Fatal("retroactive billing")
	}
	c, o := billingCheckout(t, s, a, 2)
	var master, version int64
	s.DB.QueryRow("SELECT catalog_product_id FROM products WHERE id=$1", c.Items[0].ProductID).Scan(&master)
	s.DB.QueryRow("SELECT id FROM billing_rates WHERE product_id=$1 ORDER BY id DESC LIMIT 1", master).Scan(&version)
	mustStatus(t, billingCall(t, a, owner, "/api/owner/billing/rates", billingMutation{ID: master, Kind: "product", Rate: 20, Version: version}), 403)
	mustStatus(t, billingCall(t, a, provider, "/api/provider/rates", billingMutation{ID: master, Kind: "product", Rate: 20, Version: version}), 200)
	mustStatus(t, billingCall(t, a, provider, "/api/provider/rates", billingMutation{ID: master, Kind: "product", Rate: 30, Version: version}), 409)
	replay, e := s.CreateOrder(context.Background(), c, a.orderToken(c.RequestKey))
	if e != nil || replay.ID != o.ID {
		t.Fatal("retry", e)
	}
	completeBilling(t, s, o)
	if got := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries WHERE kind='accrual'"); got != 2000 {
		t.Fatal("frozen rate/quantity", got)
	}
	if _, e = s.UpdateOrder(context.Background(), o.ID, OrderUpdate{Status: "completed"}); e != nil {
		t.Fatal(e)
	}
	if billingScalar(t, s, "SELECT count(*) FROM billing_entries WHERE kind='accrual'") != 1 {
		t.Fatal("duplicate accrual")
	}
	_, next := billingCheckout(t, s, a, 1)
	completeBilling(t, s, next)
	if got := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries WHERE kind='accrual'"); got != 4000 {
		t.Fatal("new rate", got)
	}
	// Provider DTOs contain no guest details or private lookup credentials.
	for _, route := range []string{"/api/provider/orders", "/api/provider/summary", "/api/owner/billing/orders"} {
		cookie := provider
		if strings.Contains(route, "owner") {
			cookie = owner
		}
		rr := call(t, a, "GET", route, nil, cookie, "")
		mustStatus(t, rr, 200)
		for _, secret := range []string{c.Name, c.Note, o.Token, "token_hash", "customer_name"} {
			if secret != "" && strings.Contains(rr.Body.String(), secret) {
				t.Fatal("private billing payload", route)
			}
		}
	}
	// Rate cannot exceed published price, and menu price cannot undercut an active rate.
	mustStatus(t, billingCall(t, a, provider, "/api/provider/rates", billingMutation{ID: master, Kind: "product", Rate: 99999}), 409)
	masters, _ := catalogProducts(context.Background(), s.DB)
	for _, m := range masters {
		if m.ID == master {
			m.Price = 1
			mustStatus(t, call(t, a, "PUT", fmt.Sprint("/api/owner/menu/products/", master), m.Product, owner, a.Config.Origin), 409)
		}
	}
}

func TestBillingSettlementsCorrectionsIdempotencyAndRetention(t *testing.T) {
	s, a, owner, provider := billingFixture(t)
	activateBilling(t, s, a, owner, provider)
	_, o := billingCheckout(t, s, a, 3)
	completeBilling(t, s, o)
	bo := billingScalar(t, s, "SELECT id FROM billing_orders WHERE order_id=$1", o.ID)
	line, qty := 0, 1
	// Owner requests a one-portion refund; no change until provider approval.
	request := billingCall(t, a, owner, "/api/owner/billing/adjustments", billingMutation{Action: "request", OrderID: bo, Line: &line, Quantity: &qty, Reason: "refund"})
	mustStatus(t, request, 200)
	var created struct{ ID int64 }
	json.Unmarshal(request.Body.Bytes(), &created)
	mustStatus(t, billingCall(t, a, owner, "/api/owner/billing/adjustments", billingMutation{Action: "approve", ID: created.ID}), 403)
	mustStatus(t, billingCall(t, a, provider, "/api/provider/adjustments", billingMutation{Action: "approve", ID: created.ID}), 200)
	if got := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries"); got != 2000 {
		t.Fatal("refund", got)
	}
	// Close a synthetic previous week. All mutation fixtures remain isolated.
	week := billingMonday(time.Now().AddDate(0, 0, -7))
	s.DB.Exec("UPDATE billing_entries SET week=$1::date", week)
	stmt := billingCall(t, a, provider, "/api/provider/statements", billingMutation{Week: week})
	mustStatus(t, stmt, 200)
	var st struct {
		ID    int64
		Total int64
	}
	json.Unmarshal(stmt.Body.Bytes(), &st)
	if st.Total != 2000 {
		t.Fatal(st)
	}
	for _, cookie := range []*http.Cookie{provider, owner} {
		rr := call(t, a, "GET", fmt.Sprintf("/api/%s/statement.csv?id=%d", map[bool]string{true: "provider", false: "owner/billing"}[cookie == provider], st.ID), nil, cookie, "")
		mustStatus(t, rr, 200)
		if !strings.Contains(rr.Body.String(), "Начислено") || strings.Contains(rr.Body.String(), "PRIVATE_") {
			t.Fatal("bad CSV")
		}
	}
	// A reported transfer is not a confirmed payment. Same key cannot create another.
	transfer := billingMutation{Key: fmt.Sprintf("payment-%032d", billingTestKey.Add(1)), Action: "report", Amount: 500, PaidOn: time.Now().Format("2006-01-02"), Reference: "synthetic-bank-1"}
	rr := billingCall(t, a, owner, "/api/owner/billing/payments", transfer)
	mustStatus(t, rr, 200)
	json.Unmarshal(rr.Body.Bytes(), &created)
	mustStatus(t, billingCall(t, a, owner, "/api/owner/billing/payments", transfer), 200)
	if billingScalar(t, s, "SELECT count(*) FROM billing_payments") != 1 {
		t.Fatal("duplicate transfer")
	}
	if billingScalar(t, s, "SELECT sum(amount) FROM billing_entries") != 2000 {
		t.Fatal("reported payment reduced debt")
	}
	mustStatus(t, billingCall(t, a, owner, "/api/owner/billing/payments", billingMutation{Action: "confirm", ID: created.ID}), 403)
	mustStatus(t, billingCall(t, a, provider, "/api/provider/payments", billingMutation{Action: "confirm", ID: created.ID}), 200)
	if billingScalar(t, s, "SELECT sum(amount) FROM billing_allocations") != 500 {
		t.Fatal("partial allocation")
	}
	mustStatus(t, billingCall(t, a, provider, "/api/provider/payments", billingMutation{Action: "receive", Amount: 3000, PaidOn: transfer.PaidOn, Reference: "synthetic-bank-2"}), 200)
	if got := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries"); got != -1500 {
		t.Fatal("overpayment", got)
	}
	mustStatus(t, billingCall(t, a, provider, "/api/provider/payments", billingMutation{Action: "reverse", ID: created.ID}), 200)
	if got := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries"); got != -1000 {
		t.Fatal("reversal", got)
	}
	// Receipt expiry removes every order lookup link; financial balance and statement survive.
	before := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries")
	tx, e := s.DB.BeginTx(context.Background(), nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.archiveReceipt(context.Background(), tx, o.ID); e != nil {
		tx.Rollback()
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if billingScalar(t, s, "SELECT count(*) FROM billing_orders") != 0 {
		t.Fatal("receipt mapping survived")
	}
	if billingScalar(t, s, "SELECT sum(amount) FROM billing_entries") != before {
		t.Fatal("expiry lost balance")
	}
	if billingScalar(t, s, "SELECT sum(earned) FROM billing_product_archive") != 3000 {
		t.Fatal("archive totals")
	}
	if billingScalar(t, s, "SELECT total FROM billing_statements WHERE id=$1", st.ID) != 2000 {
		t.Fatal("statement mutated")
	}
}

func TestBillingConcurrentCompletionAndSessionRevocation(t *testing.T) {
	s, a, owner, provider := billingFixture(t)
	activateBilling(t, s, a, owner, provider)
	_, o := billingCheckout(t, s, a, 2)
	for _, status := range []string{"preparing", "ready"} {
		if _, e := s.UpdateOrder(context.Background(), o.ID, OrderUpdate{Status: status}); e != nil {
			t.Fatal(e)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := s.UpdateOrder(context.Background(), o.ID, OrderUpdate{Status: "completed"})
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	if billingScalar(t, s, "SELECT count(*) FROM billing_entries WHERE kind='accrual'") != 1 {
		t.Fatal("concurrent duplicate")
	}
	s.DB.Exec("UPDATE sessions SET confirmed_at=now()-interval '6 minutes' WHERE user_id=(SELECT id FROM staff_accounts WHERE account_type='provider')")
	rr := billingCall(t, a, provider, "/api/provider/payments", billingMutation{Action: "receive", Amount: 100, PaidOn: time.Now().Format("2006-01-02")})
	mustStatus(t, rr, 403)
	if !strings.Contains(rr.Body.String(), "reauthentication_required") {
		t.Fatal("missing reauth")
	}
	if e := s.ProvisionProvider(context.Background(), "provider", "", testPassword, true); e != nil {
		t.Fatal(e)
	}
	mustStatus(t, call(t, a, "GET", "/api/provider/summary", nil, provider, ""), 401)
}

func TestBillingMoscowWeekBoundary(t *testing.T) {
	cases := map[string]string{"2026-10-18T20:59:59Z": "2026-10-12", "2026-10-18T21:00:00Z": "2026-10-19"}
	for raw, want := range cases {
		when, _ := time.Parse(time.RFC3339, raw)
		if got := billingMonday(when); got != want {
			t.Fatalf("%s: %s", raw, got)
		}
	}
}

func TestBillingZeroRatesOptionsCancellationAndDeletedProducts(t *testing.T) {
	s, a, owner, provider := billingFixture(t)
	activateBilling(t, s, a, owner, provider)
	ctx := context.Background()
	_, order := billingCheckout(t, s, a, 1)
	if _, e := s.UpdateOrder(ctx, order.ID, OrderUpdate{Status: "cancelled", CancellationReason: "synthetic cancellation"}); e != nil {
		t.Fatal(e)
	}
	if billingScalar(t, s, "SELECT count(*) FROM billing_entries") != 0 {
		t.Fatal("cancelled order charged")
	}
	// Canonical standalone extras start at zero; selected extras never add billable portions.
	var master int64
	if e := s.DB.QueryRow("SELECT catalog_product_id FROM products WHERE id=$1", order.Items[0].ProductID).Scan(&master); e != nil {
		t.Fatal(e)
	}
	top := Topping{Name: "Billing synthetic sauce", Image: "/images/placeholder.svg", ExtraPrice: 60, ExtraPortion: "20 г", StandalonePrice: 90, StandalonePortion: "40 г", ProductIDs: []int64{master}}
	rr := call(t, a, "POST", "/api/owner/menu/toppings", top, owner, a.Config.Origin)
	mustStatus(t, rr, 200)
	json.Unmarshal(rr.Body.Bytes(), &top)
	var localTop, standalone int64
	if e := s.DB.QueryRow("UPDATE toppings SET available=true WHERE store_id=1 AND catalog_topping_id=$1 RETURNING id,standalone_product_id", top.ID).Scan(&localTop, &standalone); e != nil {
		t.Fatal(e)
	}
	s.DB.Exec("UPDATE products SET available=true WHERE id=$1", standalone)
	s.DB.Exec("UPDATE products SET options=(SELECT jsonb_agg(o||jsonb_build_object('available',true)) FROM jsonb_array_elements(options)o) WHERE id=$1", order.Items[0].ProductID)
	var price int
	var options []byte
	if e := s.DB.QueryRow("SELECT price,options FROM products WHERE id=$1", order.Items[0].ProductID).Scan(&price, &options); e != nil {
		t.Fatal(e)
	}
	var available []ProductOption
	json.Unmarshal(options, &available)
	option := ""
	for _, o := range available {
		if o.ToppingID == localTop {
			option = o.ID
		}
	}
	if option == "" {
		t.Fatal("missing extra assignment")
	}
	c := checkout()
	c.RequestKey = fmt.Sprintf("mixed-%032d", billingTestKey.Add(1))
	c.Items = []CartItem{{ProductID: order.Items[0].ProductID, Quantity: 2, ExpectedPrice: price + 60, Options: []string{option}}, {ProductID: standalone, Quantity: 3, ExpectedPrice: 90}}
	mixed, e := s.CreateOrder(ctx, c, a.orderToken(c.RequestKey))
	if e != nil {
		t.Fatal(e)
	}
	completeBilling(t, s, mixed)
	if got := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries"); got != 2000 {
		t.Fatal("extra or zero-rate quantity charged", got)
	}
	// An explicit standalone rate is supported without changing its selling price.
	mustStatus(t, billingCall(t, a, provider, "/api/provider/rates", billingMutation{ID: top.ID, Kind: "topping", Rate: 5}), 200)
	c.RequestKey = fmt.Sprintf("standalone-%032d", billingTestKey.Add(1))
	c.Items = []CartItem{{ProductID: standalone, Quantity: 2, ExpectedPrice: 90}}
	extra, e := s.CreateOrder(ctx, c, a.orderToken(c.RequestKey))
	if e != nil {
		t.Fatal(e)
	}
	completeBilling(t, s, extra)
	if got := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries"); got != 3000 {
		t.Fatal("standalone rate", got)
	}
	mustStatus(t, call(t, a, "DELETE", fmt.Sprint("/api/owner/menu/products/", master), nil, owner, a.Config.Origin), 200)
	replay, e := s.CreateOrder(ctx, c, a.orderToken(c.RequestKey))
	if e != nil || replay.ID != extra.ID {
		t.Fatal("deleted-menu retry", e)
	}
	if got := billingScalar(t, s, "SELECT sum(amount) FROM billing_entries"); got != 3000 {
		t.Fatal("delete lost earnings", got)
	}
	// Reusing a payment key for another amount is a conflict, not a second receipt.
	in := billingMutation{Key: fmt.Sprintf("cash-%032d", billingTestKey.Add(1)), Action: "receive", Amount: 100, PaidOn: time.Now().Format("2006-01-02")}
	mustStatus(t, billingCall(t, a, provider, "/api/provider/payments", in), 200)
	in.Amount = 200
	mustStatus(t, billingCall(t, a, provider, "/api/provider/payments", in), 409)
}
