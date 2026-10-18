package app

import (
	"context"
	"fmt"
	"testing"
)

func TestBusinessCatalogUpgradePreservesConflictsIDsAndToppingChoices(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	// Recreate the pre-catalogue schema in this test's isolated namespace,
	// including removing dependent later billing structures before replaying both migrations.
	if _, e := s.DB.Exec(`DROP TRIGGER billing_order_snapshot ON orders;
 DROP TRIGGER billing_order_complete ON orders;
 DROP TRIGGER billing_order_expire ON orders;
 DROP FUNCTION billing_snapshot_order(),billing_complete_order(),billing_expire_order();
 DROP TABLE billing_actions,billing_allocations,billing_payments,billing_adjustments,billing_entries,billing_statements,billing_orders,billing_rates,billing_product_archive,billing_config;
 DROP INDEX one_active_provider;
 DELETE FROM schema_migrations WHERE version='migrations/012_provider_billing.sql';
 ALTER TABLE products DROP COLUMN catalog_product_id;
 ALTER TABLE toppings DROP COLUMN catalog_topping_id;
 DROP TABLE menu_topping_products,menu_toppings,menu_products,business_catalog_state;
 DELETE FROM schema_migrations WHERE version='migrations/011_business_catalog.sql';
 INSERT INTO stores(id,slug) VALUES(2,'second-catalog-fixture');
 INSERT INTO settings(id,address) VALUES(2,'Second synthetic address');
 INSERT INTO products(store_id,name,description,price,image,weight,category,available,sort_order,ingredients,allergens,options,nutrition,option_groups)
 SELECT 2,name,description,CASE WHEN id=2 THEN 999 ELSE price END,image,weight,category,false,sort_order,ingredients,allergens,options,nutrition,option_groups FROM products WHERE store_id=1;`); e != nil {
		t.Fatal(e)
	}
	first := toppingFixture(t, s)
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	other, e := saveToppingTx(ctx, tx, Topping{Name: first.Name, Image: first.Image, ExtraPrice: first.ExtraPrice, ExtraPortion: first.ExtraPortion, StandalonePrice: first.StandalonePrice, StandalonePortion: first.StandalonePortion, ProductIDs: []int64{4}}, 2)
	if e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if e = s.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	var firstMaster, secondMaster int64
	s.DB.QueryRow("SELECT catalog_product_id FROM products WHERE id=1").Scan(&firstMaster)
	s.DB.QueryRow("SELECT catalog_product_id FROM products WHERE id=4").Scan(&secondMaster)
	if firstMaster == 0 || firstMaster != secondMaster {
		t.Fatal("Identical dishes did not share a master")
	}
	for _, id := range []int64{2, 5} {
		var price int
		var review bool
		if e = s.DB.QueryRow("SELECT p.price,m.review_required FROM products p JOIN menu_products m ON m.id=p.catalog_product_id WHERE p.id=$1", id).Scan(&price, &review); e != nil {
			t.Fatal(e)
		}
		expected := 320
		if id == 5 {
			expected = 999
		}
		if price != expected || !review {
			t.Fatal("Conflicting prices were silently resolved")
		}
	}
	for i, top := range []Topping{first, other} {
		var option string
		var available bool
		e = s.DB.QueryRow("SELECT option_id FROM product_toppings WHERE topping_id=$1", top.ID).Scan(&option)
		if e != nil || option != fmt.Sprint("t", top.ID) {
			t.Fatal("Existing topping choice ID changed", e)
		}
		if e = s.DB.QueryRow("SELECT available FROM toppings WHERE id=$1", top.ID).Scan(&available); e != nil || available != (i == 0) {
			t.Fatal("Local topping stock changed", e)
		}
	}
	var before, after int
	s.DB.QueryRow("SELECT count(*) FROM products").Scan(&before)
	if e = s.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	s.DB.QueryRow("SELECT count(*) FROM products").Scan(&after)
	if before != after {
		t.Fatal("Repeated migration duplicated local offers")
	}
}
