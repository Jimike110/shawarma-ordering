package app

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a *API) providerOnly(next http.HandlerFunc) http.HandlerFunc {
	return a.authenticated(func(w http.ResponseWriter, r *http.Request) {
		if actor(r.Context()).AccountType != "provider" {
			reply(w, 403, map[string]string{"error": "Доступ только поставщику сервиса."})
			return
		}
		next(w, r)
	}, false)
}
func (a *API) registerBilling(mux *http.ServeMux) {
	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /api/provider/{section}", a.providerOnly(a.billingHTTP))
		mux.HandleFunc(method+" /api/owner/billing/{section}", a.ownerOnly(a.billingHTTP, false))
	}
}

type billingFilter struct {
	Store, Before int64
	From, To      string
}

func (a *API) billingFilter(r *http.Request) (billingFilter, error) {
	f := billingFilter{}
	q := r.URL.Query()
	var e error
	for key, target := range map[string]*int64{"store_id": &f.Store, "before": &f.Before} {
		if q.Get(key) != "" {
			*target, e = strconv.ParseInt(q.Get(key), 10, 64)
			if e != nil || *target < 1 {
				return f, problem(400, "Проверьте фильтры.")
			}
		}
	}
	if f.Store > 0 {
		var exists bool
		if e = a.Store.DB.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1)", f.Store).Scan(&exists); e != nil {
			return f, e
		}
		if !exists {
			return f, ErrMissing
		}
	}
	zone := time.FixedZone("MSK", 10800)
	today := time.Now().In(zone)
	f.From = q.Get("from")
	f.To = q.Get("to")
	if f.From == "" {
		f.From = billingMonday(today)
		if r.PathValue("section") == "settlements" {
			f.From = today.AddDate(0, 0, -29).Format("2006-01-02")
		}
	}
	if f.To == "" {
		f.To = today.Format("2006-01-02")
	}
	start, e := time.ParseInLocation("2006-01-02", f.From, zone)
	if e != nil {
		return f, problem(400, "Проверьте даты.")
	}
	end, e := time.ParseInLocation("2006-01-02", f.To, zone)
	if e != nil || start.After(end) || end.Sub(start) > 365*24*time.Hour {
		return f, problem(400, "Период: не более одного года.")
	}
	return f, nil
}
func (a *API) billingHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		a.billingWrite(w, r)
		return
	}
	f, e := a.billingFilter(r)
	if e != nil {
		fail(w, e)
		return
	}
	ctx := r.Context()
	tx, e := a.Store.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		fail(w, e)
		return
	}
	defer tx.Rollback()
	var out any
	switch r.PathValue("section") {
	case "activation":
		out, e = billingActivationPreview(ctx, tx)
	case "rates":
		var items []billingItem
		items, e = billingItems(ctx, tx)
		if e == nil {
			var history []json.RawMessage
			history, e = billingRows(ctx, tx, `SELECT jsonb_build_object('id',id,'product_id',product_id,'topping_id',topping_id,'name',product_name,'rate',rate,'created_at',created_at,'actor_id',actor_id) FROM billing_rates WHERE ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 100`, f.Before)
			out = map[string]any{"items": items, "history": history}
		}
	case "summary":
		var totals []byte
		var enabled bool
		e = tx.QueryRowContext(ctx, "SELECT enabled FROM billing_config WHERE id=1").Scan(&enabled)
		if e == nil {
			e = tx.QueryRowContext(ctx, `SELECT jsonb_build_object(
   'accrued',COALESCE(sum(amount) FILTER(WHERE kind='accrual' AND ($1::bigint=0 OR store_id=$1) AND (posted_at AT TIME ZONE 'Europe/Moscow')::date BETWEEN $2::date AND $3::date),0),
   'adjusted',COALESCE(sum(amount) FILTER(WHERE kind='adjustment' AND ($1::bigint=0 OR store_id=$1) AND (posted_at AT TIME ZONE 'Europe/Moscow')::date BETWEEN $2::date AND $3::date),0),
   'outstanding',COALESCE(sum(amount),0),
   'received',-COALESCE(sum(amount) FILTER(WHERE kind IN('payment','reversal')),0),
   'expected',(SELECT COALESCE(sum(expected),0) FROM billing_orders WHERE status IN('new','preparing','ready') AND ($1::bigint=0 OR store_id=$1)),
   'reported',(SELECT COALESCE(sum(amount),0) FROM billing_payments WHERE state='reported'),
   'completed_orders',(SELECT count(*) FROM billing_orders WHERE status='completed' AND ($1::bigint=0 OR store_id=$1) AND (completed_at AT TIME ZONE 'Europe/Moscow')::date BETWEEN $2::date AND $3::date),
   'credit',GREATEST(-COALESCE(sum(amount),0),0)) FROM billing_entries`, f.Store, f.From, f.To).Scan(&totals)
		}
		var stores []json.RawMessage
		if e == nil {
			stores, e = billingRows(ctx, tx, "SELECT jsonb_build_object('id',s.id,'address',st.address,'archived',s.archived) FROM stores s JOIN settings st ON st.id=s.id ORDER BY s.id")
		}
		out = map[string]any{"enabled": enabled, "week": billingMonday(time.Now()), "totals": json.RawMessage(totals), "stores": stores}
	case "orders":
		var rows []json.RawMessage
		status := r.URL.Query().Get("status")
		if status != "" && status != "new" && status != "preparing" && status != "ready" && status != "completed" && status != "cancelled" {
			fail(w, problem(400, "Неизвестный статус."))
			return
		}
		rows, e = billingRows(ctx, tx, `SELECT jsonb_build_object('id',id,'number',number,'store_id',store_id,'address',address,'status',status,'created_at',created_at,'completed_at',completed_at,'items',items,'expected',expected)
   FROM billing_orders WHERE ($1::bigint=0 OR store_id=$1) AND ($2::bigint=0 OR id<$2) AND ($3='' OR status=$3)
   AND (COALESCE(completed_at,created_at) AT TIME ZONE 'Europe/Moscow')::date BETWEEN $4::date AND $5::date ORDER BY id DESC LIMIT 100`, f.Store, f.Before, status, f.From, f.To)
		out = map[string]any{"orders": rows}
	case "settlements":
		out, e = billingSettlementRead(ctx, tx, f)
	case "statement.csv":
		a.billingCSV(w, r, tx)
		return
	default:
		fail(w, ErrMissing)
		return
	}
	if e != nil {
		fail(w, e)
		return
	}
	if e = tx.Commit(); e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, out)
}
func billingSettlementRead(ctx context.Context, db billingDB, f billingFilter) (any, error) {
	out := map[string]any{}
	queries := map[string]string{
		"statements":  `SELECT to_jsonb(s)||jsonb_build_object('allocated',COALESCE((SELECT sum(a.amount) FROM billing_allocations a WHERE a.statement_id=s.id),0)) FROM billing_statements s WHERE week BETWEEN date_trunc('week',$1::date)::date AND $2::date ORDER BY week DESC LIMIT 100`,
		"payments":    `SELECT to_jsonb(p)||jsonb_build_object('allocated',COALESCE((SELECT sum(a.amount) FROM billing_allocations a WHERE a.payment_id=p.id),0)) FROM billing_payments p WHERE paid_on BETWEEN $1::date AND $2::date ORDER BY id DESC LIMIT 100`,
		"adjustments": `SELECT to_jsonb(a) FROM billing_adjustments a WHERE (created_at AT TIME ZONE 'Europe/Moscow')::date BETWEEN $1::date AND $2::date ORDER BY id DESC LIMIT 100`,
	}
	for key, q := range queries {
		rows, e := billingRows(ctx, db, q, f.From, f.To)
		if e != nil {
			return nil, e
		}
		out[key] = rows
	}
	entries, e := billingRows(ctx, db, `SELECT jsonb_build_object('id',e.id,'kind',e.kind,'amount',e.amount,'store_id',e.store_id,'statement_id',e.statement_id,'billing_order_id',e.billing_order_id,'number',b.number,'posted_at',e.posted_at,'reason',e.reason,'related_entry_id',e.related_entry_id)
 FROM billing_entries e LEFT JOIN billing_orders b ON b.id=e.billing_order_id WHERE ($1::bigint=0 OR e.store_id=$1) AND ($2::bigint=0 OR e.id<$2)
 AND (e.posted_at AT TIME ZONE 'Europe/Moscow')::date BETWEEN $3::date AND $4::date ORDER BY e.id DESC LIMIT 100`, f.Store, f.Before, f.From, f.To)
	out["entries"] = entries
	out["current_week"] = billingMonday(time.Now())
	return out, e
}
func csvCell(s string) string {
	if strings.HasPrefix(s, "=") || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "@") || strings.HasPrefix(s, "\t") {
		return "'" + s
	}
	return s
}
func (a *API) billingCSV(w http.ResponseWriter, r *http.Request, tx *sql.Tx) {
	id, e := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if e != nil || id < 1 {
		fail(w, problem(400, "Выберите ведомость."))
		return
	}
	var week string
	if e = tx.QueryRowContext(r.Context(), "SELECT week::text FROM billing_statements WHERE id=$1", id).Scan(&week); e != nil {
		fail(w, billingMissing(e))
		return
	}
	// Build before writing headers, so database failures cannot create a successful truncated export.
	rows, e := tx.QueryContext(r.Context(), `SELECT e.id,e.kind,e.amount,e.store_id,b.number,COALESCE(b.items,'[]'),e.reason FROM billing_entries e LEFT JOIN billing_orders b ON b.id=e.billing_order_id WHERE e.statement_id=$1 ORDER BY e.id`, id)
	if e != nil {
		fail(w, e)
		return
	}
	var buf strings.Builder
	buf.WriteString("\ufeff")
	cw := csv.NewWriter(&buf)
	cw.Comma = ';'
	cw.Write([]string{"Запись", "Тип", "Точка", "Заказ", "Позиция", "Количество", "Ставка, ₽", "Начислено, ₽", "Причина"})
	for rows.Next() {
		var entry, amount int64
		var kind, reason string
		var store, number sql.NullInt64
		var raw []byte
		if e = rows.Scan(&entry, &kind, &amount, &store, &number, &raw, &reason); e != nil {
			break
		}
		type item struct {
			Name           string `json:"name"`
			Quantity, Rate int
		}
		items := []item{}
		if e = json.Unmarshal(raw, &items); e != nil {
			break
		}
		prefix := []string{fmt.Sprint(entry), kind, "", ""}
		if store.Valid {
			prefix[2] = fmt.Sprint(store.Int64)
		}
		if number.Valid {
			prefix[3] = fmt.Sprint(number.Int64)
		}
		if kind == "accrual" && len(items) > 0 {
			for _, i := range items {
				cw.Write(append(append([]string{}, prefix...), csvCell(i.Name), fmt.Sprint(i.Quantity), fmt.Sprint(i.Rate), fmt.Sprintf("%.2f", float64(i.Quantity*i.Rate)), ""))
			}
		} else {
			cw.Write(append(prefix, "Сводная финансовая запись", "", "", fmt.Sprintf("%.2f", float64(amount)/100), reason))
		}
	}
	if e == nil {
		e = rows.Err()
	}
	rows.Close()
	cw.Flush()
	if e == nil {
		e = cw.Error()
	}
	if e != nil {
		fail(w, e)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="billing-%s.csv"`, week))
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(buf.String()))
}
