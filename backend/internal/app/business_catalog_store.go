package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// All global edits take this lock before any store locks, also used by store creation.
func lockBusinessCatalog(ctx context.Context, tx *sql.Tx) error {
	if _, e := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(184017)"); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, "SELECT id FROM stores ORDER BY id FOR UPDATE")
	return e
}

func (s *Store) initializeBusinessCatalog(ctx context.Context) error {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = lockBusinessCatalog(ctx, tx); e != nil {
		return e
	}
	var initialized bool
	if e = tx.QueryRowContext(ctx, "SELECT initialized FROM business_catalog_state WHERE id=1").Scan(&initialized); e != nil {
		return e
	}
	if !initialized {
		if e = syncBusinessCatalog(ctx, tx); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE business_catalog_state SET initialized=true WHERE id=1"); e != nil {
			return e
		}
	}
	return tx.Commit()
}

type catalogProduct struct {
	Product
	ReviewRequired bool    `json:"review_required"`
	OriginStores   []int64 `json:"origin_stores"`
}
type catalogTopping struct {
	Topping
	ReviewRequired bool    `json:"review_required"`
	OriginStores   []int64 `json:"origin_stores"`
}

func catalogProducts(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) ([]catalogProduct, error) {
	rows, e := db.QueryContext(ctx, "SELECT id,content,review_required,origin_stores FROM menu_products ORDER BY (content->>'sort_order')::integer,id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []catalogProduct{}
	for rows.Next() {
		var p catalogProduct
		var raw, origins []byte
		var id int64
		if e = rows.Scan(&id, &raw, &p.ReviewRequired, &origins); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &p.Product); e != nil {
			return nil, e
		}
		p.ID = id
		p.Available = false
		if e = json.Unmarshal(origins, &p.OriginStores); e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func catalogToppings(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) ([]catalogTopping, error) {
	rows, e := db.QueryContext(ctx, "SELECT id,content,review_required,origin_stores,COALESCE((SELECT jsonb_agg(product_id ORDER BY product_id) FROM menu_topping_products WHERE topping_id=t.id),'[]') FROM menu_toppings t ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []catalogTopping{}
	for rows.Next() {
		var t catalogTopping
		var raw, origins, ids []byte
		var id int64
		if e = rows.Scan(&id, &raw, &t.ReviewRequired, &origins, &ids); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &t.Topping); e != nil {
			return nil, e
		}
		t.ID = id
		t.Available = false
		if e = json.Unmarshal(origins, &t.OriginStores); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(ids, &t.ProductIDs); e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Materialized store offers preserve wire IDs and local stock while content comes only from masters.
// Caller holds the global lock and every store lock, serializing fan-out with checkout.
type catalogChange struct{ ProductID, ToppingID int64 }

func syncBusinessCatalog(ctx context.Context, tx *sql.Tx, changes ...catalogChange) error {
	products, e := catalogProducts(ctx, tx)
	if e != nil {
		return e
	}
	toppings, e := catalogToppings(ctx, tx)
	if e != nil {
		return e
	}
	// A normal owner edit fans out only the affected item, not the entire catalogue.
	for _, p := range products {
		if e = checkBillingPrice(ctx, tx, "product", p.ID, p.Price); e != nil {
			return e
		}
	}
	for _, t := range toppings {
		if e = checkBillingPrice(ctx, tx, "topping", t.ID, t.StandalonePrice); e != nil {
			return e
		}
	}
	// Migration, store creation and reviewed bulk imports deliberately synchronize everything.
	if len(changes) > 0 {
		selectedProducts := []catalogProduct{}
		selectedToppings := []catalogTopping{}
		for _, p := range products {
			for _, c := range changes {
				if c.ProductID == p.ID {
					selectedProducts = append(selectedProducts, p)
					break
				}
			}
		}
		for _, t := range toppings {
			for _, c := range changes {
				if c.ToppingID == t.ID {
					selectedToppings = append(selectedToppings, t)
					break
				}
			}
		}
		products = selectedProducts
		toppings = selectedToppings
	}
	rows, e := tx.QueryContext(ctx, "SELECT id FROM stores ORDER BY id")
	if e != nil {
		return e
	}
	stores := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		stores = append(stores, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, sid := range stores {
		for _, master := range products {
			p := master.Product
			current, err := scanProduct(tx.QueryRowContext(ctx, "SELECT "+productCols+" FROM products WHERE store_id=$1 AND catalog_product_id=$2", sid, p.ID))
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == sql.ErrNoRows && master.ReviewRequired {
				continue
			}
			if err == sql.ErrNoRows {
				_, e = tx.ExecContext(ctx, "INSERT INTO products(store_id,catalog_product_id,name,description,price,image,weight,category,available,sort_order,ingredients,allergens,options,nutrition,option_groups) VALUES($1,$2,$3,$4,$5,$6,$7,$8,false,$9,$10,$11,$12,$13,$14)", sid, p.ID, p.Name, p.Description, p.Price, p.Image, p.Weight, p.Category, p.SortOrder, p.Ingredients, p.Allergens, mustJSON(p.Options), nutritionJSON(p.Nutrition), mustJSON(p.OptionGroups))
			} else {
				// Existing option availability is operational, not part of the master definition.
				options := append([]ProductOption{}, p.Options...)
				for i := range options {
					for _, old := range current.Options {
						if old.ID == options[i].ID && old.ToppingID == 0 {
							options[i].Available = old.Available
						}
					}
				}
				for _, old := range current.Options {
					if old.ToppingID != 0 {
						options = append(options, old)
					}
				}
				_, e = tx.ExecContext(ctx, "UPDATE products SET name=$3,description=$4,price=$5,image=$6,weight=$7,category=$8,sort_order=$9,ingredients=$10,allergens=$11,options=$12,nutrition=$13,option_groups=$14 WHERE store_id=$1 AND catalog_product_id=$2", sid, p.ID, p.Name, p.Description, p.Price, p.Image, p.Weight, p.Category, p.SortOrder, p.Ingredients, p.Allergens, mustJSON(options), nutritionJSON(p.Nutrition), mustJSON(p.OptionGroups))
			}
			if e != nil {
				return e
			}
		}
		for _, master := range toppings {
			t := master.Topping
			var local, standalone int64
			var available bool
			err := tx.QueryRowContext(ctx, "SELECT id,standalone_product_id,available FROM toppings WHERE store_id=$1 AND catalog_topping_id=$2", sid, t.ID).Scan(&local, &standalone, &available)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == sql.ErrNoRows && master.ReviewRequired {
				continue
			}
			globalID := t.ID
			t.ID = local
			t.StandaloneProductID = standalone
			t.Available = available
			ids := []int64{}
			for _, globalProduct := range t.ProductIDs {
				var pid int64
				if e = tx.QueryRowContext(ctx, "SELECT id FROM products WHERE store_id=$1 AND catalog_product_id=$2", sid, globalProduct).Scan(&pid); e == sql.ErrNoRows {
					continue
				} else if e != nil {
					return e
				}
				ids = append(ids, pid)
			}
			t.ProductIDs = ids
			t, e = saveToppingTx(ctx, tx, t, sid)
			if e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, "UPDATE toppings SET catalog_topping_id=$1 WHERE id=$2 AND store_id=$3", globalID, t.ID, sid); e != nil {
				return e
			}
		}
	}
	var invalid bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM products WHERE jsonb_array_length(options)>12)").Scan(&invalid); e != nil {
		return e
	}
	if invalid {
		return problem(400, "У блюда больше 12 опций с учётом добавок. Проверьте назначения.")
	}
	return nil
}

func deleteCatalogTopping(ctx context.Context, tx *sql.Tx, id int64) error {
	rows, e := tx.QueryContext(ctx, "SELECT id,store_id,standalone_product_id FROM toppings WHERE catalog_topping_id=$1", id)
	if e != nil {
		return e
	}
	type offer struct{ id, sid, pid int64 }
	offers := []offer{}
	for rows.Next() {
		var o offer
		if e = rows.Scan(&o.id, &o.sid, &o.pid); e != nil {
			rows.Close()
			return e
		}
		offers = append(offers, o)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, o := range offers {
		if e = removeTopping(ctx, tx, o.id, o.sid); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM products WHERE id=$1 AND store_id=$2", o.pid, o.sid); e != nil {
			return e
		}
	}
	result, e := tx.ExecContext(ctx, "DELETE FROM menu_toppings WHERE id=$1", id)
	if e != nil {
		return e
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return ErrMissing
	}
	return nil
}

func catalogAudit(ctx context.Context, tx *sql.Tx, action string, id int64) error {
	return audit(ctx, tx, action, fmt.Sprint(id))
}
