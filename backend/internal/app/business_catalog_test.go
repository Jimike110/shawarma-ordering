package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestBusinessCatalogPermissionsPropagationAndRetries(t *testing.T) {
	s, a, owner := accessFixture(t)
	second := fixtureShop(t, a, owner)
	fixtureAccount(t, s, "manager", []Membership{{1, "manager"}, {second.ID, "worker"}}, false)
	manager := loginAccount(t, a, "manager", testPassword)
	fixtureAccount(t, s, "worker", []Membership{{1, "worker"}}, false)
	worker := loginAccount(t, a, "worker", testPassword)
	for _, cookie := range []*http.Cookie{manager, worker} {
		mustStatus(t, call(t, a, "GET", "/api/owner/menu", nil, cookie, ""), 403)
		mustStatus(t, call(t, a, "POST", "/api/owner/menu/products", Product{}, cookie, a.Config.Origin), 403)
		mustStatus(t, call(t, a, "PUT", "/api/staff/stores/1/products/1", Product{}, cookie, a.Config.Origin), 403)
	}
	mustStatus(t, call(t, a, "POST", "/api/kitchen/products", Product{}, owner, a.Config.Origin), 403)
	mustStatus(t, call(t, a, "POST", "/api/owner/menu-copy", map[string]any{}, owner, a.Config.Origin), 403)
	c := checkout()
	before, e := s.CreateOrder(context.Background(), c, a.orderToken(c.RequestKey))
	if e != nil {
		t.Fatal(e)
	}
	masters, e := catalogProducts(context.Background(), s.DB)
	if e != nil {
		t.Fatal(e)
	}
	p := masters[0].Product
	p.Price = 510
	p.Ingredients = "Reviewed composition"
	mustStatus(t, call(t, a, "PUT", fmt.Sprint("/api/owner/menu/products/", p.ID), p, owner, a.Config.Origin), 200)
	var otherID int64
	if e = s.DB.QueryRow("SELECT id FROM products WHERE store_id=$1 AND catalog_product_id=$2", second.ID, p.ID).Scan(&otherID); e != nil {
		t.Fatal(e)
	}
	for _, sid := range []int64{1, second.ID} {
		rows, e := s.Products(shopContext(context.Background(), sid))
		if e != nil {
			t.Fatal(e)
		}
		found := false
		for _, offer := range rows {
			if (sid == 1 && offer.ID == p.ID) || (sid == second.ID && offer.ID == otherID) {
				found = true
				if offer.Price != 510 || offer.Ingredients != p.Ingredients || offer.Available != (sid == 1) {
					t.Fatalf("Bad local offer: %+v", offer)
				}
			}
		}
		if !found {
			t.Fatal("Missing offer")
		}
	}
	mustStatus(t, call(t, a, "PATCH", fmt.Sprint("/api/staff/stores/", second.ID, "/products/", otherID, "/availability"), map[string]bool{"available": true}, manager, a.Config.Origin), 200)
	mustStatus(t, call(t, a, "PATCH", fmt.Sprint("/api/staff/stores/1/products/", otherID, "/availability"), map[string]bool{"available": false}, worker, a.Config.Origin), 404)
	after, e := s.CreateOrder(context.Background(), c, a.orderToken(c.RequestKey))
	if e != nil || !reflect.DeepEqual(before.Items, after.Items) || before.ID != after.ID {
		t.Fatal("Accepted retry changed", e)
	}
	c.RequestKey = strings.Repeat("h", 36)
	mustStatus(t, call(t, a, "POST", "/api/orders", c, nil, a.Config.Origin), 409)
	p.ID = 0
	p.Name = "New shared dish"
	p.Available = true
	rr := call(t, a, "POST", "/api/owner/menu/products", p, owner, a.Config.Origin)
	mustStatus(t, rr, 200)
	var created Product
	json.Unmarshal(rr.Body.Bytes(), &created)
	var count int
	if e = s.DB.QueryRow("SELECT count(*) FROM products WHERE catalog_product_id=$1 AND NOT available", created.ID).Scan(&count); e != nil || count != 2 {
		t.Fatal("New offers must be off everywhere", e, count)
	}
}

func TestBusinessToppingSharedContentLocalAvailability(t *testing.T) {
	s, a, owner := accessFixture(t)
	second := fixtureShop(t, a, owner)
	top := Topping{Name: "Global sauce", Image: "/images/classic.jpg", Available: true, ExtraPrice: 30, ExtraPortion: "20 г", StandalonePrice: 50, StandalonePortion: "40 г", ProductIDs: []int64{1}}
	rr := call(t, a, "POST", "/api/owner/menu/toppings", top, owner, a.Config.Origin)
	mustStatus(t, rr, 200)
	json.Unmarshal(rr.Body.Bytes(), &top)
	local := []Topping{}
	for _, sid := range []int64{1, second.ID} {
		var t1 Topping
		e := s.DB.QueryRow("SELECT id,standalone_product_id FROM toppings WHERE store_id=$1 AND catalog_topping_id=$2", sid, top.ID).Scan(&t1.ID, &t1.StandaloneProductID)
		if e != nil {
			t.Fatal(e)
		}
		local = append(local, t1)
		mustStatus(t, call(t, a, "PATCH", fmt.Sprint("/api/staff/stores/", sid, "/toppings/", t1.ID, "/availability"), map[string]bool{"available": sid == 1}, owner, a.Config.Origin), 200)
	}
	top.ExtraPrice = 45
	top.StandalonePrice = 65
	mustStatus(t, call(t, a, "PUT", fmt.Sprint("/api/owner/menu/toppings/", top.ID), top, owner, a.Config.Origin), 200)
	for i, sid := range []int64{1, second.ID} {
		products, e := s.Products(shopContext(context.Background(), sid))
		if e != nil {
			t.Fatal(e)
		}
		found := false
		for _, p := range products {
			if p.ID == local[i].StandaloneProductID && (p.Price != 65 || p.Available != (i == 0)) {
				t.Fatal("Standalone content/stock mismatch")
			}
			for _, o := range p.Options {
				if o.ToppingID == local[i].ID {
					found = true
					if o.Price != 45 || o.Available == nil || *o.Available != (i == 0) {
						t.Fatal("Extra content/stock mismatch")
					}
				}
			}
		}
		if !found {
			t.Fatal("Missing dish assignment")
		}
	}
	mustStatus(t, call(t, a, "DELETE", fmt.Sprint("/api/owner/menu/toppings/", top.ID), nil, owner, a.Config.Origin), 200)
	var count int
	s.DB.QueryRow("SELECT count(*) FROM toppings").Scan(&count)
	if count != 0 {
		t.Fatal("Local topping copies survived deletion")
	}
}

func TestBusinessCatalogImportPreviewReplayAndReceipts(t *testing.T) {
	s, a, owner := accessFixture(t)
	raw, e := os.ReadFile("../../../config/menu-yandex-eats.json")
	if e != nil {
		t.Fatal(e)
	}
	c := checkout()
	order, e := s.CreateOrder(context.Background(), c, a.orderToken(c.RequestKey))
	if e != nil {
		t.Fatal(e)
	}
	if count, e := s.ImportBusinessMenu(context.Background(), raw, 1, "full", false); e != nil || count != 21 {
		t.Fatal("Import preview failed", count, e)
	}
	var count int
	s.DB.QueryRow("SELECT count(*) FROM menu_products").Scan(&count)
	if count != 3 {
		t.Fatal("Preview committed changes")
	}
	if count, e := s.ImportBusinessMenu(context.Background(), raw, 1, "full", true); e != nil || count != 21 {
		t.Fatal("Import failed", count, e)
	}
	s.DB.QueryRow("SELECT count(*) FROM products WHERE store_id=1 AND NOT available").Scan(&count)
	if count != 21 {
		t.Fatal("New imported offers must start off", count)
	}
	products, e := catalogProducts(context.Background(), s.DB)
	if e != nil || len(products) != 21 {
		t.Fatal(e)
	}
	p := products[0].Product
	p.Price = 777
	mustStatus(t, call(t, a, "PUT", fmt.Sprint("/api/owner/menu/products/", p.ID), p, owner, a.Config.Origin), 200)
	if count, e := s.ImportBusinessMenu(context.Background(), raw, 1, "full", true); e != nil || count != 0 {
		t.Fatal("Repeat should be a no-op", e)
	}
	var price int
	s.DB.QueryRow("SELECT price FROM products WHERE store_id=1 AND catalog_product_id=$1", p.ID).Scan(&price)
	if price != 777 {
		t.Fatal("Repeat clobbered owner price")
	}
	retry, e := s.CreateOrder(context.Background(), c, a.orderToken(c.RequestKey))
	if e != nil || retry.ID != order.ID || !reflect.DeepEqual(retry.Items, order.Items) {
		t.Fatal("Import changed accepted receipt/retry", e)
	}
}

func TestLegacyExtraAvailabilityIsLocalAndNarrow(t *testing.T) {
	s, a, owner := accessFixture(t)
	second := fixtureShop(t, a, owner)
	masters, e := catalogProducts(context.Background(), s.DB)
	if e != nil {
		t.Fatal(e)
	}
	p := masters[0].Product
	p.Options = []ProductOption{{ID: "local-extra", Label: "Extra", Price: 40}}
	mustStatus(t, call(t, a, "PUT", "/api/owner/menu/products/1", p, owner, a.Config.Origin), 200)
	fixtureAccount(t, s, "worker", []Membership{{1, "worker"}}, false)
	worker := loginAccount(t, a, "worker", testPassword)
	path := "/api/staff/stores/1/products/1/options/local-extra/availability"
	mustStatus(t, call(t, a, "PATCH", path, map[string]any{"available": false, "price": 0}, worker, a.Config.Origin), 400)
	mustStatus(t, call(t, a, "PATCH", path, map[string]bool{"available": false}, worker, a.Config.Origin), 200)
	var otherID int64
	s.DB.QueryRow("SELECT id FROM products WHERE store_id=$1 AND catalog_product_id=1", second.ID).Scan(&otherID)
	mustStatus(t, call(t, a, "PATCH", fmt.Sprint("/api/staff/stores/1/products/", otherID, "/options/local-extra/availability"), map[string]bool{"available": false}, worker, a.Config.Origin), 404)
	p.Price = 350
	mustStatus(t, call(t, a, "PUT", "/api/owner/menu/products/1", p, owner, a.Config.Origin), 200)
	for _, sid := range []int64{1, second.ID} {
		products, e := s.Products(shopContext(context.Background(), sid))
		if e != nil {
			t.Fatal(e)
		}
		for _, offer := range products {
			if offer.ID == 1 || offer.ID == otherID {
				if len(offer.Options) != 1 || offer.Options[0].Price != 40 || (offer.Options[0].Available == nil || *offer.Options[0].Available) != (sid != 1) {
					t.Fatal("Global edit changed local extra stock")
				}
			}
		}
	}
}
