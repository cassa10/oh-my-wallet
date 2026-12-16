package positionscsv

import (
	"strings"
	"testing"
)

func TestReadEmptyInput(t *testing.T) {
	if _, err := Read(strings.NewReader("")); err == nil || err.Error() != "archivo vacío" {
		t.Fatalf("err = %v, want %q", err, "archivo vacío")
	}
}

// With two bad numbers, the error must always name the first one in column order.
func TestParseReportsBadNumbersInColumnOrder(t *testing.T) {
	for range 50 {
		row := []string{"Broker", "AAA", "cedear", "x", "ARS", "y", "z", "2026-12-12"}
		if _, err := Parse(row); err == nil || err.Error() != "quantity inválido" {
			t.Fatalf("err = %v, want %q", err, "quantity inválido")
		}
	}
}
