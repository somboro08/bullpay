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
	// DevMerchantKey / DevWebhookSecret allow testing immediately without manual DB seeding.
	DevMerchantID    string
	DevMerchantName  string
	DevMerchantKey   string
	DevWebhookSecret string
	FCMProjectID     string
	FCMBearerToken   string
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
		Port:               getenv("PORT", "8080"),
		PublicWebBaseURL:   strings.TrimRight(getenv("PUBLIC_WEB_BASE_URL", "http://localhost:3000"), "/"),
		DeepLinkScheme:     getenv("DEEP_LINK_SCHEME", "bullpay"),
		AndroidPackage:     getenv("ANDROID_PACKAGE", "com.bullpay"),
		AndroidSHA256List:  shaList,
		AppleAppID:         getenv("APPLE_APP_ID", "TEAMID.com.bullpay.app"),
		DatabaseURL:        strings.TrimSpace(os.Getenv("DATABASE_URL")),
		MigrationsDir:      getenv("MIGRATIONS_DIR", "migrations"),
		RedisURL:           strings.TrimSpace(os.Getenv("REDIS_URL")),
		AdminAPIKey:        getenv("ADMIN_API_KEY", "bp_admin_demo_key_change_me"),
		PlatformFeeBPS:     int64(getenvInt("PLATFORM_FEE_BPS", 0)),
		RateLimitPerMinute: getenvInt("RATE_LIMIT_PER_MINUTE", 120),
		ExpirySweepSeconds: getenvInt("EXPIRY_SWEEP_INTERVAL_SECONDS", 5),
		DevMerchantID:      getenv("DEV_MERCHANT_ID", "mrc_demo_01"),
		DevMerchantName:    getenv("DEV_MERCHANT_NAME", "Boutique Soleil"),
		DevMerchantKey:     getenv("DEV_MERCHANT_API_KEY", "bp_test_demo_key_change_me"),
		DevWebhookSecret:   getenv("DEV_WEBHOOK_SECRET", "whsec_demo_secret_change_me"),
		FCMProjectID:       os.Getenv("FCM_PROJECT_ID"),
		FCMBearerToken:     os.Getenv("FCM_BEARER_TOKEN"),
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
