package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
)

type record struct {
	owner string
	data  json.RawMessage
}

type key struct{ collection, id string }

// Memory is the in-process DB used for development and tests.
type Memory struct {
	mu   sync.Mutex
	data map[key]record
}

// NewMemory returns an empty store.
func NewMemory() *Memory { return &Memory{data: map[key]record{}} }

// Name identifies the backend in /healthz.
func (m *Memory) Name() string { return "memory" }

// Ping always succeeds.
func (m *Memory) Ping(context.Context) error { return nil }

// Update buffers writes and applies them only if fn succeeds.
func (m *Memory) Update(_ context.Context, fn func(Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tx := &memTx{db: m, writes: map[key]*record{}}
	if err := fn(tx); err != nil {
		return err
	}
	for k, r := range tx.writes {
		if r == nil {
			delete(m.data, k)
		} else {
			m.data[k] = *r
		}
	}
	return nil
}

// View runs a read-only transaction.
func (m *Memory) View(_ context.Context, fn func(Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(&memTx{db: m})
}

type memTx struct {
	db     *Memory
	writes map[key]*record // nil entry = deleted; nil map = read only
}

var errReadOnly = errors.New("store: write in a read-only transaction")

func (t *memTx) lookup(k key) (record, bool) {
	if r, ok := t.writes[k]; ok {
		if r == nil {
			return record{}, false
		}
		return *r, true
	}
	r, ok := t.db.data[k]
	return r, ok
}

func (t *memTx) Get(collection, id string, out any) error {
	r, ok := t.lookup(key{collection, id})
	if !ok {
		return ErrNotFound
	}
	return json.Unmarshal(r.data, out)
}

func (t *memTx) Put(collection, id, owner string, value any) error {
	if t.writes == nil {
		return errReadOnly
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	t.writes[key{collection, id}] = &record{owner: owner, data: raw}
	return nil
}

func (t *memTx) Delete(collection, id string) error {
	if t.writes == nil {
		return errReadOnly
	}
	t.writes[key{collection, id}] = nil
	return nil
}

func (t *memTx) List(collection, owner string) ([]json.RawMessage, error) {
	ids := map[string]record{}
	for k, r := range t.db.data {
		if k.collection == collection {
			ids[k.id] = r
		}
	}
	for k, r := range t.writes {
		if k.collection != collection {
			continue
		}
		if r == nil {
			delete(ids, k.id)
		} else {
			ids[k.id] = *r
		}
	}
	sorted := make([]string, 0, len(ids))
	for id, r := range ids {
		if owner == "" || r.owner == owner {
			sorted = append(sorted, id)
		}
	}
	slices.Sort(sorted)
	out := make([]json.RawMessage, 0, len(sorted))
	for _, id := range sorted {
		out = append(out, ids[id].data)
	}
	return out, nil
}
