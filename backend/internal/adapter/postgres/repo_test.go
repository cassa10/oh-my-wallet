package postgres

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// No database needed: wrapErr only inspects the error value.
func TestWrapErr(t *testing.T) {
	pg := func(code string) error { return &pgconn.PgError{Code: code} }
	generic := errors.New("connection reset")
	domainErrs := []error{domain.ErrConflict, domain.ErrNotFound, domain.ErrInvalid}

	for name, tc := range map[string]struct {
		err, fk error
		want    error // nil: must stay unmapped
	}{
		"unique violation":             {pg("23505"), nil, domain.ErrConflict},
		"check violation":              {pg("23514"), nil, domain.ErrInvalid},
		"fk violation on write":        {pg("23503"), domain.ErrNotFound, domain.ErrNotFound},
		"fk violation on delete":       {pg("23503"), domain.ErrConflict, domain.ErrConflict},
		"fk violation without fk":      {pg("23503"), nil, nil},
		"no rows":                      {pgx.ErrNoRows, nil, domain.ErrNotFound},
		"wrapped pg error":             {fmt.Errorf("outer: %w", pg("23505")), nil, domain.ErrConflict},
		"unrelated pg code":            {pg("42P01"), domain.ErrNotFound, nil},
		"generic error":                {generic, domain.ErrNotFound, nil},
		"generic error on delete (fk)": {generic, domain.ErrConflict, nil},
	} {
		got := wrapErr("op", tc.err, tc.fk)
		if !errors.Is(got, tc.err) && tc.want == nil {
			t.Errorf("%s: err = %v, want it to wrap the original error", name, got)
		}
		for _, d := range domainErrs {
			if is := errors.Is(got, d); is != (d == tc.want) {
				t.Errorf("%s: errors.Is(%v, %v) = %v, want %v", name, got, d, is, d == tc.want)
			}
		}
	}
}
