package mock

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

var allKinds = []domain.FXKind{domain.FXOficial, domain.FXMEP, domain.FXCCL, domain.FXCripto, domain.FXBlue}

func TestName(t *testing.T) {
	if got := New().Name(); got != "mock" {
		t.Errorf("Name() = %q, want %q", got, "mock")
	}
}

func TestFetchOneValidQuotePerKind(t *testing.T) {
	quotes, err := New().Fetch(context.Background(), allKinds)
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes) != len(allKinds) {
		t.Fatalf("got %d quotes, want %d", len(quotes), len(allKinds))
	}
	for i, q := range quotes {
		if q.Kind != allKinds[i] {
			t.Errorf("quote %d: kind %s, want %s", i, q.Kind, allKinds[i])
		}
		if q.Source != "mock" {
			t.Errorf("%s: source %q, want %q", q.Kind, q.Source, "mock")
		}
		if q.QuotedAt.IsZero() || q.QuotedAt.Location() != time.UTC {
			t.Errorf("%s: QuotedAt %s, want non-zero UTC", q.Kind, q.QuotedAt)
		}
		if !q.Buy.GreaterThan(decimal.Zero) || !q.Buy.LessThan(q.Sell) {
			t.Errorf("%s: want 0 < buy < sell, got buy %s sell %s", q.Kind, q.Buy, q.Sell)
		}
	}
}

func TestFetchSkipsUnsupportedKind(t *testing.T) {
	kinds := []domain.FXKind{domain.FXMEP, domain.FXKind("bitcoin"), domain.FXBlue}
	quotes, err := New().Fetch(context.Background(), kinds)
	if err != nil {
		t.Fatal(err)
	}
	var got []domain.FXKind
	for _, q := range quotes {
		got = append(got, q.Kind)
	}
	want := []domain.FXKind{domain.FXMEP, domain.FXBlue}
	if !slices.Equal(got, want) {
		t.Errorf("kinds = %v, want %v", got, want)
	}
}

func TestFetchEmptyKinds(t *testing.T) {
	quotes, err := New().Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes) != 0 {
		t.Errorf("got %d quotes, want none", len(quotes))
	}
}

func TestFetchQuotedAtWithinCall(t *testing.T) {
	before := time.Now().UTC()
	quotes, err := New().Fetch(context.Background(), allKinds)
	after := time.Now().UTC()
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes) != len(allKinds) {
		t.Fatalf("got %d quotes, want %d", len(quotes), len(allKinds))
	}
	for _, q := range quotes {
		if q.QuotedAt.Before(before) || q.QuotedAt.After(after) {
			t.Errorf("%s: QuotedAt %s, want between %s and %s", q.Kind, q.QuotedAt, before, after)
		}
		if q.QuotedAt.Location() != time.UTC {
			t.Errorf("%s: QuotedAt location %s, want UTC", q.Kind, q.QuotedAt.Location())
		}
	}
}
