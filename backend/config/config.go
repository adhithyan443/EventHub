package config

import (
	"fmt"
	"os"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
)

type Config struct {
	ServerPort  string
	AppEnv      string
	AppTimezone string
	AppLocation *time.Location
	DatabaseURL string
	JWTSecret   string
	FrontendURL string

	SMTPHost     string
	SMTPPort     string
	SMTPUsername string
	SMTPPassword string
	SMTPFrom     string

	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string

	EncryptionKey string

	AWSAccessKeyID     string
	AWSSecretAccessKey string
	AWSRegion          string
	AWSS3Bucket        string

	QRSecret string

	RazorpayKeyID         string
	RazorpayKeySecret     string
	RazorpayWebhookSecret string

	ReceiptIssuerName string
}

func Load() (Config, error) {
	databaseURL, err := requiredEnv("DATABASE_URL")
	if err != nil {
		return Config{}, err
	}

	jwtSecret, err := requiredEnv("JWT_SECRET")
	if err != nil {
		return Config{}, err
	}

	encryptionKey, err := requiredEnv("ENCRYPTION_KEY")
	if err != nil {
		return Config{}, err
	}

	smtpHost, err := requiredEnv("SMTP_HOST")
	if err != nil {
		return Config{}, err
	}

	smtpPort, err := requiredEnv("SMTP_PORT")
	if err != nil {
		return Config{}, err
	}

	smtpUsername, err := requiredEnv("SMTP_USERNAME")
	if err != nil {
		return Config{}, err
	}

	smtpPassword, err := requiredEnv("SMTP_PASSWORD")
	if err != nil {
		return Config{}, err
	}

	smtpFrom, err := requiredEnv("SMTP_FROM")
	if err != nil {
		return Config{}, err
	}

	googleClientID, err := requiredEnv("GOOGLE_CLIENT_ID")
	if err != nil {
		return Config{}, err
	}

	googleClientSecret, err := requiredEnv("GOOGLE_CLIENT_SECRET")
	if err != nil {
		return Config{}, err
	}

	googleRedirectURL, err := requiredEnv("GOOGLE_REDIRECT_URL")
	if err != nil {
		return Config{}, err
	}

	awsAccessKeyID, err := requiredEnv("AWS_ACCESS_KEY_ID")
	if err != nil {
		return Config{}, err
	}
	awsSecretAccessKey, err := requiredEnv("AWS_SECRET_ACCESS_KEY")
	if err != nil {
		return Config{}, err
	}
	awsRegion, err := requiredEnv("AWS_REGION")
	if err != nil {
		return Config{}, err
	}
	awsS3Bucket, err := requiredEnv("AWS_S3_BUCKET")
	if err != nil {
		return Config{}, err
	}

	razorpayKeyID, err := requiredEnv("RAZORPAY_KEY_ID")
	if err != nil {
		return Config{}, err
	}

	razorpayKeySecret, err := requiredEnv("RAZORPAY_KEY_SECRET")
	if err != nil {
		return Config{}, err
	}
	razorpayWebhookSecret, err := requiredEnv("RAZORPAY_WEBHOOK_SECRET")
	if err != nil {
		return Config{}, err
	}

	qrSecret, err := requiredEnv("QR_SECRET")
	if err != nil {
		return Config{}, err
	}

	appTimezone := getEnv("APP_TIMEZONE", domain.DefaultAppTimezone)
	appLocation, err := domain.LoadEventLocation(appTimezone)
	if err != nil {
		return Config{}, err
	}

	return Config{
		ServerPort:  getEnv("SERVER_PORT", "8080"),
		AppEnv:      getEnv("APP_ENV", "development"),
		AppTimezone: appTimezone,
		AppLocation: appLocation,
		DatabaseURL: databaseURL,
		JWTSecret:   jwtSecret,
		FrontendURL: getEnv("FRONTEND_URL", "http://localhost:5173"),

		SMTPHost:     smtpHost,
		SMTPPort:     smtpPort,
		SMTPUsername: smtpUsername,
		SMTPPassword: smtpPassword,
		SMTPFrom:     smtpFrom,

		GoogleClientID:     googleClientID,
		GoogleClientSecret: googleClientSecret,
		GoogleRedirectURL:  googleRedirectURL,

		EncryptionKey: encryptionKey,

		AWSAccessKeyID:     awsAccessKeyID,
		AWSSecretAccessKey: awsSecretAccessKey,
		AWSRegion:          awsRegion,
		AWSS3Bucket:        awsS3Bucket,

		QRSecret: qrSecret,

		RazorpayKeyID:         razorpayKeyID,
		RazorpayKeySecret:     razorpayKeySecret,
		RazorpayWebhookSecret: razorpayWebhookSecret,

		ReceiptIssuerName: getEnv("RECEIPT_ISSUER_NAME", "EventHub Bookings"),
	}, nil
}

func getEnv(key, fallback string) string {
	value := os.Getenv(key)

	if value == "" {
		return fallback
	}

	return value
}

func requiredEnv(key string) (string, error) {
	value := os.Getenv(key)
	if value == "" {
		return "", fmt.Errorf("required environment variable %s is missing", key)
	}

	return value, nil
}
