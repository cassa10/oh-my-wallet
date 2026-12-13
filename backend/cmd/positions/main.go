// Command positions converts local broker exports and reconciles position snapshots.
package main

import (
	"archive/zip"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

var header = strings.Split("platform,ticker,asset_type,quantity,currency,average_cost,market_price,quoted_at", ",")
var unsigned = regexp.MustCompile(`^[0-9]{1,60}([.][0-9]{1,30})?$`)

type identity struct{ platform, ticker, kind, currency string }
type position struct {
	identity
	quantity, cost, price decimal.Decimal
	date                  string
}

func (p position) value() decimal.Decimal { return p.quantity.Mul(p.price) }
func (p position) fields() []string {
	return []string{p.platform, p.ticker, p.kind, p.quantity.String(), p.currency, p.cost.String(), p.price.String(), p.date}
}

func parse(row []string) (position, error) {
	if len(row) != len(header) {
		return position{}, errors.New("se esperaban ocho columnas")
	}
	for i, v := range row {
		row[i] = strings.TrimSpace(v)
	}
	p := position{identity: identity{row[0], strings.ToUpper(row[1]), row[2], row[4]}, date: row[7]}
	for _, s := range []string{p.platform, p.ticker} {
		if s == "" || strings.ContainsAny(s, "\r\n\t") || strings.ContainsAny(s[:1], "=+-@") {
			return position{}, errors.New("plataforma o ticker inválido")
		}
	}
	switch p.kind {
	case "cedear", "stock", "bond", "fund", "crypto", "cash":
	default:
		return position{}, errors.New("tipo desconocido")
	}
	if p.currency != "ARS" && p.currency != "USD" {
		return position{}, errors.New("moneda desconocida")
	}
	if _, err := time.Parse(time.DateOnly, p.date); err != nil {
		return position{}, errors.New("fecha inválida")
	}
	for i, d := range map[int]*decimal.Decimal{3: &p.quantity, 5: &p.cost, 6: &p.price} {
		if !unsigned.MatchString(row[i]) {
			return position{}, fmt.Errorf("%s inválido", header[i])
		}
		*d = decimal.RequireFromString(row[i])
	}
	if p.quantity.IsZero() {
		return position{}, errors.New("cantidad cero")
	}
	return p, nil
}

func readCSV(r io.Reader) ([]position, error) {
	reader := csv.NewReader(r)
	h, err := reader.Read()
	if err != nil {
		return nil, err
	}
	h[0] = strings.TrimPrefix(h[0], "\uFEFF")
	if !slices.Equal(h, header) {
		return nil, errors.New("encabezado CSV inválido")
	}
	var rows []position
	seen := map[identity]int{}
	for i := 2; ; i++ {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		p, err := parse(row)
		if err != nil {
			return nil, fmt.Errorf("fila %d: %w", i, err)
		}
		if prev, ok := seen[p.identity]; ok {
			return nil, fmt.Errorf("filas duplicadas %d y %d", prev, i)
		}
		seen[p.identity] = i
		rows = append(rows, p)
	}
	if len(rows) == 0 {
		return nil, errors.New("archivo sin posiciones")
	}
	return rows, nil
}

// diff compares quantities and acquisition costs. Market prices can change between exports.
func diff(current, previous []position) int {
	old := map[identity]position{}
	for _, p := range previous {
		old[p.identity] = p
	}
	count := 0
	for _, p := range current {
		other, ok := old[p.identity]
		if !ok || !p.quantity.Equal(other.quantity) || !p.cost.Equal(other.cost) {
			count++
		}
		delete(old, p.identity)
	}
	return count + len(old)
}

func load(path string) ([]position, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("no se pudo abrir el CSV")
	}
	defer f.Close()
	return readCSV(f)
}

func run() error {
	file := flag.String("balanz", "", "XLSX de tenencias")
	platform := flag.String("platform", "Balanz", "plataforma de origen")
	compare := flag.String("compare", "", "otro CSV para conciliar")
	flag.Parse()
	if *file != "" && flag.NArg() == 0 && *compare == "" {
		z, err := zip.OpenReader(*file)
		if err != nil {
			return errors.New("no se pudo abrir el XLSX")
		}
		defer z.Close()
		return convert(&z.Reader, *platform, os.Stdout)
	}
	if flag.NArg() != 1 || *file != "" {
		return errors.New("usar -balanz archivo.xlsx o [-compare anterior.csv] actual.csv")
	}
	rows, err := load(flag.Arg(0))
	if err != nil {
		return err
	}
	if *compare != "" {
		prior, err := load(*compare)
		if err != nil {
			return err
		}
		if n := diff(rows, prior); n != 0 {
			return fmt.Errorf("%d posiciones con diferencias de cantidad, costo o presencia", n)
		}
	}
	fmt.Printf("%d posiciones válidas, sin duplicados\n", len(rows))
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
