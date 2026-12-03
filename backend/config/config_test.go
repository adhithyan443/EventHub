package config

import (
	"testing"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setRequiredTestEnv(t *testing.T) {
	t.Helper()
	required := map[string]string{
		"DATABASE_URL":            "postgres://user:pass@localhost:5432/eventhub",
		"JWT_SECRET":              "test-jwt-secret",
		"ENCRYPTION_KEY":          "test-encryption-key",
		"SMTP_HOST":               "localhost",
		"SMTP_PORT":               "587",
		"SMTP_USERNAME":           "user",
		"SMTP_PASSWORD":           "pass",
		"SMTP_FROM":               "noreply@example.com",
		"GOOGLE_CLIENT_ID":        "gid",
		"GOOGLE_CLIENT_SECRET":    "gsecret",
		"GOOGLE_REDIRECT_URL":     "http://localhost/callback",
		"AWS_ACCESS_KEY_ID":       "key",
		"AWS_SECRET_ACCESS_KEY":   "secret",
		"AWS_REGION":              "ap-south-1",
		"AWS_S3_BUCKET":           "bucket",
		"RAZORPAY_KEY_ID":         "rzp_test",
		"RAZORPAY_KEY_SECRET":     "rzp_secret",
		"RAZORPAY_WEBHOOK_SECRET": "rzp_webhook",
		"QR_SECRET":               "qr_secret",
	}
	for k, v := range required {
		t.Setenv(k, v)
	}
}

func TestLoad_AppTimezone(t *testing.T) {
	t.Run("defaults to Asia/Kolkata when unset", func(t *testing.T) {
		setRequiredTestEnv(t)
		t.Setenv("APP_TIMEZONE", "")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, domain.DefaultAppTimezone, cfg.AppTimezone)
		require.NotNil(t, cfg.AppLocation)
		assert.Equal(t, domain.DefaultAppTimezone, cfg.AppLocation.String())
	})

	t.Run("accepts configured valid IANA timezone", func(t *testing.T) {
		setRequiredTestEnv(t)
		t.Setenv("APP_TIMEZONE", "UTC")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "UTC", cfg.AppTimezone)
		require.NotNil(t, cfg.AppLocation)
		assert.Equal(t, "UTC", cfg.AppLocation.String())
	})

	t.Run("rejects invalid APP_TIMEZONE", func(t *testing.T) {
		setRequiredTestEnv(t)
		t.Setenv("APP_TIMEZONE", "Mars/Olympus_Mons")

		_, err := Load()
		require.ErrorIs(t, err, domain.ErrInvalidAppTimezone)
	})
}
