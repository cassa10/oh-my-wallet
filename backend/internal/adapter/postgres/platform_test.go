package postgres

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/crypto"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// testCipher uses a fixed key: test only, never a production key.
func testCipher(t *testing.T) *crypto.Cipher {
	t.Helper()
	c, err := crypto.New(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// checkAAD pins the AAD scheme: raw ciphertext opens with its own table, column and user
// (spelled out by the caller, not taken from the repo), and with no other.
func checkAAD(t *testing.T, raw []byte, table, column string, userID int64, want string) {
	t.Helper()
	c := testCipher(t)
	if plain, err := c.Decrypt(raw, crypto.AAD(table, column, userID)); err != nil || string(plain) != want {
		t.Errorf("Decrypt with AAD(%s, %s, %d) = %q, %v, want %q", table, column, userID, plain, err, want)
	}
	for name, aad := range map[string][]byte{
		"other user":   crypto.AAD(table, column, userID+1),
		"other table":  crypto.AAD("other_table", column, userID),
		"other column": crypto.AAD(table, "other_column", userID),
	} {
		if _, err := c.Decrypt(raw, aad); !errors.Is(err, crypto.ErrDecrypt) {
			t.Errorf("Decrypt with AAD of %s err = %v, want crypto.ErrDecrypt", name, err)
		}
	}
}

func seedUser(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `INSERT INTO users DEFAULT VALUES RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func seedPlatform(t *testing.T, pool *pgxpool.Pool, userID int64) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO platforms (user_id, name, kind, country, base_currency)
		VALUES ($1, 'seed', 'bank', 'AR', 'ARS') RETURNING id`, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func seedAsset(t *testing.T, pool *pgxpool.Pool, ticker string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO assets (ticker, kind, currency) VALUES ($1, 'stock', 'USD') RETURNING id`, ticker).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPlatformRepo(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewPlatformRepo(pool, testCipher(t))
	const secret = "U1234567-secret-account"

	p, err := repo.Create(ctx, domain.Platform{
		UserID: 1, Name: "IBKR", Kind: domain.PlatformBrokerIntl, Country: "US",
		BaseCurrency: domain.USD, AccountRef: secret,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == 0 {
		t.Fatal("Create did not set ID")
	}
	got, err := repo.Get(ctx, 1, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != p {
		t.Errorf("Get = %+v, want %+v", got, p)
	}

	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT account_ref_enc FROM platforms WHERE id = $1`, p.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 || bytes.Contains(raw, []byte(secret)) {
		t.Errorf("account_ref_enc = %q: want non-empty ciphertext without the plaintext", raw)
	}
	checkAAD(t, raw, "platforms", "account_ref_enc", 1, secret)

	// Empty AccountRef is NULL in the DB and "" in Go.
	bare, err := repo.Create(ctx, domain.Platform{UserID: 1, Name: "Cash", Kind: domain.PlatformWallet, Country: "AR", BaseCurrency: domain.ARS})
	if err != nil {
		t.Fatal(err)
	}
	var isNull bool
	if err := pool.QueryRow(ctx, `SELECT account_ref_enc IS NULL FROM platforms WHERE id = $1`, bare.ID).Scan(&isNull); err != nil || !isNull {
		t.Errorf("empty AccountRef: account_ref_enc IS NULL = %v, err = %v, want true", isNull, err)
	}
	if got, err = repo.Get(ctx, 1, bare.ID); err != nil || got.AccountRef != "" {
		t.Errorf("Get bare = %+v, %v, want empty AccountRef", got, err)
	}

	list, err := repo.List(ctx, 1)
	if err != nil || len(list) != 2 || list[0] != p || list[1] != bare {
		t.Errorf("List = %+v, %v, want [%+v %+v]", list, err, p, bare)
	}

	p.Name, p.AccountRef = "IBKR 2", "other-ref"
	if err := repo.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got, _ = repo.Get(ctx, 1, p.ID); got != p {
		t.Errorf("Get after Update = %+v, want %+v", got, p)
	}
	p.AccountRef = ""
	if err := repo.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT account_ref_enc IS NULL FROM platforms WHERE id = $1`, p.ID).Scan(&isNull); err != nil || !isNull {
		t.Errorf("Update to empty AccountRef: IS NULL = %v, err = %v, want true", isNull, err)
	}

	if err := repo.Delete(ctx, 1, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, 1, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get after Delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, 1, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second Delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, p); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update of deleted err = %v, want ErrNotFound", err)
	}
}

func TestPlatformRepoUserIsolation(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewPlatformRepo(pool, testCipher(t))
	user2 := seedUser(t, pool)

	p, err := repo.Create(ctx, domain.Platform{UserID: 1, Name: "mine", Kind: domain.PlatformBank, Country: "AR", BaseCurrency: domain.ARS, AccountRef: "ref"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := repo.Get(ctx, user2, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get as user2 err = %v, want ErrNotFound", err)
	}
	if list, err := repo.List(ctx, user2); err != nil || len(list) != 0 {
		t.Errorf("List as user2 = %+v, %v, want empty", list, err)
	}
	hijack := p
	hijack.UserID, hijack.Name = user2, "hijacked"
	if err := repo.Update(ctx, hijack); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update as user2 err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, user2, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Delete as user2 err = %v, want ErrNotFound", err)
	}
	if got, err := repo.Get(ctx, 1, p.ID); err != nil || got != p {
		t.Errorf("platform changed by user2: %+v, %v, want %+v", got, err, p)
	}
}

func TestPlatformRepoErrors(t *testing.T) {
	ctx := context.Background()
	repo := NewPlatformRepo(testPool(t), testCipher(t))

	if _, err := repo.Create(ctx, domain.Platform{UserID: 999999, Name: "x", Kind: domain.PlatformBank, Country: "AR", BaseCurrency: domain.ARS}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Create for unknown user err = %v, want ErrNotFound", err)
	}
	// Validate normally blocks this; the DB CHECK is the last defense.
	if _, err := repo.Create(ctx, domain.Platform{UserID: 1, Name: "x", Kind: "nope", Country: "AR", BaseCurrency: domain.ARS}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("Create with bad kind err = %v, want ErrInvalid", err)
	}
	if _, err := repo.Get(ctx, 1, 12345); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get missing err = %v, want ErrNotFound", err)
	}
}
