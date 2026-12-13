-- +goose Up
-- prices was empty when user_id was added, so no DEFAULT/backfill is needed.
ALTER TABLE prices ADD COLUMN user_id BIGINT NOT NULL REFERENCES users (id);
ALTER TABLE prices DROP CONSTRAINT prices_asset_id_source_quoted_at_key;
ALTER TABLE prices ADD UNIQUE (user_id, asset_id, source, quoted_at);
ALTER TABLE prices ADD CHECK (source <> '');

CREATE INDEX platforms_user_id_idx ON platforms (user_id);
CREATE INDEX transactions_platform_id_idx ON transactions (platform_id);
CREATE INDEX transactions_user_id_executed_at_idx ON transactions (user_id, executed_at DESC);
CREATE INDEX prices_user_id_asset_id_quoted_at_idx ON prices (user_id, asset_id, quoted_at DESC);
-- Redundant: transactions_user_id_executed_at_idx covers user_id lookups.
DROP INDEX transactions_user_id_idx;

-- +goose Down
CREATE INDEX transactions_user_id_idx ON transactions (user_id);

DROP INDEX transactions_user_id_executed_at_idx;
DROP INDEX transactions_platform_id_idx;
DROP INDEX platforms_user_id_idx;

ALTER TABLE prices DROP CONSTRAINT prices_source_check;
-- Dropping user_id also drops prices' UNIQUE and index that include it.
ALTER TABLE prices DROP COLUMN user_id;
ALTER TABLE prices ADD UNIQUE (asset_id, source, quoted_at);
