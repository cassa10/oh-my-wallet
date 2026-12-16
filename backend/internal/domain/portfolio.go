package domain

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

var (
	// ErrConflict: the data is in use or duplicated.
	ErrConflict = errors.New("conflict")
	// ErrInvalid: the input violates a schema rule; Validate wraps it with the field.
	ErrInvalid = errors.New("invalid input")
)

// DefaultFXMaxAge is how old an FX quote may be to fill a transaction snapshot.
const DefaultFXMaxAge = 72 * time.Hour

type PlatformKind string

const (
	PlatformBrokerLocal    PlatformKind = "broker_local"
	PlatformBrokerIntl     PlatformKind = "broker_intl"
	PlatformExchangeCrypto PlatformKind = "exchange_crypto"
	PlatformBank           PlatformKind = "bank"
	PlatformWallet         PlatformKind = "wallet"
)

type AssetKind string

const (
	AssetStock  AssetKind = "stock"
	AssetCedear AssetKind = "cedear"
	AssetBond   AssetKind = "bond"
	AssetCrypto AssetKind = "crypto"
	AssetFund   AssetKind = "fund"
	AssetCash   AssetKind = "cash"
)

// TxKind is the kind of a stored transaction. Not Side: Side only feeds CalcPosition.
type TxKind string

const (
	TxBuy      TxKind = "buy"
	TxSell     TxKind = "sell"
	TxDeposit  TxKind = "deposit"
	TxWithdraw TxKind = "withdraw"
	TxDividend TxKind = "dividend"
	TxCoupon   TxKind = "coupon"
	TxFee      TxKind = "fee"
)

// Platform is where assets are held. AccountRef is plaintext here; the adapter encrypts it.
type Platform struct {
	ID           int64
	UserID       int64
	Name         string
	Kind         PlatformKind
	Country      string
	BaseCurrency Currency
	AccountRef   string
}

// Asset is the global catalog entry (no UserID). CedearRatio is only set for cedears.
type Asset struct {
	ID          int64
	Ticker      string
	Kind        AssetKind
	Currency    Currency
	CedearRatio decimal.Decimal
	Underlying  string
}

// FXPoint is one quote frozen into a transaction.
type FXPoint struct {
	Buy    decimal.Decimal
	Sell   decimal.Decimal
	Source string
}

// FXSnapshot holds the quotes of the moment; an absent kind is NULL in the DB.
// Only oficial, mep, ccl and cripto are allowed.
type FXSnapshot map[FXKind]FXPoint

// TxRecord is a stored transaction (named so because Transaction feeds CalcPosition).
// Price is per unit, in Currency. Notes is plaintext here; the adapter encrypts it.
type TxRecord struct {
	ID         int64
	UserID     int64
	PlatformID int64
	AssetID    int64
	Kind       TxKind
	Quantity   decimal.Decimal
	Price      decimal.Decimal
	Currency   Currency
	Notes      string
	ExecutedAt time.Time
	FX         FXSnapshot
}

// Price is the market price of an asset per unit, quoted by Source ("manual" allowed).
type Price struct {
	ID       int64
	UserID   int64
	AssetID  int64
	Price    decimal.Decimal
	Currency Currency
	Source   string
	QuotedAt time.Time
}

func (c Currency) valid() bool { return c == ARS || c == USD }

// maxDecExp bounds the exponent of an input decimal, zero included: a huge one makes
// Cmp, Add or String allocate a giant 10^n.
const maxDecExp = 30

func checkExp(name string, d decimal.Decimal) error {
	if e := d.Exponent(); e < -maxDecExp || e > maxDecExp {
		return fmt.Errorf("%w: %s exponent %d out of range [-%d, %d]", ErrInvalid, name, e, maxDecExp, maxDecExp)
	}
	return nil
}

func (p Platform) Validate() error {
	switch p.Kind {
	case PlatformBrokerLocal, PlatformBrokerIntl, PlatformExchangeCrypto, PlatformBank, PlatformWallet:
	default:
		return fmt.Errorf("%w: kind %q", ErrInvalid, p.Kind)
	}
	if !p.BaseCurrency.valid() {
		return fmt.Errorf("%w: base_currency %q", ErrInvalid, p.BaseCurrency)
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: name is empty", ErrInvalid)
	}
	return nil
}

// Normalize returns the asset as it is stored: only a cedear keeps its ratio.
func (a Asset) Normalize() Asset {
	if a.Kind != AssetCedear {
		a.CedearRatio = decimal.Zero
	}
	return a
}

func (a Asset) Validate() error {
	if strings.TrimSpace(a.Ticker) == "" {
		return fmt.Errorf("%w: ticker is empty", ErrInvalid)
	}
	switch a.Kind {
	case AssetStock, AssetCedear, AssetBond, AssetCrypto, AssetFund, AssetCash:
	default:
		return fmt.Errorf("%w: kind %q", ErrInvalid, a.Kind)
	}
	if !a.Currency.valid() {
		return fmt.Errorf("%w: currency %q", ErrInvalid, a.Currency)
	}
	if err := checkExp("cedear_ratio", a.CedearRatio); err != nil {
		return err
	}
	if a.Kind == AssetCedear && !a.CedearRatio.IsPositive() {
		return fmt.Errorf("%w: cedear_ratio must be > 0 for a cedear", ErrInvalid)
	}
	return nil
}

func (r TxRecord) Validate() error {
	switch r.Kind {
	case TxBuy, TxSell, TxDeposit, TxWithdraw, TxDividend, TxCoupon, TxFee:
	default:
		return fmt.Errorf("%w: kind %q", ErrInvalid, r.Kind)
	}
	if err := checkExp("quantity", r.Quantity); err != nil {
		return err
	}
	if err := checkExp("price", r.Price); err != nil {
		return err
	}
	if !r.Quantity.IsPositive() {
		return fmt.Errorf("%w: quantity must be > 0", ErrInvalid)
	}
	if r.Price.IsNegative() {
		return fmt.Errorf("%w: price must be >= 0", ErrInvalid)
	}
	if !r.Currency.valid() {
		return fmt.Errorf("%w: currency %q", ErrInvalid, r.Currency)
	}
	// A zero time passes the DB NOT NULL but breaks ordering and FX lookup.
	if r.ExecutedAt.IsZero() {
		return fmt.Errorf("%w: executed_at is zero", ErrInvalid)
	}
	for k, p := range r.FX {
		if !isSnapshotKind(k) {
			return fmt.Errorf("%w: fx kind %q not allowed in a snapshot", ErrInvalid, k)
		}
		if err := checkExp(fmt.Sprintf("fx %s buy", k), p.Buy); err != nil {
			return err
		}
		if err := checkExp(fmt.Sprintf("fx %s sell", k), p.Sell); err != nil {
			return err
		}
		if !p.Buy.IsPositive() || !p.Sell.IsPositive() {
			return fmt.Errorf("%w: fx %s buy and sell must be > 0", ErrInvalid, k)
		}
		if p.Source == "" {
			return fmt.Errorf("%w: fx %s source is empty", ErrInvalid, k)
		}
	}
	return nil
}

func (p Price) Validate() error {
	if err := checkExp("price", p.Price); err != nil {
		return err
	}
	if p.Price.IsNegative() {
		return fmt.Errorf("%w: price must be >= 0", ErrInvalid)
	}
	if !p.Currency.valid() {
		return fmt.Errorf("%w: currency %q", ErrInvalid, p.Currency)
	}
	if p.Source == "" {
		return fmt.Errorf("%w: source is empty", ErrInvalid)
	}
	if p.QuotedAt.IsZero() {
		return fmt.Errorf("%w: quoted_at is zero", ErrInvalid)
	}
	return nil
}

var snapshotKinds = []FXKind{FXOficial, FXMEP, FXCCL, FXCripto}

func isSnapshotKind(k FXKind) bool {
	for _, s := range snapshotKinds {
		if s == k {
			return true
		}
	}
	return false
}

// ResolveFX merges the snapshot of a transaction: per kind, the explicit point
// wins; else the lookup quote; else the kind stays absent (lookup returned
// ErrNotFound). Any other lookup error aborts and is returned wrapped. The
// snapshot is never nil.
func ResolveFX(explicit FXSnapshot, lookup func(FXKind) (FXQuote, error)) (FXSnapshot, error) {
	out := FXSnapshot{}
	for k, p := range explicit {
		out[k] = p
	}
	for _, k := range snapshotKinds {
		if _, ok := out[k]; ok {
			continue
		}
		q, err := lookup(k)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return FXSnapshot{}, fmt.Errorf("fx lookup %s: %w", k, err)
		}
		out[k] = FXPoint{Buy: q.Buy, Sell: q.Sell, Source: q.Source}
	}
	return out, nil
}

// Repos below: every user-data method takes userID and must never cross users.
// Get, Update and Delete return ErrNotFound when the row is absent for that user.
// Delete returns ErrConflict when the row is still referenced.

// PlatformRepo persists platforms. Create returns the platform with its ID set.
type PlatformRepo interface {
	Create(ctx context.Context, p Platform) (Platform, error)
	Get(ctx context.Context, userID, id int64) (Platform, error)
	List(ctx context.Context, userID int64) ([]Platform, error)
	Update(ctx context.Context, p Platform) error
	Delete(ctx context.Context, userID, id int64) error
}

// AssetRepo persists the global asset catalog (no user scope: it assumes a single
// user until there is an admin). Create and Update return ErrConflict on a
// duplicate (ticker, kind, currency).
type AssetRepo interface {
	Create(ctx context.Context, a Asset) (Asset, error)
	Get(ctx context.Context, id int64) (Asset, error)
	List(ctx context.Context) ([]Asset, error)
	Update(ctx context.Context, a Asset) error
	Delete(ctx context.Context, id int64) error
}

// TxFilter narrows TransactionRepo.List; a zero field matches everything.
type TxFilter struct {
	PlatformID int64
	AssetID    int64
}

// TransactionRepo persists transactions. Create returns the record with its ID set.
// Create and Update return ErrNotFound when the platform, asset or user does not
// exist (foreign key).
type TransactionRepo interface {
	Create(ctx context.Context, r TxRecord) (TxRecord, error)
	Get(ctx context.Context, userID, id int64) (TxRecord, error)
	List(ctx context.Context, userID int64, f TxFilter) ([]TxRecord, error)
	Update(ctx context.Context, r TxRecord) error
	Delete(ctx context.Context, userID, id int64) error
}

// PriceRepo persists asset prices. Create returns the price with its ID set.
// Create and Update return ErrNotFound when the asset or user does not exist
// (foreign key) and ErrConflict on a duplicate (user, asset, source, quoted_at).
type PriceRepo interface {
	Create(ctx context.Context, p Price) (Price, error)
	Get(ctx context.Context, userID, id int64) (Price, error)
	// List returns the user's prices; assetID 0 means all assets.
	List(ctx context.Context, userID, assetID int64) ([]Price, error)
	Update(ctx context.Context, p Price) error
	Delete(ctx context.Context, userID, id int64) error
}

// OpeningRepo persists the openings of a user. Apply stores the upserts and the prices
// in one transaction: all of them or none. It returns ErrConflict when a platform or an
// asset of them does not exist (foreign key).
type OpeningRepo interface {
	List(ctx context.Context, userID int64) ([]Opening, error)
	Apply(ctx context.Context, userID int64, upserts []Opening, prices []Price) error
}
