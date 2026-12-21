// Package crypto provides the concrete security primitives: AES-256-GCM
// secret sealing, argon2id password hashing and HS256 JWT issuance.
package crypto

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// Secrets implements ports.Secrets with AES-256-GCM. Nonces are random
// 12-byte values prefixed to the ciphertext; AAD binds ciphertexts to their
// purpose (e.g. "datasource:<id>") so they cannot be shuffled between records.
type Secrets struct {
	aead cipher.AEAD
}

const nonceSize = 12

// NewSecrets builds an AES-256-GCM cipher from a 32-byte master key.
func NewSecrets(masterKey []byte) (*Secrets, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes, got %d", len(masterKey))
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("aes: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("gcm: %w", err)
	}
	return &Secrets{aead: aead}, nil
}

// Seal encrypts plaintext with a random nonce; AAD binds it to a purpose.
func (s *Secrets) Seal(_ context.Context, plaintext []byte, aad string) ([]byte, error) {
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("nonce: %w", err)
	}
	out := s.aead.Seal(nonce, nonce, plaintext, []byte(aad))
	return out, nil
}

// Open decrypts and verifies a sealed payload.
func (s *Secrets) Open(_ context.Context, ciphertext []byte, aad string) ([]byte, error) {
	if len(ciphertext) < nonceSize+1 {
		return nil, errors.New("ciphertext too short")
	}
	nonce, body := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := s.aead.Open(nil, nonce, body, []byte(aad))
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	return plaintext, nil
}

// Encode wraps ciphertext as base64 for TEXT storage.
func Encode(raw []byte) string { return base64.StdEncoding.EncodeToString(raw) }

// Decode unwraps base64 storage back to raw ciphertext bytes.
func Decode(encoded string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(encoded)
}
