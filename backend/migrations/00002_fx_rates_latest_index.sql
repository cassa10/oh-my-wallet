-- +goose Up
CREATE INDEX fx_rates_kind_quoted_at_idx ON fx_rates (kind, quoted_at DESC);

-- +goose Down
DROP INDEX fx_rates_kind_quoted_at_idx;
