package app

import (
	"database/sql"
	"fmt"
	"net/http"
)

func (a *API) optionAvailability(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var in struct {
		Available *bool `json:"available"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Available == nil {
		fail(w, problem(400, "Укажите доступность опции."))
		return
	}
	tx, e := a.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, e)
		return
	}
	defer tx.Rollback()
	sid := shopID(r.Context())
	if _, e = tx.ExecContext(r.Context(), "SELECT id FROM stores WHERE id=$1 FOR UPDATE", sid); e != nil {
		fail(w, e)
		return
	}
	p, e := scanProduct(tx.QueryRowContext(r.Context(), "SELECT "+productCols+" FROM products WHERE id=$1 AND store_id=$2", id, sid))
	if e == sql.ErrNoRows {
		fail(w, ErrMissing)
		return
	}
	if e != nil {
		fail(w, e)
		return
	}
	found := false
	for i := range p.Options {
		if p.Options[i].ID == r.PathValue("optionId") {
			if p.Options[i].ToppingID != 0 {
				fail(w, problem(400, "Измените общую доступность добавки в разделе «Добавки и соусы»."))
				return
			}
			p.Options[i].Available = in.Available
			found = true
		}
	}
	if !found {
		fail(w, ErrMissing)
		return
	}
	_, e = tx.ExecContext(r.Context(), "UPDATE products SET options=$1 WHERE id=$2 AND store_id=$3", mustJSON(p.Options), id, sid)
	if e == nil {
		e = auditDetails(r.Context(), tx, "product.option.availability", fmt.Sprint(id, ":", r.PathValue("optionId")), mustJSON(in))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, in)
}
