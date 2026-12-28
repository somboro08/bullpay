package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Regressions found by the security review.

func TestPublicLinkRetryAndFlood(t *testing.T) {
	w := newWorld(t)
	link := w.must(201, "POST", "/v1/links", "key", obj{"title": "Cours", "amount_minor": 2000, "currency": "XOF", "max_uses": 1})
	path := "/v1/public/links/" + link["code"].(string) + "/pay"
	first := w.must(201, "POST", path, "", obj{"phone": alice, "rail": "sandbox"})
	again := w.must(201, "POST", path, "", obj{"phone": alice, "rail": "sandbox"})
	if first["id"] != again["id"] {
		t.Fatal("a retry created a second request")
	}
	open := w.must(201, "POST", "/v1/links", "key", obj{"title": "Don", "amount_minor": 100, "currency": "XOF"})
	free := "/v1/public/links/" + open["code"].(string) + "/pay"
	w.must(201, "POST", free, "", obj{"phone": bob, "rail": "sandbox"})
	for range 5 {
		w.call("POST", free, "", obj{"phone": bob, "rail": "sandbox"})
	}
	if n := w.must(200, "GET", "/v1/payments/requests?customer_ref=%2B2290100000002", "key", nil)["total"].(float64); n > 3 {
		t.Fatalf("%v requests waiting on one phone", n)
	}
}

func TestProductEditKeepsSoldStock(t *testing.T) {
	w := newWorld(t)
	id := w.must(200, "POST", "/v1/catalogs", "key", obj{"name": "Menu", "status": "published"})["id"].(string)
	prd := w.must(200, "POST", "/v1/catalogs/"+id+"/products", "key", obj{"title": "Jus", "price_minor": 700, "currency": "XOF", "stock": 1})
	order := obj{"catalog_id": id, "phone": alice, "rail": "sandbox", "items": []obj{{"product_id": prd["id"], "quantity": 1}}}
	w.must(201, "POST", "/v1/public/orders", "", order)
	edited := w.must(200, "PUT", "/v1/catalogs/"+id+"/products/"+prd["id"].(string), "key", obj{"title": "Jus frais"})
	if edited["stock"].(float64) != 0 {
		t.Fatalf("stock %v", edited["stock"])
	}
}

func TestOldRefreshTokenRevokesTheSession(t *testing.T) {
	w := newWorld(t)
	code := w.must(200, "POST", "/v1/auth/otp/request", "", obj{"phone": alice})["dev_code"]
	first := w.must(200, "POST", "/v1/auth/otp/verify", "", obj{"phone": alice, "code": code})["tokens"].(obj)["refresh_token"]
	second := w.must(200, "POST", "/v1/auth/refresh", "", obj{"refresh_token": first})["refresh_token"]
	third := w.must(200, "POST", "/v1/auth/refresh", "", obj{"refresh_token": second})["refresh_token"]
	w.must(401, "POST", "/v1/auth/refresh", "", obj{"refresh_token": first})
	w.must(401, "POST", "/v1/auth/refresh", "", obj{"refresh_token": third})
}

func TestPhoneSpellingDoesNotMatter(t *testing.T) {
	w := newWorld(t)
	a := w.signIn(alice)
	id := w.create(request("+229-01.00.00 00 01"))
	w.must(200, "GET", "/v1/me/payments/"+id, a, nil)
}

func TestBrokenScheduleDoesNotBlockOthers(t *testing.T) {
	w := newWorld(t)
	schedule := obj{"customer_ref": alice, "description": strings.Repeat("x", 281), "amount_minor": 500, "currency": "XOF", "interval": "weekly"}
	w.must(400, "POST", "/v1/schedules", "key", schedule)
	schedule["description"] = "Abonnement"
	w.must(201, "POST", "/v1/schedules", "key", schedule)
	w.clock.Add(time.Minute)
	if err := w.a.Billing.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.must(200, "GET", "/v1/payments/requests", "key", nil)["total"].(float64) != 1 {
		t.Fatal("not billed")
	}
}
