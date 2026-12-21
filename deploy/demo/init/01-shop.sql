-- Lumen BI demo dataset: a small e-commerce shop with deterministic data.
-- Runs once on first container start (docker-entrypoint-initdb.d).
-- A dedicated read-only role (lumen_reader) is provisioned for the app.

-- ---------------------------------------------------------------- read-only role
DO $$
BEGIN
   IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'lumen_reader') THEN
      CREATE ROLE lumen_reader LOGIN PASSWORD 'demo_reader_password';
   END IF;
END
$$;
GRANT CONNECT ON DATABASE shop TO lumen_reader;

-- ---------------------------------------------------------------- schema
CREATE TABLE categories (
    id          SERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    description TEXT
);

CREATE TABLE products (
    id          SERIAL PRIMARY KEY,
    sku         TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    category_id INTEGER NOT NULL REFERENCES categories(id),
    price_cents INTEGER NOT NULL CHECK (price_cents >= 0),
    cost_cents  INTEGER NOT NULL CHECK (cost_cents >= 0),
    active      BOOLEAN NOT NULL DEFAULT true,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE customers (
    id          SERIAL PRIMARY KEY,
    email       TEXT NOT NULL UNIQUE,
    full_name   TEXT NOT NULL,
    city        TEXT NOT NULL,
    country     TEXT NOT NULL,
    signup_date DATE NOT NULL
);

CREATE TABLE orders (
    id          SERIAL PRIMARY KEY,
    customer_id INTEGER NOT NULL REFERENCES customers(id),
    status      TEXT NOT NULL CHECK (status IN ('pending','paid','shipped','delivered','cancelled','refunded')),
    total_cents INTEGER NOT NULL DEFAULT 0,
    currency    TEXT NOT NULL DEFAULT 'USD',
    placed_at   TIMESTAMPTZ NOT NULL,
    shipped_at  TIMESTAMPTZ
);

CREATE TABLE order_items (
    id         SERIAL PRIMARY KEY,
    order_id   INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    product_id INTEGER NOT NULL REFERENCES products(id),
    quantity   INTEGER NOT NULL CHECK (quantity > 0),
    unit_price_cents INTEGER NOT NULL
);

CREATE INDEX idx_orders_customer ON orders(customer_id);
CREATE INDEX idx_orders_placed ON orders(placed_at);
CREATE INDEX idx_items_order ON order_items(order_id);
CREATE INDEX idx_items_product ON order_items(product_id);

COMMENT ON TABLE orders IS 'Customer orders; status lifecycle pending → paid → shipped → delivered, or cancelled/refunded.';
COMMENT ON TABLE order_items IS 'Line items; unit_price_cents snapshots the product price at purchase time.';

-- ---------------------------------------------------------------- data
INSERT INTO categories (name, description) VALUES
    ('Electronics', 'Gadgets and devices'),
    ('Home & Kitchen', 'Household goods'),
    ('Books', 'Print and media'),
    ('Sports', 'Equipment and apparel'),
    ('Toys & Games', 'Fun for all ages'),
    ('Beauty', 'Personal care'),
    ('Garden', 'Outdoor living'),
    ('Office', 'Supplies and furniture');

INSERT INTO products (sku, name, category_id, price_cents, cost_cents, created_at)
SELECT
    'SKU-' || lpad(g::text, 5, '0'),
    (ARRAY['Wireless','Compact','Premium','Essential','Smart','Classic','Ergonomic','Portable'])[1 + (g % 8)]
      || ' ' ||
    (ARRAY['Headphones','Kettle','Notebook','Yoga Mat','Puzzle','Lamp','Desk Organizer','Charger'])[1 + (g % 8)],
    1 + (g % 8),
    1500 + (g * 137) % 28000,           -- price between ~15 and ~295 USD
    900  + (g * 89)  % 16000,           -- cost below price
    now() - (g || ' hours')::interval
FROM generate_series(1, 200) AS g;

INSERT INTO customers (email, full_name, city, country, signup_date)
SELECT
    'customer' || g || '@example.com',
    (ARRAY['Ada','Grace','Alan','Edsger','Barbara','Donald','Radia','Jean'])[1 + (g % 8)]
      || ' ' ||
    (ARRAY['Lovelace','Hopper','Turing','Dijkstra','Liskov','Knuth','Perlman','Bartik'])[1 + ((g * 3) % 8)],
    (ARRAY['Berlin','Lisbon','Cairo','Toronto','Osaka','Seattle','Austin','Zurich'])[1 + (g % 8)],
    (ARRAY['DE','PT','EG','CA','JP','US','US','CH'])[1 + (g % 8)],
    DATE '2023-01-01' + ((g * 7) % 700)
FROM generate_series(1, 500) AS g;

-- Orders over ~20 months with a simple deterministic distribution.
INSERT INTO orders (customer_id, status, total_cents, currency, placed_at, shipped_at)
SELECT
    1 + (sub.g * 13) % 500,
    sub.status_code,
    0, -- recomputed from order_items below
    'USD',
    sub.placed,
    CASE
        WHEN sub.status_code IN ('shipped', 'delivered')
        THEN sub.placed + ((1 + (sub.g % 5)) || ' days')::interval
    END
FROM (
    SELECT
        g,
        (ARRAY['pending','paid','paid','shipped','shipped','delivered','delivered','delivered','delivered','cancelled','refunded'])[1 + (g % 11)] AS status_code,
        TIMESTAMPTZ '2024-01-05 08:00:00+00'
          + ((g * 11) % 340) * INTERVAL '1 day'
          + ((g * 7) % 24)   * INTERVAL '1 hour' AS placed
    FROM generate_series(1, 3000) AS g
) sub;

INSERT INTO order_items (order_id, product_id, quantity, unit_price_cents)
SELECT o.id,
       p.id,
       1 + (o.id * p.id % 3),
       p.price_cents
FROM orders o
JOIN LATERAL (
    SELECT id, price_cents
    FROM products
    ORDER BY (o.id * 31 + id * 17) % 100, id
    LIMIT 1 + (o.id % 3)
) p ON true;

UPDATE orders o
SET total_cents = agg.sum_cents
FROM (
    SELECT order_id, SUM(quantity * unit_price_cents) AS sum_cents
    FROM order_items
    GROUP BY order_id
) agg
WHERE agg.order_id = o.id;

-- ---------------------------------------------------------------- read-only grants
GRANT USAGE ON SCHEMA public TO lumen_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO lumen_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO lumen_reader;
