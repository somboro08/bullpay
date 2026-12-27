//go:build !nodeps

package store_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/bullpay/api/internal/platform/store"
)

// Runs in CI against a real PostgreSQL.
func TestPostgresStore(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	raw, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	ctx := context.Background()
	db, err := store.NewSQL(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Update(ctx, func(tx store.Tx) error { return tx.Delete("it", "counter") })

	var wg sync.WaitGroup
	for range 25 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := db.Update(ctx, func(tx store.Tx) error {
				var n int
				if err := tx.Get("it", "counter", &n); err != nil && !errors.Is(err, store.ErrNotFound) {
					return err
				}
				return tx.Put("it", "counter", "o", n+1)
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	boom := errors.New("boom")
	_ = db.Update(ctx, func(tx store.Tx) error {
		if err := tx.Put("it", "counter", "o", 999); err != nil {
			return err
		}
		return boom
	})
	n, err := store.Load[int](ctx, db, "it", "counter")
	if err != nil || n != 25 {
		t.Fatalf("counter = %d (%v): writes must be serialized and rolled back on error", n, err)
	}
}
