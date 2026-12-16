package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/positionscsv"
)

type cell struct {
	Ref   string `xml:"r,attr"`
	Type  string `xml:"t,attr"`
	Value string `xml:"v"`
}
type sheet struct {
	Rows []struct {
		Cells []cell `xml:"c"`
	} `xml:"sheetData>row"`
}

// The Balanz export stores strings directly in v, with numeric cells in decimal notation.
func convert(z *zip.Reader, platform string, out io.Writer) error {
	f, err := z.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		return err
	}
	defer f.Close()
	var s sheet
	if err := xml.NewDecoder(io.LimitReader(f, 16<<20)).Decode(&s); err != nil {
		return err
	}
	if len(s.Rows) < 2 {
		return errors.New("sin tenencias")
	}
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write(positionscsv.Header); err != nil {
		return err
	}
	for i, r := range s.Rows {
		var cols [17]string
		for _, c := range r.Cells {
			if len(c.Ref) < 2 || c.Ref[0] < 'A' || c.Ref[0] > 'Q' || c.Ref[1] < '0' || c.Ref[1] > '9' || c.Type == "s" || c.Type == "inlineStr" {
				return fmt.Errorf("fila %d: formato de celda inesperado", i+1)
			}
			cols[c.Ref[0]-'A'] = strings.TrimSpace(c.Value)
		}
		if i == 0 {
			expected := strings.Split("Ticker,Tipo de Instrumento,Descripcion,Nominales,Garantías,Precio,Fecha,Porcentaje de tenencia,Precio promedio de compra,Valor actual,Valor inicial,Rendimiento,Variación (%),Porcentaje de rendimiento,Días promedio de tenencia,TNA,Moneda", ",")
			if !slices.Equal(cols[:], expected) {
				return errors.New("encabezado Balanz inesperado")
			}
			continue
		}
		if strings.Join(cols[:], "") == "" {
			continue
		}
		kind := map[string]string{"cedears": "cedear", "cedear": "cedear", "acciones": "stock", "bonos": "bond", "fci": "fund"}[strings.ToLower(cols[1])]
		currency := map[string]string{"pesos": "ARS", "ars": "ARS", "dólares": "USD", "usd": "USD"}[strings.ToLower(cols[16])]
		date, err := time.Parse("02/01/2006", cols[6])
		if err != nil {
			return fmt.Errorf("fila %d: fecha inválida", i+1)
		}
		p, err := positionscsv.Parse([]string{platform, cols[0], kind, cols[3], currency, cols[8], cols[5], date.Format(time.DateOnly)})
		if err != nil {
			return fmt.Errorf("fila %d: %w", i+1, err)
		}
		if !positionscsv.Unsigned.MatchString(cols[9]) || !p.Value().Round(2).Equal(decimal.RequireFromString(cols[9]).Round(2)) {
			return fmt.Errorf("fila %d: revisar valor actual y unidad de precio", i+1)
		}
		if err := writer.Write(p.Fields()); err != nil {
			return err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return err
	}
	if _, err := positionscsv.Read(bytes.NewReader(buffer.Bytes())); err != nil {
		return err
	}
	_, err = io.Copy(out, &buffer)
	return err
}
