// Package config loads and validates the process configuration.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// Config is the whole runtime configuration. Secrets come from the environment only.
type Config struct {
	Env, Port, PublicWebURL, DeepLinkScheme string
	DatabaseURL, RedisURL                   string
	AppSecret, AdminAPIKey                  string
	Currencies, CORSOrigins                 []string
	TrustProxy                              bool
	PlatformFeeBPS                          int64
	RateLimitPerMinute                      int

	AndroidPackage, AppleAppID string
	AndroidSHA256              []string

	SMSWebhookURL, SMSWebhookToken string

	FCMProjectID, FCMServiceAccountJSON, GoogleCredentialsPath string
	APNSTeamID, APNSKeyID, APNSBundleID, APNSPrivateKeyPEM     string
	APNSSandbox                                                bool

	MoMoBaseURL, MoMoSubscriptionKey, MoMoAPIUser, MoMoAPIKey, MoMoEnvironment string

	MailerSendKey, ResendKey, EmailFrom, EmailFromName string
	EmailLogin                                         bool // sign-in code by e-mail

	PublicAPIURL                             string
	SupabaseURL, SupabaseKey, SupabaseBucket string

	DevMerchantKey, DevWebhookSecret string
}

// Production reports whether unsafe development shortcuts must be disabled.
// Everything but "development" is hardened, including "staging".
func (c Config) Production() bool { return c.Env != "development" }

// SandboxPayments allows the simulator, which moves no money.
func (c Config) SandboxPayments() bool { return c.Env != "production" }

// EmailConfigured reports whether e-mails can be sent.
func (c Config) EmailConfigured() bool {
	return c.EmailFrom != "" && (c.MailerSendKey != "" || c.ResendKey != "")
}

// Load reads the environment and refuses unsafe production settings.
func Load(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	get := func(k, def string) string {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
		return def
	}
	list := func(k, def string) []string {
		var out []string
		for _, s := range strings.Split(get(k, def), ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	fee, err := strconv.ParseInt(get("PLATFORM_FEE_BPS", "0"), 10, 64)
	if err != nil || fee < 0 || fee > 1000 {
		return Config{}, errors.New("PLATFORM_FEE_BPS must be between 0 and 1000")
	}
	rate, err := strconv.Atoi(get("RATE_LIMIT_PER_MINUTE", "240"))
	if err != nil || rate <= 0 {
		return Config{}, errors.New("RATE_LIMIT_PER_MINUTE must be a positive integer")
	}
	c := Config{
		Env: get("APP_ENV", "production"), Port: get("PORT", "8080"),
		PublicWebURL:   strings.TrimRight(get("PUBLIC_WEB_BASE_URL", "http://localhost:3000"), "/"),
		DeepLinkScheme: get("DEEP_LINK_SCHEME", "bullpay"),
		DatabaseURL:    get("DATABASE_URL", ""), RedisURL: get("REDIS_URL", ""),
		AppSecret: get("APP_SECRET", ""), AdminAPIKey: get("ADMIN_API_KEY", ""),
		Currencies: list("ALLOWED_CURRENCIES", "XOF"), CORSOrigins: list("CORS_ORIGINS", ""),
		TrustProxy: get("TRUST_PROXY", "") == "true", PlatformFeeBPS: fee, RateLimitPerMinute: rate,
		AndroidPackage: get("ANDROID_PACKAGE", "com.bullpay"), AppleAppID: get("APPLE_APP_ID", "TEAMID.com.bullpay.app"),
		AndroidSHA256: list("ANDROID_SHA256_FINGERPRINTS", ""),
		SMSWebhookURL: get("SMS_WEBHOOK_URL", ""), SMSWebhookToken: get("SMS_WEBHOOK_TOKEN", ""),
		FCMProjectID: get("FCM_PROJECT_ID", ""), FCMServiceAccountJSON: get("FCM_SERVICE_ACCOUNT_JSON", ""),
		GoogleCredentialsPath: get("GOOGLE_APPLICATION_CREDENTIALS", ""),
		APNSTeamID:            get("APNS_TEAM_ID", ""), APNSKeyID: get("APNS_KEY_ID", ""),
		APNSBundleID: get("APNS_BUNDLE_ID", "com.bullpay.app"), APNSPrivateKeyPEM: get("APNS_PRIVATE_KEY_PEM", ""),
		APNSSandbox:         get("APNS_SANDBOX", "true") == "true",
		MoMoBaseURL:         get("MTN_MOMO_BASE_URL", "https://sandbox.momodeveloper.mtn.com"),
		MoMoSubscriptionKey: get("MTN_MOMO_SUBSCRIPTION_KEY", ""), MoMoAPIUser: get("MTN_MOMO_API_USER", ""),
		MoMoAPIKey: get("MTN_MOMO_API_KEY", ""), MoMoEnvironment: get("MTN_MOMO_ENVIRONMENT", "sandbox"),
		DevMerchantKey:   get("DEV_MERCHANT_API_KEY", "bp_test_demo_key_change_me"),
		DevWebhookSecret: get("DEV_WEBHOOK_SECRET", "whsec_demo_secret_change_me"),
	}
	if c.Env != "development" && c.Env != "staging" && c.Env != "production" {
		return Config{}, errors.New("APP_ENV must be development, staging or production")
	}
	c.MailerSendKey, c.ResendKey = get("MAILERSEND_API_KEY", ""), get("RESEND_API_KEY", "")
	c.EmailFrom, c.EmailFromName = get("EMAIL_FROM", ""), strings.Trim(get("EMAIL_FROM_NAME", "BullPay"), `"`)
	// E-mail does not prove ownership of the phone number: off in production
	// unless explicitly asked for.
	c.EmailLogin = c.EmailConfigured() && get("EMAIL_LOGIN", strconv.FormatBool(c.SandboxPayments())) == "true"
	c.PublicAPIURL = strings.TrimRight(get("PUBLIC_API_BASE_URL", get("RENDER_EXTERNAL_URL", "http://localhost:"+c.Port)), "/")
	c.SupabaseURL = strings.TrimRight(get("SUPABASE_URL", ""), "/")
	c.SupabaseKey, c.SupabaseBucket = get("SUPABASE_SERVICE_ROLE_KEY", ""), get("SUPABASE_BUCKET", "bullpay-media")
	if c.Production() {
		var missing []string
		if len(c.AppSecret) < 32 {
			missing = append(missing, "APP_SECRET (32 characters or more)")
		}
		if c.DatabaseURL == "" {
			missing = append(missing, "DATABASE_URL")
		}
		if c.SMSWebhookURL == "" && !c.EmailLogin {
			missing = append(missing, "SMS_WEBHOOK_URL (or e-mail sign-in: EMAIL_FROM and MAILERSEND_API_KEY)")
		}
		momoSandbox := c.MoMoEnvironment == "sandbox" || strings.Contains(c.MoMoBaseURL, "sandbox")
		if c.Env == "production" && c.MoMoAPIKey != "" && momoSandbox {
			missing = append(missing, "MTN MoMo production settings (sandbox credentials would fake successes)")
		}
		if len(missing) > 0 {
			return Config{}, errors.New("production requires " + strings.Join(missing, ", "))
		}
	} else if c.AppSecret == "" {
		c.AppSecret = "development-only-secret-not-for-production"
	}
	return c, nil
}
