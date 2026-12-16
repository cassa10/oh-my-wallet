package http

import (
	"errors"
	"mime"
	nethttp "net/http"
	"time"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/positionscsv"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
	"github.com/cassa10/oh-my-wallet/backend/internal/usecase"
)

// maxImportBody caps the CSV of an openings import.
const maxImportBody = 1 << 20 // 1 MiB

// importOpenings reconciles a broker CSV with the stored openings. ?apply=true writes
// when the report allows it; otherwise the request is a dry run.
func importOpenings(p *usecase.Portfolio) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "text/csv" {
			writeJSON(w, nethttp.StatusUnsupportedMediaType, errBody("unsupported media type"))
			return
		}
		r.Body = nethttp.MaxBytesReader(w, r.Body, maxImportBody)
		positions, err := positionscsv.Read(r.Body)
		if err != nil {
			var tooBig *nethttp.MaxBytesError
			if errors.As(err, &tooBig) {
				writeJSON(w, nethttp.StatusRequestEntityTooLarge, errBody("body too large"))
			} else {
				writeJSON(w, nethttp.StatusBadRequest, errBody(err.Error()))
			}
			return
		}
		rows, err := importRows(positions)
		if err != nil {
			writeJSON(w, nethttp.StatusBadRequest, errBody(err.Error()))
			return
		}
		rep, err := p.ImportOpenings(r.Context(), userID(r), rows, r.URL.Query().Get("apply") == "true")
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, nethttp.StatusOK, newImportReportDTO(rep))
	}
}

// importRows maps the parsed file to domain rows. The use case resolves the ids.
func importRows(ps []positionscsv.Position) ([]domain.ImportRow, error) {
	rows := make([]domain.ImportRow, 0, len(ps))
	for _, p := range ps {
		asOf, err := time.Parse(time.DateOnly, p.Date)
		if err != nil {
			return nil, err
		}
		rows = append(rows, domain.ImportRow{
			Platform: p.Platform, Ticker: p.Ticker, Kind: domain.AssetKind(p.Kind), Currency: domain.Currency(p.Currency),
			Quantity: p.Quantity, AverageCost: p.Cost, MarketPrice: p.Price, AsOf: asOf,
		})
	}
	return rows, nil
}

// refDTO names a position of a report. Names are set only for rows of the file.
type refDTO struct {
	PlatformID int64  `json:"platform_id"`
	AssetID    int64  `json:"asset_id"`
	Platform   string `json:"platform,omitempty"`
	Ticker     string `json:"ticker,omitempty"`
}

type importReportDTO struct {
	Applied       bool     `json:"applied"`
	Added         []refDTO `json:"added"`
	Unchanged     []refDTO `json:"unchanged"`
	Replaced      []refDTO `json:"replaced"`
	Differences   []refDTO `json:"differences"`
	MissingInFile []refDTO `json:"missing_in_file"`
	Unknown       []refDTO `json:"unknown"`
	Conflicts     []refDTO `json:"conflicts"`
}

func newImportReportDTO(r domain.Report) importReportDTO {
	refs := func(rs []domain.Ref) []refDTO {
		out := make([]refDTO, 0, len(rs)) // never null
		for _, ref := range rs {
			out = append(out, refDTO(ref))
		}
		return out
	}
	return importReportDTO{
		Applied: r.Applied, Added: refs(r.Added), Unchanged: refs(r.Unchanged), Replaced: refs(r.Replaced),
		Differences: refs(r.Differences), MissingInFile: refs(r.MissingInFile), Unknown: refs(r.Unknown), Conflicts: refs(r.Conflicts),
	}
}
