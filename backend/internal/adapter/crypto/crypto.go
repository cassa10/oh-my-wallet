// Package crypto encrypts sensitive fields at app level with AES-256-GCM.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

const keySize = 32

var (
	ErrInvalidKey = errors.New("OMW_ENC_KEY must be base64 of exactly 32 bytes")
	ErrDecrypt    = errors.New("decrypt failed")
)

// Cipher seals and opens values. Output layout: nonce || ciphertext+tag.
type Cipher struct{ aead cipher.AEAD }

// New builds a Cipher from a base64 (std) encoded 32-byte key, e.g. the
// value of OMW_ENC_KEY. Generate one with: openssl rand -base64 32
func New(keyB64 string) (*Cipher, error) {
	key, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil || len(key) != keySize {
		return nil, ErrInvalidKey // never echo the key
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// Encrypt uses a fresh random nonce per call.
func (c *Cipher) Encrypt(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("nonce: %w", err)
	}
	return c.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Decrypt fails with ErrDecrypt on a wrong key, truncated or altered data.
func (c *Cipher) Decrypt(data []byte) ([]byte, error) {
	n := c.aead.NonceSize()
	if len(data) < n+c.aead.Overhead() {
		return nil, ErrDecrypt
	}
	plaintext, err := c.aead.Open(nil, data[:n], data[n:], nil)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plaintext, nil
}
