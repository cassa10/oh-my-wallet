package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/crypto"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// rowScanner is satisfied by both pgx.Row and pgx.Rows.
type rowScanner interface{ Scan(dest ...any) error }

// wrapErr maps a driver error to a domain error and wraps it with op. fk is what
// a foreign key violation (23503) means for the caller; nil leaves it unmapped.
// Anything else is wrapped as is.
func wrapErr(op string, err, fk error) error {
	var pgErr *pgconn.PgError
	var code string
	if errors.As(err, &pgErr) {
		code = pgErr.Code
	}
	var mapped error
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		mapped = domain.ErrNotFound
	case code == "23505":
		mapped = domain.ErrConflict
	case code == "23503" && fk != nil:
		mapped = fk
	case code == "23514":
		mapped = domain.ErrInvalid
	default:
		return fmt.Errorf("%s: %w", op, err)
	}
	return fmt.Errorf("%s: %w", op, mapped)
}

// execOne runs an UPDATE or DELETE that must hit exactly one row: none means ErrNotFound.
func execOne(ctx context.Context, pool *pgxpool.Pool, op string, fk error, sql string, args ...any) error {
	tag, err := pool.Exec(ctx, sql, args...)
	if err != nil {
		return wrapErr(op, err, fk)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s: %w", op, domain.ErrNotFound)
	}
	return nil
}

// seal encrypts a non-empty value; empty is NULL (nil).
func seal(c *crypto.Cipher, plain string, aad []byte) ([]byte, error) {
	if plain == "" {
		return nil, nil
	}
	return c.Encrypt([]byte(plain), aad)
}

// open decrypts a sealed value; NULL (empty) is "".
func open(c *crypto.Cipher, data, aad []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	plain, err := c.Decrypt(data, aad)
	return string(plain), err
}
