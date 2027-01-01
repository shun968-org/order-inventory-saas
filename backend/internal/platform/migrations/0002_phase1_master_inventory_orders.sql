-- 段階 1: マスタ(取引先、商品、倉庫)、在庫、受注、出荷。
-- 設計は docs/data-model.md にある。業務のデータを持つテーブルはすべて tenant_id を持つ。

CREATE TABLE customers (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    billing_address TEXT NOT NULL DEFAULT '',
    closing_day INT NOT NULL CHECK (closing_day BETWEEN 1 AND 31),
    payment_terms_days INT NOT NULL CHECK (payment_terms_days >= 0),
    credit_limit BIGINT NOT NULL CHECK (credit_limit >= 0),
    status TEXT NOT NULL CHECK (status IN ('active', 'disabled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, code)
);

CREATE INDEX customers_tenant_created_idx ON customers (tenant_id, created_at, id);

CREATE TABLE products (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    unit TEXT NOT NULL,
    list_price BIGINT NOT NULL CHECK (list_price >= 0),
    tax_rate INT NOT NULL CHECK (tax_rate IN (10, 8)),
    status TEXT NOT NULL CHECK (status IN ('active', 'disabled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, code)
);

CREATE INDEX products_tenant_created_idx ON products (tenant_id, created_at, id);

CREATE TABLE customer_prices (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    customer_id UUID NOT NULL REFERENCES customers (id),
    product_id UUID NOT NULL REFERENCES products (id),
    unit_price BIGINT NOT NULL CHECK (unit_price >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, customer_id, product_id)
);

CREATE TABLE warehouses (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'disabled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, code)
);

CREATE INDEX warehouses_tenant_code_idx ON warehouses (tenant_id, code);

CREATE TABLE stocks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    warehouse_id UUID NOT NULL REFERENCES warehouses (id),
    product_id UUID NOT NULL REFERENCES products (id),
    on_hand BIGINT NOT NULL DEFAULT 0 CHECK (on_hand >= 0),
    allocated BIGINT NOT NULL DEFAULT 0 CHECK (allocated >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, warehouse_id, product_id),
    CHECK (allocated <= on_hand)
);

CREATE TABLE goods_receipts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    warehouse_id UUID NOT NULL REFERENCES warehouses (id),
    product_id UUID NOT NULL REFERENCES products (id),
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    received_on DATE NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    created_by UUID NOT NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX goods_receipts_tenant_created_idx ON goods_receipts (tenant_id, created_at DESC, id DESC);

CREATE TABLE stock_adjustments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    warehouse_id UUID NOT NULL REFERENCES warehouses (id),
    product_id UUID NOT NULL REFERENCES products (id),
    on_hand_before BIGINT NOT NULL CHECK (on_hand_before >= 0),
    on_hand_after BIGINT NOT NULL CHECK (on_hand_after >= 0),
    reason TEXT NOT NULL,
    created_by UUID NOT NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX stock_adjustments_tenant_created_idx ON stock_adjustments (tenant_id, created_at DESC, id DESC);

-- 受注番号、出荷番号、請求番号の採番。種類と年月ごとに最後の連番を持つ。
CREATE TABLE document_numbers (
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    kind TEXT NOT NULL,
    period TEXT NOT NULL,
    last_seq INT NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, kind, period)
);

CREATE TABLE sales_orders (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    order_no TEXT NOT NULL,
    customer_id UUID NOT NULL REFERENCES customers (id),
    ordered_on DATE NOT NULL,
    requested_ship_on DATE,
    status TEXT NOT NULL CHECK (status IN ('draft', 'confirmed', 'partially_shipped', 'shipped', 'cancelled')),
    subtotal BIGINT NOT NULL DEFAULT 0 CHECK (subtotal >= 0),
    tax BIGINT NOT NULL DEFAULT 0 CHECK (tax >= 0),
    total BIGINT NOT NULL DEFAULT 0 CHECK (total >= 0),
    created_by UUID NOT NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, order_no)
);

CREATE INDEX sales_orders_tenant_created_idx ON sales_orders (tenant_id, created_at DESC, id DESC);

CREATE TABLE sales_order_lines (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    sales_order_id UUID NOT NULL REFERENCES sales_orders (id),
    line_no INT NOT NULL,
    product_id UUID NOT NULL REFERENCES products (id),
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    unit_price BIGINT NOT NULL CHECK (unit_price >= 0),
    tax_rate INT NOT NULL CHECK (tax_rate IN (10, 8)),
    amount BIGINT NOT NULL CHECK (amount >= 0),
    allocated_quantity BIGINT NOT NULL DEFAULT 0 CHECK (allocated_quantity >= 0),
    shipped_quantity BIGINT NOT NULL DEFAULT 0 CHECK (shipped_quantity >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, sales_order_id, line_no),
    CHECK (allocated_quantity <= quantity),
    CHECK (shipped_quantity <= allocated_quantity)
);

CREATE INDEX sales_order_lines_tenant_order_idx ON sales_order_lines (tenant_id, sales_order_id);

CREATE TABLE stock_allocations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    sales_order_line_id UUID NOT NULL REFERENCES sales_order_lines (id),
    warehouse_id UUID NOT NULL REFERENCES warehouses (id),
    product_id UUID NOT NULL REFERENCES products (id),
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    status TEXT NOT NULL CHECK (status IN ('active', 'released', 'shipped')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX stock_allocations_tenant_line_idx ON stock_allocations (tenant_id, sales_order_line_id);
CREATE INDEX stock_allocations_tenant_status_idx ON stock_allocations (tenant_id, status);

CREATE TABLE shipments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    shipment_no TEXT NOT NULL,
    sales_order_id UUID NOT NULL REFERENCES sales_orders (id),
    shipped_on DATE NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('draft', 'shipped')),
    created_by UUID NOT NULL REFERENCES users (id),
    shipped_by UUID REFERENCES users (id),
    shipped_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, shipment_no)
);

CREATE INDEX shipments_tenant_created_idx ON shipments (tenant_id, created_at DESC, id DESC);

CREATE TABLE shipment_lines (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    shipment_id UUID NOT NULL REFERENCES shipments (id),
    sales_order_line_id UUID NOT NULL REFERENCES sales_order_lines (id),
    warehouse_id UUID NOT NULL REFERENCES warehouses (id),
    product_id UUID NOT NULL REFERENCES products (id),
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX shipment_lines_tenant_shipment_idx ON shipment_lines (tenant_id, shipment_id);
