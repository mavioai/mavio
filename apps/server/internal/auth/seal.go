package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// PluginAccountKeyPurpose derives the AES-GCM key that seals linked plugin
// account credentials from the server's identity key.
const PluginAccountKeyPurpose = "mavio plugin account credentials v1"

var errBadSealedCredential = errors.New("unreadable sealed credential")

// CredentialSealer encrypts and authenticates sensitive credentials at rest
// using AES-GCM bound to an associated-data context (such as plugin, provider
// and user scope).
type CredentialSealer struct {
	aead cipher.AEAD
}

// NewCredentialSealer returns a CredentialSealer using a 32-byte key.
func NewCredentialSealer(key []byte) *CredentialSealer {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return &CredentialSealer{aead: aead}
}

// Seal encrypts plaintext bound to aad and returns a base64 string.
func (s *CredentialSealer) Seal(aad, plaintext string) (string, error) {
	if s == nil {
		return "", errors.New("credential sealer is not configured")
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("nonce: %w", err)
	}
	ct := s.aead.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return base64.StdEncoding.EncodeToString(ct), nil
}

// Open authenticates and decrypts sealed under aad.
func (s *CredentialSealer) Open(aad, sealed string) (string, error) {
	if s == nil {
		return "", errors.New("credential sealer is not configured")
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < s.aead.NonceSize() {
		return "", errBadSealedCredential
	}
	nonce, ct := raw[:s.aead.NonceSize()], raw[s.aead.NonceSize():]
	pt, err := s.aead.Open(nil, nonce, ct, []byte(aad))
	if err != nil {
		return "", errBadSealedCredential
	}
	return string(pt), nil
}
