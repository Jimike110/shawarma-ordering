package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type billingDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type billingItem struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Price   int    `json:"price"`
	Rate    int    `json:"rate"`
	Version int64  `json:"version"`
}

const billingItemsSQL = `SELECT m.id,'product',m.content->>'name',(m.content->>'price')::integer,COALESCE(r.rate,0),COALESCE(r.id,0)
 FROM menu_products m LEFT JOIN LATERAL(SELECT id,rate FROM billing_rates WHERE product_id=m.id ORDER BY id DESC LIMIT 1)r ON true
 UNION ALL SELECT m.id,'topping',m.content->>'name',(m.content->>'standalone_price')::integer,COALESCE(r.rate,0),COALESCE(r.id,0)
 FROM menu_toppings m LEFT JOIN LATERAL(SELECT id,rate FROM billing_rates WHERE topping_id=m.id ORDER BY id DESC LIMIT 1)r ON true ORDER BY 2,3,1`

func billingItems(ctx context.Context, db billingDB) ([]billingItem, error) {
	rows, e := db.QueryContext(ctx, billingItemsSQL)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []billingItem{}
	for rows.Next() {
		var p billingItem
		if e = rows.Scan(&p.ID, &p.Kind, &p.Name, &p.Price, &p.Rate, &p.Version); e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func billingRows(ctx context.Context, db billingDB, q string, args ...any) ([]json.RawMessage, error) {
	rows, e := db.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		out = append(out, json.RawMessage(raw))
	}
	return out, rows.Err()
}
func billingLock(ctx context.Context, tx *sql.Tx) error {
	_, e := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(184030)")
	return e
}
func billingMonday(t time.Time) string {
	t = t.In(time.FixedZone("MSK", 10800))
	offset := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -offset).Format("2006-01-02")
}

type billingPreview struct {
	Hash         string        `json:"hash"`
	Enabled      bool          `json:"enabled"`
	Acknowledged bool          `json:"acknowledged"`
	Items        []billingItem `json:"items"`
}

func billingActivationPreview(ctx context.Context, db billingDB) (billingPreview, error) {
	out := billingPreview{Items: []billingItem{}}
	var ack sql.NullString
	var all []byte
	if e := db.QueryRowContext(ctx, "SELECT enabled,acknowledged_hash FROM billing_config WHERE id=1").Scan(&out.Enabled, &ack); e != nil {
		return out, e
	}
	// The approved poster identifies the exact twenty dishes, not a mutable category label.
	rows, e := db.QueryContext(ctx, `SELECT DISTINCT m.id,m.content->>'name',(m.content->>'price')::integer
 FROM menu_products m JOIN products p ON p.catalog_product_id=m.id JOIN menu_product_sources s ON s.product_id=p.id AND s.store_id=p.store_id
 WHERE s.source='owner-menu-poster:2026-10-18' AND s.external_id NOT LIKE 'poster-%' ORDER BY m.id`)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		p := billingItem{Kind: "product", Rate: 10}
		if e = rows.Scan(&p.ID, &p.Name, &p.Price); e != nil {
			rows.Close()
			return out, e
		}
		out.Items = append(out.Items, p)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	if e = db.QueryRowContext(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'content',content) ORDER BY id),'[]') FROM menu_products`).Scan(&all); e != nil {
		return out, e
	}
	out.Hash = Hash(string(all) + string(mustJSON(out.Items)))
	out.Acknowledged = ack.Valid && ack.String == out.Hash
	return out, nil
}
func checkBillingPrice(ctx context.Context, tx *sql.Tx, kind string, id int64, price int) error {
	column := "product_id"
	if kind == "topping" {
		column = "topping_id"
	}
	var rate int
	e := tx.QueryRowContext(ctx, "SELECT rate FROM billing_rates WHERE "+column+"=$1 ORDER BY id DESC LIMIT 1", id).Scan(&rate)
	if e != nil && e != sql.ErrNoRows {
		return e
	}
	if rate > price {
		return problem(409, "Цена ниже действующей ставки сервиса. Поставщик должен сначала уменьшить ставку в разделе «Ставки».")
	}
	return nil
}

// allocateBillingPayments is derived metadata. Financial entries themselves are append-only.
func allocateBillingPayments(ctx context.Context, tx *sql.Tx) error {
	if _, e := tx.ExecContext(ctx, "DELETE FROM billing_allocations"); e != nil {
		return e
	}
	type balance struct{ id, amount int64 }
	statements := []balance{}
	payments := []balance{}
	rows, e := tx.QueryContext(ctx, "SELECT id,GREATEST(total,0) FROM billing_statements ORDER BY week,id")
	if e != nil {
		return e
	}
	for rows.Next() {
		var b balance
		if e = rows.Scan(&b.id, &b.amount); e != nil {
			rows.Close()
			return e
		}
		statements = append(statements, b)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	rows, e = tx.QueryContext(ctx, "SELECT id,amount FROM billing_payments WHERE state='confirmed' ORDER BY paid_on,id")
	if e != nil {
		return e
	}
	for rows.Next() {
		var b balance
		if e = rows.Scan(&b.id, &b.amount); e != nil {
			rows.Close()
			return e
		}
		payments = append(payments, b)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	j := 0
	for _, p := range payments {
		for p.amount > 0 && j < len(statements) {
			s := &statements[j]
			if s.amount == 0 {
				j++
				continue
			}
			amount := p.amount
			if s.amount < amount {
				amount = s.amount
			}
			if _, e = tx.ExecContext(ctx, "INSERT INTO billing_allocations VALUES($1,$2,$3)", p.id, s.id, amount); e != nil {
				return e
			}
			p.amount -= amount
			s.amount -= amount
		}
	}
	return nil
}
func validateBillingReference(s string) error {
	if len(s) > 100 || strings.ContainsAny(s, "\r\n\t") {
		return problem(400, "Референс перевода: до 100 символов, без персональных данных.")
	}
	return nil
}
func validBillingReason(s string) bool {
	return s == "refund" || s == "mistake" || s == "test" || s == "other"
}
func billingTarget(in billingMutation) (string, error) {
	if in.Kind == "product" {
		return "product_id", nil
	}
	if in.Kind == "topping" {
		return "topping_id", nil
	}
	return "", problem(400, "Неизвестный тип позиции.")
}
func billingConflict() error {
	return problem(409, "Данные уже изменились. Обновите раздел и проверьте действие.")
}
func billingMissing(e error) error {
	if e == sql.ErrNoRows {
		return ErrMissing
	}
	return e
}
func billingActionAudit(ctx context.Context, tx *sql.Tx, section string, id int64) error {
	return audit(ctx, tx, "billing."+section, fmt.Sprint(id))
}
