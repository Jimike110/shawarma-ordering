package app

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestMenuDetailsCheckoutAndCopy(t *testing.T) {
	s, a, owner := accessFixture(t)
	products, e := s.Products(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	p := products[0]
	calories, zero := 180.0, 0.0
	p.Nutrition = &Nutrition{Basis: "100g", Calories: &calories, Proteins: &zero}
	p.Options = []ProductOption{{ID: "sauce-a", Label: "Соус", Price: 0}, {ID: "sauce-b", Label: "BBQ", Price: 50}}
	p.OptionGroups = []ProductOptionGroup{{ID: "sauce", Name: "Соус", MinSelected: 1, MaxSelected: 1, OptionIDs: []string{"sauce-a", "sauce-b"}}}
	response := call(t, a, "PUT", "/api/owner/menu/products/1", p, owner, a.Config.Origin)
	mustStatus(t, response, 200)
	e = json.Unmarshal(response.Body.Bytes(), &p)
	if e != nil {
		t.Fatal(e)
	}
	current, e := s.Products(context.Background())
	if e != nil || !reflect.DeepEqual(current[0].Nutrition, p.Nutrition) || !reflect.DeepEqual(current[0].OptionGroups, p.OptionGroups) {
		t.Fatal("menu details did not round trip", e)
	}
	c := checkout()
	c.RequestKey = strings.Repeat("v", 36)
	// Direct checkout cannot bypass required/exclusive choices.
	mustStatus(t, call(t, a, "POST", "/api/orders", c, nil, a.Config.Origin), 409)
	c.Items[0].Options = []string{"sauce-a", "sauce-b"}
	mustStatus(t, call(t, a, "POST", "/api/orders", c, nil, a.Config.Origin), 409)
	c.Items[0].Options = []string{"sauce-b"}
	c.Items[0].ExpectedPrice = p.Price + 50
	response = call(t, a, "POST", "/api/orders", c, nil, a.Config.Origin)
	mustStatus(t, response, 201)
	var order Order
	if e = json.Unmarshal(response.Body.Bytes(), &order); e != nil {
		t.Fatal(e)
	}
	if order.Total != (p.Price+50)*2 || order.Items[0].Options[0].Label != "BBQ" {
		t.Fatal("option snapshots or quantity pricing changed")
	}
	// The shared catalogue retains rules/nutrition in new stores, initially unavailable.
	second := fixtureShop(t, a, owner)
	copies, e := s.Products(shopContext(context.Background(), second.ID))
	if e != nil {
		t.Fatal(e)
	}
	if len(copies) != 3 || copies[0].Available || !reflect.DeepEqual(copies[0].Nutrition, p.Nutrition) || !reflect.DeepEqual(copies[0].OptionGroups, p.OptionGroups) {
		t.Fatal("Central offers lost details")
	}
	// Previously accepted requests still return the original order after rule/price changes.
	p.Options[1].Price = 80
	p.OptionGroups[0].MaxSelected = 0
	p.OptionGroups[0].MinSelected = 0
	if _, e = s.SaveProduct(context.Background(), p); e != nil {
		t.Fatal(e)
	}
	response = call(t, a, "POST", "/api/orders", c, nil, a.Config.Origin)
	mustStatus(t, response, 201)
	var retry Order
	if e = json.Unmarshal(response.Body.Bytes(), &retry); e != nil {
		t.Fatal(e)
	}
	if retry.ID != order.ID || retry.Total != order.Total {
		t.Fatal("accepted retry changed")
	}
}

func TestMenuDetailsValidation(t *testing.T) {
	negative := -1.0
	for _, p := range []Product{
		{Nutrition: &Nutrition{Basis: "unknown"}},
		{Nutrition: &Nutrition{Basis: "100g", Calories: &negative}},
		{Options: []ProductOption{{ID: "a"}}, OptionGroups: []ProductOptionGroup{{ID: "g", Name: "Group", MinSelected: 2, MaxSelected: 1, OptionIDs: []string{"a"}}}},
		{Options: []ProductOption{{ID: "a"}}, OptionGroups: []ProductOptionGroup{{ID: "g", Name: "Group", MaxSelected: 1, OptionIDs: []string{"missing"}}}},
		{Options: []ProductOption{{ID: "a", ToppingID: 1}}, OptionGroups: []ProductOptionGroup{{ID: "g", Name: "Group", MaxSelected: 1, OptionIDs: []string{"a"}}}},
	} {
		if p.validateDetails() == nil {
			t.Fatal("invalid menu details accepted")
		}
	}
}
