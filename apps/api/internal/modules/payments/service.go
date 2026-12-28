package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/bullpay/api/internal/modules/providers"
	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/events"
	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/money"
	"github.com/bullpay/api/internal/platform/phone"
	"github.com/bullpay/api/internal/platform/store"
)

const (
	payments    = "payments"
	byPhone     = "payments_phone"
	open        = "payments_open"
	idempotency = "payments_idempotency"
	ledger      = "ledger"

	maxDigitTries   = 3
	providerTimeout = 20 * time.Second

	notReceivedAfter = 10 * time.Minute
	maxPublicPending = 3 // per phone, for requests anyone can create
)

// Merchant is what payments needs to know about a beneficiary.
type Merchant struct{ ID, Name, WebhookURL string }

// NewRequest describes a payment to create.
type NewRequest struct {
	AmountMinor      int64  `json:"amount_minor"`
	Currency         string `json:"currency"`
	MerchantRef      string `json:"merchant_ref"`
	Description      string `json:"description"`
	Phone            string `json:"customer_ref"`
	Rail             string `json:"settlement_rail"`
	WebhookURL       string `json:"webhook_url"`
	RequireDigits    bool   `json:"require_digits_match"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
	IdempotencyKey   string `json:"-"`
	Source           string `json:"-"`
	SourceID         string `json:"-"`
}

// Service implements the payment rules.
type Service struct {
	DB              store.DB
	Bus             *events.Bus
	Providers       *providers.Registry
	Money           money.Rules
	FeeBPS          int64
	WebURL, Scheme  string
	Now             func() time.Time
	CheckWebhookURL func(string) error
}

func (s *Service) now() time.Time { return s.Now().UTC() }

// CreateTx creates a payment inside the caller's transaction.
func (s *Service) CreateTx(tx store.Tx, m Merchant, in NewRequest) (Payment, error) {
	currency, err := s.Money.Check(in.AmountMinor, in.Currency)
	if err != nil {
		return Payment{}, err
	}
	in.MerchantRef, in.Description = strings.TrimSpace(in.MerchantRef), strings.TrimSpace(in.Description)
	if in.MerchantRef == "" || in.Description == "" || len(in.MerchantRef) > 120 || len(in.Description) > 280 {
		return Payment{}, apperr.Invalid("référence et description obligatoires (120 et 280 caractères au plus)")
	}
	if in.ExpiresInSeconds == 0 {
		in.ExpiresInSeconds = 300
	}
	if in.ExpiresInSeconds < 60 || in.ExpiresInSeconds > 7*24*3600 {
		return Payment{}, apperr.Invalid("expiration entre 60 secondes et 7 jours")
	}
	rail := strings.ToLower(strings.TrimSpace(in.Rail))
	if rail == "" {
		rail = s.Providers.Default()
	}
	if _, ok := s.Providers.Get(rail, currency); !ok {
		return Payment{}, ErrRail
	}
	hook := strings.TrimSpace(in.WebhookURL)
	if hook == "" {
		hook = m.WebhookURL
	} else if s.CheckWebhookURL != nil {
		if err := s.CheckWebhookURL(hook); err != nil {
			return Payment{}, err
		}
	}
	number := ""
	if strings.TrimSpace(in.Phone) != "" {
		if number, err = phone.Normalize(in.Phone); err != nil {
			return Payment{}, err
		}
	}
	if number != "" && (in.Source == "link" || in.Source == "order") {
		if err := s.checkPublicLimit(tx, number); err != nil {
			return Payment{}, err
		}
	}
	now := s.now()
	id := ids.New("pay")
	p := Payment{
		ID: id, Status: Pending, AmountMinor: in.AmountMinor, Currency: currency,
		MerchantID: m.ID, MerchantName: m.Name, MerchantRef: in.MerchantRef, Description: in.Description,
		Phone: number, RequireDigits: in.RequireDigits, Rail: rail,
		WebhookURL: hook, Source: in.Source, SourceID: in.SourceID,
		PaymentURL: s.WebURL + "/p/" + id, DeepLink: s.Scheme + "://pay/" + id,
		ExpiresAt: now.Add(time.Duration(in.ExpiresInSeconds) * time.Second), CreatedAt: now,
	}
	if p.Source == "" {
		p.Source = "api"
	}
	if p.RequireDigits {
		p.ConfirmDigits = ids.Digits(2)
	}
	if err := tx.Put(payments, p.ID, p.MerchantID, p); err != nil {
		return p, err
	}
	if err := tx.Put(open, p.ID, "", p.ID); err != nil {
		return p, err
	}
	if p.Phone != "" {
		if err := tx.Put(byPhone, p.Phone+"|"+p.ID, p.Phone, p.ID); err != nil {
			return p, err
		}
	}
	return p, s.Bus.Publish(tx, "payment.created", p)
}

// checkPublicLimit stops anonymous pages from flooding one phone with requests.
func (s *Service) checkPublicLimit(tx store.Tx, number string) error {
	refs, err := store.All[string](tx, byPhone, number)
	if err != nil {
		return err
	}
	count, now := 0, s.now()
	for _, id := range refs {
		p, err := load(tx, id)
		if err != nil {
			return err
		}
		if p.Status == Pending && now.Before(p.ExpiresAt) && (p.Source == "link" || p.Source == "order") {
			count++
		}
	}
	if count >= maxPublicPending {
		return ErrTooMany
	}
	return nil
}

// PendingFor returns the payment if it is still waiting for this phone.
func (s *Service) PendingFor(tx store.Tx, id, number string) (Payment, bool, error) {
	p, err := load(tx, id)
	ok := err == nil && p.Phone == number && p.Status == Pending && s.now().Before(p.ExpiresAt)
	return p, ok, err
}

// Create is CreateTx with idempotency. replayed is true for a repeated request.
func (s *Service) Create(ctx context.Context, m Merchant, in NewRequest) (p Payment, replayed bool, err error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return p, false, err
	}
	type entry struct{ PaymentID, Hash string }
	key, hash := strings.TrimSpace(in.IdempotencyKey), ids.Hash(string(raw))
	if len(key) > 200 {
		return p, false, apperr.Invalid("Idempotency-Key trop longue")
	}
	err = s.DB.Update(ctx, func(tx store.Tx) error {
		if key != "" {
			var e entry
			err := tx.Get(idempotency, m.ID+"|"+key, &e)
			if err == nil {
				if e.Hash != hash {
					return ErrIdempotency
				}
				replayed = true
				return tx.Get(payments, e.PaymentID, &p)
			}
			if !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		if p, err = s.CreateTx(tx, m, in); err != nil || key == "" {
			return err
		}
		return tx.Put(idempotency, m.ID+"|"+key, m.ID, entry{p.ID, hash})
	})
	return p, replayed, err
}

// move applies one transition and publishes its event.
func (s *Service) move(tx store.Tx, p *Payment, to Status) error {
	if !CanMove(p.Status, to) {
		return ErrResolved
	}
	p.Status = to
	now := s.now()
	if to == Processing {
		p.SentAt = &now
	}
	if to.Final() {
		p.ResolvedAt = &now
		if err := tx.Delete(open, p.ID); err != nil {
			return err
		}
	}
	if to == Approved {
		p.FeeMinor = money.Fee(p.AmountMinor, s.FeeBPS)
		lines := []LedgerEntry{
			{p.ID, "user:" + p.Phone, "DEBIT", p.AmountMinor, p.Currency, now},
			{p.ID, "merchant:" + p.MerchantID, "CREDIT", p.AmountMinor - p.FeeMinor, p.Currency, now},
		}
		if p.FeeMinor > 0 {
			lines = append(lines, LedgerEntry{p.ID, "fees:platform", "CREDIT", p.FeeMinor, p.Currency, now})
		}
		for i, l := range lines {
			if err := tx.Put(ledger, fmt.Sprintf("%s#%d", p.ID, i), p.ID, l); err != nil {
				return err
			}
		}
	}
	if err := tx.Put(payments, p.ID, p.MerchantID, *p); err != nil {
		return err
	}
	return s.Bus.Publish(tx, topics[to], *p)
}

func load(tx store.Tx, id string) (Payment, error) {
	var p Payment
	err := tx.Get(payments, id, &p)
	if errors.Is(err, store.ErrNotFound) {
		err = apperr.ErrNotFound
	}
	return p, err
}

// update loads a payment, lets fn change it and returns the result. A pending
// payment past its deadline is expired first.
func (s *Service) update(ctx context.Context, id string, fn func(tx store.Tx, p *Payment) error) (p Payment, err error) {
	err = s.DB.Update(ctx, func(tx store.Tx) error {
		if p, err = load(tx, id); err != nil {
			return err
		}
		if p.Status == Pending && !s.now().Before(p.ExpiresAt) {
			if err := s.move(tx, &p, Expired); err != nil {
				return err
			}
		}
		return fn(tx, &p)
	})
	return p, err
}

// Get returns a payment, expiring it if its time is up.
func (s *Service) Get(ctx context.Context, id string) (Payment, error) {
	return s.update(ctx, id, func(store.Tx, *Payment) error { return nil })
}

func checkPending(p Payment) error {
	switch p.Status {
	case Pending:
		return nil
	case Expired:
		return ErrExpired
	}
	return ErrResolved
}

// Payer is an authenticated user acting on a request addressed to their phone.
type Payer struct {
	Phone     string
	Authorize func(ctx context.Context, message, pin, signature string) (method string, err error)
}

// ForPayer returns a payment only to its recipient.
func (s *Service) ForPayer(ctx context.Context, payer Payer, id string) (Payment, error) {
	p, err := s.Get(ctx, id)
	if err == nil && (payer.Phone == "" || p.Phone != payer.Phone) {
		return Payment{}, apperr.ErrNotFound // do not reveal other users' requests
	}
	return p, err
}

// Confirm authorizes and collects a payment.
func (s *Service) Confirm(ctx context.Context, payer Payer, id, digits, pin, signature string) (Payment, error) {
	p, err := s.ForPayer(ctx, payer, id)
	if err != nil {
		return p, err
	}
	if err := checkPending(p); err != nil {
		return p, err
	}
	method, err := payer.Authorize(ctx, p.ID+"|"+digits+"|biometric", pin, signature)
	if err != nil {
		return p, err
	}
	wrongDigits := false
	p, err = s.update(ctx, id, func(tx store.Tx, p *Payment) error {
		if err := checkPending(*p); err != nil {
			return err
		}
		if p.RequireDigits && digits != p.ConfirmDigits {
			// Commit the attempt: returning an error would undo the counter.
			wrongDigits = true
			if p.DigitTries++; p.DigitTries >= maxDigitTries {
				p.Reason = "too_many_wrong_digits"
				return s.move(tx, p, Failed)
			}
			return tx.Put(payments, p.ID, p.MerchantID, *p)
		}
		p.AuthMethod, p.ProviderRef = method, ids.UUID()
		return s.move(tx, p, Processing)
	})
	if err != nil {
		return p, err
	}
	if wrongDigits {
		return p, ErrDigits
	}
	return s.collect(ctx, p)
}

// Start collects a payment without the app, for rails where the provider itself
// asks the payer to confirm on their phone.
func (s *Service) Start(ctx context.Context, id string) (Payment, error) {
	p, err := s.update(ctx, id, func(tx store.Tx, p *Payment) error {
		if err := checkPending(*p); err != nil {
			return err
		}
		provider, ok := s.Providers.Get(p.Rail, p.Currency)
		if !ok || !provider.Capabilities().PhoneApproval || p.Phone == "" {
			return ErrRail
		}
		p.AuthMethod, p.ProviderRef = "provider", ids.UUID()
		return s.move(tx, p, Processing)
	})
	if err != nil {
		return p, err
	}
	return s.collect(ctx, p)
}

func request(p Payment) providers.CollectRequest {
	return providers.CollectRequest{Reference: p.ProviderRef, PaymentID: p.ID, Phone: p.Phone,
		AmountMinor: p.AmountMinor, Currency: p.Currency}
}

// collect calls the provider outside any transaction. The payment is already
// PROCESSING, so no other request can collect it again.
func (s *Service) collect(ctx context.Context, p Payment) (Payment, error) {
	provider, ok := s.Providers.Get(p.Rail, p.Currency)
	if !ok {
		return s.apply(ctx, p.ID, providers.Result{State: providers.Failed, Reason: "rail_unavailable"})
	}
	// A client that hangs up must not interrupt a collection.
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), providerTimeout)
	defer cancel()
	res, err := provider.Collect(callCtx, request(p))
	if err != nil {
		slog.Warn("collection outcome unknown", "payment", p.ID, "err", err)
		return s.update(context.WithoutCancel(ctx), p.ID, func(tx store.Tx, p *Payment) error {
			if p.Status != Processing {
				return nil
			}
			return s.move(tx, p, Unknown)
		})
	}
	return s.apply(context.WithoutCancel(ctx), p.ID, res)
}

// apply records a provider answer. Late or repeated answers change nothing.
func (s *Service) apply(ctx context.Context, id string, res providers.Result) (Payment, error) {
	return s.update(ctx, id, func(tx store.Tx, p *Payment) error {
		if p.Status != Processing && p.Status != Unknown {
			return nil
		}
		switch res.State {
		case providers.Succeeded:
			return s.move(tx, p, Approved)
		case providers.Failed:
			p.Reason = res.Reason
			return s.move(tx, p, Failed)
		}
		return nil
	})
}

// Reconcile asks the provider what became of a payment.
func (s *Service) Reconcile(ctx context.Context, id string) (Payment, error) {
	p, err := s.Get(ctx, id)
	if err != nil || (p.Status != Processing && p.Status != Unknown) {
		return p, err
	}
	provider, ok := s.Providers.Get(p.Rail, p.Currency)
	if !ok {
		return p, ErrRail
	}
	res, err := provider.Status(ctx, request(p))
	// A request the provider never received cannot succeed later. The grace
	// period covers one still on its way.
	if errors.Is(err, providers.ErrNotReceived) && p.SentAt != nil && s.now().Sub(*p.SentAt) >= notReceivedAfter {
		res, err = providers.Result{State: providers.Failed, Reason: "not_received"}, nil
	}
	if err != nil {
		return p, err
	}
	return s.apply(ctx, id, res)
}

// Reject records an explicit refusal by the recipient.
func (s *Service) Reject(ctx context.Context, payer Payer, id, reason string) (Payment, error) {
	if _, err := s.ForPayer(ctx, payer, id); err != nil {
		return Payment{}, err
	}
	return s.close(ctx, id, "", Rejected, reason)
}

// Cancel withdraws a pending request of a merchant.
func (s *Service) Cancel(ctx context.Context, merchantID, id string) (Payment, error) {
	return s.close(ctx, id, merchantID, Cancelled, "cancelled_by_merchant")
}

func (s *Service) close(ctx context.Context, id, merchantID string, to Status, reason string) (Payment, error) {
	if len(reason) > 120 {
		reason = reason[:120]
	}
	return s.update(ctx, id, func(tx store.Tx, p *Payment) error {
		if merchantID != "" && p.MerchantID != merchantID {
			return apperr.ErrNotFound
		}
		if err := checkPending(*p); err != nil {
			return err
		}
		p.Reason = reason
		return s.move(tx, p, to)
	})
}

// Sweep expires overdue requests and reconciles the ones in flight.
func (s *Service) Sweep(ctx context.Context) error {
	var pending []string
	if err := s.DB.View(ctx, func(tx store.Tx) (err error) {
		pending, err = store.All[string](tx, open, "")
		return err
	}); err != nil {
		return err
	}
	for _, id := range pending {
		p, err := s.Get(ctx, id) // expires when due
		if err != nil {
			return err
		}
		if p.Status == Processing || p.Status == Unknown {
			if _, err := s.Reconcile(ctx, id); err != nil {
				slog.Warn("reconciliation failed", "payment", id, "err", err)
			}
		}
	}
	return nil
}

// Filter selects payments.
type Filter struct {
	MerchantID, Phone, Query, Rail string
	Status                         Status
	Since                          time.Time
}

// List returns matching payments, newest first.
func (s *Service) List(ctx context.Context, f Filter) (out []Payment, err error) {
	err = s.DB.View(ctx, func(tx store.Tx) error {
		if f.Phone == "" {
			out, err = store.All[Payment](tx, payments, f.MerchantID)
			return err
		}
		refs, err := store.All[string](tx, byPhone, f.Phone)
		if err != nil {
			return err
		}
		for _, id := range refs {
			p, err := load(tx, id)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	q := strings.ToLower(strings.TrimSpace(f.Query))
	now := s.now()
	for i := range out { // display only; Sweep records the expiry
		if out[i].Status == Pending && !now.Before(out[i].ExpiresAt) {
			out[i].Status = Expired
		}
	}
	out = slices.DeleteFunc(out, func(p Payment) bool {
		return (f.MerchantID != "" && p.MerchantID != f.MerchantID) || (f.Status != "" && p.Status != f.Status) ||
			(f.Rail != "" && p.Rail != f.Rail) || p.CreatedAt.Before(f.Since) ||
			(q != "" && !strings.Contains(strings.ToLower(p.ID+" "+p.MerchantRef+" "+p.MerchantName+" "+p.Description+" "+p.Phone), q))
	})
	slices.SortStableFunc(out, func(a, b Payment) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, err
}

// Stats aggregates the payments of a merchant ("" = all).
func (s *Service) Stats(ctx context.Context, merchantID string) (Stats, error) {
	all, err := s.List(ctx, Filter{MerchantID: merchantID})
	st := Stats{Currency: "XOF", TotalCount: len(all)}
	for _, p := range all {
		switch p.Status {
		case Pending:
			st.PendingCount++
		case Approved:
			st.ApprovedCount++
			st.ApprovedVolumeMinor += p.AmountMinor
			st.FeesVolumeMinor += p.FeeMinor
			st.Currency = p.Currency
		case Rejected:
			st.RejectedCount++
		case Expired:
			st.ExpiredCount++
		}
	}
	return st, err
}

// Ledger returns the lines of one payment, or of every payment of a merchant.
func (s *Service) Ledger(ctx context.Context, merchantID, paymentID string) (out []LedgerEntry, err error) {
	err = s.DB.View(ctx, func(tx store.Tx) error {
		all, err := store.All[LedgerEntry](tx, ledger, paymentID)
		if err != nil {
			return err
		}
		for _, e := range all {
			if merchantID != "" {
				if p, err := load(tx, e.PaymentID); err != nil || p.MerchantID != merchantID {
					continue
				}
			}
			out = append(out, e)
		}
		return nil
	})
	return out, err
}
