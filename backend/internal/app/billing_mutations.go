package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type billingMutation struct {
	Key         string `json:"key"`
	Action      string `json:"action"`
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Rate        int    `json:"rate"`
	Version     int64  `json:"version"`
	Hash        string `json:"hash"`
	Confirm     bool   `json:"confirm"`
	Amount      int64  `json:"amount"` // integer kopecks, never float arithmetic
	PaidOn      string `json:"paid_on"`
	Reference   string `json:"reference"`
	Reason      string `json:"reason"`
	OrderID     int64  `json:"billing_order_id"`
	StatementID int64  `json:"statement_id"`
	StoreID     int64  `json:"store_id"`
	Line        *int   `json:"line"`
	Quantity    *int   `json:"quantity"`
	Week        string `json:"week"`
}

func validBillingKey(s string) bool {
	if len(s) < 32 || len(s) > 80 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}
func (a *API) billingWrite(w http.ResponseWriter, r *http.Request) {
	var in billingMutation
	if !decode(w, r, &in) {
		return
	}
	section := r.PathValue("section")
	provider := actor(r.Context()).AccountType == "provider"
	allowed := provider && section != "acknowledge" || !provider && (section == "acknowledge" || section == "payments" && in.Action == "report" || section == "adjustments" && in.Action == "request")
	if !allowed {
		reply(w, 403, map[string]string{"error": "Недостаточно прав для финансового действия."})
		return
	}
	if !validBillingKey(in.Key) {
		fail(w, problem(400, "Нужен уникальный ключ действия."))
		return
	}
	if !a.recentPassword(w, r) {
		return
	}
	ctx := r.Context()
	tx, e := a.Store.DB.BeginTx(ctx, nil)
	if e != nil {
		fail(w, e)
		return
	}
	defer tx.Rollback()
	// Retention owns the exclusive counterpart. Never approve against a receipt
	// while its billing details and foreign-key links are being removed.
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock_shared(184020)"); e != nil {
		fail(w, e)
		return
	}
	if section == "rates" || section == "activation" || section == "acknowledge" {
		if e = lockBusinessCatalog(ctx, tx); e != nil {
			fail(w, e)
			return
		}
	}
	if e = billingLock(ctx, tx); e != nil {
		fail(w, e)
		return
	}
	fingerprint := Hash(section + string(mustJSON(in)))
	var savedHash string
	var saved []byte
	e = tx.QueryRowContext(ctx, "SELECT fingerprint,result FROM billing_actions WHERE actor_id=$1 AND key=$2", actor(ctx).ID, in.Key).Scan(&savedHash, &saved)
	if e == nil {
		if savedHash != fingerprint {
			fail(w, billingConflict())
			return
		}
		reply(w, 200, json.RawMessage(saved))
		return
	}
	if e != sql.ErrNoRows {
		fail(w, e)
		return
	}
	var result any
	switch section {
	case "acknowledge", "activation":
		result, e = billingActivate(ctx, tx, in, section == "acknowledge")
	case "rates":
		result, e = billingChangeRate(ctx, tx, in)
	case "statements":
		result, e = billingIssueStatement(ctx, tx, in)
	case "adjustments":
		result, e = billingAdjustment(ctx, tx, in, provider)
	case "payments":
		result, e = billingPayment(ctx, tx, in, provider)
	default:
		e = ErrMissing
	}
	if e == nil {
		_, e = tx.ExecContext(ctx, "INSERT INTO billing_actions(actor_id,key,fingerprint,result) VALUES($1,$2,$3,$4)", actor(ctx).ID, in.Key, fingerprint, mustJSON(result))
	}
	if e == nil {
		e = billingActionAudit(ctx, tx, section, in.ID)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, result)
}
func billingActivate(ctx context.Context, tx *sql.Tx, in billingMutation, ack bool) (any, error) {
	p, e := billingActivationPreview(ctx, tx)
	if e != nil {
		return nil, e
	}
	if p.Enabled {
		return nil, problem(409, "Расчёт вознаграждения уже включён. Повторная наценка запрещена.")
	}
	if len(p.Items) != 20 {
		return nil, problem(409, "Сначала импортируйте утверждённое меню с плаката: должны быть сопоставлены ровно 20 блюд.")
	}
	if !in.Confirm || in.Hash != p.Hash {
		return nil, problem(409, "Просмотрите актуальные цены и подтвердите условия заново.")
	}
	if ack {
		_, e = tx.ExecContext(ctx, "UPDATE billing_config SET acknowledged_hash=$1,acknowledged_by=$2,acknowledged_at=clock_timestamp() WHERE id=1", p.Hash, actor(ctx).ID)
		return map[string]bool{"acknowledged": true}, e
	}
	if !p.Acknowledged {
		return nil, problem(409, "Владелец должен подтвердить цены и право поставщика менять ставки.")
	}
	for _, item := range p.Items {
		var raw []byte
		var product Product
		if e = tx.QueryRowContext(ctx, "SELECT content FROM menu_products WHERE id=$1", item.ID).Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &product); e != nil {
			return nil, e
		}
		product.Price += 10
		if e = product.Validate(); e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE menu_products SET content=$2 WHERE id=$1", item.ID, mustJSON(product)); e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO billing_rates(product_id,product_name,rate,actor_id) VALUES($1,$2,10,$3)", item.ID, item.Name, actor(ctx).ID); e != nil {
			return nil, e
		}
	}
	if e = syncBusinessCatalog(ctx, tx); e != nil {
		return nil, e
	}
	_, e = tx.ExecContext(ctx, "UPDATE billing_config SET enabled=true,activated_at=clock_timestamp() WHERE id=1")
	return map[string]bool{"enabled": true}, e
}
func billingChangeRate(ctx context.Context, tx *sql.Tx, in billingMutation) (any, error) {
	if !in.Confirm {
		return nil, problem(400, "Подтвердите изменение ставки без изменения цены для гостя.")
	}
	var enabled bool
	if e := tx.QueryRowContext(ctx, "SELECT enabled FROM billing_config WHERE id=1").Scan(&enabled); e != nil {
		return nil, e
	}
	if !enabled {
		return nil, problem(409, "Сначала активируйте расчёт вознаграждения.")
	}
	column, e := billingTarget(in)
	if e != nil {
		return nil, e
	}
	table, field := "menu_products", "price"
	if in.Kind == "topping" {
		table, field = "menu_toppings", "standalone_price"
	}
	var name string
	var price, rate int
	var version int64
	if e = tx.QueryRowContext(ctx, "SELECT content->>'name',(content->>$2)::integer FROM "+table+" WHERE id=$1", in.ID, field).Scan(&name, &price); e != nil {
		return nil, billingMissing(e)
	}
	e = tx.QueryRowContext(ctx, "SELECT id,rate FROM billing_rates WHERE "+column+"=$1 ORDER BY id DESC LIMIT 1", in.ID).Scan(&version, &rate)
	if e != nil && e != sql.ErrNoRows {
		return nil, e
	}
	if version != in.Version {
		return nil, billingConflict()
	}
	if in.Rate < 0 || in.Rate > price {
		return nil, problem(400, "Ставка: целое число от нуля до цены позиции без добавок.")
	}
	if in.Rate == rate {
		return map[string]any{"version": version, "rate": rate}, nil
	}
	if e = tx.QueryRowContext(ctx, "INSERT INTO billing_rates("+column+",product_name,rate,actor_id) VALUES($1,$2,$3,$4) RETURNING id", in.ID, name, in.Rate, actor(ctx).ID).Scan(&version); e != nil {
		return nil, e
	}
	return map[string]any{"version": version, "rate": in.Rate}, nil
}
func billingIssueStatement(ctx context.Context, tx *sql.Tx, in billingMutation) (any, error) {
	week, e := time.Parse("2006-01-02", in.Week)
	var now time.Time
	if e == nil {
		e = tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&now)
	}
	if e != nil || week.Weekday() != time.Monday || in.Week >= billingMonday(now) {
		return nil, problem(400, "Можно закрыть только завершённую неделю с понедельника.")
	}
	var id int64
	var total int64
	e = tx.QueryRowContext(ctx, "SELECT id,total FROM billing_statements WHERE week=$1::date", in.Week).Scan(&id, &total)
	if e == nil {
		return map[string]any{"id": id, "total": total}, nil
	}
	if e != sql.ErrNoRows {
		return nil, e
	}
	if e = tx.QueryRowContext(ctx, "SELECT COALESCE(sum(amount),0) FROM billing_entries WHERE week=$1::date AND kind IN('accrual','adjustment')", in.Week).Scan(&total); e != nil {
		return nil, e
	}
	if e = tx.QueryRowContext(ctx, "INSERT INTO billing_statements(week,total,actor_id) VALUES($1,$2,$3) RETURNING id", in.Week, total, actor(ctx).ID).Scan(&id); e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE billing_entries SET statement_id=$1 WHERE week=$2::date AND kind IN('accrual','adjustment') AND statement_id IS NULL", id, in.Week); e != nil {
		return nil, e
	}
	e = allocateBillingPayments(ctx, tx)
	return map[string]any{"id": id, "total": total}, e
}
func billingAdjustment(ctx context.Context, tx *sql.Tx, in billingMutation, provider bool) (any, error) {
	if in.Action == "request" {
		if !validBillingReason(in.Reason) {
			return nil, problem(400, "Выберите причину корректировки.")
		}
		if in.OrderID > 0 {
			var items []byte
			var status string
			if e := tx.QueryRowContext(ctx, "SELECT items,store_id,status FROM billing_orders WHERE id=$1", in.OrderID).Scan(&items, &in.StoreID, &status); e != nil {
				return nil, billingMissing(e)
			}
			if status != "completed" {
				return nil, problem(409, "Корректировать можно начисление выданного заказа.")
			}
			if in.Quantity != nil {
				var lines []struct{ Quantity, Rate int }
				if e := json.Unmarshal(items, &lines); e != nil {
					return nil, e
				}
				if in.Line == nil || *in.Line < 0 || *in.Line >= len(lines) || *in.Quantity < 1 {
					return nil, problem(400, "Проверьте строку и количество.")
				}
				item := lines[*in.Line]
				var credited int
				if e := tx.QueryRowContext(ctx, "SELECT COALESCE(sum(quantity),0) FROM billing_adjustments WHERE billing_order_id=$1 AND line=$2 AND state='approved'", in.OrderID, *in.Line).Scan(&credited); e != nil {
					return nil, e
				}
				if *in.Quantity+credited > item.Quantity {
					return nil, problem(409, "Количество превышает оставшееся количество порций.")
				}
				in.Amount = -int64(*in.Quantity) * int64(item.Rate) * 100
			}
		} else if in.Quantity != nil {
			return nil, problem(400, "Для количества нужен сохранённый заказ.")
		}
		if in.StoreID < 1 || in.Amount == 0 || in.Amount > 100000000000 || in.Amount < -100000000000 {
			return nil, problem(400, "Проверьте точку и сумму в копейках.")
		}
		var exists bool
		if e := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1)", in.StoreID).Scan(&exists); e != nil {
			return nil, e
		}
		if !exists {
			return nil, ErrMissing
		}
		if in.StatementID > 0 {
			if e := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM billing_statements WHERE id=$1)", in.StatementID).Scan(&exists); e != nil {
				return nil, e
			}
			if !exists {
				return nil, ErrMissing
			}
		}
		var id int64
		e := tx.QueryRowContext(ctx, `INSERT INTO billing_adjustments(billing_order_id,related_statement_id,store_id,line,quantity,amount,reason,requested_by)
   VALUES(NULLIF($1,0),NULLIF($2,0),$3,$4,$5,$6,$7,$8) RETURNING id`, in.OrderID, in.StatementID, in.StoreID, in.Line, in.Quantity, in.Amount, in.Reason, actor(ctx).ID).Scan(&id)
		return map[string]int64{"id": id}, e
	}
	if !provider || (in.Action != "approve" && in.Action != "reject") {
		return nil, problem(403, "Решение принимает поставщик сервиса.")
	}
	var state, reason string
	var amount, store int64
	var order sql.NullInt64
	var line, quantity sql.NullInt64
	if e := tx.QueryRowContext(ctx, "SELECT state,reason,amount,store_id,billing_order_id,line,quantity FROM billing_adjustments WHERE id=$1 FOR UPDATE", in.ID).Scan(&state, &reason, &amount, &store, &order, &line, &quantity); e != nil {
		return nil, billingMissing(e)
	}
	if state != "pending" {
		return nil, billingConflict()
	}
	if !in.Confirm {
		return nil, problem(400, "Подтвердите решение.")
	}
	var entry any
	if in.Action == "approve" {
		if quantity.Valid {
			if !order.Valid {
				return nil, problem(409, "Детали заказа уже удалены; используйте денежную корректировку.")
			}
			var available, credited int64
			if e := tx.QueryRowContext(ctx, "SELECT (items->($2::integer)->>'quantity')::bigint FROM billing_orders WHERE id=$1", order.Int64, int(line.Int64)).Scan(&available); e != nil {
				return nil, e
			}
			if e := tx.QueryRowContext(ctx, "SELECT COALESCE(sum(quantity),0) FROM billing_adjustments WHERE billing_order_id=$1 AND line=$2 AND state='approved'", order.Int64, line.Int64).Scan(&credited); e != nil {
				return nil, e
			}
			if credited+quantity.Int64 > available {
				return nil, problem(409, "Часть порций уже скорректирована.")
			}
		}
		var id int64
		if e := tx.QueryRowContext(ctx, `INSERT INTO billing_entries(kind,amount,store_id,billing_order_id,reason,actor_id,related_entry_id)
    VALUES('adjustment',$1,$2,$3,$4,$5,(SELECT id FROM billing_entries WHERE billing_order_id=$3 AND kind='accrual')) RETURNING id`, amount, store, order, reason, actor(ctx).ID).Scan(&id); e != nil {
			return nil, e
		}
		entry = id
		state = "approved"
	} else {
		state = "rejected"
	}
	_, e := tx.ExecContext(ctx, "UPDATE billing_adjustments SET state=$1,decided_by=$2,entry_id=$3 WHERE id=$4", state, actor(ctx).ID, entry, in.ID)
	return map[string]string{"state": state}, e
}
func billingPayment(ctx context.Context, tx *sql.Tx, in billingMutation, provider bool) (any, error) {
	if in.Action == "report" || in.Action == "receive" {
		if in.Action == "receive" && (!provider || !in.Confirm) {
			return nil, problem(403, "Получение подтверждает поставщик.")
		}
		if in.Amount < 1 || in.Amount > 100000000000 {
			return nil, problem(400, "Проверьте сумму перевода в копейках.")
		}
		date, e := time.Parse("2006-01-02", in.PaidOn)
		if e != nil || date.Format("2006-01-02") > time.Now().In(time.FixedZone("MSK", 10800)).Format("2006-01-02") {
			return nil, problem(400, "Проверьте дату перевода.")
		}
		in.Reference = strings.TrimSpace(in.Reference)
		if e = validateBillingReference(in.Reference); e != nil {
			return nil, e
		}
		if in.Reference != "" {
			var exists bool
			if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM billing_payments WHERE lower(reference)=lower($1))", in.Reference).Scan(&exists); e != nil {
				return nil, e
			}
			if exists {
				return nil, problem(409, "Такой референс уже записан. Проверьте существующий перевод.")
			}
		}
		if e = tx.QueryRowContext(ctx, "INSERT INTO billing_payments(amount,paid_on,reference,reported_by) VALUES($1,$2,$3,$4) RETURNING id", in.Amount, in.PaidOn, in.Reference, actor(ctx).ID).Scan(&in.ID); e != nil {
			return nil, e
		}
		if in.Action == "report" {
			return map[string]int64{"id": in.ID}, nil
		}
		in.Action = "confirm"
	}
	if !provider || !in.Confirm {
		return nil, problem(403, "Действие подтверждает поставщик сервиса.")
	}
	var state string
	var amount int64
	var original sql.NullInt64
	if e := tx.QueryRowContext(ctx, "SELECT state,amount,entry_id FROM billing_payments WHERE id=$1 FOR UPDATE", in.ID).Scan(&state, &amount, &original); e != nil {
		return nil, billingMissing(e)
	}
	kind := "payment"
	switch in.Action {
	case "confirm":
		if state != "reported" {
			return nil, billingConflict()
		}
		state = "confirmed"
		amount = -amount
	case "reverse":
		if state != "confirmed" {
			return nil, billingConflict()
		}
		state = "reversed"
		kind = "reversal"
	case "reject":
		if state != "reported" {
			return nil, billingConflict()
		}
		_, e := tx.ExecContext(ctx, "UPDATE billing_payments SET state='rejected',confirmed_by=$1 WHERE id=$2", actor(ctx).ID, in.ID)
		return map[string]string{"state": "rejected"}, e
	default:
		return nil, problem(400, "Неизвестное действие с переводом.")
	}
	var entry int64
	if e := tx.QueryRowContext(ctx, "INSERT INTO billing_entries(kind,amount,actor_id,related_entry_id,reason) VALUES($1,$2,$3,$4,$5) RETURNING id", kind, amount, actor(ctx).ID, original, "transfer:"+fmt.Sprint(in.ID)).Scan(&entry); e != nil {
		return nil, e
	}
	if _, e := tx.ExecContext(ctx, "UPDATE billing_payments SET state=$1,confirmed_by=$2,entry_id=$3 WHERE id=$4", state, actor(ctx).ID, entry, in.ID); e != nil {
		return nil, e
	}
	e := allocateBillingPayments(ctx, tx)
	return map[string]any{"id": in.ID, "state": state}, e
}
