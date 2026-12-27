-- +goose Up
ALTER TABLE service_lines ADD COLUMN related_line_id uuid REFERENCES service_lines(id) ON DELETE SET NULL;

CREATE TABLE service_invoice_details (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    invoice_id uuid NOT NULL REFERENCES service_invoices(id) ON DELETE CASCADE,
    line_order integer NOT NULL CHECK (line_order BETWEEN 0 AND 99),
    definition text NOT NULL,
    answers text NOT NULL,
    notes varchar(1500) NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX serviceinvoicedetail_invoice_id_line_order ON service_invoice_details(invoice_id, line_order);

CREATE TABLE service_packages (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    name varchar(200) NOT NULL,
    definition text NOT NULL,
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    retired boolean NOT NULL DEFAULT false
);
CREATE INDEX servicepackage_group_id_id ON service_packages(group_id, id);

-- +goose Down
DROP TABLE service_packages;
DROP TABLE service_invoice_details;
ALTER TABLE service_lines DROP COLUMN related_line_id;
