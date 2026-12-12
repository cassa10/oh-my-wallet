package crypto

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
)

// Throwaway test key, not a real secret.
var testKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, keySize))

func newTestCipher(t *testing.T) *Cipher {
	t.Helper()
	c, err := New(testKey)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRoundtrip(t *testing.T) {
	c := newTestCipher(t)
	for _, plain := range [][]byte{[]byte("account-ref-example"), []byte("x"), {}} {
		enc, err := c.Encrypt(plain)
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Decrypt(enc)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, plain) {
			t.Errorf("roundtrip = %q, want %q", got, plain)
		}
	}
}

func TestEncryptUsesRandomNonce(t *testing.T) {
	c := newTestCipher(t)
	a, _ := c.Encrypt([]byte("same"))
	b, _ := c.Encrypt([]byte("same"))
	if bytes.Equal(a, b) {
		t.Error("two encryptions of the same plaintext are identical")
	}
}

func TestNewInvalidKey(t *testing.T) {
	tests := map[string]string{
		"empty":      "",
		"not base64": "not base64!!",
		"16 bytes":   base64.StdEncoding.EncodeToString(make([]byte, 16)),
		"33 bytes":   base64.StdEncoding.EncodeToString(make([]byte, 33)),
	}
	for name, key := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := New(key); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("err = %v, want ErrInvalidKey", err)
			}
		})
	}
}

func TestDecryptRejectsBadData(t *testing.T) {
	c := newTestCipher(t)
	enc, err := c.Encrypt([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := New(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, keySize)))
	if err != nil {
		t.Fatal(err)
	}

	flip := func(i int) []byte {
		b := bytes.Clone(enc)
		b[i] ^= 1
		return b
	}
	tests := map[string][]byte{
		"altered nonce":      flip(0),
		"altered ciphertext": flip(len(enc) - 1),
		"truncated":          enc[:len(enc)-1],
		"too short":          enc[:5],
		"nil":                nil,
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := c.Decrypt(data); !errors.Is(err, ErrDecrypt) {
				t.Errorf("err = %v, want ErrDecrypt", err)
			}
		})
	}
	t.Run("wrong key", func(t *testing.T) {
		if _, err := other.Decrypt(enc); !errors.Is(err, ErrDecrypt) {
			t.Errorf("err = %v, want ErrDecrypt", err)
		}
	})
}
