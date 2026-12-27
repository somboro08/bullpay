package notifications

import (
	"context"
	"log/slog"
	"time"

	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/store"
)

const outbox = "push_outbox"

// Device is a push target.
type Device struct {
	CustomerRef, Platform, PushToken string
}

// Prompt is what a notification shows. The app always reloads the request from
// the API: notification data is never trusted for the decision itself.
type Prompt struct {
	ID, MerchantName, Description, Currency, DeepLink string
	AmountMinor                                       int64
	RequireDigitsMatch                                bool
	ExpiresAt                                         time.Time
}

type job struct {
	ID       string
	Phone    string
	Prompt   Prompt
	Attempts int
}

// Module queues notifications transactionally and sends them in the background.
type Module struct {
	DB      store.DB
	Sender  Dispatcher
	Devices func(ctx context.Context, phone string) ([]Device, error)
}

// Queue stores a notification inside the caller's transaction.
func (m *Module) Queue(tx store.Tx, phone string, p Prompt) error {
	j := job{ID: ids.New("ntf"), Phone: phone, Prompt: p}
	return tx.Put(outbox, j.ID, "", j)
}

// Flush sends queued notifications, giving up after three attempts or at expiry.
func (m *Module) Flush(ctx context.Context) error {
	var jobs []job
	if err := m.DB.View(ctx, func(tx store.Tx) (err error) {
		jobs, err = store.All[job](tx, outbox, "")
		return err
	}); err != nil {
		return err
	}
	for _, j := range jobs {
		sent := false
		devices, err := m.Devices(ctx, j.Phone)
		if err == nil && time.Now().Before(j.Prompt.ExpiresAt) {
			for _, d := range devices {
				if err := m.Sender.SendPaymentPrompt(ctx, d, j.Prompt); err != nil {
					slog.Warn("push failed", "payment", j.Prompt.ID, "err", err)
				} else {
					sent = true
				}
			}
		}
		j.Attempts++
		drop := sent || j.Attempts >= 3 || !time.Now().Before(j.Prompt.ExpiresAt)
		if err := m.DB.Update(ctx, func(tx store.Tx) error {
			if drop {
				return tx.Delete(outbox, j.ID)
			}
			return tx.Put(outbox, j.ID, "", j)
		}); err != nil {
			return err
		}
	}
	return nil
}
