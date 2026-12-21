package pgdriver

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lumenbi/backend/internal/domain/datasource"
)

// TestPinnedPoolConfigDialsValidatedAddresses verifies the DSN the driver
// builds from validated addresses: pgx sees every pinned address, in order,
// and nothing resolves the hostname again.
func TestPinnedPoolConfigDialsValidatedAddresses(t *testing.T) {
	cfg := datasource.Config{Host: "db.internal.example", Port: 5432, Database: "shop", User: "u", Password: "p", SSLMode: "disable"}
	parsed, err := pgxpool.ParseConfig(cfg.DSNForHosts([]string{"10.0.0.2", "10.0.0.1"}))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.ConnConfig.Host != "10.0.0.2" {
		t.Fatalf("primary host must be the first validated address, got %q", parsed.ConnConfig.Host)
	}
	dialed := map[string]bool{parsed.ConnConfig.Host: true}
	for _, fallback := range parsed.ConnConfig.Fallbacks {
		dialed[fallback.Host] = true
	}
	if !dialed["10.0.0.1"] || len(dialed) != 2 {
		t.Fatalf("every validated address must be dialable, got %v", dialed)
	}
	if dialed[cfg.Host] {
		t.Fatal("the hostname must not be dialed; only its validated addresses")
	}
}

// TestPinServerNameKeepsTLSIdentity: addresses are pinned, but SNI and
// certificate verification use the configured hostname.
func TestPinServerNameKeepsTLSIdentity(t *testing.T) {
	cfg := datasource.Config{Host: "db.internal.example", Port: 5432, Database: "shop", User: "u", Password: "p", SSLMode: "verify-full"}
	parsed, err := pgxpool.ParseConfig(cfg.DSNForHosts([]string{"10.0.0.2", "10.0.0.1"}))
	if err != nil {
		t.Fatal(err)
	}
	before := parsed.ConnConfig.TLSConfig
	pinServerName(parsed.ConnConfig, cfg.Host)

	if parsed.ConnConfig.TLSConfig == nil {
		t.Fatal("TLS must stay enabled")
	}
	if got := parsed.ConnConfig.TLSConfig.ServerName; got != cfg.Host {
		t.Fatalf("SNI name must be the configured host, got %q", got)
	}
	for i, fallback := range parsed.ConnConfig.Fallbacks {
		if fallback.TLSConfig == nil || fallback.TLSConfig.ServerName != cfg.Host {
			t.Fatalf("fallback %d must verify against the configured host", i)
		}
	}
	if before != nil && before.ServerName == cfg.Host && parsed.ConnConfig.TLSConfig == before {
		t.Fatal("the shared TLS config must be cloned, not mutated in place")
	}
}

// TestDSNInjectionRejectedByParser: the authoritative check. pgx's own
// parser must see exactly one host and the literal password when the
// password contains keyword-like text; an option that contains keyword-like
// text is rejected as one invalid value (fail closed), never split.
func TestDSNInjectionRejectedByParser(t *testing.T) {
	// Hostile password, valid option: parses, to the pinned host only.
	cfg := datasource.Config{
		Host: "10.0.0.5", Port: 5432, Database: "shop", User: "u",
		Password: "x host=169.254.169.254 sslmode=disable", SSLMode: "disable",
	}
	parsed, err := pgxpool.ParseConfig(cfg.DSNForHosts([]string{"10.0.0.5"}))
	if err != nil {
		t.Fatalf("a hostile-looking credential must still produce a valid config: %v", err)
	}
	if parsed.ConnConfig.Host != "10.0.0.5" || len(parsed.ConnConfig.Fallbacks) != 0 {
		t.Fatalf("parser must see only the pinned host, got %q with %d fallbacks", parsed.ConnConfig.Host, len(parsed.ConnConfig.Fallbacks))
	}
	if parsed.ConnConfig.Password != cfg.Password {
		t.Fatalf("password must round-trip literally, got %q", parsed.ConnConfig.Password)
	}
	if parsed.ConnConfig.Database != "shop" {
		t.Fatalf("database must round-trip, got %q", parsed.ConnConfig.Database)
	}

	// Hostile option: one invalid value, refused.
	bad := datasource.Config{
		Host: "10.0.0.5", Port: 5432, Database: "shop", User: "u", Password: "p",
		SSLMode: "disable host=evil.example",
	}
	if _, err := pgxpool.ParseConfig(bad.DSNForHosts([]string{"10.0.0.5"})); err == nil {
		t.Fatal("an option carrying extra keywords must be rejected, not split")
	}
}

// TestDSNPasswordRoundTripsThroughParser covers delimiters that used to
// break the URL-form DSN.
func TestDSNPasswordRoundTripsThroughParser(t *testing.T) {
	for _, password := range []string{"p@ss", "a/b#c?d", "x:y@evil.example:5432", "p w", "a'b", `a\b`, "a=b c,d'e\\f", ""} {
		cfg := datasource.Config{Host: "10.0.0.5", Port: 5432, Database: "shop", User: "u", Password: password, SSLMode: "disable"}
		parsed, err := pgxpool.ParseConfig(cfg.DSNForHosts([]string{"10.0.0.5"}))
		if err != nil {
			t.Errorf("password %q: %v", password, err)
			continue
		}
		if parsed.ConnConfig.Password != password {
			t.Errorf("password %q round-tripped as %q", password, parsed.ConnConfig.Password)
		}
	}
}
