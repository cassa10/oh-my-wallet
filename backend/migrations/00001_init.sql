-- +goose Up
CREATE TABLE users (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Default user (id 1) used by the middleware until JWT login exists.
INSERT INTO users DEFAULT VALUES;

CREATE TABLE platforms (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users (id),
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('broker_local', 'broker_intl', 'exchange_crypto', 'bank', 'wallet')),
    country         TEXT NOT NULL,
    base_currency   TEXT NOT NULL CHECK (base_currency IN ('ARS', 'USD')),
    account_ref_enc BYTEA, -- AES-256-GCM, app level
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (id, user_id) -- target of transactions' composite FK
);

CREATE TABLE assets (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticker       TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('stock', 'cedear', 'bond', 'crypto', 'fund', 'cash')),
    currency     TEXT NOT NULL CHECK (currency IN ('ARS', 'USD')),
    cedear_ratio NUMERIC,
    underlying   TEXT,
    UNIQUE (ticker, kind, currency),
    CHECK (kind <> 'cedear' OR (cedear_ratio IS NOT NULL AND cedear_ratio > 0))
);

-- The fx_<kind>_* columns are the snapshot of that quote at execution time.
CREATE TABLE transactions (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id           BIGINT NOT NULL REFERENCES users (id),
    platform_id       BIGINT NOT NULL,
    asset_id          BIGINT NOT NULL REFERENCES assets (id),
    side              TEXT NOT NULL CHECK (side IN ('buy', 'sell', 'deposit', 'withdraw', 'dividend', 'coupon', 'fee')),
    quantity          NUMERIC NOT NULL CHECK (quantity > 0),
    price             NUMERIC NOT NULL CHECK (price >= 0),
    currency          TEXT NOT NULL CHECK (currency IN ('ARS', 'USD')),
    fx_oficial_buy    NUMERIC CHECK (fx_oficial_buy > 0),
    fx_oficial_sell   NUMERIC CHECK (fx_oficial_sell > 0),
    fx_oficial_source TEXT,
    fx_mep_buy        NUMERIC CHECK (fx_mep_buy > 0),
    fx_mep_sell       NUMERIC CHECK (fx_mep_sell > 0),
    fx_mep_source     TEXT,
    fx_ccl_buy        NUMERIC CHECK (fx_ccl_buy > 0),
    fx_ccl_sell       NUMERIC CHECK (fx_ccl_sell > 0),
    fx_ccl_source     TEXT,
    fx_cripto_buy     NUMERIC CHECK (fx_cripto_buy > 0),
    fx_cripto_sell    NUMERIC CHECK (fx_cripto_sell > 0),
    fx_cripto_source  TEXT,
    notes_enc         BYTEA, -- AES-256-GCM, app level
    executed_at       TIMESTAMPTZ NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- A transaction can only use a platform of its own user.
    FOREIGN KEY (platform_id, user_id) REFERENCES platforms (id, user_id)
);
CREATE INDEX transactions_user_id_idx ON transactions (user_id);
CREATE INDEX transactions_asset_id_idx ON transactions (asset_id);

CREATE TABLE fx_rates (
    id        BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind      TEXT NOT NULL CHECK (kind IN ('oficial', 'mep', 'ccl', 'cripto', 'blue')),
    buy       NUMERIC NOT NULL CHECK (buy > 0),
    sell      NUMERIC NOT NULL CHECK (sell > 0),
    source    TEXT NOT NULL CHECK (source <> ''),
    quoted_at TIMESTAMPTZ NOT NULL,
    UNIQUE (kind, source, quoted_at)
);

CREATE TABLE prices (
    id        BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    asset_id  BIGINT NOT NULL REFERENCES assets (id),
    price     NUMERIC NOT NULL CHECK (price >= 0),
    currency  TEXT NOT NULL CHECK (currency IN ('ARS', 'USD')),
    source    TEXT NOT NULL, -- 'manual' allowed
    quoted_at TIMESTAMPTZ NOT NULL,
    UNIQUE (asset_id, source, quoted_at)
);

-- +goose Down
DROP TABLE prices;
DROP TABLE fx_rates;
DROP TABLE transactions;
DROP TABLE assets;
DROP TABLE platforms;
DROP TABLE users;
