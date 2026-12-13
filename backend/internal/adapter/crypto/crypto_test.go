package crypto

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
)

// Throwaway test keys, not real secrets.
var (
	testKey  = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, keySize))
	otherKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, keySize))
)

func newTestCipher(t *testing.T, key string) *Cipher {
	t.Helper()
	c, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAAD(t *testing.T) {
	if got, want := string(AAD("platforms", "account_ref_enc", 42)), "platforms|account_ref_enc|42"; got != want {
		t.Errorf("AAD = %q, want %q", got, want)
	}
}

func TestRoundtrip(t *testing.T) {
	c := newTestCipher(t, testKey)
	aad := AAD("platforms", "account_ref_enc", 1)
	for _, plain := range [][]byte{[]byte("account-ref-example"), []byte("x"), {}} {
		enc, err := c.Encrypt(plain, aad)
		if err != nil {
			t.Fatal(err)
		}
		if enc[0] != 0x01 {
			t.Errorf("version byte = %#x, want 0x01", enc[0])
		}
		got, err := c.Decrypt(enc, aad)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, plain) {
			t.Errorf("roundtrip = %q, want %q", got, plain)
		}
	}
}

func TestEncryptUsesRandomNonce(t *testing.T) {
	c := newTestCipher(t, testKey)
	aad := AAD("platforms", "account_ref_enc", 1)
	a, _ := c.Encrypt([]byte("same"), aad)
	b, _ := c.Encrypt([]byte("same"), aad)
	if bytes.Equal(a, b) {
		t.Error("two encryptions of the same plaintext are identical")
	}
}

func TestEncryptRejectsEmptyAAD(t *testing.T) {
	c := newTestCipher(t, testKey)
	for name, aad := range map[string][]byte{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			got, err := c.Encrypt([]byte("secret"), aad)
			if !errors.Is(err, ErrInvalidAAD) {
				t.Errorf("err = %v, want ErrInvalidAAD", err)
			}
			if got != nil {
				t.Errorf("ciphertext = %x, want nil", got)
			}
		})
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

func TestDecryptRejects(t *testing.T) {
	c := newTestCipher(t, testKey)
	other := newTestCipher(t, otherKey)
	aad := AAD("platforms", "account_ref_enc", 1)
	enc, err := c.Encrypt([]byte("secret"), aad)
	if err != nil {
		t.Fatal(err)
	}
	// with returns a copy of enc with byte i set to v.
	with := func(i int, v byte) []byte {
		b := bytes.Clone(enc)
		b[i] = v
		return b
	}
	body := 1 + c.aead.NonceSize() // first byte of the encrypted body, after version and nonce

	// Sealed with empty aad directly through the AEAD: only the Decrypt guard rejects it.
	nonce := make([]byte, c.aead.NonceSize())
	noAAD := c.aead.Seal(append([]byte{version}, nonce...), nonce, []byte("secret"), nil)

	tests := []struct {
		name string
		c    *Cipher
		data []byte
		aad  []byte
	}{
		{"different aad", c, enc, []byte("other")},
		{"nil aad", c, enc, nil},
		{"sealed with empty aad, nil aad", c, noAAD, nil},
		{"sealed with empty aad, empty aad", c, noAAD, []byte{}},
		{"different table", c, enc, AAD("transactions", "account_ref_enc", 1)},
		{"different column", c, enc, AAD("platforms", "notes_enc", 1)},
		{"different user", c, enc, AAD("platforms", "account_ref_enc", 2)},
		{"version 0x02", c, with(0, 0x02), aad},
		{"version 0x00", c, with(0, 0x00), aad},
		{"altered nonce", c, with(1, enc[1]^1), aad},
		{"altered ciphertext", c, with(body, enc[body]^1), aad},
		{"truncated", c, enc[:len(enc)-1], aad},
		{"only version byte", c, enc[:1], aad},
		{"too short", c, enc[:5], aad},
		{"nil", c, nil, aad},
		{"wrong key", other, enc, aad},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.c.Decrypt(tt.data, tt.aad)
			if !errors.Is(err, ErrDecrypt) {
				t.Errorf("err = %v, want ErrDecrypt", err)
			}
			if got != nil {
				t.Errorf("plaintext = %q, want nil", got)
			}
		})
	}
}
