-- +goose Up
-- The existing price_currency is the collection currency for the Garage lock.
-- A non-null transaction currency identifies a price in another currency.
ALTER TABLE service_visits ADD COLUMN transaction_currency varchar(10) CHECK (transaction_currency IS NULL OR (price_currency IS NOT NULL AND transaction_currency <> price_currency));
ALTER TABLE service_visits ADD COLUMN converted_minor bigint CHECK (converted_minor IS NULL OR (transaction_currency IS NOT NULL AND converted_minor BETWEEN 0 AND 1000000000000));
ALTER TABLE service_visits ADD COLUMN converted_exponent integer NOT NULL DEFAULT 0 CHECK (converted_exponent BETWEEN 0 AND 8);
ALTER TABLE service_visits ADD COLUMN conversion_source varchar(255) NOT NULL DEFAULT '' CHECK ((conversion_source = '') = (converted_minor IS NULL));
ALTER TABLE service_invoices ADD COLUMN transaction_currency varchar(10) CHECK (transaction_currency IS NULL OR transaction_currency <> price_currency);
ALTER TABLE entities ADD COLUMN garage_purchase_price_known boolean NOT NULL DEFAULT false;
ALTER TABLE entities ADD COLUMN garage_sale_price_known boolean NOT NULL DEFAULT false;

CREATE TABLE garage_expenses (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    date varchar(10) NOT NULL,
    category varchar(30) NOT NULL CHECK (category IN ('maintenance','repair','modification','consumables','registration','fuel','charging','other')),
    kind varchar(10) NOT NULL CHECK (kind IN ('expense','credit')),
    title varchar(255) NOT NULL,
    notes varchar(2500) NOT NULL DEFAULT '',
    amount_minor bigint CHECK (amount_minor BETWEEN 0 AND 1000000000000),
    currency varchar(10) NOT NULL,
    currency_exponent integer NOT NULL DEFAULT 0 CHECK (currency_exponent BETWEEN 0 AND 8),
    collection_currency varchar(10),
    converted_minor bigint CHECK (converted_minor BETWEEN 0 AND 1000000000000),
    converted_exponent integer NOT NULL DEFAULT 0 CHECK (converted_exponent BETWEEN 0 AND 8),
    conversion_source varchar(255) NOT NULL DEFAULT '',
    attachment_id uuid REFERENCES attachments(id) ON DELETE SET NULL,
    credit_visit_id uuid REFERENCES service_visits(id) ON DELETE SET NULL,
    purchase_item_id uuid UNIQUE REFERENCES entities(id) ON DELETE SET NULL,
    renewal_term_id uuid REFERENCES garage_renewal_terms(id) ON DELETE SET NULL,
    coverage_term_id uuid REFERENCES garage_coverage_terms(id) ON DELETE SET NULL,
    project_id uuid REFERENCES garage_restoration_projects(id) ON DELETE SET NULL,
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK ((amount_minor IS NULL) = (collection_currency IS NULL)),
    CHECK (amount_minor IS NOT NULL OR currency_exponent = 0),
    CHECK (converted_minor IS NOT NULL OR converted_exponent = 0),
    CHECK ((conversion_source = '') = (converted_minor IS NULL)),
    CHECK (converted_minor IS NULL OR (collection_currency IS NOT NULL AND currency <> collection_currency)),
    CHECK (credit_visit_id IS NULL OR kind = 'credit'),
    CHECK (renewal_term_id IS NULL OR category = 'registration'),
    CHECK (purchase_item_id IS NULL OR (kind = 'expense' AND purchase_item_id <> entity_id)),
    FOREIGN KEY (group_id, collection_currency) REFERENCES groups(id, currency) ON UPDATE RESTRICT ON DELETE CASCADE
);
CREATE INDEX garageexpense_group_id_date_id ON garage_expenses(group_id, date, id);
CREATE INDEX garageexpense_entity_id_date_id ON garage_expenses(entity_id, date, id);
CREATE INDEX garageexpense_attachment_id ON garage_expenses(attachment_id);
CREATE INDEX garageexpense_credit_visit_id ON garage_expenses(credit_visit_id);
CREATE INDEX garageexpense_renewal_term_id ON garage_expenses(renewal_term_id);
CREATE INDEX garageexpense_coverage_term_id ON garage_expenses(coverage_term_id);
CREATE INDEX garageexpense_project_id ON garage_expenses(project_id);

CREATE TABLE garage_valuation_points (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    date varchar(10) NOT NULL,
    amount_minor bigint NOT NULL CHECK (amount_minor BETWEEN 0 AND 1000000000000),
    currency varchar(10) NOT NULL,
    currency_exponent integer NOT NULL CHECK (currency_exponent BETWEEN 0 AND 8),
    source varchar(255) NOT NULL,
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    FOREIGN KEY (group_id, currency) REFERENCES groups(id, currency) ON UPDATE RESTRICT ON DELETE CASCADE
);
CREATE INDEX garagevaluationpoint_group_id_entity_id_date_id ON garage_valuation_points(group_id, entity_id, date, id);

-- +goose Down
DROP TABLE garage_valuation_points;
DROP TABLE garage_expenses;
ALTER TABLE entities DROP COLUMN garage_sale_price_known;
ALTER TABLE entities DROP COLUMN garage_purchase_price_known;
ALTER TABLE service_invoices DROP COLUMN transaction_currency;
ALTER TABLE service_visits DROP COLUMN conversion_source;
ALTER TABLE service_visits DROP COLUMN converted_exponent;
ALTER TABLE service_visits DROP COLUMN converted_minor;
ALTER TABLE service_visits DROP COLUMN transaction_currency;
