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
	ErrInvalidAAD = errors.New("aad must not be empty")
)

// version prefixes every sealed value so the format can change later.
const version byte = 0x01

// Cipher seals and opens values. Output layout:
// version (0x01) || nonce || ciphertext+tag.
type Cipher struct{ aead cipher.AEAD }

// AAD builds the additional authenticated data that binds a sealed value to
// its table, column and owner. Decrypt detects a change of table, column or
// user. It does NOT detect swapping values between rows of the same user: the
// AAD has no row id.
func AAD(table, column string, userID int64) []byte {
	return []byte(fmt.Sprintf("%s|%s|%d", table, column, userID))
}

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

// Encrypt uses a fresh random nonce per call and authenticates aad (see AAD).
// It fails with ErrInvalidAAD if aad is empty.
func (c *Cipher) Encrypt(plaintext, aad []byte) ([]byte, error) {
	if len(aad) == 0 {
		return nil, ErrInvalidAAD
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("nonce: %w", err)
	}
	out := append([]byte{version}, nonce...)
	return c.aead.Seal(out, nonce, plaintext, aad), nil
}

// Decrypt fails with ErrDecrypt on a wrong key, an empty or wrong aad, an
// unknown version, or truncated or altered data.
func (c *Cipher) Decrypt(data, aad []byte) ([]byte, error) {
	n := c.aead.NonceSize()
	if len(aad) == 0 || len(data) < 1+n+c.aead.Overhead() || data[0] != version {
		return nil, ErrDecrypt
	}
	plaintext, err := c.aead.Open(nil, data[1:1+n], data[1+n:], aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plaintext, nil
}
