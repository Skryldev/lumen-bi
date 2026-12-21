package datasource

import "testing"

// TestDSNQuoting pins the libpq keyword/value form: a value with spaces,
// quotes, backslashes or delimiters is quoted and escaped, and an empty
// value is written as ”.
func TestDSNQuoting(t *testing.T) {
	base := Config{Host: "10.0.0.5", Port: 5432, Database: "shop", User: "reader", SSLMode: "require"}
	cases := []struct {
		password string
		want     string
	}{
		{"plain", "host=10.0.0.5 port=5432 user=reader password=plain dbname=shop sslmode=require"},
		{"", "host=10.0.0.5 port=5432 user=reader password='' dbname=shop sslmode=require"},
		{"p@ss/x?y#z", "host=10.0.0.5 port=5432 user=reader password=p@ss/x?y#z dbname=shop sslmode=require"},
		{"p w", "host=10.0.0.5 port=5432 user=reader password='p w' dbname=shop sslmode=require"},
		{"a'b", `host=10.0.0.5 port=5432 user=reader password='a\'b' dbname=shop sslmode=require`},
		{`a\b`, `host=10.0.0.5 port=5432 user=reader password='a\\b' dbname=shop sslmode=require`},
		{"a=b c,d'e\\f", `host=10.0.0.5 port=5432 user=reader password='a=b c,d\'e\\f' dbname=shop sslmode=require`},
	}
	for _, tc := range cases {
		cfg := base
		cfg.Password = tc.password
		if got := cfg.DSN(); got != tc.want {
			t.Errorf("password %q:\n got %s\nwant %s", tc.password, got, tc.want)
		}
	}
}

// TestDSNInjectionQuoted: a credential or option that contains keywords
// and whitespace is emitted as one quoted value, never as extra keywords.
func TestDSNInjectionQuoted(t *testing.T) {
	cfg := Config{
		Host: "10.0.0.5", Port: 5432, Database: "shop", User: "u",
		Password: "x host=169.254.169.254 sslmode=disable",
		SSLMode:  "disable host=evil.example",
	}
	got := cfg.DSN()
	want := `host=10.0.0.5 port=5432 user=u password='x host=169.254.169.254 sslmode=disable' dbname=shop sslmode='disable host=evil.example'`
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
}

// TestDSNForHosts covers the pinned multi-address form the driver dials,
// including mixed address families.
func TestDSNForHosts(t *testing.T) {
	cfg := Config{Host: "db.internal", Port: 5432, Database: "shop", User: "u", Password: "p", SSLMode: "disable"}
	got := cfg.DSNForHosts([]string{"::1", "127.0.0.1", "fd00::1"})
	want := "host=::1,127.0.0.1,fd00::1 port=5432 user=u password=p dbname=shop sslmode=disable"
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
	if cfg.DSN() != "host=db.internal port=5432 user=u password=p dbname=shop sslmode=disable" {
		t.Fatalf("single-host DSN: %s", cfg.DSN())
	}
}

func TestDSNDefaults(t *testing.T) {
	got := Config{Host: "db", Database: "app", User: "u", Password: "p"}.DSN()
	want := "host=db port=5432 user=u password=p dbname=app sslmode=prefer"
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
}
