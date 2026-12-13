package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/crypto"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// PlatformRepo implements domain.PlatformRepo; account_ref is encrypted at app level.
type PlatformRepo struct {
	pool   *pgxpool.Pool
	cipher *crypto.Cipher
}

var _ domain.PlatformRepo = (*PlatformRepo)(nil)

func NewPlatformRepo(pool *pgxpool.Pool, cipher *crypto.Cipher) *PlatformRepo {
	return &PlatformRepo{pool: pool, cipher: cipher}
}

const platformCols = `id, user_id, name, kind, country, base_currency, account_ref_enc`

func platformAAD(userID int64) []byte { return crypto.AAD("platforms", "account_ref_enc", userID) }

func (r *PlatformRepo) Create(ctx context.Context, p domain.Platform) (domain.Platform, error) {
	enc, err := seal(r.cipher, p.AccountRef, platformAAD(p.UserID))
	if err != nil {
		return domain.Platform{}, fmt.Errorf("create platform: encrypt account_ref: %w", err)
	}
	err = r.pool.QueryRow(ctx, `
		INSERT INTO platforms (user_id, name, kind, country, base_currency, account_ref_enc)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		p.UserID, p.Name, p.Kind, p.Country, p.BaseCurrency, enc).Scan(&p.ID)
	if err != nil {
		return domain.Platform{}, wrapErr("create platform", err, domain.ErrNotFound)
	}
	return p, nil
}

func (r *PlatformRepo) scan(row rowScanner) (domain.Platform, error) {
	var p domain.Platform
	var enc []byte
	if err := row.Scan(&p.ID, &p.UserID, &p.Name, &p.Kind, &p.Country, &p.BaseCurrency, &enc); err != nil {
		return domain.Platform{}, err
	}
	ref, err := open(r.cipher, enc, platformAAD(p.UserID))
	if err != nil {
		return domain.Platform{}, fmt.Errorf("decrypt account_ref of platform %d: %w", p.ID, err)
	}
	p.AccountRef = ref
	return p, nil
}

func (r *PlatformRepo) Get(ctx context.Context, userID, id int64) (domain.Platform, error) {
	p, err := r.scan(r.pool.QueryRow(ctx,
		`SELECT `+platformCols+` FROM platforms WHERE id = $1 AND user_id = $2`, id, userID))
	if err != nil {
		return domain.Platform{}, wrapErr("get platform", err, nil)
	}
	return p, nil
}

func (r *PlatformRepo) List(ctx context.Context, userID int64) ([]domain.Platform, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+platformCols+` FROM platforms WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, wrapErr("list platforms", err, nil)
	}
	defer rows.Close()
	out := []domain.Platform{}
	for rows.Next() {
		p, err := r.scan(rows)
		if err != nil {
			return nil, wrapErr("list platforms", err, nil)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("list platforms", err, nil)
	}
	return out, nil
}

func (r *PlatformRepo) Update(ctx context.Context, p domain.Platform) error {
	enc, err := seal(r.cipher, p.AccountRef, platformAAD(p.UserID))
	if err != nil {
		return fmt.Errorf("update platform: encrypt account_ref: %w", err)
	}
	return execOne(ctx, r.pool, "update platform", domain.ErrNotFound, `
		UPDATE platforms SET name = $3, kind = $4, country = $5, base_currency = $6, account_ref_enc = $7
		WHERE id = $1 AND user_id = $2`,
		p.ID, p.UserID, p.Name, p.Kind, p.Country, p.BaseCurrency, enc)
}

func (r *PlatformRepo) Delete(ctx context.Context, userID, id int64) error {
	return execOne(ctx, r.pool, "delete platform", domain.ErrConflict,
		`DELETE FROM platforms WHERE id = $1 AND user_id = $2`, id, userID)
}
