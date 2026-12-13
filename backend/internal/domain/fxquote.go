package domain

import (
	"context"
	"errors"
	"time"
)

var ErrNotFound = errors.New("not found")

type FXKind string

const (
	FXOficial FXKind = "oficial"
	FXMEP     FXKind = "mep"
	FXCCL     FXKind = "ccl"
	FXCripto  FXKind = "cripto"
	FXBlue    FXKind = "blue"
)

// FXQuote is an FXRate of one kind, as quoted by one source at one time.
type FXQuote struct {
	Kind FXKind
	FXRate
	Source   string
	QuotedAt time.Time
}

// FXProvider is the port to one external FX source.
type FXProvider interface {
	Name() string
	// Fetch returns quotes only for the kinds this provider supports.
	Fetch(ctx context.Context, kinds []FXKind) ([]FXQuote, error)
}

// FXRateRepo is the persistence port for FX quotes.
type FXRateRepo interface {
	// Save is idempotent per (Kind, Source, QuotedAt): a repeat overwrites Buy and Sell.
	Save(ctx context.Context, q FXQuote) error
	// Latest returns the most recent quote of kind, or ErrNotFound.
	Latest(ctx context.Context, kind FXKind) (FXQuote, error)
	// At returns the latest quote of kind with QuotedAt <= at and at-QuotedAt <= maxAge,
	// or ErrNotFound.
	At(ctx context.Context, kind FXKind, at time.Time, maxAge time.Duration) (FXQuote, error)
}
