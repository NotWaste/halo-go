package config

import (
	"testing"
	"time"
)

func TestLoadEnvOverrides(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HALO_DB_PASSWORD", "secret")
	t.Setenv("HALO_DB_PORT", "3310")
	t.Setenv("HALO_DB_CONN_LIFETIME", "90s")
	t.Setenv("HALO_WORK_DIR", "/srv/halo")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DB.Password != "secret" || c.DB.Port != 3310 || c.DB.ConnLifetime != 90*time.Second ||
		c.WorkDir != "/srv/halo" || !c.DB.ReadOnly || c.DB.MaxOpen != 4 {
		t.Fatalf("unexpected config: %+v", c)
	}
}

func TestLoadRejectsParentEnvAndBadPool(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HALO_DB_PASSWORD", "secret")
	t.Setenv("HALO_DB", "halodb")
	if _, err := Load(); err == nil {
		t.Fatal("want error for HALO_DB")
	}
	t.Setenv("HALO_DB", "")
	if _, err := Load(); err == nil {
		t.Fatal("want error for empty HALO_DB too")
	}
}

func TestLoadRejectsUnboundedPool(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HALO_DB_PASSWORD", "secret")
	t.Setenv("HALO_DB_MAX_OPEN", "0")
	if _, err := Load(); err == nil {
		t.Fatal("want error for max_open=0")
	}
}

func TestTrustedProxiesFromEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HALO_DB_PASSWORD", "secret")
	t.Setenv("HALO_TRUSTED_PROXIES", "127.0.0.1,10.0.0.0/8")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TrustedProxies) != 2 || c.TrustedProxies[1] != "10.0.0.0/8" {
		t.Fatalf("trusted proxies = %q", c.TrustedProxies)
	}
}
