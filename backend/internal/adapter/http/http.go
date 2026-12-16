// Package http is the REST adapter over the portfolio use cases.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	nethttp "net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
	"github.com/cassa10/oh-my-wallet/backend/internal/usecase"
)

// DefaultUserID is the user of every request until there is JWT login.
const DefaultUserID int64 = 1

// maxBody caps the body of POST and PUT.
const maxBody = 64 << 10 // 64 KiB

type userKey struct{}

// withDefaultUser puts DefaultUserID in the context. Swap it for the JWT middleware later.
func withDefaultUser(next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, DefaultUserID)))
	})
}

func userID(r *nethttp.Request) int64 { return r.Context().Value(userKey{}).(int64) }

// Mount adds /api/v1/{platforms,assets,transactions,prices,balance,openings/import} to r.
// Lists have no pagination or limit, and no query filters.
func Mount(r chi.Router, p *usecase.Portfolio) {
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(withDefaultUser)
		r.Get("/balance", getBalance(p))
		r.Post("/openings/import", importOpenings(p))
		resource[platformDTO, domain.Platform]{
			toEntity: platformDTO.entity, render: newPlatformDTO,
			create: p.CreatePlatform, get: p.GetPlatform, list: p.ListPlatforms, update: p.UpdatePlatform, del: p.DeletePlatform,
		}.mount(r, "/platforms")
		// Assets are a global catalog: the use case takes no user.
		resource[assetDTO, domain.Asset]{
			toEntity: assetDTO.entity, render: newAssetDTO,
			create: func(ctx context.Context, _ int64, a domain.Asset) (domain.Asset, error) { return p.CreateAsset(ctx, a) },
			get:    func(ctx context.Context, _, id int64) (domain.Asset, error) { return p.GetAsset(ctx, id) },
			list:   func(ctx context.Context, _ int64) ([]domain.Asset, error) { return p.ListAssets(ctx) },
			update: func(ctx context.Context, _ int64, a domain.Asset) (domain.Asset, error) { return p.UpdateAsset(ctx, a) },
			del:    func(ctx context.Context, _, id int64) error { return p.DeleteAsset(ctx, id) },
		}.mount(r, "/assets")
		resource[transactionDTO, domain.TxRecord]{
			toEntity: transactionDTO.entity, render: newTransactionDTO,
			create: p.CreateTransaction, get: p.GetTransaction, update: p.UpdateTransaction, del: p.DeleteTransaction,
			list: func(ctx context.Context, uid int64) ([]domain.TxRecord, error) {
				return p.ListTransactions(ctx, uid, domain.TxFilter{})
			},
		}.mount(r, "/transactions")
		resource[priceDTO, domain.Price]{
			toEntity: priceDTO.entity, render: newPriceDTO,
			create: p.CreatePrice, get: p.GetPrice, update: p.UpdatePrice, del: p.DeletePrice,
			list: func(ctx context.Context, uid int64) ([]domain.Price, error) { return p.ListPrices(ctx, uid, 0) },
		}.mount(r, "/prices")
	})
}

// resource serves the five CRUD routes of one entity E, with D as its JSON shape.
type resource[D, E any] struct {
	toEntity func(d D, id int64) E
	render   func(e E) D
	create   func(ctx context.Context, userID int64, e E) (E, error)
	get      func(ctx context.Context, userID, id int64) (E, error)
	list     func(ctx context.Context, userID int64) ([]E, error)
	update   func(ctx context.Context, userID int64, e E) (E, error)
	del      func(ctx context.Context, userID, id int64) error
}

func (rs resource[D, E]) mount(r chi.Router, path string) {
	r.Route(path, func(r chi.Router) {
		r.Get("/", rs.handleList)
		r.Post("/", rs.handleCreate)
		r.Get("/{id}", rs.handleGet)
		r.Put("/{id}", rs.handleUpdate)
		r.Delete("/{id}", rs.handleDelete)
	})
}

func (rs resource[D, E]) handleList(w nethttp.ResponseWriter, r *nethttp.Request) {
	es, err := rs.list(r.Context(), userID(r))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	out := make([]D, 0, len(es)) // never null
	for _, e := range es {
		out = append(out, rs.render(e))
	}
	writeJSON(w, nethttp.StatusOK, out)
}

func (rs resource[D, E]) handleCreate(w nethttp.ResponseWriter, r *nethttp.Request) {
	var d D
	if !decode(w, r, &d) {
		return
	}
	e, err := rs.create(r.Context(), userID(r), rs.toEntity(d, 0))
	if errors.Is(err, domain.ErrNotFound) { // on a create it is a foreign key that does not exist
		writeJSON(w, nethttp.StatusUnprocessableEntity, errBody("referenced id not found"))
		return
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, nethttp.StatusCreated, rs.render(e))
}

func (rs resource[D, E]) handleGet(w nethttp.ResponseWriter, r *nethttp.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	e, err := rs.get(r.Context(), userID(r), id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, nethttp.StatusOK, rs.render(e))
}

func (rs resource[D, E]) handleUpdate(w nethttp.ResponseWriter, r *nethttp.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var d D
	if !decode(w, r, &d) {
		return
	}
	e, err := rs.update(r.Context(), userID(r), rs.toEntity(d, id))
	// ErrNotFound is a 404 here even if it came from a missing foreign key: both share the sentinel.
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, nethttp.StatusOK, rs.render(e))
}

func (rs resource[D, E]) handleDelete(w nethttp.ResponseWriter, r *nethttp.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := rs.del(r.Context(), userID(r), id); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(nethttp.StatusNoContent)
}

// pathID parses {id}; on failure it writes the 400 and reports false.
func pathID(w nethttp.ResponseWriter, r *nethttp.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeJSON(w, nethttp.StatusBadRequest, errBody("invalid id"))
		return 0, false
	}
	return id, true
}

// decode reads the JSON body (max maxBody) into dst; on failure it writes the error
// and reports false: 415 if the Content-Type is not application/json, 413 if the
// body is too large, else 400 with a fixed message (the text of encoding/json
// names Go types and fields, so it is not sent). Unknown fields are ignored; data
// after the JSON value (other than whitespace) is a 400.
func decode(w nethttp.ResponseWriter, r *nethttp.Request, dst any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, nethttp.StatusUnsupportedMediaType, errBody("unsupported media type"))
		return false
	}
	r.Body = nethttp.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	err := dec.Decode(dst)
	if err == nil {
		switch err = dec.Decode(&json.RawMessage{}); {
		case err == nil:
			err = errors.New("data after the json value")
		case errors.Is(err, io.EOF):
			err = nil
		}
	}
	if err != nil {
		var tooBig *nethttp.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, nethttp.StatusRequestEntityTooLarge, errBody("body too large"))
		} else {
			writeJSON(w, nethttp.StatusBadRequest, errBody("invalid body"))
		}
		return false
	}
	return true
}

func errBody(msg string) map[string]string { return map[string]string{"error": msg} }

// writeErr maps a domain error to a status. Anything else is a 500 with a generic
// message; the detail only goes to the log.
func writeErr(w nethttp.ResponseWriter, r *nethttp.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalid):
		writeJSON(w, nethttp.StatusBadRequest, errBody(err.Error()))
	case errors.Is(err, domain.ErrNotFound):
		writeJSON(w, nethttp.StatusNotFound, errBody("not found"))
	case errors.Is(err, domain.ErrConflict):
		writeJSON(w, nethttp.StatusConflict, errBody("conflict"))
	case errors.Is(err, domain.ErrSellExceedsPosition):
		msg := "la venta supera la posición"
		var se *domain.SellExceedsError
		if errors.As(err, &se) {
			msg = se.Error()
		}
		writeJSON(w, nethttp.StatusConflict, errBody(msg))
	default:
		log.Printf("http: %s %s: %v", r.Method, r.URL.Path, err)
		writeJSON(w, nethttp.StatusInternalServerError, errBody("internal error"))
	}
}

func writeJSON(w nethttp.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("http: write response: %v", err)
	}
}
