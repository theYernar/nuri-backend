package config

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	AppEnv              string        `env:"APP_ENV" envDefault:"dev"`
	Addr                string        `env:"ADDR" envDefault:":8080"`
	PublicBaseURL       string        `env:"PUBLIC_BASE_URL,required"`
	DatabaseURL         string        `env:"DATABASE_URL,required"`
	AutoMigrate         bool          `env:"AUTO_MIGRATE" envDefault:"true"`
	MediaDir            string        `env:"MEDIA_DIR" envDefault:"./data/media"`
	MediaSigningKey     string        `env:"MEDIA_SIGNING_KEY,required"`
	MediaEncryptionKey  string        `env:"MEDIA_ENCRYPTION_KEY"`
	MediaURLTTL         time.Duration `env:"MEDIA_URL_TTL" envDefault:"30m"`
	MaxUploadBytes      int64         `env:"MAX_UPLOAD_BYTES" envDefault:"8388808"`
	FirebaseCredentials string        `env:"FIREBASE_CREDENTIALS"`
	TrustProxy          bool          `env:"TRUST_PROXY" envDefault:"true"`
	LogLevel            string        `env:"LOG_LEVEL" envDefault:"info"`
	InactiveUserDays    int           `env:"INACTIVE_USER_DAYS" envDefault:"90"`
	SupportEmail        string        `env:"SUPPORT_EMAIL" envDefault:"support@maven.org.kz"`
	PairRequestTTL      time.Duration `env:"PAIR_REQUEST_TTL" envDefault:"24h"`
	PushWorkers         int           `env:"PUSH_WORKERS" envDefault:"4"`
	PushQueueSize       int           `env:"PUSH_QUEUE_SIZE" envDefault:"1024"`
	ShutdownTimeout     time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"15s"`
}

func (c Config) IsProd() bool {
	envName := strings.ToLower(strings.TrimSpace(c.AppEnv))
	return envName == "prod" || envName == "production"
}

func Load() (Config, error) {
	loadDotEnv(".env")

	var cfg Config
	if err := env.Parse(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse env: %w", err)
	}
	cfg.PublicBaseURL = strings.TrimRight(cfg.PublicBaseURL, "/")
	if len(cfg.MediaSigningKey) < 16 {
		return Config{}, fmt.Errorf("MEDIA_SIGNING_KEY must be at least 16 characters")
	}
	if cfg.MediaURLTTL <= 0 {
		return Config{}, fmt.Errorf("MEDIA_URL_TTL must be positive")
	}
	if cfg.IsProd() {
		if !strings.HasPrefix(strings.ToLower(cfg.PublicBaseURL), "https://") {
			return Config{}, fmt.Errorf("PUBLIC_BASE_URL must use https:// when APP_ENV=prod")
		}
		if len(cfg.MediaSigningKey) < 32 || strings.Contains(strings.ToLower(cfg.MediaSigningKey), "dev_") || strings.Contains(strings.ToLower(cfg.MediaSigningKey), "change_in_prod") {
			return Config{}, fmt.Errorf("MEDIA_SIGNING_KEY must be a strong >=32-char secret when APP_ENV=prod")
		}
		if strings.TrimSpace(cfg.MediaEncryptionKey) == "" {
			return Config{}, fmt.Errorf("MEDIA_ENCRYPTION_KEY is required when APP_ENV=prod")
		}
	}
	return cfg, nil
}

// loadDotEnv loads KEY=VALUE pairs from a local .env file if it exists,
// without overriding variables already set in the environment.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			if _, exists := os.LookupEnv(k); !exists {
				_ = os.Setenv(k, v)
			}
		}
	}
}
