package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	Addr     string `mapstructure:"addr"`
	WorkDir  string `mapstructure:"work_dir"`
	LogLevel string `mapstructure:"log_level"`
	// Secret signs visitor access cookies; random per process when empty.
	Secret        string `mapstructure:"secret"`
	SecureCookies bool   `mapstructure:"secure_cookies"`
	// TrustedProxies are reverse proxies (IPs/CIDRs) whose X-Forwarded-For is believed, e.g. "127.0.0.1".
	TrustedProxies []string `mapstructure:"trusted_proxies"`
	// AdminHost, when set, serves the admin SPA and API only on this Host (e.g. admin.example.com),
	// keeping the admin token out of reach of scripts on public pages.
	AdminHost string   `mapstructure:"admin_host"`
	DB        DBConfig `mapstructure:"db"`
}

type DBConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Name     string `mapstructure:"name"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	Timezone string `mapstructure:"timezone"`
	ReadOnly bool   `mapstructure:"read_only"`
	// TLS: false, true (verify server certificate), skip-verify (encrypt without verification)
	TLS          string        `mapstructure:"tls"`
	MaxOpen      int           `mapstructure:"max_open"`
	MaxIdle      int           `mapstructure:"max_idle"`
	ConnLifetime time.Duration `mapstructure:"conn_lifetime"`
}

// Load reads defaults, then an optional TOML file (HALO_CONFIG or ./config.toml), then HALO_* env vars.
func Load() (*Config, error) {
	// A parent env var such as HALO_DB would make viper shadow every db.* key.
	for _, parent := range []string{"HALO_DB"} {
		if _, ok := os.LookupEnv(parent); ok {
			return nil, fmt.Errorf("env %s is not a config key; use %s_HOST, %s_PASSWORD, ...", parent, parent, parent)
		}
	}
	v := viper.New()
	for key, def := range defaults {
		v.SetDefault(key, def)
		if err := v.BindEnv(key, "HALO_"+strings.ToUpper(strings.ReplaceAll(key, ".", "_"))); err != nil {
			return nil, err
		}
	}

	if path := os.Getenv("HALO_CONFIG"); path != "" {
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
	} else {
		v.SetConfigName("config")
		v.SetConfigType("toml")
		v.AddConfigPath(".")
		if err := v.ReadInConfig(); err != nil {
			var notFound viper.ConfigFileNotFoundError
			if !errors.As(err, &notFound) {
				return nil, fmt.Errorf("read config: %w", err)
			}
		}
	}

	var c Config
	if err := v.Unmarshal(&c); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	dir, err := expandHome(c.WorkDir)
	if err != nil {
		return nil, err
	}
	c.WorkDir = dir
	return &c, c.validate()
}

var defaults = map[string]any{
	"addr":             "127.0.0.1:8091",
	"work_dir":         "~/.halo",
	"log_level":        "info",
	"secret":           "",
	"secure_cookies":   false,
	"trusted_proxies":  []string{"127.0.0.1", "::1"},
	"admin_host":       "",
	"db.host":          "127.0.0.1",
	"db.port":          3306,
	"db.name":          "halodb",
	"db.user":          "root",
	"db.password":      "",
	"db.timezone":      "Asia/Shanghai",
	"db.read_only":     true,
	"db.tls":           "false",
	"db.max_open":      4,
	"db.max_idle":      2,
	"db.conn_lifetime": 5 * time.Minute,
}

func (c *Config) validate() error {
	if c.DB.Password == "" {
		return errors.New("db password is required (HALO_DB_PASSWORD or db.password)")
	}
	if _, err := time.LoadLocation(c.DB.Timezone); err != nil {
		return fmt.Errorf("invalid db timezone %q: %w", c.DB.Timezone, err)
	}
	if c.DB.MaxOpen < 1 || c.DB.MaxIdle < 0 || c.DB.MaxIdle > c.DB.MaxOpen {
		return fmt.Errorf("invalid db pool: max_open=%d max_idle=%d", c.DB.MaxOpen, c.DB.MaxIdle)
	}
	return nil
}

func (c *Config) UploadDir() string { return filepath.Join(c.WorkDir, "upload") }

func expandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return filepath.Abs(p)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, strings.TrimPrefix(p, "~")), nil
}
