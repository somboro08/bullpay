package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// writeLock is the PostgreSQL advisory lock that serializes write transactions.
const writeLock = 727001

const schema = `
CREATE TABLE IF NOT EXISTS documents (
	collection TEXT NOT NULL,
	id         TEXT NOT NULL,
	owner      TEXT NOT NULL DEFAULT '',
	data       JSONB NOT NULL,
	updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	PRIMARY KEY (collection, id)
);
CREATE INDEX IF NOT EXISTS documents_owner ON documents (collection, owner);
-- Hosts such as Supabase publish the "public" schema over HTTP. Row level
-- security without any policy closes that door; the owner is not affected.
ALTER TABLE documents ENABLE ROW LEVEL SECURITY;`

// SQL is the PostgreSQL implementation of DB. The driver is registered by cmd/server.
type SQL struct{ db *sql.DB }

// NewSQL applies the schema and returns the store.
func NewSQL(ctx context.Context, db *sql.DB) (*SQL, error) {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, err
	}
	return &SQL{db: db}, nil
}

// Name identifies the backend in /healthz.
func (s *SQL) Name() string { return "postgres" }

// Ping checks the connection.
func (s *SQL) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// Update runs fn under the write lock.
func (s *SQL) Update(ctx context.Context, fn func(Tx) error) error {
	return s.run(ctx, nil, true, fn)
}

// View runs fn in a consistent read-only snapshot.
func (s *SQL) View(ctx context.Context, fn func(Tx) error) error {
	return s.run(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}, false, fn)
}

func (s *SQL) run(ctx context.Context, opts *sql.TxOptions, lock bool, fn func(Tx) error) error {
	tx, err := s.db.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if lock {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, writeLock); err != nil {
			return err
		}
	}
	if err := fn(&sqlTx{ctx: ctx, tx: tx}); err != nil {
		return err
	}
	return tx.Commit()
}

type sqlTx struct {
	ctx context.Context
	tx  *sql.Tx
}

func (t *sqlTx) Get(collection, id string, out any) error {
	var raw []byte
	err := t.tx.QueryRowContext(t.ctx,
		`SELECT data FROM documents WHERE collection=$1 AND id=$2`, collection, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (t *sqlTx) Put(collection, id, owner string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(t.ctx, `
		INSERT INTO documents (collection, id, owner, data) VALUES ($1,$2,$3,$4)
		ON CONFLICT (collection, id) DO UPDATE SET owner=$3, data=$4, updated_at=NOW()`,
		collection, id, owner, string(raw))
	return err
}

func (t *sqlTx) Delete(collection, id string) error {
	_, err := t.tx.ExecContext(t.ctx,
		`DELETE FROM documents WHERE collection=$1 AND id=$2`, collection, id)
	return err
}

func (t *sqlTx) List(collection, owner string) ([]json.RawMessage, error) {
	rows, err := t.tx.QueryContext(t.ctx, `
		SELECT data FROM documents
		WHERE collection=$1 AND ($2='' OR owner=$2)
		ORDER BY id COLLATE "C"`, collection, owner)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []json.RawMessage
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, rows.Err()
}
