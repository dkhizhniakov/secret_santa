package config

import (
	"encoding/base64"
	"log"
	"os"
	"strings"
)

type Config struct {
	Env         string
	Port        string
	DBHost      string
	DBPort      string
	DBUser      string
	DBPassword  string
	DBName      string
	JWTSecret   string
	CorsOrigins []string
	BaseURL     string // Frontend URL для редиректов после авторизации
	ServerURL   string // Backend URL для OAuth callbacks

	// Google OAuth
	GoogleClientID     string
	GoogleClientSecret string

	// Telegram Login
	TelegramBotToken string

	// Yandex OAuth
	YandexClientID     string
	YandexClientSecret string

	// AWS S3 для хранения файлов
	AWSAccessKey string
	AWSSecretKey string
	AWSRegion    string
	S3Bucket     string

	// Шифрование сообщений в БД (32 байта)
	EncryptionKey []byte

	// VK ID application (client_id) for token verification
	VKClientID string
}

const (
	devJWTSecret     = "dev-secret-change-in-production"
	devEncryptionKey = "ZGV2LWVuY3J5cHRpb24ta2V5LTMyLWJ5dGVzLTAwMDA="
	defaultVKClient  = "54396280"
)

// validateProduction aborts startup when insecure defaults are used in production.
// It never prints secret values.
func validateProduction(jwtSecret, encKeyRaw string) {
	if jwtSecret == "" || jwtSecret == devJWTSecret {
		log.Fatal("FATAL: JWT_SECRET must be set to a non-default value when ENV=production")
	}
	if len(jwtSecret) < 32 {
		log.Fatal("FATAL: JWT_SECRET must be at least 32 bytes long when ENV=production")
	}
	if encKeyRaw == "" || encKeyRaw == devEncryptionKey {
		log.Fatal("FATAL: ENCRYPTION_KEY must be set to a non-default value when ENV=production")
	}
}

func Load() *Config {
	corsOrigins := os.Getenv("CORS_ORIGINS")
	if corsOrigins == "" {
		corsOrigins = "http://localhost:3000"
	}

	baseURL := os.Getenv("BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:3000"
	}

	serverURL := os.Getenv("SERVER_URL")
	if serverURL == "" {
		serverURL = "http://localhost:8080"
	}

	env := getEnv("ENV", "development")
	if env == "production" {
		validateProduction(os.Getenv("JWT_SECRET"), os.Getenv("ENCRYPTION_KEY"))
	}

	return &Config{
		Env:         env,
		Port:        getEnv("PORT", "8080"),
		DBHost:      getEnv("DB_HOST", "localhost"),
		DBPort:      getEnv("DB_PORT", "5432"),
		DBUser:      getEnv("DB_USER", "postgres"),
		DBPassword:  getEnv("DB_PASSWORD", "postgres"),
		DBName:      getEnv("DB_NAME", "secret_santa"),
		JWTSecret:   getEnv("JWT_SECRET", devJWTSecret),
		CorsOrigins: splitOrigins(corsOrigins),
		BaseURL:     baseURL,
		ServerURL:   serverURL,

		// Google OAuth
		GoogleClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),

		// Telegram Login
		TelegramBotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),

		// Yandex OAuth
		YandexClientID:     os.Getenv("YANDEX_CLIENT_ID"),
		YandexClientSecret: os.Getenv("YANDEX_CLIENT_SECRET"),

		// AWS S3
		AWSAccessKey: os.Getenv("AWS_ACCESS_KEY_ID"),
		AWSSecretKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
		AWSRegion:    getEnv("AWS_REGION", "eu-south-2"),
		S3Bucket:     os.Getenv("S3_BUCKET"),

		// Шифрование (base64 строка, которая декодируется в 32 байта)
		VKClientID: getEnv("VK_CLIENT_ID", defaultVKClient),

		EncryptionKey: decodeEncryptionKey(getEnv("ENCRYPTION_KEY", devEncryptionKey)),
	}
}

func splitOrigins(s string) []string {
	var out []string
	for _, o := range strings.Split(s, ",") {
		o = strings.TrimSpace(o)
		if o != "" {
			out = append(out, o)
		}
	}
	return out
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// decodeEncryptionKey декодирует base64 строку в 32 байта
func decodeEncryptionKey(base64Key string) []byte {
	key, err := base64.StdEncoding.DecodeString(base64Key)
	if err != nil {
		log.Printf("Warning: ENCRYPTION_KEY is not valid base64, using raw bytes")
		// Если не base64, используем как есть (возможно это просто 32-символьная строка)
		key = []byte(base64Key)
	}

	if len(key) != 32 {
		log.Fatalf("Encryption key must be exactly 32 bytes, got %d bytes. Generate with: openssl rand -base64 32", len(key))
	}

	return key
}
