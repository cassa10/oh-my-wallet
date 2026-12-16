package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/positionscsv"
)

const columns = "platform,ticker,asset_type,quantity,currency,average_cost,market_price,quoted_at\n"
const valid = "Broker,AAA,cedear,2.5,ARS,4,10,2026-12-12\n"

func TestCSV(t *testing.T) {
	for _, s := range []string{columns, columns + valid + valid, columns + strings.Replace(valid, "2.5", "0", 1), columns + strings.Replace(valid, "ARS", "EUR", 1), columns + strings.Replace(valid, "10,", "1e1000000,", 1), columns + strings.Replace(valid, "12-12", "02-30", 1)} {
		if _, err := positionscsv.Read(strings.NewReader(s)); err == nil {
			t.Fatal(s)
		}
	}
	rows, err := positionscsv.Read(strings.NewReader(columns + valid))
	if err != nil || len(rows) != 1 || rows[0].Value().String() != "25" {
		t.Fatal(rows, err)
	}
	if diff(rows, rows) != 0 || diff(rows, nil) != 1 {
		t.Fatal("reconciliation")
	}
}

func TestBalanz(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	f, _ := z.Create("xl/worksheets/sheet1.xml")
	fmt.Fprint(f, "<worksheet><sheetData>")
	for i, row := range [][]string{strings.Split("Ticker,Tipo de Instrumento,Descripcion,Nominales,Garantías,Precio,Fecha,Porcentaje de tenencia,Precio promedio de compra,Valor actual,Valor inicial,Rendimiento,Variación (%),Porcentaje de rendimiento,Días promedio de tenencia,TNA,Moneda", ","), {"AAA", "Cedears", "Ejemplo", "2.5", "0", "10", "12/12/2026", "", "4", "25", "", "", "", "", "", "", "Pesos"}} {
		fmt.Fprint(f, "<row>")
		for j, v := range row {
			fmt.Fprintf(f, "<c r=\"%c%d\"><v>%s</v></c>", 'A'+j, i+1, v)
		}
		fmt.Fprint(f, "</row>")
	}
	fmt.Fprint(f, "</sheetData></worksheet>")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var csv bytes.Buffer
	if err := convert(reader, "Broker", &csv); err != nil || csv.String() != columns+valid {
		t.Fatal(csv.String(), err)
	}
}

func TestReconcile(t *testing.T) {
	read := func(line string) []positionscsv.Position {
		t.Helper()
		rows, err := positionscsv.Read(strings.NewReader(columns + line))
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	original := read(valid)
	if diff(original, read(strings.Replace(valid, ",10,", ",12,", 1))) != 0 {
		t.Fatal("market price affects reconciliation")
	}
	for _, s := range []string{strings.Replace(valid, ",4,", ",5,", 1), strings.Replace(valid, "2.5", "2.6", 1), strings.Replace(valid, "Broker", "Other", 1)} {
		if diff(original, read(s)) == 0 {
			t.Fatal("undetected change")
		}
	}
}
