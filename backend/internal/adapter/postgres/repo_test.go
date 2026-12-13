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
		"unique violation":                      {pg("23505"), nil, domain.ErrConflict},
		"check violation":                       {pg("23514"), nil, domain.ErrInvalid},
		"NUL character (22021)":                 {pg("22021"), nil, domain.ErrInvalid},
		"untranslatable char (22P05)":           {pg("22P05"), nil, domain.ErrInvalid},
		"invalid datetime format (22007)":       {pg("22007"), nil, domain.ErrInvalid},
		"datetime field overflow (22008)":       {pg("22008"), nil, domain.ErrInvalid},
		"other class 22 stays unmapped (22P02)": {pg("22P02"), nil, nil},
		"not null violation (23502)":            {pg("23502"), nil, nil},
		"numeric out of range (22003)":          {pg("22003"), nil, domain.ErrInvalid},
		"fk violation on write":                 {pg("23503"), domain.ErrNotFound, domain.ErrNotFound},
		"fk violation on delete":                {pg("23503"), domain.ErrConflict, domain.ErrConflict},
		"fk violation without fk":               {pg("23503"), nil, nil},
		"no rows":                               {pgx.ErrNoRows, nil, domain.ErrNotFound},
		"wrapped pg error":                      {fmt.Errorf("outer: %w", pg("23505")), nil, domain.ErrConflict},
		"unrelated pg code":                     {pg("42P01"), domain.ErrNotFound, nil},
		"generic error":                         {generic, domain.ErrNotFound, nil},
		"generic error on delete (fk)":          {generic, domain.ErrConflict, nil},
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
