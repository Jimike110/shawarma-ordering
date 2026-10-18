package app

import (
	"encoding/json"
	"testing"
)

func TestTrackingCurrentStorePhone(t *testing.T) {
	a, s, _ := telegramTestAPI(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, e := s.DB.Exec(query, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("UPDATE settings SET phone=$1,address=$2 WHERE id=1", "+70000000001", "Original pickup")
	session := telegramTestSession(t, a, 111)
	_, created := telegramTestCheckout(t, a, s, session)
	if created.Shop == nil || created.Shop.Phone != "+70000000001" {
		t.Fatal("initial receipt phone missing")
	}
	exec("INSERT INTO stores(id,slug,published) VALUES(2,'other-point',true)")
	exec("INSERT INTO settings(id,phone) VALUES(2,$1)", "+70000000002")
	// Closing/archiving a point must not make its existing receipts lose contact information.
	exec("UPDATE orders SET status='completed',closed_at=now() WHERE id=$1", created.ID)
	exec("UPDATE stores SET published=false,archived=true WHERE id=1")
	exec("UPDATE settings SET address='New pickup address' WHERE id=1")
	for _, tc := range []struct {
		name, phone string
		legacy      bool
	}{
		{"changed phone", "+70000000003", false},
		{"removed phone", "", false},
		{"legacy receipt without snapshot", "+70000000004", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec("UPDATE settings SET phone=$1 WHERE id=1", tc.phone)
			if tc.legacy {
				exec("UPDATE orders SET shop='null'::jsonb WHERE id=$1", created.ID)
			}
			for _, path := range []string{"/api/orders/" + created.Token, "/api/telegram/orders/" + created.TelegramHandle} {
				response := telegramCall(t, a, "GET", path, nil, session)
				mustStatus(t, response, 200)
				var tracked Order
				if e := json.Unmarshal(response.Body.Bytes(), &tracked); e != nil {
					t.Fatal(e)
				}
				if tracked.Shop == nil || tracked.Shop.Phone != tc.phone {
					t.Fatal("tracking did not use the ordered point's current phone")
				}
				if !tc.legacy && tracked.Shop.Address != "Original pickup" {
					t.Fatal("tracking changed the original pickup address")
				}
				if tracked.Total != created.Total || tracked.Items[0].Price != created.Items[0].Price || tracked.Name != "" || tracked.Note != "" {
					t.Fatal("receipt values or tracking privacy changed")
				}
			}
			if !tc.legacy {
				var phone string
				if e := s.DB.QueryRow("SELECT shop->>'phone' FROM orders WHERE id=$1", created.ID).Scan(&phone); e != nil {
					t.Fatal(e)
				}
				if phone != "+70000000001" {
					t.Fatal("tracking rewrote the stored snapshot")
				}
			}
		})
	}
}
