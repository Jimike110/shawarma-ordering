package app

import (
	"database/sql"
	"net/http"
)

func (a *API) businessMenu(w http.ResponseWriter, r *http.Request) {
	products, e := catalogProducts(r.Context(), a.Store.DB)
	if e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, map[string]any{"products": products})
}
func (a *API) businessToppings(w http.ResponseWriter, r *http.Request) {
	toppings, e := catalogToppings(r.Context(), a.Store.DB)
	if e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, toppings)
}
func (a *API) businessProduct(w http.ResponseWriter, r *http.Request) {
	var p Product
	if r.Method != "DELETE" && !decode(w, r, &p) {
		return
	}
	if r.Method != "POST" {
		id, ok := parseID(w, r)
		if !ok {
			return
		}
		p.ID = id
	} else {
		p.ID = 0
	}
	if r.Method != "DELETE" {
		if p.ToppingID != 0 {
			fail(w, problem(400, "Измените добавку в общем каталоге добавок."))
			return
		}
		for i := range p.Options {
			if p.Options[i].ToppingID != 0 {
				fail(w, problem(400, "Назначения добавок управляются отдельно."))
				return
			}
			p.Options[i].Available = nil
		}
		p.Available = false
		if e := p.Validate(); e != nil {
			fail(w, e)
			return
		}
	}
	tx, e := a.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, e)
		return
	}
	defer tx.Rollback()
	if e = lockBusinessCatalog(r.Context(), tx); e != nil {
		fail(w, e)
		return
	}
	id := p.ID
	if r.Method != "DELETE" && id > 0 {
		if e = checkBillingPrice(r.Context(), tx, "product", id, p.Price); e != nil {
			fail(w, e)
			return
		}
	}
	if r.Method == "DELETE" {
		var result sql.Result
		result, e = tx.ExecContext(r.Context(), "DELETE FROM menu_products WHERE id=$1", id)
		if e == nil {
			n, _ := result.RowsAffected()
			if n == 0 {
				e = ErrMissing
			}
		}
	} else if id == 0 {
		e = tx.QueryRowContext(r.Context(), "INSERT INTO menu_products(content) VALUES($1) RETURNING id", mustJSON(p)).Scan(&id)
	} else {
		var result sql.Result
		result, e = tx.ExecContext(r.Context(), "UPDATE menu_products SET content=$2,review_required=false WHERE id=$1", id, mustJSON(p))
		if e == nil {
			n, _ := result.RowsAffected()
			if n == 0 {
				e = ErrMissing
			}
		}
	}
	if e == nil {
		e = syncBusinessCatalog(r.Context(), tx, catalogChange{ProductID: id})
	}
	if e == nil {
		action := "catalog.product.save"
		if r.Method == "DELETE" {
			action = "catalog.product.delete"
		}
		e = catalogAudit(r.Context(), tx, action, id)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		fail(w, e)
		return
	}
	p.ID = id
	if r.Method == "DELETE" {
		reply(w, 200, map[string]bool{"ok": true})
	} else {
		reply(w, 200, p)
	}
}
func (a *API) businessTopping(w http.ResponseWriter, r *http.Request) {
	var t Topping
	if r.Method != "DELETE" && !decode(w, r, &t) {
		return
	}
	if r.Method != "POST" {
		id, ok := parseID(w, r)
		if !ok {
			return
		}
		t.ID = id
	} else {
		t.ID = 0
	}
	t.Available = false
	t.StandaloneProductID = 0
	if r.Method != "DELETE" {
		if e := t.validate(); e != nil {
			fail(w, e)
			return
		}
	}
	tx, e := a.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, e)
		return
	}
	defer tx.Rollback()
	if e = lockBusinessCatalog(r.Context(), tx); e != nil {
		fail(w, e)
		return
	}
	id := t.ID
	if r.Method != "DELETE" && id > 0 {
		if e = checkBillingPrice(r.Context(), tx, "topping", id, t.StandalonePrice); e != nil {
			fail(w, e)
			return
		}
	}
	if r.Method == "DELETE" {
		e = deleteCatalogTopping(r.Context(), tx, id)
	} else {
		if id == 0 {
			e = tx.QueryRowContext(r.Context(), "INSERT INTO menu_toppings(content) VALUES($1) RETURNING id", mustJSON(t)).Scan(&id)
		} else {
			var result sql.Result
			result, e = tx.ExecContext(r.Context(), "UPDATE menu_toppings SET content=$2,review_required=false WHERE id=$1", id, mustJSON(t))
			if e == nil {
				n, _ := result.RowsAffected()
				if n == 0 {
					e = ErrMissing
				}
			}
		}
		if e == nil {
			_, e = tx.ExecContext(r.Context(), "DELETE FROM menu_topping_products WHERE topping_id=$1", id)
		}
		for _, pid := range t.ProductIDs {
			if e != nil {
				break
			}
			var exists bool
			e = tx.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM menu_products WHERE id=$1)", pid).Scan(&exists)
			if e == nil && !exists {
				e = problem(400, "Блюдо отсутствует в общем меню.")
			}
			if e == nil {
				_, e = tx.ExecContext(r.Context(), "INSERT INTO menu_topping_products(topping_id,product_id) VALUES($1,$2)", id, pid)
			}
		}
	}
	if e == nil {
		e = syncBusinessCatalog(r.Context(), tx, catalogChange{ToppingID: id})
	}
	if e == nil {
		action := "catalog.topping.save"
		if r.Method == "DELETE" {
			action = "catalog.topping.delete"
		}
		e = catalogAudit(r.Context(), tx, action, id)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		fail(w, e)
		return
	}
	t.ID = id
	reply(w, 200, t)
}

// Retired aliases intentionally reject content writes, even for owners: a store ID must
// never silently turn a local edit/deletion into a business-wide change.
func (a *API) centralMenuRequired(w http.ResponseWriter, r *http.Request) {
	reply(w, 403, map[string]string{"error": "Меню единое для бизнеса. Изменения доступны владельцу в разделе «Общее меню».", "code": "central_menu_required"})
}
