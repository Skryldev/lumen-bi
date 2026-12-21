package querying

import "testing"

// TestSanitizeCSVCell pins the spreadsheet formula-injection guard.
func TestSanitizeCSVCell(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"plain text", "plain text"},
		{"", ""},
		{"a = b", "a = b"}, // formula char is not leading
		{"-5", "'-5"},      // text that looks like a formula
		{"=1+1", "'=1+1"},  // arithmetic
		{"+cmd|' /C calc'!A0", "'+cmd|' /C calc'!A0"},
		{"-2+3", "'-2+3"},
		{"@SUM(A1:A9)", "'@SUM(A1:A9)"},
		{"=HYPERLINK(\"http://evil\",\"x\")", "'=HYPERLINK(\"http://evil\",\"x\")"},
		{"  =1+1", "'  =1+1"}, // leading spaces
		{"\t=1+1", "'\t=1+1"}, // leading tab
		{"\r=1+1", "'\r=1+1"}, // leading carriage return
		{"\n=1+1", "'\n=1+1"}, // leading newline
		{"already 'quoted", "already 'quoted"},
		{"@", "'@"},
	}
	for _, tc := range cases {
		if got := SanitizeCSVCell(tc.in); got != tc.want {
			t.Errorf("SanitizeCSVCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	// Idempotence guard is NOT required (a sanitized value may itself start
	// with a quote), but plain values must round-trip untouched.
	for _, plain := range []string{"tehran", "123", "0.5", "true", "نام"} {
		if got := SanitizeCSVCell(plain); got != plain {
			t.Errorf("plain value %q must be untouched, got %q", plain, got)
		}
	}
}
