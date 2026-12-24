// Package config reads configuration from environment variables only.
// Secrets (KASPI_API_TOKEN, DATABASE_URL, ADMIN_BOOTSTRAP_TOKEN) are never read from files or the database.
package config

import (
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// DB holds PostgreSQL connection settings.
type DB struct {
	URL              string        `env:"DATABASE_URL,required"`
	MaxConns         int32         `env:"DB_MAX_CONNS" envDefault:"20"`
	MinConns         int32         `env:"DB_MIN_CONNS" envDefault:"2"`
	StatementTimeout time.Duration `env:"DB_STATEMENT_TIMEOUT" envDefault:"30s"`
	ConnectTimeout   time.Duration `env:"DB_CONNECT_TIMEOUT" envDefault:"10s"`
}

// HTTP holds API server settings.
type HTTP struct {
	Addr            string        `env:"HTTP_ADDR" envDefault:":8088"`
	ReadTimeout     time.Duration `env:"HTTP_READ_TIMEOUT" envDefault:"15s"`
	WriteTimeout    time.Duration `env:"HTTP_WRITE_TIMEOUT" envDefault:"30s"`
	ShutdownTimeout time.Duration `env:"HTTP_SHUTDOWN_TIMEOUT" envDefault:"20s"`
	// PublicRead: catalog read endpoints without a token; false requires catalog:read.
	PublicRead  bool  `env:"API_PUBLIC_READ" envDefault:"true"`
	MaxUploadMB int64 `env:"API_MAX_UPLOAD_MB" envDefault:"64"`
	// Administrator sessions: absolute lifetime and the allowed time without requests.
	SessionTTL  time.Duration `env:"ADMIN_SESSION_TTL" envDefault:"12h"`
	SessionIdle time.Duration `env:"ADMIN_SESSION_IDLE" envDefault:"2h"`
}

// Kaspi holds settings of the read-only Kaspi classification API client.
type Kaspi struct {
	BaseURL     string  `env:"KASPI_API_BASE_URL" envDefault:"https://kaspi.kz"`
	Token       string  `env:"KASPI_API_TOKEN"`
	Mode        string  `env:"KASPI_MODE" envDefault:"auto"` // auto | api | fixtures
	FixturesDir string  `env:"KASPI_FIXTURES_DIR" envDefault:"data/raw/kaspi/fixtures"`
	RPS         float64 `env:"KASPI_RPS" envDefault:"1"`
	Concurrency int     `env:"KASPI_CONCURRENCY" envDefault:"1"`
	MaxRetries  int     `env:"KASPI_MAX_RETRIES" envDefault:"5"`
}

// Import holds import engine settings.
type Import struct {
	BatchSize int `env:"IMPORT_BATCH_SIZE" envDefault:"1000"`
}

// Translate configures machine translation (kk/en drafts for operator review). The key lives only in the environment.
type Translate struct {
	Provider string `env:"TRANSLATE_PROVIDER"` // google_v2 | none (default: none)
	APIKey   string `env:"GOOGLE_TRANSLATE_API_KEY"`
	BaseURL  string `env:"GOOGLE_TRANSLATE_BASE_URL"`
}

// String masks the API key.
func (t Translate) String() string {
	k := "<empty>"
	if t.APIKey != "" {
		k = "***"
	}
	return fmt.Sprintf("Translate{Provider:%s APIKey:%s}", t.Provider, k)
}

// Config is the full application configuration.
type Config struct {
	Env                 string `env:"APP_ENV" envDefault:"development"`
	LogLevel            string `env:"LOG_LEVEL" envDefault:"info"`
	AdminBootstrapToken string `env:"ADMIN_BOOTSTRAP_TOKEN"`
	DB                  DB
	HTTP                HTTP
	Kaspi               Kaspi
	Import              Import
	Translate           Translate
}

// Load parses the environment and validates values.
func Load() (Config, error) {
	var c Config
	if err := env.Parse(&c); err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	return c, c.Validate()
}

// Validate checks value ranges and enumerations.
func (c Config) Validate() error {
	switch c.Kaspi.Mode {
	case "auto", "api", "fixtures":
	default:
		return fmt.Errorf("config: KASPI_MODE must be auto|api|fixtures, got %q", c.Kaspi.Mode)
	}
	if c.Kaspi.Mode == "api" && c.Kaspi.Token == "" {
		return fmt.Errorf("config: KASPI_MODE=api requires KASPI_API_TOKEN")
	}
	if c.Kaspi.RPS <= 0 || c.Kaspi.Concurrency < 1 {
		return fmt.Errorf("config: KASPI_RPS must be > 0 and KASPI_CONCURRENCY >= 1")
	}
	if c.DB.MaxConns < 1 || c.DB.MinConns < 0 || c.DB.MinConns > c.DB.MaxConns {
		return fmt.Errorf("config: invalid DB_MIN_CONNS/DB_MAX_CONNS")
	}
	if c.HTTP.SessionIdle < time.Minute || c.HTTP.SessionTTL < c.HTTP.SessionIdle || c.HTTP.SessionTTL > 30*24*time.Hour {
		return fmt.Errorf("config: ADMIN_SESSION_IDLE must be >= 1m and <= ADMIN_SESSION_TTL (<= 720h)")
	}
	if c.Import.BatchSize < 1 || c.Import.BatchSize > 100000 {
		return fmt.Errorf("config: IMPORT_BATCH_SIZE must be in 1..100000")
	}
	return nil
}

// KaspiUsesAPI reports whether the real Kaspi API is used (token present) or fixtures.
func (k Kaspi) KaspiUsesAPI() bool {
	switch k.Mode {
	case "api":
		return true
	case "fixtures":
		return false
	default:
		return k.Token != ""
	}
}

// String hides secrets when the config is logged.
func (k Kaspi) String() string {
	t := "<empty>"
	if k.Token != "" {
		t = "<set>"
	}
	return fmt.Sprintf("Kaspi{BaseURL:%s Mode:%s Token:%s RPS:%g}", k.BaseURL, k.Mode, t, k.RPS)
}
