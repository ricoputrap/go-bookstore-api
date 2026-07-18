-- Catalog module: owns the books table. No other module may query it.
CREATE TABLE books (
    id          UUID PRIMARY KEY,
    title       TEXT        NOT NULL,
    author      TEXT        NOT NULL,
    price_cents BIGINT      NOT NULL CHECK (price_cents >= 0),
    stock       INTEGER     NOT NULL CHECK (stock >= 0),
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);
