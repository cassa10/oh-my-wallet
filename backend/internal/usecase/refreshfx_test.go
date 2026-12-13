package usecase

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
	"github.com/shopspring/decimal"
)

type fakeProvider struct {
	name   string
	quotes []domain.FXQuote
	err    error
	asked  [][]domain.FXKind
	onCall func()
}

func (f *fakeProvider) Name() string { return f.name }

func (f *fakeProvider) Fetch(_ context.Context, kinds []domain.FXKind) ([]domain.FXQuote, error) {
	// Keeps kinds uncopied so tests catch a caller that mutates the slice afterwards.
	f.asked = append(f.asked, kinds)
	if f.onCall != nil {
		f.onCall()
	}
	return f.quotes, f.err
}

type fakeRepo struct {
	saved []domain.FXQuote
	err   error
}

func (r *fakeRepo) Save(_ context.Context, q domain.FXQuote) error {
	if r.err != nil {
		return r.err
	}
	r.saved = append(r.saved, q)
	return nil
}

func (r *fakeRepo) Latest(context.Context, domain.FXKind) (domain.FXQuote, error) {
	return domain.FXQuote{}, domain.ErrNotFound
}

// Unused by RefreshFX tests.
func (r *fakeRepo) At(context.Context, domain.FXKind, time.Time, time.Duration) (domain.FXQuote, error) {
	return domain.FXQuote{}, domain.ErrNotFound
}

func quote(kind domain.FXKind, source, buy, sell string) domain.FXQuote {
	return domain.FXQuote{
		Kind:   kind,
		FXRate: domain.FXRate{Buy: decimal.RequireFromString(buy), Sell: decimal.RequireFromString(sell)},
		Source: source,
	}
}

func TestRefreshFXFallbackPerKind(t *testing.T) {
	a := &fakeProvider{name: "a", quotes: []domain.FXQuote{quote(domain.FXOficial, "a", "1000", "1010")}}
	b := &fakeProvider{name: "b", quotes: []domain.FXQuote{quote(domain.FXMEP, "b", "1100", "1110")}}
	repo := &fakeRepo{}

	err := RefreshFX(context.Background(), []domain.FXProvider{a, b}, repo, []domain.FXKind{domain.FXOficial, domain.FXMEP})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(repo.saved) != 2 || repo.saved[0].Kind != domain.FXOficial || repo.saved[1].Kind != domain.FXMEP {
		t.Fatalf("saved = %+v, want oficial then mep", repo.saved)
	}
	if want := [][]domain.FXKind{{domain.FXMEP}}; !slices.EqualFunc(b.asked, want, slices.Equal) {
		t.Fatalf("b asked %v, want only missing kinds %v", b.asked, want)
	}
	if want := [][]domain.FXKind{{domain.FXOficial, domain.FXMEP}}; !slices.EqualFunc(a.asked, want, slices.Equal) {
		t.Fatalf("a asked %v, want %v (slice mutated after Fetch?)", a.asked, want)
	}
}

func TestRefreshFXProviderErrorFallsBack(t *testing.T) {
	a := &fakeProvider{name: "a", err: errors.New("boom a")}
	b := &fakeProvider{name: "b", quotes: []domain.FXQuote{quote(domain.FXOficial, "b", "1000", "1010")}}
	repo := &fakeRepo{}

	if err := RefreshFX(context.Background(), []domain.FXProvider{a, b}, repo, []domain.FXKind{domain.FXOficial}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(repo.saved) != 1 || repo.saved[0].Source != "b" {
		t.Fatalf("saved = %+v, want only b's quote", repo.saved)
	}
	if want := [][]domain.FXKind{{domain.FXOficial}}; !slices.EqualFunc(b.asked, want, slices.Equal) {
		t.Fatalf("b asked %v, want %v", b.asked, want)
	}
}

func TestRefreshFXNoKinds(t *testing.T) {
	a := &fakeProvider{name: "a"}
	repo := &fakeRepo{}

	if err := RefreshFX(context.Background(), []domain.FXProvider{a}, repo, []domain.FXKind{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a.asked) != 0 || len(repo.saved) != 0 {
		t.Fatalf("work done with no kinds: calls=%d saved=%d", len(a.asked), len(repo.saved))
	}
}

func TestRefreshFXDedupesKinds(t *testing.T) {
	a := &fakeProvider{name: "a"}
	repo := &fakeRepo{}

	err := RefreshFX(context.Background(), []domain.FXProvider{a}, repo, []domain.FXKind{domain.FXOficial, domain.FXOficial})
	if want := [][]domain.FXKind{{domain.FXOficial}}; !slices.EqualFunc(a.asked, want, slices.Equal) {
		t.Fatalf("a asked %v, want %v", a.asked, want)
	}
	if err == nil || strings.Count(err.Error(), string(domain.FXOficial)) != 1 {
		t.Fatalf("err = %v, want error naming %q once", err, domain.FXOficial)
	}
}

func TestRefreshFXDiscardsInvalidQuote(t *testing.T) {
	kinds := []domain.FXKind{domain.FXOficial}
	invalid := map[string]domain.FXQuote{
		"sell zero":     quote(domain.FXOficial, "a", "1000", "0"),
		"sell negative": quote(domain.FXOficial, "a", "1000", "-1"),
		"buy zero":      quote(domain.FXOficial, "a", "0", "1010"),
	}
	for name, bad := range invalid {
		t.Run(name+" uncovered", func(t *testing.T) {
			a := &fakeProvider{name: "a", quotes: []domain.FXQuote{bad}}
			repo := &fakeRepo{}
			err := RefreshFX(context.Background(), []domain.FXProvider{a}, repo, kinds)
			if err == nil || !strings.Contains(err.Error(), string(domain.FXOficial)) {
				t.Fatalf("err = %v, want error naming %q", err, domain.FXOficial)
			}
			if len(repo.saved) != 0 {
				t.Fatalf("saved invalid quote: %+v", repo.saved)
			}
		})
		t.Run(name+" falls back", func(t *testing.T) {
			a := &fakeProvider{name: "a", quotes: []domain.FXQuote{bad}}
			b := &fakeProvider{name: "b", quotes: []domain.FXQuote{quote(domain.FXOficial, "b", "1000", "1010")}}
			repo := &fakeRepo{}
			if err := RefreshFX(context.Background(), []domain.FXProvider{a, b}, repo, kinds); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(repo.saved) != 1 || repo.saved[0].Source != "b" {
				t.Fatalf("saved = %+v, want only b's quote", repo.saved)
			}
		})
	}
}

func TestRefreshFXAllProvidersFail(t *testing.T) {
	a := &fakeProvider{name: "a", err: errors.New("boom a")}
	b := &fakeProvider{name: "b", err: errors.New("boom b")}
	repo := &fakeRepo{}

	err := RefreshFX(context.Background(), []domain.FXProvider{a, b}, repo, []domain.FXKind{domain.FXOficial, domain.FXMEP})
	if err == nil {
		t.Fatal("want error when every provider fails")
	}
	for _, k := range []domain.FXKind{domain.FXOficial, domain.FXMEP} {
		if !strings.Contains(err.Error(), string(k)) {
			t.Fatalf("err %q does not name kind %q", err, k)
		}
	}
	if len(a.asked) != 1 || len(b.asked) != 1 {
		t.Fatalf("calls a=%d b=%d, want 1 each", len(a.asked), len(b.asked))
	}
	if len(repo.saved) != 0 {
		t.Fatalf("saved = %+v, want none", repo.saved)
	}
}

func TestRefreshFXFirstCoversAll(t *testing.T) {
	a := &fakeProvider{name: "a", quotes: []domain.FXQuote{
		quote(domain.FXOficial, "a", "1000", "1010"),
		quote(domain.FXMEP, "a", "1100", "1110"),
	}}
	b := &fakeProvider{name: "b", quotes: []domain.FXQuote{quote(domain.FXOficial, "b", "1", "2")}}
	repo := &fakeRepo{}

	err := RefreshFX(context.Background(), []domain.FXProvider{a, b}, repo, []domain.FXKind{domain.FXOficial, domain.FXMEP})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(b.asked) != 0 {
		t.Fatalf("b was called %d times, want 0", len(b.asked))
	}
	if len(repo.saved) != 2 {
		t.Fatalf("saved %d quotes, want 2", len(repo.saved))
	}
}

func TestRefreshFXIgnoresUnrequestedKind(t *testing.T) {
	a := &fakeProvider{name: "a", quotes: []domain.FXQuote{
		quote(domain.FXOficial, "a", "1000", "1010"),
		quote(domain.FXBlue, "a", "1300", "1310"),
	}}
	repo := &fakeRepo{}

	if err := RefreshFX(context.Background(), []domain.FXProvider{a}, repo, []domain.FXKind{domain.FXOficial}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(repo.saved) != 1 || repo.saved[0].Kind != domain.FXOficial {
		t.Fatalf("saved = %+v, want only oficial", repo.saved)
	}
}

func TestRefreshFXUnrequestedKindOnlyLeavesUncovered(t *testing.T) {
	a := &fakeProvider{name: "a", quotes: []domain.FXQuote{quote(domain.FXBlue, "a", "1300", "1310")}}
	repo := &fakeRepo{}

	err := RefreshFX(context.Background(), []domain.FXProvider{a}, repo, []domain.FXKind{domain.FXOficial})
	if err == nil || !strings.Contains(err.Error(), string(domain.FXOficial)) {
		t.Fatalf("err = %v, want error naming %q", err, domain.FXOficial)
	}
	if len(repo.saved) != 0 {
		t.Fatalf("saved = %+v, want none", repo.saved)
	}
}

func TestRefreshFXSaveErrorFailsFast(t *testing.T) {
	errDB := errors.New("db down")
	a := &fakeProvider{name: "a", quotes: []domain.FXQuote{quote(domain.FXOficial, "a", "1000", "1010")}}
	b := &fakeProvider{name: "b", quotes: []domain.FXQuote{quote(domain.FXMEP, "b", "1100", "1110")}}
	repo := &fakeRepo{err: errDB}

	err := RefreshFX(context.Background(), []domain.FXProvider{a, b}, repo, []domain.FXKind{domain.FXOficial, domain.FXMEP})
	if !errors.Is(err, errDB) {
		t.Fatalf("err = %v, want wrapped %v", err, errDB)
	}
	if len(b.asked) != 0 {
		t.Fatalf("b was called %d times after save failure, want 0", len(b.asked))
	}
}

func TestRefreshFXContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a := &fakeProvider{name: "a", quotes: []domain.FXQuote{quote(domain.FXOficial, "a", "1000", "1010")}}
	repo := &fakeRepo{}

	err := RefreshFX(ctx, []domain.FXProvider{a}, repo, []domain.FXKind{domain.FXOficial})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(a.asked) != 0 || len(repo.saved) != 0 {
		t.Fatalf("work done after cancel: calls=%d saved=%d", len(a.asked), len(repo.saved))
	}
}

func TestRefreshFXContextCanceledDuringFetch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &fakeProvider{name: "a", err: errors.New("context canceled"), onCall: cancel}
	repo := &fakeRepo{}

	err := RefreshFX(ctx, []domain.FXProvider{a}, repo, []domain.FXKind{domain.FXOficial})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
