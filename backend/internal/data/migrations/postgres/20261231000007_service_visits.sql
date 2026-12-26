-- +goose Up
CREATE TABLE garage_providers (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    name varchar(200) NOT NULL,
    contact varchar(500) NOT NULL DEFAULT '',
    location varchar(500) NOT NULL DEFAULT '',
    notes varchar(2500) NOT NULL DEFAULT '',
    diy boolean NOT NULL DEFAULT false,
    retired boolean NOT NULL DEFAULT false,
    revision integer NOT NULL DEFAULT 1
);
CREATE INDEX garageprovider_group_id_name_id ON garage_providers(group_id, name, id);

CREATE TABLE equipment_roles (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    component varchar(80) NOT NULL,
    position varchar(80) NOT NULL DEFAULT '',
    name varchar(200) NOT NULL,
    retired boolean NOT NULL DEFAULT false,
    revision integer NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX equipmentrole_entity_id_component_position_name ON equipment_roles(entity_id, component, position, name);

CREATE TABLE service_operation_revisions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    key varchar(100) NOT NULL,
    revision integer NOT NULL,
    definition text NOT NULL,
    retired boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX serviceoperationrevision_group_id_key_revision ON service_operation_revisions(group_id, key, revision);

CREATE TABLE service_invoices (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    provider_id uuid REFERENCES garage_providers(id) ON DELETE SET NULL,
    provider_name varchar(200) NOT NULL DEFAULT '',
    number varchar(200) NOT NULL DEFAULT '',
    price_currency varchar(10),
    currency_exponent integer NOT NULL DEFAULT 0,
    total_minor bigint,
    revision integer NOT NULL DEFAULT 1,
    CHECK (currency_exponent BETWEEN 0 AND 8),
    CHECK (total_minor BETWEEN 0 AND 1000000000000),
    CHECK ((price_currency IS NULL) = (total_minor IS NULL)),
    FOREIGN KEY (group_id, price_currency) REFERENCES groups(id, currency) ON UPDATE RESTRICT ON DELETE CASCADE,
    CHECK (total_minor IS NOT NULL)
);
CREATE INDEX serviceinvoice_group_id_id ON service_invoices(group_id, id);

CREATE TABLE service_visits (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    entry_id uuid NOT NULL UNIQUE REFERENCES maintenance_entries(id) ON DELETE CASCADE,
    provider_id uuid REFERENCES garage_providers(id) ON DELETE SET NULL,
    provider_name varchar(200) NOT NULL DEFAULT '',
    reading_id uuid REFERENCES usage_readings(id) ON DELETE SET NULL,
    invoice_number varchar(200) NOT NULL DEFAULT '',
    payer varchar(25) NOT NULL,
    cost_kind varchar(20) NOT NULL,
    price_currency varchar(10),
    currency_exponent integer NOT NULL DEFAULT 0,
    total_minor bigint,
    revision integer NOT NULL DEFAULT 1,
    CHECK (currency_exponent BETWEEN 0 AND 8),
    CHECK (total_minor BETWEEN 0 AND 1000000000000),
    CHECK ((price_currency IS NULL) = (total_minor IS NULL)),
    FOREIGN KEY (group_id, price_currency) REFERENCES groups(id, currency) ON UPDATE RESTRICT ON DELETE CASCADE,
    CHECK (payer IN ('current_owner','previous_owner','unknown')),
    CHECK ((cost_kind = 'unknown' AND total_minor IS NULL) OR (cost_kind = 'no_charge' AND total_minor = 0) OR (cost_kind IN ('actual','estimate') AND total_minor IS NOT NULL))
);
CREATE INDEX servicevisit_entity_id_id ON service_visits(entity_id, id);
CREATE INDEX servicevisit_group_id_provider_id ON service_visits(group_id, provider_id);
CREATE INDEX servicevisit_reading_id ON service_visits(reading_id);

CREATE TABLE historical_events (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    reconciled_visit_id uuid UNIQUE REFERENCES service_visits(id) ON DELETE RESTRICT,
    title varchar(255) NOT NULL,
    notes varchar(2500) NOT NULL DEFAULT '',
    precision varchar(10) NOT NULL,
    date_from varchar(10) NOT NULL DEFAULT '',
    date_to varchar(10) NOT NULL DEFAULT '',
    payer varchar(25) NOT NULL,
    cost_kind varchar(20) NOT NULL,
    price_currency varchar(10),
    currency_exponent integer NOT NULL DEFAULT 0,
    total_minor bigint,
    confidence varchar(25) NOT NULL,
    provenance varchar(25) NOT NULL,
    reported_reading varchar(20) NOT NULL DEFAULT '',
    reading_unit varchar(16) NOT NULL DEFAULT '',
    provider_id uuid REFERENCES garage_providers(id) ON DELETE SET NULL,
    provider_name varchar(200) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1,
    CHECK (currency_exponent BETWEEN 0 AND 8),
    CHECK (total_minor BETWEEN 0 AND 1000000000000),
    CHECK ((price_currency IS NULL) = (total_minor IS NULL)),
    FOREIGN KEY (group_id, price_currency) REFERENCES groups(id, currency) ON UPDATE RESTRICT ON DELETE CASCADE,
    CHECK (payer IN ('current_owner','previous_owner','unknown')),
    CHECK ((cost_kind = 'unknown' AND total_minor IS NULL) OR (cost_kind = 'no_charge' AND total_minor = 0) OR (cost_kind IN ('actual','estimate') AND total_minor IS NOT NULL)),
    CHECK (precision IN ('day','month','year','range','unknown')),
    CHECK (confidence IN ('verified','reported','uncertain')),
    CHECK (provenance IN ('invoice','service_book','seller','recollection','other'))
);
CREATE INDEX historicalevent_entity_id_date_from_id ON historical_events(entity_id, date_from, id);
CREATE INDEX historicalevent_group_id_id ON historical_events(group_id, id);

CREATE TABLE invoice_allocations (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    invoice_id uuid NOT NULL REFERENCES service_invoices(id) ON DELETE CASCADE,
    visit_id uuid NOT NULL UNIQUE REFERENCES service_visits(id) ON DELETE CASCADE,
    amount_minor bigint NOT NULL,
    CHECK (amount_minor BETWEEN 0 AND 1000000000000)
);
CREATE INDEX invoiceallocation_invoice_id_id ON invoice_allocations(invoice_id, id);

CREATE TABLE service_lines (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    visit_id uuid REFERENCES service_visits(id) ON DELETE CASCADE,
    historical_event_id uuid REFERENCES historical_events(id) ON DELETE CASCADE,
    role_id uuid REFERENCES equipment_roles(id) ON DELETE RESTRICT,
    custom_revision_id uuid REFERENCES service_operation_revisions(id) ON DELETE RESTRICT,
    line_order integer NOT NULL,
    operation_key varchar(100) NOT NULL,
    operation_revision integer NOT NULL,
    definition text NOT NULL,
    answers text NOT NULL,
    action varchar(40) NOT NULL,
    effect varchar(60) NOT NULL,
    category varchar(50) NOT NULL,
    follow_up boolean NOT NULL DEFAULT false,
    notes varchar(1500) NOT NULL DEFAULT '',
    parts_minor bigint,
    labor_minor bigint,
    discount_minor bigint,
    amount_minor bigint,
    CHECK ((visit_id IS NULL) <> (historical_event_id IS NULL)),
    CHECK (line_order >= 0),
    CHECK (operation_revision > 0)
);
CREATE UNIQUE INDEX serviceline_visit_id_line_order ON service_lines(visit_id, line_order);
CREATE UNIQUE INDEX serviceline_historical_event_id_line_order ON service_lines(historical_event_id, line_order);
CREATE INDEX serviceline_operation_key_visit_id ON service_lines(operation_key, visit_id);
CREATE INDEX serviceline_role_id ON service_lines(role_id);

CREATE TABLE service_evidences (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    visit_id uuid REFERENCES service_visits(id) ON DELETE CASCADE,
    historical_event_id uuid REFERENCES historical_events(id) ON DELETE CASCADE,
    invoice_id uuid REFERENCES service_invoices(id) ON DELETE CASCADE,
    attachment_id uuid NOT NULL REFERENCES attachments(id) ON DELETE RESTRICT,
    kind varchar(25) NOT NULL,
    CHECK ((CASE WHEN visit_id IS NULL THEN 0 ELSE 1 END) + (CASE WHEN historical_event_id IS NULL THEN 0 ELSE 1 END) + (CASE WHEN invoice_id IS NULL THEN 0 ELSE 1 END) = 1),
    CHECK (kind IN ('receipt','service_history'))
);
CREATE UNIQUE INDEX serviceevidence_visit_id_attachment_id ON service_evidences(visit_id, attachment_id);
CREATE UNIQUE INDEX serviceevidence_historical_event_id_attachment_id ON service_evidences(historical_event_id, attachment_id);
CREATE UNIQUE INDEX serviceevidence_invoice_id_attachment_id ON service_evidences(invoice_id, attachment_id);
CREATE INDEX serviceevidence_attachment_id ON service_evidences(attachment_id);

-- +goose Down
DROP TABLE service_evidences;
DROP TABLE service_lines;
DROP TABLE invoice_allocations;
DROP TABLE historical_events;
DROP TABLE service_visits;
DROP TABLE service_invoices;
DROP TABLE service_operation_revisions;
DROP TABLE equipment_roles;
DROP TABLE garage_providers;
