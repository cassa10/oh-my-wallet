// Command positions converts local broker exports and reconciles position snapshots.
package main

import (
	"archive/zip"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/positionscsv"
)

// diff compares quantities and acquisition costs. Market prices can change between exports.
func diff(current, previous []positionscsv.Position) int {
	old := map[positionscsv.Identity]positionscsv.Position{}
	for _, p := range previous {
		old[p.Identity] = p
	}
	count := 0
	for _, p := range current {
		other, ok := old[p.Identity]
		if !ok || !p.Quantity.Equal(other.Quantity) || !p.Cost.Equal(other.Cost) {
			count++
		}
		delete(old, p.Identity)
	}
	return count + len(old)
}

func load(path string) ([]positionscsv.Position, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("no se pudo abrir el CSV")
	}
	defer f.Close()
	return positionscsv.Read(f)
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
