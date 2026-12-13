package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/crypto"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// TransactionRepo implements domain.TransactionRepo; notes are encrypted at app level.
type TransactionRepo struct {
	pool   *pgxpool.Pool
	cipher *crypto.Cipher
}

var _ domain.TransactionRepo = (*TransactionRepo)(nil)

func NewTransactionRepo(pool *pgxpool.Pool, cipher *crypto.Cipher) *TransactionRepo {
	return &TransactionRepo{pool: pool, cipher: cipher}
}

// fxKinds are the snapshot kinds, in column order: fx_<kind>_buy, _sell, _source.
var fxKinds = []domain.FXKind{domain.FXOficial, domain.FXMEP, domain.FXCCL, domain.FXCripto}

var (
	// txWriteCols are the columns written by Create and Update, in args order.
	txWriteCols = "user_id, platform_id, asset_id, side, quantity, price, currency, notes_enc, executed_at" + fxCols()
	txWriteVals = placeholders(strings.Count(txWriteCols, ",") + 1)
	txReadCols  = "id, " + txWriteCols
)

func fxCols() string {
	var b strings.Builder
	for _, k := range fxKinds {
		fmt.Fprintf(&b, ", fx_%[1]s_buy, fx_%[1]s_sell, fx_%[1]s_source", k)
	}
	return b.String()
}

// placeholders returns "$1, $2, ..., $n".
func placeholders(n int) string {
	p := make([]string, n)
	for i := range p {
		p[i] = fmt.Sprintf("$%d", i+1)
	}
	return strings.Join(p, ", ")
}

func notesAAD(userID int64) []byte { return crypto.AAD("transactions", "notes_enc", userID) }

// writeArgs lists the values of txWriteCols; an absent FX kind is NULL in its three columns.
func (r *TransactionRepo) writeArgs(t domain.TxRecord) ([]any, error) {
	notes, err := seal(r.cipher, t.Notes, notesAAD(t.UserID))
	if err != nil {
		return nil, fmt.Errorf("encrypt notes: %w", err)
	}
	args := []any{t.UserID, t.PlatformID, t.AssetID, t.Kind, t.Quantity, t.Price, t.Currency, notes, t.ExecutedAt}
	for _, k := range fxKinds {
		if p, ok := t.FX[k]; ok {
			args = append(args, p.Buy, p.Sell, p.Source)
		} else {
			args = append(args, nil, nil, nil)
		}
	}
	return args, nil
}

func (r *TransactionRepo) scan(row rowScanner) (domain.TxRecord, error) {
	var t domain.TxRecord
	var notes []byte
	type fxRow struct {
		buy, sell decimal.NullDecimal
		source    *string
	}
	fx := make([]fxRow, len(fxKinds))
	dest := []any{&t.ID, &t.UserID, &t.PlatformID, &t.AssetID, &t.Kind, &t.Quantity, &t.Price, &t.Currency, &notes, &t.ExecutedAt}
	for i := range fx {
		dest = append(dest, &fx[i].buy, &fx[i].sell, &fx[i].source)
	}
	if err := row.Scan(dest...); err != nil {
		return domain.TxRecord{}, err
	}
	var err error
	if t.Notes, err = open(r.cipher, notes, notesAAD(t.UserID)); err != nil {
		return domain.TxRecord{}, fmt.Errorf("decrypt notes of transaction %d: %w", t.ID, err)
	}
	t.FX = domain.FXSnapshot{}
	for i, k := range fxKinds {
		c := fx[i]
		if !c.buy.Valid && !c.sell.Valid && c.source == nil {
			continue
		}
		p := domain.FXPoint{Buy: c.buy.Decimal, Sell: c.sell.Decimal}
		if c.source != nil {
			p.Source = *c.source
		}
		t.FX[k] = p
	}
	return t, nil
}

func (r *TransactionRepo) Create(ctx context.Context, t domain.TxRecord) (domain.TxRecord, error) {
	args, err := r.writeArgs(t)
	if err != nil {
		return domain.TxRecord{}, fmt.Errorf("create transaction: %w", err)
	}
	err = r.pool.QueryRow(ctx,
		`INSERT INTO transactions (`+txWriteCols+`) VALUES (`+txWriteVals+`) RETURNING id`, args...).Scan(&t.ID)
	if err != nil {
		return domain.TxRecord{}, wrapErr("create transaction", err, domain.ErrNotFound)
	}
	return t, nil
}

func (r *TransactionRepo) Get(ctx context.Context, userID, id int64) (domain.TxRecord, error) {
	t, err := r.scan(r.pool.QueryRow(ctx,
		`SELECT `+txReadCols+` FROM transactions WHERE id = $1 AND user_id = $2`, id, userID))
	if err != nil {
		return domain.TxRecord{}, wrapErr("get transaction", err, nil)
	}
	return t, nil
}

func (r *TransactionRepo) List(ctx context.Context, userID int64, f domain.TxFilter) ([]domain.TxRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+txReadCols+` FROM transactions
		WHERE user_id = $1 AND ($2::bigint = 0 OR platform_id = $2) AND ($3::bigint = 0 OR asset_id = $3)
		ORDER BY executed_at DESC, id DESC`, userID, f.PlatformID, f.AssetID)
	if err != nil {
		return nil, wrapErr("list transactions", err, nil)
	}
	defer rows.Close()
	out := []domain.TxRecord{}
	for rows.Next() {
		t, err := r.scan(rows)
		if err != nil {
			return nil, wrapErr("list transactions", err, nil)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("list transactions", err, nil)
	}
	return out, nil
}

func (r *TransactionRepo) Update(ctx context.Context, t domain.TxRecord) error {
	args, err := r.writeArgs(t)
	if err != nil {
		return fmt.Errorf("update transaction: %w", err)
	}
	// user_id is both set (to itself, same $1) and the ownership filter.
	return execOne(ctx, r.pool, "update transaction", domain.ErrNotFound,
		fmt.Sprintf(`UPDATE transactions SET (%s) = (%s) WHERE id = $%d AND user_id = $1`, txWriteCols, txWriteVals, len(args)+1),
		append(args, t.ID)...)
}

func (r *TransactionRepo) Delete(ctx context.Context, userID, id int64) error {
	return execOne(ctx, r.pool, "delete transaction", domain.ErrConflict,
		`DELETE FROM transactions WHERE id = $1 AND user_id = $2`, id, userID)
}
