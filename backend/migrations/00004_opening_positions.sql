-- +goose Up
CREATE TABLE opening_positions (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id       BIGINT NOT NULL REFERENCES users (id),
    platform_id   BIGINT NOT NULL,
    asset_id      BIGINT NOT NULL REFERENCES assets (id),
    quantity      NUMERIC NOT NULL CHECK (quantity > 0),
    average_cost  NUMERIC CHECK (average_cost >= 0), -- NULL: cost unknown
    cost_currency TEXT NOT NULL CHECK (cost_currency IN ('ARS', 'USD')),
    as_of         DATE NOT NULL,
    source        TEXT NOT NULL CHECK (source <> ''),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, platform_id, asset_id),
    -- An opening can only use a platform of its own user.
    FOREIGN KEY (platform_id, user_id) REFERENCES platforms (id, user_id)
);

-- +goose Down
DROP TABLE opening_positions;
