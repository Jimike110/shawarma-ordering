package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// ReplaceBusinessMenu is an explicit, destructive catalogue reconciliation, never a migration seed.
// It retains a matching local offer per store, removes other live menu entries, and leaves receipts alone.
func (s *Store) ReplaceBusinessMenu(ctx context.Context, raw []byte, sid int64, apply bool) (int, error) {
	var manifest BusinessMenuManifest
	if e := json.Unmarshal(raw, &manifest); e != nil {
		return 0, fmt.Errorf("invalid poster manifest")
	}
	if sid < 1 || manifest.Source != "owner-menu-poster:2026-10-18" || len(manifest.Products) != 23 {
		return 0, fmt.Errorf("use the reviewed 23-item pickup poster manifest and an explicit reference store")
	}
	seen := map[string]bool{}
	names := map[string]bool{}
	for i := range manifest.Products {
		p := &manifest.Products[i]
		if p.SourceID == "" || seen[p.SourceID] {
			return 0, fmt.Errorf("duplicate or missing source identity")
		}
		seen[p.SourceID] = true
		name := strings.ToLower(strings.TrimSpace(p.Name))
		if names[name] {
			return 0, fmt.Errorf("duplicate poster name")
		}
		names[name] = true
		p.ID = 0
		p.Available = false
		for j := range p.Options {
			if p.Options[j].ToppingID != 0 {
				return 0, fmt.Errorf("poster extras must use their explicit stable IDs")
			}
			p.Options[j].Available = nil
		}
		if e := p.Product.Validate(); e != nil {
			return 0, e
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
	hashBytes := sha256.Sum256(raw)
	hash := hex.EncodeToString(hashBytes[:])
	runSource := manifest.Source + ":catalog:poster"
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM menu_import_runs WHERE source=$1 AND snapshot_hash=$2)", runSource, hash).Scan(&exists); e != nil {
		return 0, e
	}
	if exists {
		return 0, nil
	}
	// The printed extras have confirmed extra prices; existing standalone prices/portions are not invented.
	prices := map[string]int{"Сыр": 80, "Курица жареная": 80, "Бекон": 100, "Сосиска": 100, "Яйцо": 80, "Пита": 80, "Огурец маринованный": 60, "Морковь по-корейски": 60, "Рыбное филе": 150}
	toppings, e := catalogToppings(ctx, tx)
	if e != nil {
		return 0, e
	}
	for _, t := range toppings {
		price, allowed := prices[t.Name]
		if !allowed {
			if e = deleteCatalogTopping(ctx, tx, t.ID); e != nil {
				return 0, e
			}
			continue
		}
		t.ExtraPrice = price
		t.Available = false
		if _, e = tx.ExecContext(ctx, "UPDATE menu_toppings SET content=$2,review_required=false WHERE id=$1", t.ID, mustJSON(t.Topping)); e != nil {
			return 0, e
		}
	}
	retained := []int64{}
	retainedIDs := map[int64]bool{}
	for _, source := range manifest.Products {
		// Generic placeholders are never identity evidence (all three drinks share one).
		imageMatch := strings.HasPrefix(source.Image, "/images/menu/yandex-eats/")
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.store_id,p.catalog_product_id,p.image,p.available
   FROM products p WHERE p.topping_id IS NULL AND p.catalog_product_id IS NOT NULL AND
   (($1 AND p.image=$2) OR ($3<>'' AND p.image=$3) OR EXISTS(
    SELECT 1 FROM menu_product_sources b WHERE b.product_id=p.id AND b.store_id=p.store_id
    AND b.external_id=$4 AND b.source IN($5,'yandex-eats:shaverma_8c72f')))
   ORDER BY (p.store_id=$6) DESC,
   EXISTS(SELECT 1 FROM menu_product_sources b WHERE b.product_id=p.id AND b.store_id=p.store_id AND b.external_id=$4 AND b.source=$5) DESC,
   EXISTS(SELECT 1 FROM menu_product_sources b WHERE b.product_id=p.id AND b.store_id=p.store_id AND b.external_id=$4 AND b.source='yandex-eats:shaverma_8c72f') DESC,
   (p.image=$2) DESC,p.available DESC,p.id`, imageMatch, source.Image, source.LegacyImage, source.SourceID, manifest.Source, sid)
		if err != nil {
			return 0, err
		}
		type offer struct {
			id, store, master int64
			image             string
			available         bool
		}
		candidates := []offer{}
		for rows.Next() {
			var o offer
			if err = rows.Scan(&o.id, &o.store, &o.master, &o.image, &o.available); err != nil {
				rows.Close()
				return 0, err
			}
			candidates = append(candidates, o)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return 0, err
		}
		target := int64(0)
		for _, o := range candidates {
			if o.store == sid {
				target = o.master
				break
			}
		}
		if target == 0 && len(candidates) > 0 {
			target = candidates[0].master
		}
		if target == 0 {
			e = tx.QueryRowContext(ctx, "INSERT INTO menu_products(content) VALUES($1) RETURNING id", mustJSON(source.Product)).Scan(&target)
		} else {
			_, e = tx.ExecContext(ctx, "UPDATE menu_products SET content=$2,review_required=false WHERE id=$1", target, mustJSON(source.Product))
		}
		if e != nil {
			return 0, e
		}
		// Prefer an already active local identity over an unavailable migration-created duplicate.
		chosen := map[int64]offer{}
		for _, o := range candidates {
			old, found := chosen[o.store]
			if !found || (o.store == sid && o.master == target) || (o.store != sid && ((o.available && !old.available) ||
				(o.available == old.available && o.master == target && old.master != target))) {
				chosen[o.store] = o
			}
		}
		for _, o := range candidates {
			keep := chosen[o.store]
			if o.id == keep.id {
				continue
			}
			if _, e = tx.ExecContext(ctx, "DELETE FROM products WHERE id=$1 AND store_id=$2", o.id, o.store); e != nil {
				return 0, e
			}
		}
		for _, o := range chosen {
			if _, e = tx.ExecContext(ctx, "UPDATE products SET catalog_product_id=$1 WHERE id=$2 AND store_id=$3", target, o.id, o.store); e != nil {
				return 0, e
			}
		}
		for _, o := range candidates {
			if o.master == target {
				continue
			}
			if _, e = tx.ExecContext(ctx, "INSERT INTO menu_topping_products(topping_id,product_id) SELECT topping_id,$1 FROM menu_topping_products WHERE product_id=$2 ON CONFLICT DO NOTHING", target, o.master); e != nil {
				return 0, e
			}
		}
		if retainedIDs[target] {
			return 0, fmt.Errorf("poster identities overlap: %s", source.Name)
		}
		retainedIDs[target] = true
		retained = append(retained, target)
	}
	// Only the explicitly reviewed poster items survive, including in archived stores.
	if _, e = tx.ExecContext(ctx, "DELETE FROM menu_products WHERE NOT(id=ANY($1::bigint[]))", retained); e != nil {
		return 0, e
	}
	if e = syncBusinessCatalog(ctx, tx); e != nil {
		return 0, e
	}
	for i, source := range manifest.Products {
		if _, e = tx.ExecContext(ctx, "INSERT INTO menu_product_sources(store_id,source,external_id,product_id) SELECT store_id,$1,$2,id FROM products WHERE catalog_product_id=$3 ON CONFLICT(store_id,source,external_id) DO UPDATE SET product_id=excluded.product_id", manifest.Source, source.SourceID, retained[i]); e != nil {
			return 0, e
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO menu_import_runs(store_id,source,snapshot_hash) VALUES($1,$2,$3)", sid, runSource, hash); e != nil {
		return 0, e
	}
	if e = catalogAudit(shopContext(ctx, sid), tx, "catalog.replace.poster", sid); e != nil {
		return 0, e
	}
	if apply {
		e = tx.Commit()
	}
	return len(retained), e
}
