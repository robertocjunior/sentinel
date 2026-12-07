// Package crypto provides authenticated encryption (AES-256-GCM) for protecting
// service account credentials at rest.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const keySize = 32 // AES-256

// Box encrypts and decrypts secret strings using AES-256-GCM.
type Box struct {
	aead cipher.AEAD
}

// NewBox constructs a Box from a 32-byte key.
func NewBox(key []byte) (*Box, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("invalid key length: got %d, want %d", len(key), keySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// LoadOrCreateKey loads a 32-byte master key from envKey (64-char hex or base64)
// or from keyPath on disk. If keyPath does not exist, a new random key is created
// atomically with 0600 permissions inside a 0700 directory.
func LoadOrCreateKey(envKey, keyPath string) ([]byte, error) {
	if strings.TrimSpace(envKey) != "" {
		return decodeKey(envKey)
	}
	if keyPath == "" {
		return nil, errors.New("master key path is empty")
	}
	dir := filepath.Dir(keyPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	raw, err := os.ReadFile(keyPath)
	if err == nil {
		return decodeKey(string(raw))
	}
	if !os.IsNotExist(err) {
		return nil, err
	}

	key := make([]byte, keySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}

	// Atomic write with 0600 permissions.
	tmp := keyPath + ".tmp"
	encoded := []byte(hex.EncodeToString(key) + "\n")
	if err := os.WriteFile(tmp, encoded, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, keyPath); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	_ = os.Chmod(keyPath, 0o600)
	return key, nil
}

func decodeKey(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if len(s) == keySize*2 {
		if b, err := hex.DecodeString(s); err == nil && len(b) == keySize {
			return b, nil
		}
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == keySize {
		return b, nil
	}
	return nil, errors.New("master key must be 32 bytes (64 hex chars or base64)")
}

// Encrypt seals plaintext and returns a base64-encoded nonce+ciphertext string.
func (b *Box) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := b.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decodes and opens a base64-encoded nonce+ciphertext string.
func (b *Box) Decrypt(ciphertext string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(ciphertext))
	if err != nil {
		return "", err
	}
	ns := b.aead.NonceSize()
	if len(raw) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := b.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
