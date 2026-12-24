-- Bullpay PostgreSQL schema enhancements (v3)
-- Ajoute le stockage de la clé publique matérielle par appareil (Android Keystore / iOS Secure Enclave)
-- ainsi que la traçabilité du rail et de la référence de règlement externe.

ALTER TABLE devices
    ADD COLUMN IF NOT EXISTS public_key_pem TEXT;

ALTER TABLE payment_requests
    ADD COLUMN IF NOT EXISTS settlement_rail TEXT,
    ADD COLUMN IF NOT EXISTS settlement_ref TEXT,
    ADD COLUMN IF NOT EXISTS settled_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_payment_requests_settlement_rail
    ON payment_requests (settlement_rail)
    WHERE settlement_rail IS NOT NULL;
