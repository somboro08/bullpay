-- Bullpay PostgreSQL schema enhancements (v2)
-- Ajoute les frais plateforme, les métadonnées d'approbation/refus,
-- le préfixe de clé API masquée et les index de requêtage dashboard/mobile.

ALTER TABLE merchants
    ADD COLUMN IF NOT EXISTS api_key_prefix TEXT NOT NULL DEFAULT '';

ALTER TABLE payment_requests
    ADD COLUMN IF NOT EXISTS fee_minor BIGINT NOT NULL DEFAULT 0 CHECK (fee_minor >= 0),
    ADD COLUMN IF NOT EXISTS auth_method TEXT,
    ADD COLUMN IF NOT EXISTS reject_reason TEXT;

CREATE INDEX IF NOT EXISTS idx_payment_requests_customer_created
    ON payment_requests (customer_ref, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_payment_requests_merchant_created
    ON payment_requests (merchant_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_payment_requests_pending_expiry
    ON payment_requests (expires_at)
    WHERE status = 'PENDING';

CREATE INDEX IF NOT EXISTS idx_ledger_entries_payment
    ON ledger_entries (payment_request_id);

CREATE INDEX IF NOT EXISTS idx_ledger_entries_account
    ON ledger_entries (account_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_created
    ON webhook_deliveries (created_at DESC);
