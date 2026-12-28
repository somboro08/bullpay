package config

import "testing"

func TestProductionRefusesUnsafeSettings(t *testing.T) {
	env := map[string]string{} // no APP_ENV means production
	get := func(k string) string { return env[k] }
	if _, err := Load(get); err == nil {
		t.Fatal("production started without secrets")
	}
	env["APP_SECRET"] = "0123456789012345678901234567890123"
	env["DATABASE_URL"] = "postgres://db"
	env["SMS_WEBHOOK_URL"] = "https://sms.example"
	c, err := Load(get)
	if err != nil || c.AdminAPIKey != "" {
		t.Fatalf("%v: administration must stay disabled without a key", err)
	}
}
