package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

type BusinessMenuManifest struct {
	Source   string `json:"source"`
	Products []struct {
		Product
		SourceID    string `json:"source_id"`
		LegacyImage string `json:"legacy_image"`
	} `json:"products"`
	Retire []struct {
		Image string `json:"image"`
		Name  string `json:"expected_name"`
		Price int    `json:"price"`
	} `json:"retire"`
}

// Preview executes the same transaction as apply, then rolls it back. No orders/settings are written.
func (s *Store) ImportBusinessMenu(ctx context.Context, raw []byte, sid int64, mode string, apply bool) (int, error) {
	if sid < 1 || (mode != "full" && mode != "prices" && mode != "ingredients") {
		return 0, fmt.Errorf("choose a store and full, prices or ingredients mode")
	}
	var manifest BusinessMenuManifest
	if e := json.Unmarshal(raw, &manifest); e != nil {
		return 0, fmt.Errorf("invalid manifest JSON")
	}
	if manifest.Source != "yandex-eats:shaverma_8c72f" || len(manifest.Products) != 21 {
		return 0, fmt.Errorf("unexpected manifest; review its source and product count")
	}
	seen := map[string]bool{}
	for i := range manifest.Products {
		p := &manifest.Products[i]
		if p.SourceID == "" || seen[p.SourceID] {
			return 0, fmt.Errorf("duplicate/missing source ID")
		}
		seen[p.SourceID] = true
		if e := p.Product.Validate(); e != nil {
			return 0, e
		}
		for _, o := range p.Options {
			if o.ToppingID != 0 {
				return 0, fmt.Errorf("canonical toppings must be assigned separately")
			}
		}
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	if e = lockBusinessCatalog(ctx, tx); e != nil {
		return 0, e
	}
	var exists bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1 AND NOT archived)", sid).Scan(&exists); e != nil {
		return 0, e
	}
	if !exists {
		return 0, ErrMissing
	}
	if mode == "full" {
		var approved bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM menu_import_runs WHERE source LIKE 'owner-menu-poster:%:catalog:poster')").Scan(&approved); e != nil {
			return 0, e
		}
		if approved {
			return 0, fmt.Errorf("the printed pickup menu is authoritative; use -mode poster with config/menu-pickup.json")
		}
	}
	hashBytes := sha256.Sum256(raw)
	hash := hex.EncodeToString(hashBytes[:])
	runSource := manifest.Source + ":catalog:" + mode
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM menu_import_runs WHERE store_id=$1 AND source=$2 AND snapshot_hash=$3)", sid, runSource, hash).Scan(&exists); e != nil {
		return 0, e
	}
	if exists {
		return 0, nil
	}
	masters := map[string]int64{}
	for _, source := range manifest.Products {
		rows, err := tx.QueryContext(ctx, "SELECT id,COALESCE(catalog_product_id,0),COALESCE(topping_id,0) FROM products p WHERE store_id=$1 AND (image=$2 OR ($3<>'' AND image=$3) OR EXISTS(SELECT 1 FROM menu_product_sources b WHERE b.product_id=p.id AND b.store_id=$1 AND b.source=$4 AND b.external_id=$5))", sid, source.Image, source.LegacyImage, manifest.Source, source.SourceID)
		if err != nil {
			return 0, err
		}
		var offerID, masterID, topID int64
		count := 0
		for rows.Next() {
			count++
			err = rows.Scan(&offerID, &masterID, &topID)
			if err != nil {
				rows.Close()
				return 0, err
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return 0, err
		}
		if count > 1 || topID != 0 {
			return 0, fmt.Errorf("ambiguous product identity: %s", source.Name)
		}
		if mode != "full" && masterID == 0 {
			return 0, fmt.Errorf("import the full menu first: %s", source.Name)
		}
		p := source.Product
		p.ID = 0
		p.Available = false
		if masterID != 0 {
			var old Product
			var content []byte
			if e = tx.QueryRowContext(ctx, "SELECT content FROM menu_products WHERE id=$1", masterID).Scan(&content); e != nil {
				return 0, e
			}
			if e = json.Unmarshal(content, &old); e != nil {
				return 0, e
			}
			switch mode {
			case "ingredients":
				p = old
				if p.Ingredients == "" {
					p.Ingredients = source.Ingredients
				}
			case "prices":
				p = old
				p.Price = source.Price
				for i := range p.Options {
					for _, n := range source.Options {
						if n.ID == p.Options[i].ID {
							p.Options[i].Price = n.Price
						}
					}
				}
			case "full":
				p.Allergens = old.Allergens
				if old.Ingredients != "" {
					p.Ingredients = old.Ingredients
				}
				for _, o := range old.Options {
					found := false
					for _, n := range p.Options {
						if n.ID == o.ID {
							found = true
						}
					}
					if !found {
						p.Options = append(p.Options, o)
					}
				}
				for _, g := range old.OptionGroups {
					found := false
					for _, n := range p.OptionGroups {
						if g.ID == n.ID {
							found = true
						}
					}
					if !found {
						p.OptionGroups = append(p.OptionGroups, g)
					}
				}
			}
		}
		p.ID = 0
		p.Available = false
		for i := range p.Options {
			p.Options[i].Available = nil
		}
		if e = p.Validate(); e != nil {
			return 0, e
		}
		if masterID == 0 {
			if e = tx.QueryRowContext(ctx, "INSERT INTO menu_products(content) VALUES($1) RETURNING id", mustJSON(p)).Scan(&masterID); e != nil {
				return 0, e
			}
			if offerID != 0 {
				if _, e = tx.ExecContext(ctx, "UPDATE products SET catalog_product_id=$1 WHERE id=$2 AND store_id=$3", masterID, offerID, sid); e != nil {
					return 0, e
				}
			}
		} else {
			if _, e = tx.ExecContext(ctx, "UPDATE menu_products SET content=$2,review_required=false WHERE id=$1", masterID, mustJSON(p)); e != nil {
				return 0, e
			}
		}
		masters[source.SourceID] = masterID
	}
	if mode == "full" {
		// Only exact untouched bootstrap examples are removed; staff-created dishes are retained.
		if _, e = tx.ExecContext(ctx, `DELETE FROM menu_products WHERE id IN (SELECT catalog_product_id FROM products WHERE store_id=$1 AND id IN(1,2,3) AND ingredients='' AND allergens='' AND options='[]' AND nutrition IS NULL AND topping_id IS NULL AND category='Шаверма' AND available AND (name,description,price,image,weight,sort_order) IN (
  ('Классическая','Курица с гриля, свежие овощи и чесночный соус в хрустящем лаваше.',290,'/images/classic.jpg','350 г',1),
  ('Острая','Курица, капуста, томаты и острый соус. Для тех, кто любит погорячее.',320,'/images/spicy.jpg','350 г',2),
  ('Сырная','Классическая шаверма с двойной порцией сыра и нежным соусом.',350,'/images/classic.jpg','380 г',3)))`, sid); e != nil {
			return 0, e
		}
	}
	if e = syncBusinessCatalog(ctx, tx); e != nil {
		return 0, e
	}
	for sourceID, masterID := range masters {
		if _, e = tx.ExecContext(ctx, "INSERT INTO menu_product_sources(store_id,source,external_id,product_id) SELECT $1,$2,$3,id FROM products WHERE store_id=$1 AND catalog_product_id=$4 ON CONFLICT(store_id,source,external_id) DO UPDATE SET product_id=excluded.product_id", sid, manifest.Source, sourceID, masterID); e != nil {
			return 0, e
		}
	}
	if mode == "full" {
		for _, retired := range manifest.Retire {
			if _, e = tx.ExecContext(ctx, "UPDATE products SET available=false WHERE catalog_product_id IN (SELECT catalog_product_id FROM products WHERE store_id=$1 AND image=$2 AND name=$3)", sid, retired.Image, retired.Name); e != nil {
				return 0, e
			}
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO menu_import_runs(store_id,source,snapshot_hash) VALUES($1,$2,$3)", sid, runSource, hash); e != nil {
		return 0, e
	}
	if e = catalogAudit(shopContext(ctx, sid), tx, "catalog.import."+mode, sid); e != nil {
		return 0, e
	}
	if apply {
		e = tx.Commit()
	}
	return len(manifest.Products), e
}
