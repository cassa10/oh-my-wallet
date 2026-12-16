// Package positionscsv reads the common CSV of broker holdings: one row per platform,
// ticker, asset type and currency, with the market price and the quotation date.
package positionscsv

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Header is the first line of the common CSV.
var Header = strings.Split("platform,ticker,asset_type,quantity,currency,average_cost,market_price,quoted_at", ",")

// Unsigned matches the numbers of the file: no sign, no exponent.
var Unsigned = regexp.MustCompile(`^[0-9]{1,60}([.][0-9]{1,30})?$`)

// Identity is what makes a row unique in a file.
type Identity struct{ Platform, Ticker, Kind, Currency string }

// Position is one valid row. Price is the market price, Cost the average acquisition
// cost, and Date the quotation date (YYYY-MM-DD).
type Position struct {
	Identity
	Quantity, Cost, Price decimal.Decimal
	Date                  string
}

func (p Position) Value() decimal.Decimal { return p.Quantity.Mul(p.Price) }

func (p Position) Fields() []string {
	return []string{p.Platform, p.Ticker, p.Kind, p.Quantity.String(), p.Currency, p.Cost.String(), p.Price.String(), p.Date}
}

func Parse(row []string) (Position, error) {
	if len(row) != len(Header) {
		return Position{}, errors.New("se esperaban ocho columnas")
	}
	for i, v := range row {
		row[i] = strings.TrimSpace(v)
	}
	p := Position{Identity: Identity{row[0], strings.ToUpper(row[1]), row[2], row[4]}, Date: row[7]}
	for _, s := range []string{p.Platform, p.Ticker} {
		if s == "" || strings.ContainsAny(s, "\r\n\t") || strings.ContainsAny(s[:1], "=+-@") {
			return Position{}, errors.New("plataforma o ticker inválido")
		}
	}
	switch p.Kind {
	case "cedear", "stock", "bond", "fund", "crypto", "cash":
	default:
		return Position{}, errors.New("tipo desconocido")
	}
	if p.Currency != "ARS" && p.Currency != "USD" {
		return Position{}, errors.New("moneda desconocida")
	}
	if _, err := time.Parse(time.DateOnly, p.Date); err != nil {
		return Position{}, errors.New("fecha inválida")
	}
	// A slice, not a map: the first bad number in column order is the one reported.
	for _, f := range []struct {
		col int
		dst *decimal.Decimal
	}{{3, &p.Quantity}, {5, &p.Cost}, {6, &p.Price}} {
		if !Unsigned.MatchString(row[f.col]) {
			return Position{}, fmt.Errorf("%s inválido", Header[f.col])
		}
		*f.dst = decimal.RequireFromString(row[f.col])
	}
	if p.Quantity.IsZero() {
		return Position{}, errors.New("cantidad cero")
	}
	return p, nil
}

// Read parses a whole file. The header must match and every identity must be unique.
func Read(r io.Reader) ([]Position, error) {
	reader := csv.NewReader(r)
	h, err := reader.Read()
	if err == io.EOF {
		return nil, errors.New("archivo vacío")
	}
	if err != nil {
		return nil, err
	}
	h[0] = strings.TrimPrefix(h[0], "\uFEFF")
	if !slices.Equal(h, Header) {
		return nil, errors.New("encabezado CSV inválido")
	}
	var rows []Position
	seen := map[Identity]int{}
	for i := 2; ; i++ {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		p, err := Parse(row)
		if err != nil {
			return nil, fmt.Errorf("fila %d: %w", i, err)
		}
		if prev, ok := seen[p.Identity]; ok {
			return nil, fmt.Errorf("filas duplicadas %d y %d", prev, i)
		}
		seen[p.Identity] = i
		rows = append(rows, p)
	}
	if len(rows) == 0 {
		return nil, errors.New("archivo sin posiciones")
	}
	return rows, nil
}
