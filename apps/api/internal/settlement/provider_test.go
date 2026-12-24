package settlement

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeRailAndRouter(t *testing.T) {
	if rail, ok := NormalizeRail(""); !ok || rail != RailWallet {
		t.Fatalf("expected empty rail to default to wallet, got %q %v", rail, ok)
	}
	if _, ok := NormalizeRail("unknown_rail"); ok {
		t.Fatalf("expected unsupported rail to fail validation")
	}

	router := &RouterProvider{
		Providers: map[Rail]Provider{},
		Fallback:  DryRunProvider{},
	}
	res, err := router.Settle(context.Background(), Request{
		PaymentID:   "pay_test_1",
		AmountMinor: 5000,
		Currency:    "XOF",
		Rail:        RailMTNMoMo,
	})
	if err != nil {
		t.Fatalf("router fallback settle failed: %v", err)
	}
	if res.Rail != RailMTNMoMo || res.ProviderRef != "sim_mtn_momo_pay_test_1" {
		t.Fatalf("unexpected fallback result: %+v", res)
	}
	if _, err := router.Settle(context.Background(), Request{Rail: "invalid"}); !errors.Is(err, ErrUnsupportedRail) {
		t.Fatalf("expected ErrUnsupportedRail, got %v", err)
	}
}

func TestHTTPSettlementAdapters(t *testing.T) {
	// MTN MoMo
	var gotRef, gotEnv, gotSub string
	momoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/collection/v1_0/requesttopay" {
			t.Fatalf("unexpected momo path: %s", r.URL.Path)
		}
		gotRef = r.Header.Get("X-Reference-Id")
		gotEnv = r.Header.Get("X-Target-Environment")
		gotSub = r.Header.Get("Ocp-Apim-Subscription-Key")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer momoSrv.Close()

	momo := &MTNMoMoProvider{
		BaseURL:         momoSrv.URL,
		SubscriptionKey: "sub_123",
		BearerToken:     "tok_123",
		Environment:     "mtnbenin",
	}
	res, err := momo.Settle(context.Background(), Request{
		PaymentID:   "pay_momo",
		CustomerRef: "+22901020304",
		AmountMinor: 2500,
		Currency:    "XOF",
		Rail:        RailMTNMoMo,
	})
	if err != nil {
		t.Fatalf("mtn momo settle failed: %v", err)
	}
	if gotRef != "pay_momo" || gotEnv != "mtnbenin" || gotSub != "sub_123" || res.ProviderRef != "momo_pay_momo" {
		t.Fatalf("unexpected momo headers/result: ref=%s env=%s sub=%s res=%+v", gotRef, gotEnv, gotSub, res)
	}

	// Moov Money
	moovSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") != "pay_moov" {
			t.Fatalf("missing idempotency header on moov request")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"transaction_id": "tx_moov_99"})
	}))
	defer moovSrv.Close()

	moov := &MoovMoneyProvider{BaseURL: moovSrv.URL, APIKey: "moov_key"}
	res, err = moov.Settle(context.Background(), Request{
		PaymentID:   "pay_moov",
		AmountMinor: 3000,
		Currency:    "XOF",
		Rail:        RailMoovMoney,
	})
	if err != nil || res.ProviderRef != "tx_moov_99" {
		t.Fatalf("moov settle unexpected result: res=%+v err=%v", res, err)
	}

	// Wave
	waveSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/payout" {
			t.Fatalf("unexpected wave path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "wv_42"})
	}))
	defer waveSrv.Close()

	wave := &WaveProvider{BaseURL: waveSrv.URL, APIKey: "wave_key"}
	res, err = wave.Settle(context.Background(), Request{
		PaymentID:   "pay_wave",
		AmountMinor: 4000,
		Currency:    "XOF",
		Rail:        RailWave,
	})
	if err != nil || res.ProviderRef != "wv_42" {
		t.Fatalf("wave settle unexpected result: res=%+v err=%v", res, err)
	}
}
