-- 段階 2: 月次締めと請求。
-- 設計は docs/data-model.md にある。業務のデータを持つテーブルはすべて tenant_id を持つ。

CREATE TABLE closings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('open', 'closed')),
    executed_by UUID NOT NULL REFERENCES users (id),
    executed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, period_start, period_end),
    CHECK (period_start <= period_end)
);

CREATE INDEX closings_tenant_period_idx ON closings (tenant_id, period_start, period_end);

CREATE TABLE invoices (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    invoice_no TEXT NOT NULL,
    customer_id UUID NOT NULL REFERENCES customers (id),
    closing_id UUID NOT NULL REFERENCES closings (id),
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    subtotal BIGINT NOT NULL CHECK (subtotal >= 0),
    tax BIGINT NOT NULL CHECK (tax >= 0),
    total BIGINT NOT NULL CHECK (total >= 0),
    status TEXT NOT NULL CHECK (status IN ('issued', 'paid')),
    pdf_generated_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, invoice_no)
);

CREATE INDEX invoices_tenant_customer_idx ON invoices (tenant_id, customer_id);
CREATE INDEX invoices_tenant_closing_idx ON invoices (tenant_id, closing_id);

CREATE TABLE invoice_lines (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    invoice_id UUID NOT NULL REFERENCES invoices (id),
    sales_order_id UUID NOT NULL REFERENCES sales_orders (id),
    product_id UUID NOT NULL REFERENCES products (id),
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    unit_price BIGINT NOT NULL CHECK (unit_price >= 0),
    tax_rate INT NOT NULL CHECK (tax_rate IN (10, 8)),
    amount BIGINT NOT NULL CHECK (amount >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX invoice_lines_tenant_invoice_idx ON invoice_lines (tenant_id, invoice_id);
