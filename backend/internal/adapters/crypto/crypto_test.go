package crypto

import (
	"context"
	"strings"
	"testing"
)

func TestSecretsSealOpenRoundtrip(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	s, err := NewSecrets(key)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	plaintext := []byte(`{"password":"s3cret"}`)
	sealed, err := s.Seal(ctx, plaintext, "datasource:42")
	if err != nil {
		t.Fatal(err)
	}
	if string(sealed) == string(plaintext) {
		t.Fatal("ciphertext must differ from plaintext")
	}
	opened, err := s.Open(ctx, sealed, "datasource:42")
	if err != nil {
		t.Fatal(err)
	}
	if string(opened) != string(plaintext) {
		t.Fatalf("roundtrip mismatch: %q", opened)
	}
}

func TestSecretsRejectsTampering(t *testing.T) {
	key := make([]byte, 32)
	s, _ := NewSecrets(key)
	ctx := context.Background()
	sealed, _ := s.Seal(ctx, []byte("data"), "aad")

	// flip one bit in the body
	tampered := append([]byte{}, sealed...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, err := s.Open(ctx, tampered, "aad"); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}

	// wrong AAD must fail (binding property)
	if _, err := s.Open(ctx, sealed, "other"); err == nil {
		t.Fatal("wrong AAD must fail")
	}
}

func TestSecretsRejectsBadKeyLength(t *testing.T) {
	if _, err := NewSecrets(make([]byte, 16)); err == nil {
		t.Fatal("16-byte key must be rejected")
	}
}

func TestPasswordHasherRoundtrip(t *testing.T) {
	h := NewPasswordHasher()
	hash, err := h.Hash("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("hash format: %q", hash[:16])
	}
	match, err := h.Verify("correct horse battery", hash)
	if err != nil || !match {
		t.Fatalf("verify correct: match=%v err=%v", match, err)
	}
	match, err = h.Verify("wrong password", hash)
	if err != nil || match {
		t.Fatalf("verify wrong: match=%v err=%v", match, err)
	}
	// malformed hash is a clean miss, not an error
	match, err = h.Verify("x", "not-a-hash")
	if err != nil || match {
		t.Fatalf("malformed hash: match=%v err=%v", match, err)
	}
}

func TestPasswordPolicy(t *testing.T) {
	cases := []struct {
		pw    string
		valid bool
	}{
		{"Sh0rt", false},            // too short
		{"alllowercase123", false},  // 2 classes
		{"OnlyUpperClasses", false}, // letters only
		{"GoodStrength1!", true},    // lower+upper+digit+other
		{"longenoughsimple", true},  // length + lower only? NO: 1 class
		{"Abcdefghi1", true},        // lower+upper+digit, 10 chars
	}
	// fix the table entries that depend on class counting
	cases[4].valid = false
	for _, tc := range cases {
		err := PasswordPolicy(tc.pw)
		if tc.valid && err != nil {
			t.Errorf("%q: unexpected error %v", tc.pw, err)
		}
		if !tc.valid && err == nil {
			t.Errorf("%q: expected rejection", tc.pw)
		}
	}
}

func TestJWTTampering(t *testing.T) {
	keyA := make([]byte, 32)
	keyB := make([]byte, 32)
	keyA[0] = 0xAA
	keyB[0] = 0xBB
	issuer, err := NewJWTIssuer(keyA)
	if err != nil {
		t.Fatal(err)
	}
	token, exp, err := issuer.Issue("user-1", "admin", 3600000000)
	if err != nil {
		t.Fatal(err)
	}
	if exp.IsZero() {
		t.Fatal("expiry must be set")
	}
	id, role, err := issuer.Verify(token)
	if err != nil || id != "user-1" || role != "admin" {
		t.Fatalf("verify: id=%q role=%q err=%v", id, role, err)
	}

	// signed by a different key must fail
	other, _ := NewJWTIssuer(keyB)
	if _, _, err := other.Verify(token); err == nil {
		t.Fatal("token from another issuer must fail")
	}

	// alg confusion: none algorithm must fail
	parts := strings.Split(token, ".")
	noneToken := parts[0] + "." + parts[1] + "."
	if _, _, err := issuer.Verify(noneToken); err == nil {
		t.Fatal("unsigned token must fail")
	}
}

func TestOpaqueTokenShape(t *testing.T) {
	a, err := NewOpaqueToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewOpaqueToken()
	if a == b {
		t.Fatal("tokens must be unique")
	}
	if len(a) < 40 {
		t.Fatalf("256-bit token too short: %q", a)
	}
}
