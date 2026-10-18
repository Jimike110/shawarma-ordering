package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestConfiguredPreparationTime(t *testing.T) {
	s := testStore(t)
	a := New(s, Config{Origin: "http://localhost:5173", Secret: strings.Repeat("s", 64)})
	var slug string
	if e := s.DB.QueryRow("SELECT slug FROM stores WHERE id=1").Scan(&slug); e != nil {
		t.Fatal(e)
	}
	var first Order
	var firstCheckout Checkout
	for i, minutes := range []int{7, 7, 7, 23} {
		if _, e := s.DB.Exec("UPDATE settings SET prep_minutes=$1 WHERE id=1", minutes); e != nil {
			t.Fatal(e)
		}
		// Both legacy and store-specific menus must ignore the growing queue.
		for _, path := range []string{"/api/menu", "/api/stores/" + slug + "/menu"} {
			response := call(t, a, "GET", path, nil, nil, "")
			mustStatus(t, response, 200)
			var menu struct {
				Settings Settings `json:"settings"`
				Minutes  int      `json:"estimated_minutes"`
			}
			if e := json.Unmarshal(response.Body.Bytes(), &menu); e != nil {
				t.Fatal(e)
			}
			if menu.Minutes != minutes || menu.Settings.PrepMinutes != minutes {
				t.Fatal("menu cooking time differs from the store setting")
			}
		}
		c := checkout()
		c.RequestKey = fmt.Sprintf("preparation-test-%032d", i)
		before := time.Now()
		response := call(t, a, "POST", "/api/orders", c, nil, a.Config.Origin)
		after := time.Now()
		mustStatus(t, response, 201)
		var order Order
		if e := json.Unmarshal(response.Body.Bytes(), &order); e != nil {
			t.Fatal(e)
		}
		duration := time.Duration(minutes) * time.Minute
		if order.EstimatedReadyAt.Before(before.Add(duration)) || order.EstimatedReadyAt.After(after.Add(duration)) {
			t.Fatal("initial order deadline includes an adjustment beyond the store setting")
		}
		var initial time.Time
		if e := s.DB.QueryRow("SELECT initial_ready_at FROM orders WHERE id=$1", order.ID).Scan(&initial); e != nil {
			t.Fatal(e)
		}
		if !initial.Equal(order.EstimatedReadyAt) {
			t.Fatal("initial promised deadline differs from the order ETA")
		}
		if i == 0 {
			first, firstCheckout = order, c
			if _, e := s.UpdateOrder(context.Background(), first.ID, OrderUpdate{Status: "preparing"}); e != nil {
				t.Fatal(e)
			}
		}
	}
	// A settings change does not rewrite existing deadlines or accepted checkout retries.
	retry := call(t, a, "POST", "/api/orders", firstCheckout, nil, a.Config.Origin)
	mustStatus(t, retry, 201)
	var repeated Order
	if e := json.Unmarshal(retry.Body.Bytes(), &repeated); e != nil {
		t.Fatal(e)
	}
	if repeated.ID != first.ID || !repeated.EstimatedReadyAt.Equal(first.EstimatedReadyAt) {
		t.Fatal("settings change altered an accepted order")
	}
	custom := 12
	before := time.Now()
	updated, e := s.UpdateOrder(context.Background(), first.ID, OrderUpdate{ETAMinutes: &custom})
	if e != nil {
		t.Fatal(e)
	}
	if updated.EstimatedReadyAt.Before(before.Add(12*time.Minute)) || updated.EstimatedReadyAt.After(time.Now().Add(12*time.Minute)) {
		t.Fatal("explicit per-order ETA adjustment no longer works")
	}
}
