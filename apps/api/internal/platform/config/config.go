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

	DevMerchantKey, DevWebhookSecret string
}

// Production reports whether unsafe development shortcuts must be disabled.
func (c Config) Production() bool { return c.Env == "production" }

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
	if c.Env != "development" && c.Env != "production" {
		return Config{}, errors.New("APP_ENV must be development or production")
	}
	if c.Production() {
		var missing []string
		if len(c.AppSecret) < 32 {
			missing = append(missing, "APP_SECRET (32 characters or more)")
		}
		if c.DatabaseURL == "" {
			missing = append(missing, "DATABASE_URL")
		}
		if c.SMSWebhookURL == "" {
			missing = append(missing, "SMS_WEBHOOK_URL")
		}
		momoSandbox := c.MoMoEnvironment == "sandbox" || strings.Contains(c.MoMoBaseURL, "sandbox")
		if c.MoMoAPIKey != "" && momoSandbox {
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
