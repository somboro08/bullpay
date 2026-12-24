package payments

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WebhookDelivery mirrors the webhook_deliveries table for persistence and inspection.
type WebhookDelivery struct {
	ID             string          `json:"id"`
	EventID        string          `json:"event_id"`
	EventType      string          `json:"event_type"`
	TargetURL      string          `json:"target_url"`
	Payload        json.RawMessage `json:"payload"`
	Signature      string          `json:"signature"`
	Attempts       int             `json:"attempts"`
	LastHTTPStatus *int            `json:"last_http_status,omitempty"`
	DeliveredAt    *time.Time      `json:"delivered_at,omitempty"`
	NextRetryAt    *time.Time      `json:"next_retry_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// PostgresStore implements Repository backed by PostgreSQL with transactional double-entry ledger.
type PostgresStore struct {
	pool           *pgxpool.Pool
	webBaseURL     string
	deepLinkBase   string
	platformFeeBPS int64
}

var _ Repository = (*PostgresStore)(nil)

func NewPostgresStore(ctx context.Context, databaseURL, webBaseURL, deepLinkScheme string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &PostgresStore{
		pool:         pool,
		webBaseURL:   strings.TrimRight(webBaseURL, "/"),
		deepLinkBase: deepLinkScheme + "://pay/",
	}, nil
}

func (p *PostgresStore) Close() {
	p.pool.Close()
}

func (p *PostgresStore) SetPlatformFeeBPS(bps int64) {
	if bps >= 0 && bps <= 1000 {
		p.platformFeeBPS = bps
	}
}

// Migrate applies *.sql files from dir in lexical order, tracked in schema_migrations.
func (p *PostgresStore) Migrate(ctx context.Context, dir string) error {
	if _, err := p.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read migrations dir %s: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	for _, name := range files {
		var already bool
		if err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&already); err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if already {
			continue
		}
		sqlBytes, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		// If docker-entrypoint already applied 001_init.sql before schema_migrations existed,
		// detect existing merchants table and record 001_init.sql without failing.
		if name == "001_init.sql" {
			var hasMerchants bool
			if err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'merchants')`).Scan(&hasMerchants); err == nil && hasMerchants {
				_, _ = p.pool.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING`, name)
				continue
			}
		}

		tx, err := p.pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("exec migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

// EnsureMerchant inserts a seed merchant (used for local dev bootstrap).
func (p *PostgresStore) EnsureMerchant(ctx context.Context, m Merchant) error {
	hash := m.APIKeyHash
	if hash == "" {
		hash = HashAPIKey(m.APIKey)
	}
	prefix := m.APIKeyPrefix
	if prefix == "" {
		prefix = KeyPrefix(m.APIKey)
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO merchants (id, name, api_key_hash, api_key_prefix, webhook_secret, default_webhook, is_verified)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7)
		ON CONFLICT (id) DO NOTHING
	`, m.ID, m.Name, hash, prefix, m.WebhookSecret, m.DefaultWebhook, m.IsVerified)
	return err
}

func (p *PostgresStore) RegisterDevice(ctx context.Context, customerRef, platform, pushToken, publicKeyPEM string) (Device, error) {
	customerRef = strings.TrimSpace(customerRef)
	platform = strings.ToLower(strings.TrimSpace(platform))
	pushToken = strings.TrimSpace(pushToken)
	publicKeyPEM = strings.TrimSpace(publicKeyPEM)
	if customerRef == "" || pushToken == "" || (platform != "android" && platform != "ios") {
		return Device{}, fmt.Errorf("%w: customer_ref, platform (android|ios) and push_token are required", ErrInvalidInput)
	}
	if publicKeyPEM != "" {
		if err := ValidatePublicKeyPEM(publicKeyPEM); err != nil {
			return Device{}, fmt.Errorf("%w: invalid public_key_pem: %v", ErrInvalidInput, err)
		}
	}

	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return Device{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Auto-create user record if missing so devices FK constraint succeeds seamlessly.
	if _, err := tx.Exec(ctx, `
		INSERT INTO users (id, customer_ref, display_name, public_key_pem)
		VALUES ($1, $2, $2, NULLIF($3, ''))
		ON CONFLICT (customer_ref) DO UPDATE
			SET public_key_pem = COALESCE(NULLIF($3, ''), users.public_key_pem)
	`, "usr_"+randomHex(6), customerRef, publicKeyPEM); err != nil {
		return Device{}, err
	}

	var dev Device
	err = tx.QueryRow(ctx, `
		INSERT INTO devices (id, customer_ref, platform, push_token, public_key_pem, updated_at)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NOW())
		ON CONFLICT (customer_ref, platform)
		DO UPDATE SET
			push_token = EXCLUDED.push_token,
			public_key_pem = COALESCE(EXCLUDED.public_key_pem, devices.public_key_pem),
			updated_at = NOW()
		RETURNING customer_ref, platform, push_token, COALESCE(public_key_pem, ''), updated_at
	`, "dev_"+randomHex(6), customerRef, platform, pushToken, publicKeyPEM).Scan(
		&dev.CustomerRef, &dev.Platform, &dev.PushToken, &dev.PublicKeyPEM, &dev.UpdatedAt,
	)
	if err != nil {
		return Device{}, err
	}
	dev.HasPublicKey = dev.PublicKeyPEM != ""
	if err := tx.Commit(ctx); err != nil {
		return Device{}, err
	}
	return dev, nil
}

func (p *PostgresStore) LookupDevice(ctx context.Context, customerRef string) (Device, bool, error) {
	var dev Device
	err := p.pool.QueryRow(ctx, `
		SELECT customer_ref, platform, push_token, COALESCE(public_key_pem, ''), updated_at
		FROM devices
		WHERE customer_ref = $1
		ORDER BY updated_at DESC
		LIMIT 1
	`, strings.TrimSpace(customerRef)).Scan(&dev.CustomerRef, &dev.Platform, &dev.PushToken, &dev.PublicKeyPEM, &dev.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Device{}, false, nil
	}
	if err != nil {
		return Device{}, false, err
	}
	dev.HasPublicKey = dev.PublicKeyPEM != ""
	return dev, true, nil
}

func (p *PostgresStore) AuthenticateMerchant(ctx context.Context, apiKey string) (Merchant, bool, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return Merchant{}, false, nil
	}
	hash := HashAPIKey(key)

	var m Merchant
	var defWebhook *string
	err := p.pool.QueryRow(ctx, `
		SELECT id, name, api_key_hash, api_key_prefix, webhook_secret, default_webhook, is_verified, created_at
		FROM merchants
		WHERE api_key_hash = $1
	`, hash).Scan(&m.ID, &m.Name, &m.APIKeyHash, &m.APIKeyPrefix, &m.WebhookSecret, &defWebhook, &m.IsVerified, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Merchant{}, false, nil
	}
	if err != nil {
		return Merchant{}, false, err
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(m.APIKeyHash)) != 1 {
		return Merchant{}, false, nil
	}
	if defWebhook != nil {
		m.DefaultWebhook = *defWebhook
	}
	return m, true, nil
}

func (p *PostgresStore) MerchantByID(ctx context.Context, id string) (Merchant, bool, error) {
	var m Merchant
	var defWebhook *string
	err := p.pool.QueryRow(ctx, `
		SELECT id, name, api_key_hash, api_key_prefix, webhook_secret, default_webhook, is_verified, created_at
		FROM merchants
		WHERE id = $1
	`, id).Scan(&m.ID, &m.Name, &m.APIKeyHash, &m.APIKeyPrefix, &m.WebhookSecret, &defWebhook, &m.IsVerified, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Merchant{}, false, nil
	}
	if err != nil {
		return Merchant{}, false, err
	}
	if defWebhook != nil {
		m.DefaultWebhook = *defWebhook
	}
	return m, true, nil
}

func (p *PostgresStore) ListMerchants(ctx context.Context) ([]MerchantSummary, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, name, api_key_prefix, COALESCE(default_webhook, ''), is_verified, created_at
		FROM merchants
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MerchantSummary
	for rows.Next() {
		var s MerchantSummary
		if err := rows.Scan(&s.ID, &s.Name, &s.APIKeyPrefix, &s.DefaultWebhook, &s.IsVerified, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if out == nil {
		out = []MerchantSummary{}
	}
	return out, rows.Err()
}

func (p *PostgresStore) CreateMerchant(ctx context.Context, in CreateMerchantInput) (CreatedMerchant, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CreatedMerchant{}, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	id := "mrc_" + randomHex(6)
	rawKey := "bp_live_" + randomHex(16)
	hash := HashAPIKey(rawKey)
	prefix := KeyPrefix(rawKey)
	secret := "whsec_" + randomHex(16)
	defWH := strings.TrimSpace(in.DefaultWebhook)

	var createdAt time.Time
	err := p.pool.QueryRow(ctx, `
		INSERT INTO merchants (id, name, api_key_hash, api_key_prefix, webhook_secret, default_webhook, is_verified)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7)
		RETURNING created_at
	`, id, name, hash, prefix, secret, defWH, in.IsVerified).Scan(&createdAt)
	if err != nil {
		return CreatedMerchant{}, err
	}

	return CreatedMerchant{
		MerchantSummary: MerchantSummary{
			ID:             id,
			Name:           name,
			APIKeyPrefix:   prefix,
			DefaultWebhook: defWH,
			IsVerified:     in.IsVerified,
			CreatedAt:      createdAt,
		},
		APIKey:        rawKey,
		WebhookSecret: secret,
	}, nil
}

func (p *PostgresStore) RotateMerchantKey(ctx context.Context, merchantID string) (CreatedMerchant, error) {
	rawKey := "bp_live_" + randomHex(16)
	hash := HashAPIKey(rawKey)
	prefix := KeyPrefix(rawKey)

	var s MerchantSummary
	err := p.pool.QueryRow(ctx, `
		UPDATE merchants
		SET api_key_hash = $2, api_key_prefix = $3
		WHERE id = $1
		RETURNING id, name, api_key_prefix, COALESCE(default_webhook, ''), is_verified, created_at
	`, merchantID, hash, prefix).Scan(&s.ID, &s.Name, &s.APIKeyPrefix, &s.DefaultWebhook, &s.IsVerified, &s.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreatedMerchant{}, ErrMerchantMissing
	}
	if err != nil {
		return CreatedMerchant{}, err
	}
	return CreatedMerchant{
		MerchantSummary: s,
		APIKey:          rawKey,
	}, nil
}

func (p *PostgresStore) Create(ctx context.Context, merchant Merchant, in CreateInput) (PaymentRequest, bool, error) {
	if in.AmountMinor <= 0 {
		return PaymentRequest{}, false, fmt.Errorf("%w: amount_minor must be > 0", ErrInvalidInput)
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if len(currency) != 3 {
		return PaymentRequest{}, false, fmt.Errorf("%w: currency must be a 3-letter ISO code", ErrInvalidInput)
	}
	if strings.TrimSpace(in.MerchantRef) == "" || strings.TrimSpace(in.Description) == "" {
		return PaymentRequest{}, false, fmt.Errorf("%w: merchant_ref and description are required", ErrInvalidInput)
	}
	ttl := in.ExpiresInSeconds
	if ttl == 0 {
		ttl = 300
	}
	if ttl < 60 || ttl > 900 {
		return PaymentRequest{}, false, fmt.Errorf("%w: expires_in_seconds must be between 60 and 900", ErrInvalidInput)
	}

	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return PaymentRequest{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idemKey := strings.TrimSpace(in.IdempotencyKey)
	if idemKey != "" {
		var existingID string
		err := tx.QueryRow(ctx, `
			SELECT payment_request_id
			FROM idempotency_keys
			WHERE merchant_id = $1 AND idempotency_key = $2
		`, merchant.ID, idemKey).Scan(&existingID)
		if err == nil {
			pr, err := p.scanPaymentRow(tx.QueryRow(ctx, selectPaymentSQL+` WHERE id = $1`, existingID))
			if err != nil {
				return PaymentRequest{}, false, err
			}
			_ = tx.Commit(ctx)
			return pr, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return PaymentRequest{}, false, err
		}
	}

	id := "pay_" + randomHex(8)
	now := time.Now().UTC()
	var confirmDigits *string
	if in.RequireDigitsMatch {
		d := randomTwoDigits()
		confirmDigits = &d
	}
	webhookURL := strings.TrimSpace(in.WebhookURL)
	if webhookURL == "" {
		webhookURL = strings.TrimSpace(merchant.DefaultWebhook)
	}
	rail, ok := normalizeSettlementRail(in.SettlementRail)
	if !ok {
		return PaymentRequest{}, false, fmt.Errorf("%w: invalid settlement_rail (allowed: wallet, mtn_momo, moov_money, wave)", ErrInvalidInput)
	}
	expiresAt := now.Add(time.Duration(ttl) * time.Second)

	pr, err := p.scanPaymentRow(tx.QueryRow(ctx, `
		INSERT INTO payment_requests (
			id, merchant_id, merchant_name, merchant_ref, amount_minor, fee_minor, currency,
			description, customer_ref, status, require_digits_match, confirm_digits,
			settlement_rail, webhook_url, push_dispatched, expires_at, created_at
		) VALUES (
			$1, $2, $3, $4, $5, 0, $6,
			$7, NULLIF($8, ''), 'PENDING', $9, $10,
			$11, NULLIF($12, ''), FALSE, $13, $14
		)
		RETURNING id, status, amount_minor, fee_minor, currency, merchant_id, merchant_name,
			merchant_ref, description, COALESCE(customer_ref, ''), require_digits_match,
			COALESCE(confirm_digits, ''), COALESCE(auth_method, ''), COALESCE(reject_reason, ''),
			COALESCE(settlement_rail, ''), COALESCE(settlement_ref, ''), settled_at,
			COALESCE(webhook_url, ''), push_dispatched, expires_at, created_at, resolved_at
	`, id, merchant.ID, merchant.Name, strings.TrimSpace(in.MerchantRef), in.AmountMinor, currency,
		strings.TrimSpace(in.Description), strings.TrimSpace(in.CustomerRef), in.RequireDigitsMatch, confirmDigits,
		rail, webhookURL, expiresAt, now))
	if err != nil {
		return PaymentRequest{}, false, err
	}

	if idemKey != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO idempotency_keys (merchant_id, idempotency_key, payment_request_id)
			VALUES ($1, $2, $3)
		`, merchant.ID, idemKey, id); err != nil {
			return PaymentRequest{}, false, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PaymentRequest{}, false, err
	}
	return pr, false, nil
}

func (p *PostgresStore) MarkPushDispatched(ctx context.Context, id string) error {
	_, err := p.pool.Exec(ctx, `UPDATE payment_requests SET push_dispatched = TRUE WHERE id = $1`, id)
	return err
}

func (p *PostgresStore) Get(ctx context.Context, id string) (PaymentRequest, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return PaymentRequest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	pr, err := p.scanPaymentRow(tx.QueryRow(ctx, selectPaymentSQL+` WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentRequest{}, ErrNotFound
	}
	if err != nil {
		return PaymentRequest{}, err
	}

	if pr.Status == StatusPending && !time.Now().UTC().Before(pr.ExpiresAt) {
		now := time.Now().UTC()
		if _, err := tx.Exec(ctx, `UPDATE payment_requests SET status = 'EXPIRED', resolved_at = $2 WHERE id = $1`, id, now); err != nil {
			return PaymentRequest{}, err
		}
		pr.Status = StatusExpired
		pr.ResolvedAt = &now
	}
	if err := tx.Commit(ctx); err != nil {
		return PaymentRequest{}, err
	}
	return pr, nil
}

func (p *PostgresStore) List(ctx context.Context, filter ListFilter) ([]PaymentRequest, int, error) {
	var conds []string
	var args []any
	addArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	// Lazily expire overdue rows before listing.
	_, _ = p.pool.Exec(ctx, `UPDATE payment_requests SET status = 'EXPIRED', resolved_at = NOW() WHERE status = 'PENDING' AND expires_at <= NOW()`)

	if filter.MerchantID != "" {
		conds = append(conds, "merchant_id = "+addArg(filter.MerchantID))
	}
	if strings.TrimSpace(filter.CustomerRef) != "" {
		conds = append(conds, "customer_ref = "+addArg(strings.TrimSpace(filter.CustomerRef)))
	}
	if filter.Status != "" {
		conds = append(conds, "status = "+addArg(string(filter.Status)))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		pat := "%" + strings.ToLower(q) + "%"
		ph := addArg(pat)
		conds = append(conds, fmt.Sprintf("(LOWER(id) LIKE %s OR LOWER(merchant_ref) LIKE %s OR LOWER(merchant_name) LIKE %s OR LOWER(description) LIKE %s OR LOWER(COALESCE(customer_ref,'')) LIKE %s)", ph, ph, ph, ph, ph))
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := p.pool.QueryRow(ctx, `SELECT COUNT(*) FROM payment_requests`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	listArgs := append(args, limit, offset)
	query := selectPaymentSQL + where + fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", len(listArgs)-1, len(listArgs))
	rows, err := p.pool.Query(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]PaymentRequest, 0, limit)
	for rows.Next() {
		pr, err := p.scanPaymentRow(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, pr)
	}
	return out, total, rows.Err()
}

func (p *PostgresStore) GetStats(ctx context.Context, merchantID string) (Stats, error) {
	_, _ = p.pool.Exec(ctx, `UPDATE payment_requests SET status = 'EXPIRED', resolved_at = NOW() WHERE status = 'PENDING' AND expires_at <= NOW()`)

	query := `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE status = 'PENDING'),
			COUNT(*) FILTER (WHERE status = 'APPROVED'),
			COUNT(*) FILTER (WHERE status = 'REJECTED'),
			COUNT(*) FILTER (WHERE status = 'EXPIRED'),
			COALESCE(SUM(amount_minor) FILTER (WHERE status = 'APPROVED'), 0),
			COALESCE(SUM(fee_minor) FILTER (WHERE status = 'APPROVED'), 0),
			COALESCE(MAX(currency) FILTER (WHERE status = 'APPROVED'), 'XOF')
		FROM payment_requests
	`
	var args []any
	if merchantID != "" {
		query += ` WHERE merchant_id = $1`
		args = append(args, merchantID)
	}

	var s Stats
	err := p.pool.QueryRow(ctx, query, args...).Scan(
		&s.TotalCount,
		&s.PendingCount,
		&s.ApprovedCount,
		&s.RejectedCount,
		&s.ExpiredCount,
		&s.ApprovedVolumeMinor,
		&s.FeesVolumeMinor,
		&s.Currency,
	)
	return s, err
}

func (p *PostgresStore) Approve(ctx context.Context, id, digits, authMethod string, settlement SettlementResult) (PaymentRequest, []LedgerEntry, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return PaymentRequest{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	pr, err := p.scanPaymentRow(tx.QueryRow(ctx, selectPaymentSQL+` WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentRequest{}, nil, ErrNotFound
	}
	if err != nil {
		return PaymentRequest{}, nil, err
	}

	now := time.Now().UTC()
	if pr.Status == StatusPending && !now.Before(pr.ExpiresAt) {
		_, _ = tx.Exec(ctx, `UPDATE payment_requests SET status = 'EXPIRED', resolved_at = $2 WHERE id = $1`, id, now)
		_ = tx.Commit(ctx)
		pr.Status = StatusExpired
		pr.ResolvedAt = &now
		return pr, nil, ErrExpired
	}
	if pr.Status == StatusExpired {
		return pr, nil, ErrExpired
	}
	if pr.Status != StatusPending {
		return pr, nil, ErrAlreadyResolved
	}
	if pr.RequireDigitsMatch && strings.TrimSpace(digits) != pr.ConfirmDigits {
		return PaymentRequest{}, nil, ErrInvalidDigits
	}

	feeMinor := ComputeFeeMinor(pr.AmountMinor, p.platformFeeBPS)
	method := normalizeAuthMethod(authMethod)
	rail := strings.TrimSpace(settlement.Rail)
	if rail == "" {
		rail = pr.SettlementRail
	}
	var settledAt *time.Time
	if !settlement.SettledAt.IsZero() {
		t := settlement.SettledAt
		settledAt = &t
	}

	if _, err := tx.Exec(ctx, `
		UPDATE payment_requests
		SET status = 'APPROVED', fee_minor = $2, auth_method = $3,
			settlement_rail = NULLIF($4, ''), settlement_ref = NULLIF($5, ''), settled_at = $6,
			resolved_at = $7
		WHERE id = $1
	`, id, feeMinor, method, rail, strings.TrimSpace(settlement.ProviderRef), settledAt, now); err != nil {
		return PaymentRequest{}, nil, err
	}
	pr.Status = StatusApproved
	pr.FeeMinor = feeMinor
	pr.AuthMethod = method
	pr.SettlementRail = rail
	pr.SettlementRef = strings.TrimSpace(settlement.ProviderRef)
	pr.SettledAt = settledAt
	pr.ResolvedAt = &now

	entries := BuildLedgerEntries(pr, feeMinor, now)
	for i := range entries {
		err := tx.QueryRow(ctx, `
			INSERT INTO ledger_entries (payment_request_id, account_id, direction, amount_minor, currency, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id
		`, entries[i].PaymentRequestID, entries[i].AccountID, entries[i].Direction, entries[i].AmountMinor, entries[i].Currency, entries[i].CreatedAt).Scan(&entries[i].ID)
		if err != nil {
			return PaymentRequest{}, nil, fmt.Errorf("insert ledger entry: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PaymentRequest{}, nil, err
	}
	return pr, entries, nil
}

func (p *PostgresStore) Reject(ctx context.Context, id, reason string) (PaymentRequest, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return PaymentRequest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	pr, err := p.scanPaymentRow(tx.QueryRow(ctx, selectPaymentSQL+` WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentRequest{}, ErrNotFound
	}
	if err != nil {
		return PaymentRequest{}, err
	}

	now := time.Now().UTC()
	if pr.Status == StatusPending && !now.Before(pr.ExpiresAt) {
		_, _ = tx.Exec(ctx, `UPDATE payment_requests SET status = 'EXPIRED', resolved_at = $2 WHERE id = $1`, id, now)
		_ = tx.Commit(ctx)
		pr.Status = StatusExpired
		pr.ResolvedAt = &now
		return pr, ErrExpired
	}
	if pr.Status == StatusExpired {
		return pr, ErrExpired
	}
	if pr.Status != StatusPending {
		return pr, ErrAlreadyResolved
	}

	cleanReason := strings.TrimSpace(reason)
	if _, err := tx.Exec(ctx, `
		UPDATE payment_requests
		SET status = 'REJECTED', reject_reason = NULLIF($2, ''), resolved_at = $3
		WHERE id = $1
	`, id, cleanReason, now); err != nil {
		return PaymentRequest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PaymentRequest{}, err
	}
	pr.Status = StatusRejected
	pr.RejectReason = cleanReason
	pr.ResolvedAt = &now
	return pr, nil
}

func (p *PostgresStore) ExpireDue(ctx context.Context, now time.Time, ids []string) ([]PaymentRequest, error) {
	var rows pgx.Rows
	var err error
	if len(ids) > 0 {
		rows, err = p.pool.Query(ctx, `
			UPDATE payment_requests
			SET status = 'EXPIRED', resolved_at = $1
			WHERE status = 'PENDING' AND expires_at <= $1 AND id = ANY($2)
			RETURNING id, status, amount_minor, fee_minor, currency, merchant_id, merchant_name,
				merchant_ref, description, COALESCE(customer_ref, ''), require_digits_match,
				COALESCE(confirm_digits, ''), COALESCE(auth_method, ''), COALESCE(reject_reason, ''),
				COALESCE(settlement_rail, ''), COALESCE(settlement_ref, ''), settled_at,
				COALESCE(webhook_url, ''), push_dispatched, expires_at, created_at, resolved_at
		`, now, ids)
	} else {
		rows, err = p.pool.Query(ctx, `
			UPDATE payment_requests
			SET status = 'EXPIRED', resolved_at = $1
			WHERE status = 'PENDING' AND expires_at <= $1
			RETURNING id, status, amount_minor, fee_minor, currency, merchant_id, merchant_name,
				merchant_ref, description, COALESCE(customer_ref, ''), require_digits_match,
				COALESCE(confirm_digits, ''), COALESCE(auth_method, ''), COALESCE(reject_reason, ''),
				COALESCE(settlement_rail, ''), COALESCE(settlement_ref, ''), settled_at,
				COALESCE(webhook_url, ''), push_dispatched, expires_at, created_at, resolved_at
		`, now)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var expired []PaymentRequest
	for rows.Next() {
		pr, err := p.scanPaymentRow(rows)
		if err != nil {
			return nil, err
		}
		expired = append(expired, pr)
	}
	return expired, rows.Err()
}

func (p *PostgresStore) ListLedgerEntries(ctx context.Context, paymentID, accountID, merchantID string, limit int) ([]LedgerEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var conds []string
	var args []any
	addArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	if paymentID != "" {
		conds = append(conds, "l.payment_request_id = "+addArg(paymentID))
	}
	if accountID != "" {
		conds = append(conds, "l.account_id = "+addArg(accountID))
	}
	if merchantID != "" {
		conds = append(conds, "p.merchant_id = "+addArg(merchantID))
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, limit)
	query := `
		SELECT l.id, l.payment_request_id, l.account_id, l.direction, l.amount_minor, l.currency, l.created_at
		FROM ledger_entries l
		JOIN payment_requests p ON p.id = l.payment_request_id
	` + where + fmt.Sprintf(" ORDER BY l.id DESC LIMIT $%d", len(args))

	rows, err := p.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]LedgerEntry, 0, limit)
	for rows.Next() {
		var e LedgerEntry
		if err := rows.Scan(&e.ID, &e.PaymentRequestID, &e.AccountID, &e.Direction, &e.AmountMinor, &e.Currency, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SaveWebhookDelivery upserts a webhook delivery attempt into webhook_deliveries.
func (p *PostgresStore) SaveWebhookDelivery(ctx context.Context, d WebhookDelivery) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO webhook_deliveries (
			id, event_id, event_type, target_url, payload, signature,
			attempts, last_http_status, delivered_at, next_retry_at, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (id) DO UPDATE SET
			attempts = EXCLUDED.attempts,
			last_http_status = EXCLUDED.last_http_status,
			delivered_at = EXCLUDED.delivered_at,
			next_retry_at = EXCLUDED.next_retry_at
	`, d.ID, d.EventID, d.EventType, d.TargetURL, d.Payload, d.Signature,
		d.Attempts, d.LastHTTPStatus, d.DeliveredAt, d.NextRetryAt, d.CreatedAt)
	return err
}

// ListWebhookDeliveries returns recent webhook deliveries (optionally filtered to a merchant via payload->data->merchant_id).
func (p *PostgresStore) ListWebhookDeliveries(ctx context.Context, merchantID string, limit int) ([]WebhookDelivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows pgx.Rows
	var err error
	if merchantID != "" {
		rows, err = p.pool.Query(ctx, `
			SELECT id, event_id, event_type, target_url, payload, signature, attempts, last_http_status, delivered_at, next_retry_at, created_at
			FROM webhook_deliveries
			WHERE payload->'data'->>'merchant_id' = $1
			ORDER BY created_at DESC
			LIMIT $2
		`, merchantID, limit)
	} else {
		rows, err = p.pool.Query(ctx, `
			SELECT id, event_id, event_type, target_url, payload, signature, attempts, last_http_status, delivered_at, next_retry_at, created_at
			FROM webhook_deliveries
			ORDER BY created_at DESC
			LIMIT $1
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WebhookDelivery, 0, limit)
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ID, &d.EventID, &d.EventType, &d.TargetURL, &d.Payload, &d.Signature, &d.Attempts, &d.LastHTTPStatus, &d.DeliveredAt, &d.NextRetryAt, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

const selectPaymentSQL = `
	SELECT id, status, amount_minor, fee_minor, currency, merchant_id, merchant_name,
		merchant_ref, description, COALESCE(customer_ref, ''), require_digits_match,
		COALESCE(confirm_digits, ''), COALESCE(auth_method, ''), COALESCE(reject_reason, ''),
		COALESCE(settlement_rail, ''), COALESCE(settlement_ref, ''), settled_at,
		COALESCE(webhook_url, ''), push_dispatched, expires_at, created_at, resolved_at
	FROM payment_requests
`

type scanner interface {
	Scan(dest ...any) error
}

func (p *PostgresStore) scanPaymentRow(row scanner) (PaymentRequest, error) {
	var pr PaymentRequest
	var status string
	err := row.Scan(
		&pr.ID, &status, &pr.AmountMinor, &pr.FeeMinor, &pr.Currency, &pr.MerchantID, &pr.MerchantName,
		&pr.MerchantRef, &pr.Description, &pr.CustomerRef, &pr.RequireDigitsMatch,
		&pr.ConfirmDigits, &pr.AuthMethod, &pr.RejectReason,
		&pr.SettlementRail, &pr.SettlementRef, &pr.SettledAt,
		&pr.WebhookURL, &pr.PushDispatched, &pr.ExpiresAt, &pr.CreatedAt, &pr.ResolvedAt,
	)
	if err != nil {
		return PaymentRequest{}, err
	}
	pr.Status = Status(status)
	pr.PaymentURL = p.webBaseURL + "/p/" + pr.ID
	pr.DeepLink = p.deepLinkBase + pr.ID
	return pr, nil
}
