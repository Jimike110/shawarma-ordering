package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func TestPosterMenuReplacesDuplicatesAndKeepsLocalIDsReceiptsAndStock(t *testing.T) {
	s, a, owner := accessFixture(t)
	second := fixtureShop(t, a, owner)
	ctx := context.Background()
	c := checkout()
	receipt, e := s.CreateOrder(ctx, c, a.orderToken(c.RequestKey))
	if e != nil {
		t.Fatal(e)
	}
	eats, e := os.ReadFile("../../../config/menu-yandex-eats.json")
	if e != nil {
		t.Fatal(e)
	}
	poster, e := os.ReadFile("../../../config/menu-pickup.json")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ImportBusinessMenu(ctx, eats, 1, "full", true); e != nil {
		t.Fatal(e)
	}
	var pitaID, masterID int64
	var content []byte
	if e = s.DB.QueryRow("SELECT p.id,p.catalog_product_id,m.content FROM products p JOIN menu_products m ON m.id=p.catalog_product_id WHERE p.store_id=$1 AND p.image='/images/menu/yandex-eats/3031538537.jpg'", second.ID).Scan(&pitaID, &masterID, &content); e != nil {
		t.Fatal(e)
	}
	var p Product
	json.Unmarshal(content, &p)
	p.Price = 999
	var duplicate int64
	if e = s.DB.QueryRow("INSERT INTO menu_products(content,review_required) VALUES($1,true) RETURNING id", mustJSON(p)).Scan(&duplicate); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("UPDATE products SET catalog_product_id=$1,available=true WHERE id=$2", duplicate, pitaID); e != nil {
		t.Fatal(e)
	}
	mustStatus(t, call(t, a, "POST", "/api/owner/menu/products", Product{Name: "Extra old item", Price: 450, Image: "/images/placeholder.svg", Category: "Legacy"}, owner, a.Config.Origin), 200)
	if _, e = s.DB.Exec("UPDATE menu_products SET review_required=true"); e != nil {
		t.Fatal(e)
	}
	var before string
	snapshot := `SELECT md5(jsonb_build_object('products',(SELECT jsonb_agg(to_jsonb(p) ORDER BY id) FROM products p),'masters',(SELECT jsonb_agg(to_jsonb(m) ORDER BY id) FROM menu_products m),'orders',(SELECT jsonb_agg(to_jsonb(o) ORDER BY id) FROM orders o))::text)`
	if e = s.DB.QueryRow(snapshot).Scan(&before); e != nil {
		t.Fatal(e)
	}
	if n, e := s.ReplaceBusinessMenu(ctx, poster, 1, false); e != nil || n != 23 {
		t.Fatal("Poster preview failed", n, e)
	}
	var after string
	s.DB.QueryRow(snapshot).Scan(&after)
	if before != after {
		t.Fatal("Preview changed the catalogue")
	}
	if n, e := s.ReplaceBusinessMenu(ctx, poster, 1, true); e != nil || n != 23 {
		t.Fatal("Poster replacement failed", n, e)
	}
	var manifest BusinessMenuManifest
	json.Unmarshal(poster, &manifest)
	for _, sid := range []int64{1, second.ID} {
		products, e := s.Products(shopContext(ctx, sid))
		if e != nil || len(products) != 23 {
			t.Fatal("Poster-only menu missing", len(products), e)
		}
		for _, expected := range manifest.Products {
			matches := 0
			for _, offer := range products {
				if offer.Name == expected.Name {
					matches++
					if offer.Price != expected.Price {
						t.Fatal("Wrong poster price")
					}
					if offer.Name == "Клаб-сэндвич" && (len(offer.Options) != 2 || offer.OptionGroups[0].MinSelected != 1) {
						t.Fatal("Club variants were duplicated instead of a choice")
					}
					if offer.Category == "Напитки" && offer.Available {
						t.Fatal("New drink offer auto-enabled")
					}
				}
			}
			if matches != 1 {
				t.Fatalf("Expected one %s, got %d", expected.Name, matches)
			}
		}
	}
	var price int
	var available bool
	var actualMaster int64
	if e = s.DB.QueryRow("SELECT price,available,catalog_product_id FROM products WHERE id=$1 AND store_id=$2", pitaID, second.ID).Scan(&price, &available, &actualMaster); e != nil || !available || price != 330 || actualMaster != masterID {
		t.Fatal("Local ID/availability not retained", e)
	}
	var count int
	s.DB.QueryRow("SELECT count(*) FROM menu_products WHERE review_required").Scan(&count)
	if count != 0 {
		t.Fatal("Resolved warnings remain")
	}
	s.DB.QueryRow("SELECT count(*) FROM menu_products").Scan(&count)
	if count != 23 {
		t.Fatal("Unlisted or duplicate masters remain", count)
	}
	mustStatus(t, call(t, a, "GET", fmt.Sprint("/api/staff/stores/", second.ID, "/menu"), nil, owner, ""), 200)
	retry, e := s.CreateOrder(ctx, c, a.orderToken(c.RequestKey))
	if e != nil || retry.ID != receipt.ID || !reflect.DeepEqual(retry.Items, receipt.Items) {
		t.Fatal("Poster cleanup changed accepted order", e)
	}
	if n, e := s.ReplaceBusinessMenu(ctx, poster, 1, true); e != nil || n != 0 {
		t.Fatal("Repeated poster replacement not idempotent", n, e)
	}
	if _, e = s.ImportBusinessMenu(ctx, eats, 1, "full", true); e == nil {
		t.Fatal("Historical import resurrected unwanted versions")
	}
}

func TestPosterCleanupRollsBackWhenAuditFails(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	poster, e := os.ReadFile("../../../config/menu-pickup.json")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("ALTER TABLE audit_events ADD CONSTRAINT reject_poster_audit CHECK(action<>'catalog.replace.poster')"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ReplaceBusinessMenu(ctx, poster, 1, true); e == nil {
		t.Fatal("Expected rejected audit")
	}
	var count int
	s.DB.QueryRow("SELECT count(*) FROM menu_products").Scan(&count)
	if count != 3 {
		t.Fatal("Failed replacement partially committed", count)
	}
}
