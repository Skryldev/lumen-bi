package config

import (
	"encoding/base64"
	"os"
	"testing"
)

func prodEnv(t *testing.T) {
	t.Helper()
	jwt := base64.StdEncoding.EncodeToString(make([]byte, 32))
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_JWT_SECRET", jwt)
}

func withEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for k := range kv {
		t.Setenv(k, kv[k])
	}
}

func TestLoadMasterKeyRequiredInProd(t *testing.T) {
	prodEnv(t)
	_ = os.Unsetenv("APP_MASTER_KEY") //nolint:errcheck
	if _, err := Load(); err == nil {
		t.Fatal("expected error when APP_MASTER_KEY missing in production")
	}
}

func TestLoadMasterKeyInvalidBase64(t *testing.T) {
	prodEnv(t)
	t.Setenv("APP_MASTER_KEY", "!!!not-base64!!!")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for non-base64 master key")
	}
}

func TestLoadMasterKeyWrongLength(t *testing.T) {
	prodEnv(t)
	t.Setenv("APP_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 16)))
	if _, err := Load(); err == nil {
		t.Fatal("expected error for 16-byte master key (need 32)")
	}
}

func TestLoadMasterKeyValid(t *testing.T) {
	key := make([]byte, masterKeyLen)
	prodEnv(t)
	t.Setenv("APP_MASTER_KEY", base64.StdEncoding.EncodeToString(key))
	cfg, err := Load()
	if err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
	if cfg.MasterKeyEphemeral {
		t.Fatal("explicit key must not be marked ephemeral")
	}
	if len(cfg.MasterKey) != masterKeyLen {
		t.Fatalf("key length = %d, want %d", len(cfg.MasterKey), masterKeyLen)
	}
}

func TestLoadDevWithoutKeyGeneratesEphemeral(t *testing.T) {
	withEnv(t, map[string]string{"APP_ENV": "development", "APP_MASTER_KEY": ""})
	cfg, err := Load()
	if err != nil {
		t.Fatalf("dev without key must boot: %v", err)
	}
	if !cfg.MasterKeyEphemeral {
		t.Fatal("dev key must be marked ephemeral")
	}
	if len(cfg.MasterKey) != masterKeyLen {
		t.Fatalf("ephemeral key length = %d, want %d", len(cfg.MasterKey), masterKeyLen)
	}
}

func TestLoadInvalidEnvRejected(t *testing.T) {
	withEnv(t, map[string]string{"APP_ENV": "staging"})
	if _, err := Load(); err == nil {
		t.Fatal("unsupported APP_ENV must be rejected")
	}
}

func TestLoadCORSDigestsList(t *testing.T) {
	withEnv(t, map[string]string{
		"APP_ENV":      "development",
		"CORS_ORIGINS": "http://a.example, http://b.example ,,",
	})
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.CORSOrigins) != 2 {
		t.Fatalf("CORSOrigins = %v, want 2 entries", cfg.CORSOrigins)
	}
}
