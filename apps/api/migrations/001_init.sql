-- Bullpay PostgreSQL schema (montants toujours en entiers / plus petite unité)
-- Utilisé automatiquement par docker-compose.yml au démarrage.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE merchants (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    api_key_hash    TEXT NOT NULL UNIQUE,
    webhook_secret  TEXT NOT NULL,
    default_webhook TEXT,
    is_verified     BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE users (
    id              TEXT PRIMARY KEY,
    customer_ref    TEXT NOT NULL UNIQUE, -- ex. téléphone E.164 (+229...)
    display_name    TEXT NOT NULL,
    pin_hash        TEXT,
    public_key_pem  TEXT,                 -- Clé publique Keystore / Secure Enclave
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE devices (
    id              TEXT PRIMARY KEY,
    customer_ref    TEXT NOT NULL REFERENCES users(customer_ref) ON DELETE CASCADE,
    platform        TEXT NOT NULL CHECK (platform IN ('android', 'ios')),
    push_token      TEXT NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (customer_ref, platform)
);

CREATE TABLE payment_requests (
    id                   TEXT PRIMARY KEY,
    merchant_id          TEXT NOT NULL REFERENCES merchants(id),
    merchant_name        TEXT NOT NULL,
    merchant_ref         TEXT NOT NULL,
    amount_minor         BIGINT NOT NULL CHECK (amount_minor > 0),
    currency             CHAR(3) NOT NULL,
    description          TEXT NOT NULL,
    customer_ref         TEXT,
    status               TEXT NOT NULL CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'EXPIRED')),
    require_digits_match BOOLEAN NOT NULL DEFAULT FALSE,
    confirm_digits       CHAR(2),
    webhook_url          TEXT,
    push_dispatched      BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at           TIMESTAMPTZ NOT NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at          TIMESTAMPTZ
);

CREATE INDEX idx_payment_requests_customer_status
    ON payment_requests (customer_ref, status)
    WHERE status = 'PENDING';

CREATE TABLE idempotency_keys (
    merchant_id         TEXT NOT NULL REFERENCES merchants(id),
    idempotency_key     TEXT NOT NULL,
    payment_request_id  TEXT NOT NULL REFERENCES payment_requests(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (merchant_id, idempotency_key)
);

-- Grand livre en partie double (double-entry ledger) pour éviter tout écart financier
CREATE TABLE ledger_entries (
    id                  BIGSERIAL PRIMARY KEY,
    payment_request_id  TEXT NOT NULL REFERENCES payment_requests(id),
    account_id          TEXT NOT NULL, -- ex: user:xxx, merchant:yyy, fees:platform
    direction           TEXT NOT NULL CHECK (direction IN ('DEBIT', 'CREDIT')),
    amount_minor        BIGINT NOT NULL CHECK (amount_minor > 0),
    currency            CHAR(3) NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE webhook_deliveries (
    id                  TEXT PRIMARY KEY,
    event_id            TEXT NOT NULL,
    event_type          TEXT NOT NULL,
    target_url          TEXT NOT NULL,
    payload             JSONB NOT NULL,
    signature           TEXT NOT NULL,
    attempts            INT NOT NULL DEFAULT 0,
    last_http_status    INT,
    delivered_at        TIMESTAMPTZ,
    next_retry_at       TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
