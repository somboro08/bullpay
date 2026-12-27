package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Contract test against the shape of the MTN MoMo Collection API.
func TestMoMoContract(t *testing.T) {
	var accept = http.StatusAccepted
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/collection/token/":
			if u, p, ok := r.BasicAuth(); !ok || u != "user" || p != "key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		case r.Method == http.MethodPost && r.URL.Path == "/collection/v1_0/requesttopay":
			if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("X-Reference-Id") != "ref-1" {
				t.Errorf("headers %v", r.Header)
			}
			w.WriteHeader(accept)
		case r.Method == http.MethodGet && r.URL.Path == "/collection/v1_0/requesttopay/ref-1":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "SUCCESSFUL"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	m := &MoMo{BaseURL: srv.URL, SubscriptionKey: "sub", APIUser: "user", APIKey: "key", Environment: "sandbox", Client: srv.Client()}
	req := CollectRequest{Reference: "ref-1", PaymentID: "pay_1", Phone: "+22901000000", AmountMinor: 500, Currency: "EUR"}

	// 202 only means "accepted", never "paid".
	res, err := m.Collect(context.Background(), req)
	if err != nil || res.State != Pending {
		t.Fatalf("collect: %v %v", res, err)
	}
	res, err = m.Status(context.Background(), req)
	if err != nil || res.State != Succeeded {
		t.Fatalf("status: %v %v", res, err)
	}
	accept = http.StatusInternalServerError
	if res, err = m.Collect(context.Background(), req); err == nil {
		t.Fatalf("a server error must leave the outcome unknown, got %v", res)
	}
}
