-- Order module: owns orders and order_items.
--
-- Deliberate design choice: order_items.book_id has NO foreign key to
-- books. Modules must not couple at the database level — the order module
-- talks to the catalog module through its Go service API, and order items
-- snapshot the title and price at purchase time. This is what makes the
-- module extractable into its own service later.
CREATE TABLE orders (
    id             UUID PRIMARY KEY,
    customer_email TEXT        NOT NULL,
    total_cents    BIGINT      NOT NULL CHECK (total_cents >= 0),
    status         TEXT        NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL
);

CREATE TABLE order_items (
    order_id         UUID    NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    book_id          UUID    NOT NULL,
    title            TEXT    NOT NULL,
    quantity         INTEGER NOT NULL CHECK (quantity > 0),
    unit_price_cents BIGINT  NOT NULL CHECK (unit_price_cents >= 0),
    PRIMARY KEY (order_id, book_id)
);
