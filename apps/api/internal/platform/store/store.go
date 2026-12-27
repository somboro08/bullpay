// Package store is the persistence port used by every module.
//
// Records are JSON documents grouped in collections, with one indexed "owner"
// key per record. Update runs serializable transactions, which is what protects
// against double approval and overselling. See docs/architecture/DECISIONS.md.
package store

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrNotFound is returned by Get when the record does not exist.
var ErrNotFound = errors.New("store: not found")

// Tx is a unit of work.
type Tx interface {
	Get(collection, id string, out any) error
	Put(collection, id, owner string, value any) error
	Delete(collection, id string) error
	// List returns the raw records of a collection; an empty owner means all.
	List(collection, owner string) ([]json.RawMessage, error)
}

// DB runs transactions. A non-nil error from fn rolls everything back.
type DB interface {
	Update(ctx context.Context, fn func(Tx) error) error
	View(ctx context.Context, fn func(Tx) error) error
	Ping(ctx context.Context) error
	Name() string
}

// All decodes every record of a collection for an owner.
func All[T any](tx Tx, collection, owner string) ([]T, error) {
	raws, err := tx.List(collection, owner)
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, len(raws))
	for _, raw := range raws {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Load reads one record inside its own read transaction.
func Load[T any](ctx context.Context, db DB, collection, id string) (T, error) {
	var v T
	err := db.View(ctx, func(tx Tx) error { return tx.Get(collection, id, &v) })
	return v, err
}
