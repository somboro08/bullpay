package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port                 string
	PublicWebBaseURL     string
	DeepLinkScheme       string
	AndroidPackage       string
	AndroidSHA256List    []string
	AppleAppID           string
	DatabaseURL          string
	MigrationsDir        string
	RedisURL             string
	AdminAPIKey          string
	PlatformFeeBPS       int64
	RateLimitPerMinute   int
	ExpirySweepSeconds   int
	RequireHardwareProof bool
	// DevMerchantKey / DevWebhookSecret allow testing immediately without manual DB seeding.
	DevMerchantID    string
	DevMerchantName  string
	DevMerchantKey   string
	DevWebhookSecret string
	// Push: FCM HTTP v1 (service account OAuth2 or static bearer token) + APNs HTTP/2 (iOS).
	FCMProjectID          string
	FCMBearerToken        string
	FCMServiceAccountJSON string
	GoogleCredentialsPath string
	APNSTeamID            string
	APNSKeyID             string
	APNSBundleID          string
	APNSPrivateKeyPEM     string
	APNSPrivateKeyPath    string
	APNSSandbox           bool
	// Settlement rail credentials (optional; defaults to DryRunProvider when unset).
	MTNMoMoBaseURL         string
	MTNMoMoSubscriptionKey string
	MTNMoMoBearerToken     string
	MTNMoMoEnvironment     string
	MoovMoneyBaseURL       string
	MoovMoneyAPIKey        string
	WaveBaseURL            string
	WaveAPIKey             string
}

func Load() Config {
	shaList := []string{"00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00"}
	if raw := strings.TrimSpace(os.Getenv("ANDROID_SHA256_FINGERPRINTS")); raw != "" {
		shaList = strings.Split(raw, ",")
		for i := range shaList {
			shaList[i] = strings.TrimSpace(shaList[i])
		}
	}

	return Config{
		Port:                   getenv("PORT", "8080"),
		PublicWebBaseURL:       strings.TrimRight(getenv("PUBLIC_WEB_BASE_URL", "http://localhost:3000"), "/"),
		DeepLinkScheme:         getenv("DEEP_LINK_SCHEME", "bullpay"),
		AndroidPackage:         getenv("ANDROID_PACKAGE", "com.bullpay"),
		AndroidSHA256List:      shaList,
		AppleAppID:             getenv("APPLE_APP_ID", "TEAMID.com.bullpay.app"),
		DatabaseURL:            strings.TrimSpace(os.Getenv("DATABASE_URL")),
		MigrationsDir:          getenv("MIGRATIONS_DIR", "migrations"),
		RedisURL:               strings.TrimSpace(os.Getenv("REDIS_URL")),
		AdminAPIKey:            getenv("ADMIN_API_KEY", "bp_admin_demo_key_change_me"),
		PlatformFeeBPS:         int64(getenvInt("PLATFORM_FEE_BPS", 0)),
		RateLimitPerMinute:     getenvInt("RATE_LIMIT_PER_MINUTE", 120),
		ExpirySweepSeconds:     getenvInt("EXPIRY_SWEEP_INTERVAL_SECONDS", 5),
		RequireHardwareProof:   getenvBool("REQUIRE_HARDWARE_PROOF", false),
		DevMerchantID:          getenv("DEV_MERCHANT_ID", "mrc_demo_01"),
		DevMerchantName:        getenv("DEV_MERCHANT_NAME", "Boutique Soleil"),
		DevMerchantKey:         getenv("DEV_MERCHANT_API_KEY", "bp_test_demo_key_change_me"),
		DevWebhookSecret:       getenv("DEV_WEBHOOK_SECRET", "whsec_demo_secret_change_me"),
		FCMProjectID:           strings.TrimSpace(os.Getenv("FCM_PROJECT_ID")),
		FCMBearerToken:         strings.TrimSpace(os.Getenv("FCM_BEARER_TOKEN")),
		FCMServiceAccountJSON:  strings.TrimSpace(os.Getenv("FCM_SERVICE_ACCOUNT_JSON")),
		GoogleCredentialsPath:  strings.TrimSpace(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")),
		APNSTeamID:             strings.TrimSpace(os.Getenv("APNS_TEAM_ID")),
		APNSKeyID:              strings.TrimSpace(os.Getenv("APNS_KEY_ID")),
		APNSBundleID:           getenv("APNS_BUNDLE_ID", "com.bullpay.app"),
		APNSPrivateKeyPEM:      strings.TrimSpace(os.Getenv("APNS_PRIVATE_KEY_PEM")),
		APNSPrivateKeyPath:     strings.TrimSpace(os.Getenv("APNS_PRIVATE_KEY_PATH")),
		APNSSandbox:            getenvBool("APNS_SANDBOX", true),
		MTNMoMoBaseURL:         strings.TrimSpace(os.Getenv("MTN_MOMO_BASE_URL")),
		MTNMoMoSubscriptionKey: strings.TrimSpace(os.Getenv("MTN_MOMO_SUBSCRIPTION_KEY")),
		MTNMoMoBearerToken:     strings.TrimSpace(os.Getenv("MTN_MOMO_BEARER_TOKEN")),
		MTNMoMoEnvironment:     getenv("MTN_MOMO_ENVIRONMENT", "sandbox"),
		MoovMoneyBaseURL:       strings.TrimSpace(os.Getenv("MOOV_MONEY_BASE_URL")),
		MoovMoneyAPIKey:        strings.TrimSpace(os.Getenv("MOOV_MONEY_API_KEY")),
		WaveBaseURL:            strings.TrimSpace(os.Getenv("WAVE_BASE_URL")),
		WaveAPIKey:             strings.TrimSpace(os.Getenv("WAVE_API_KEY")),
	}
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getenvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
