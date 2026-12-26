-- +goose Up
CREATE TABLE garage_documents (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    attachment_id uuid NOT NULL REFERENCES attachments(id) ON DELETE RESTRICT,
    category varchar(32) NOT NULL CHECK (category IN ('title','purchase_agreement','build_sheet','window_sticker','registration','inspection','emissions','service_contract','recall','invoice','manual','photo','other')),
    title varchar(255) NOT NULL,
    document_on varchar(10) NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0)
);
CREATE UNIQUE INDEX garagedocument_entity_id_attachment_id ON garage_documents(entity_id, attachment_id);
CREATE INDEX garagedocument_entity_id_category_id ON garage_documents(entity_id, category, id);
CREATE INDEX garagedocument_attachment_id ON garage_documents(attachment_id);

CREATE TABLE garage_provenances (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    part_id uuid REFERENCES entities(id) ON DELETE SET NULL,
    part_name varchar(255) NOT NULL DEFAULT '',
    kind varchar(32) NOT NULL CHECK (kind IN ('previous_owner','matching_numbers','originality','configuration','other')),
    originality varchar(20) NOT NULL CHECK (originality IN ('original','restored','period_correct','modified','unknown')),
    confidence varchar(20) NOT NULL CHECK (confidence IN ('verified','reported','uncertain')),
    source varchar(500) NOT NULL,
    precision varchar(10) NOT NULL CHECK (precision IN ('day','month','year','range','unknown')),
    date_from varchar(10) NOT NULL DEFAULT '',
    date_to varchar(10) NOT NULL DEFAULT '',
    subject varchar(255) NOT NULL,
    description text NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK (entity_id <> part_id)
);
CREATE INDEX garageprovenance_entity_id_id ON garage_provenances(entity_id, id);
CREATE INDEX garageprovenance_part_id ON garage_provenances(part_id);

CREATE TABLE garage_renewal_terms (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    previous_id uuid UNIQUE REFERENCES garage_renewal_terms(id),
    kind varchar(20) NOT NULL CHECK (kind IN ('registration','inspection','emissions')),
    jurisdiction varchar(160) NOT NULL,
    reference varchar(160) NOT NULL DEFAULT '',
    effective_on varchar(10) NOT NULL,
    expires_on varchar(10) NOT NULL DEFAULT '',
    remind boolean NOT NULL DEFAULT false,
    notes text NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK (id <> previous_id),
    CHECK (expires_on = '' OR effective_on <= expires_on)
);
CREATE UNIQUE INDEX garagerenewalterm_entity_id_kind_effective_on ON garage_renewal_terms(entity_id, kind, effective_on);

CREATE TABLE garage_plate_periods (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    jurisdiction varchar(160) NOT NULL,
    plate varchar(80) NOT NULL DEFAULT '',
    effective_on varchar(10) NOT NULL,
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0)
);
CREATE UNIQUE INDEX garageplateperiod_entity_id_effective_on ON garage_plate_periods(entity_id, effective_on);

CREATE TABLE garage_coverage_terms (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    previous_id uuid UNIQUE REFERENCES garage_coverage_terms(id),
    wheel_source_id uuid UNIQUE REFERENCES garage_wheel_items(id) ON DELETE RESTRICT,
    meter_id uuid REFERENCES usage_meters(id) ON DELETE SET NULL,
    baseline_reading_id uuid REFERENCES usage_readings(id) ON DELETE SET NULL,
    legacy_linked boolean NOT NULL DEFAULT false,
    kind varchar(20) NOT NULL CHECK (kind IN ('factory','powertrain','tire','extended','aftermarket','other','legacy')),
    name varchar(255) NOT NULL,
    starts_on varchar(10) NOT NULL DEFAULT '',
    expires_on varchar(10) NOT NULL DEFAULT '',
    duration_months integer NOT NULL DEFAULT 0 CHECK (duration_months BETWEEN 0 AND 1200),
    duration_days integer NOT NULL DEFAULT 0 CHECK (duration_days BETWEEN 0 AND 36600),
    lifetime boolean NOT NULL DEFAULT false,
    usage_limit varchar(20) NOT NULL DEFAULT '',
    usage_unit varchar(16) NOT NULL DEFAULT '',
    usage_mode varchar(16) NOT NULL DEFAULT '',
    usage_source varchar(16) NOT NULL DEFAULT '',
    usage_inclusive boolean NOT NULL DEFAULT false,
    provider varchar(255) NOT NULL DEFAULT '',
    reference varchar(160) NOT NULL DEFAULT '',
    claim_contact varchar(500) NOT NULL DEFAULT '',
    exclusions text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    remind boolean NOT NULL DEFAULT false,
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK (id <> previous_id),
    CHECK (NOT legacy_linked OR (kind = 'legacy' AND expires_on = '' AND NOT lifetime AND NOT remind)),
    CHECK (starts_on = '' OR expires_on = '' OR starts_on <= expires_on),
    CHECK ((usage_limit = '' AND usage_unit = '' AND usage_mode = '' AND usage_source = '')
        OR (usage_limit <> '' AND usage_unit <> '' AND usage_mode IN ('absolute','relative') AND usage_source IN ('meter','mounted'))),
    CHECK (meter_id IS NULL OR usage_source = 'meter'),
    CHECK (baseline_reading_id IS NULL OR (usage_source = 'meter' AND usage_mode = 'relative')),
    CHECK (usage_source <> 'mounted' OR usage_mode = 'relative')
);
CREATE INDEX garagecoverageterm_entity_id_id ON garage_coverage_terms(entity_id, id);
CREATE UNIQUE INDEX garagecoverageterm_entity_id ON garage_coverage_terms(entity_id) WHERE legacy_linked;
CREATE INDEX garagecoverageterm_meter_id ON garage_coverage_terms(meter_id);
CREATE INDEX garagecoverageterm_baseline_reading_id ON garage_coverage_terms(baseline_reading_id);

CREATE TABLE garage_document_evidences (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    document_id uuid NOT NULL REFERENCES garage_documents(id) ON DELETE CASCADE,
    provenance_id uuid REFERENCES garage_provenances(id) ON DELETE CASCADE,
    renewal_id uuid REFERENCES garage_renewal_terms(id) ON DELETE CASCADE,
    coverage_id uuid REFERENCES garage_coverage_terms(id) ON DELETE CASCADE,
    observation_id uuid REFERENCES catalog_component_observations(id) ON DELETE CASCADE,
    CHECK ((CASE WHEN provenance_id IS NULL THEN 0 ELSE 1 END)
         + (CASE WHEN renewal_id IS NULL THEN 0 ELSE 1 END)
         + (CASE WHEN coverage_id IS NULL THEN 0 ELSE 1 END)
         + (CASE WHEN observation_id IS NULL THEN 0 ELSE 1 END) = 1)
);
CREATE UNIQUE INDEX garagedocumentevidence_provenance_id_document_id ON garage_document_evidences(provenance_id, document_id);
CREATE UNIQUE INDEX garagedocumentevidence_renewal_id_document_id ON garage_document_evidences(renewal_id, document_id);
CREATE UNIQUE INDEX garagedocumentevidence_coverage_id_document_id ON garage_document_evidences(coverage_id, document_id);
CREATE UNIQUE INDEX garagedocumentevidence_observation_id_document_id ON garage_document_evidences(observation_id, document_id);
CREATE INDEX garagedocumentevidence_document_id ON garage_document_evidences(document_id);

-- Copy both tables under foreign-key enforcement to retain delivery claims.
ALTER TABLE garage_deliveries RENAME TO garage_deliveries_m5;
ALTER TABLE garage_deadlines RENAME TO garage_deadlines_m5;
CREATE TABLE garage_deadlines (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    appointment_id uuid REFERENCES service_appointments(id) ON DELETE CASCADE,
    schedule_revision_id uuid REFERENCES schedule_rule_revisions(id) ON DELETE CASCADE,
    renewal_term_id uuid REFERENCES garage_renewal_terms(id) ON DELETE CASCADE,
    coverage_term_id uuid REFERENCES garage_coverage_terms(id) ON DELETE CASCADE,
    baseline_line_id uuid REFERENCES service_lines(id) ON DELETE CASCADE,
    context_id uuid REFERENCES schedule_contexts(id) ON DELETE CASCADE,
    condition_report_id uuid REFERENCES schedule_condition_reports(id) ON DELETE CASCADE,
    wheel_measurement_id uuid REFERENCES garage_wheel_measurements(id) ON DELETE CASCADE
        CHECK (wheel_measurement_id IS NULL OR (schedule_revision_id IS NOT NULL AND phase = 'condition'
               AND condition_report_id IS NULL AND context_id IS NULL)),
    starting_baseline boolean NOT NULL DEFAULT false,
    slot integer NOT NULL DEFAULT 0 CHECK (slot >= 0),
    phase varchar(24) NOT NULL DEFAULT '',
    session integer NOT NULL DEFAULT 0 CHECK (session >= 0),
    occurrence_key varchar(160) NOT NULL,
    quiet_through_stage varchar(16) NOT NULL DEFAULT '' CHECK (quiet_through_stage IN ('','check_reading','approaching','due')),
    CONSTRAINT garage_deadline_source CHECK (
        (CASE WHEN appointment_id IS NULL THEN 0 ELSE 1 END)
      + (CASE WHEN schedule_revision_id IS NULL THEN 0 ELSE 1 END)
      + (CASE WHEN renewal_term_id IS NULL THEN 0 ELSE 1 END)
      + (CASE WHEN coverage_term_id IS NULL THEN 0 ELSE 1 END) = 1),
    CHECK ((schedule_revision_id IS NULL AND slot = 0) OR (schedule_revision_id IS NOT NULL AND slot > 0)),
    CHECK (NOT starting_baseline OR (schedule_revision_id IS NOT NULL AND baseline_line_id IS NULL)),
    CHECK (context_id IS NULL OR (schedule_revision_id IS NOT NULL AND phase NOT IN ('','condition'))),
    CHECK (condition_report_id IS NULL OR (schedule_revision_id IS NOT NULL AND phase = 'condition')),
    CHECK (baseline_line_id IS NULL OR schedule_revision_id IS NOT NULL)
);
CREATE TABLE garage_deliveries (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    deadline_id uuid NOT NULL REFERENCES garage_deadlines(id) ON DELETE CASCADE,
    destination_id uuid NOT NULL REFERENCES notifiers(id) ON DELETE CASCADE,
    stage varchar(16) NOT NULL CHECK (stage IN ('check_reading','approaching','due')),
    state varchar(12) NOT NULL CHECK (state IN ('sending','delivered','retry','dormant','uncertain')),
    claim_token uuid,
    attempts integer NOT NULL CHECK (attempts >= 1),
    next_at datetime,
    CHECK ((next_at IS NOT NULL) = (state IN ('sending','retry'))),
    CHECK (state <> 'sending' OR claim_token IS NOT NULL),
    CHECK (claim_token IS NULL OR state IN ('sending','uncertain'))
);
INSERT INTO garage_deadlines (id, created_at, updated_at, entity_id, appointment_id, schedule_revision_id,
    baseline_line_id, context_id, condition_report_id, wheel_measurement_id, starting_baseline, slot, phase, session,
    occurrence_key, quiet_through_stage)
SELECT id, created_at, updated_at, entity_id, appointment_id, schedule_revision_id,
    baseline_line_id, context_id, condition_report_id, wheel_measurement_id, starting_baseline, slot, phase, session,
    occurrence_key, quiet_through_stage FROM garage_deadlines_m5;
INSERT INTO garage_deliveries (id, created_at, updated_at, deadline_id, destination_id, stage, state, claim_token, attempts, next_at)
SELECT id, created_at, updated_at, deadline_id, destination_id, stage, state, claim_token, attempts, next_at FROM garage_deliveries_m5;
DROP TABLE garage_deliveries_m5;
DROP TABLE garage_deadlines_m5;
CREATE UNIQUE INDEX garagedeadline_entity_id_occurrence_key ON garage_deadlines(entity_id, occurrence_key);
CREATE INDEX garagedeadline_wheel_measurement_id ON garage_deadlines(wheel_measurement_id);

CREATE UNIQUE INDEX garagedelivery_deadline_id_destination_id_stage ON garage_deliveries(deadline_id, destination_id, stage);
CREATE INDEX garagedelivery_state_next_at ON garage_deliveries(state, next_at);
CREATE INDEX garagedelivery_destination_id_claim_token ON garage_deliveries(destination_id, claim_token);

CREATE INDEX garagedeadline_renewal_term_id ON garage_deadlines(renewal_term_id);
CREATE INDEX garagedeadline_coverage_term_id ON garage_deadlines(coverage_term_id);

-- +goose Down
ALTER TABLE garage_deliveries RENAME TO garage_deliveries_m5;
ALTER TABLE garage_deadlines RENAME TO garage_deadlines_m5;
CREATE TABLE garage_deadlines (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    appointment_id uuid REFERENCES service_appointments(id) ON DELETE CASCADE,
    schedule_revision_id uuid REFERENCES schedule_rule_revisions(id) ON DELETE CASCADE,
    baseline_line_id uuid REFERENCES service_lines(id) ON DELETE CASCADE,
    context_id uuid REFERENCES schedule_contexts(id) ON DELETE CASCADE,
    condition_report_id uuid REFERENCES schedule_condition_reports(id) ON DELETE CASCADE,
    wheel_measurement_id uuid REFERENCES garage_wheel_measurements(id) ON DELETE CASCADE
        CHECK (wheel_measurement_id IS NULL OR (schedule_revision_id IS NOT NULL AND phase = 'condition'
               AND condition_report_id IS NULL AND context_id IS NULL)),
    starting_baseline boolean NOT NULL DEFAULT false,
    slot integer NOT NULL DEFAULT 0 CHECK (slot >= 0),
    phase varchar(24) NOT NULL DEFAULT '',
    session integer NOT NULL DEFAULT 0 CHECK (session >= 0),
    occurrence_key varchar(160) NOT NULL,
    quiet_through_stage varchar(16) NOT NULL DEFAULT '' CHECK (quiet_through_stage IN ('','check_reading','approaching','due')),
    CONSTRAINT garage_deadline_source CHECK ((appointment_id IS NULL) <> (schedule_revision_id IS NULL)),
    CHECK ((schedule_revision_id IS NULL AND slot = 0) OR (schedule_revision_id IS NOT NULL AND slot > 0)),
    CHECK (NOT starting_baseline OR (schedule_revision_id IS NOT NULL AND baseline_line_id IS NULL)),
    CHECK (context_id IS NULL OR (schedule_revision_id IS NOT NULL AND phase NOT IN ('','condition'))),
    CHECK (condition_report_id IS NULL OR (schedule_revision_id IS NOT NULL AND phase = 'condition')),
    CHECK (baseline_line_id IS NULL OR schedule_revision_id IS NOT NULL)
);
CREATE TABLE garage_deliveries (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    deadline_id uuid NOT NULL REFERENCES garage_deadlines(id) ON DELETE CASCADE,
    destination_id uuid NOT NULL REFERENCES notifiers(id) ON DELETE CASCADE,
    stage varchar(16) NOT NULL CHECK (stage IN ('check_reading','approaching','due')),
    state varchar(12) NOT NULL CHECK (state IN ('sending','delivered','retry','dormant','uncertain')),
    claim_token uuid,
    attempts integer NOT NULL CHECK (attempts >= 1),
    next_at datetime,
    CHECK ((next_at IS NOT NULL) = (state IN ('sending','retry'))),
    CHECK (state <> 'sending' OR claim_token IS NOT NULL),
    CHECK (claim_token IS NULL OR state IN ('sending','uncertain'))
);
INSERT INTO garage_deadlines (id, created_at, updated_at, entity_id, appointment_id, schedule_revision_id,
    baseline_line_id, context_id, condition_report_id, wheel_measurement_id, starting_baseline, slot, phase, session,
    occurrence_key, quiet_through_stage)
SELECT id, created_at, updated_at, entity_id, appointment_id, schedule_revision_id,
    baseline_line_id, context_id, condition_report_id, wheel_measurement_id, starting_baseline, slot, phase, session,
    occurrence_key, quiet_through_stage FROM garage_deadlines_m5 WHERE renewal_term_id IS NULL AND coverage_term_id IS NULL;
INSERT INTO garage_deliveries (id, created_at, updated_at, deadline_id, destination_id, stage, state, claim_token, attempts, next_at)
SELECT id, created_at, updated_at, deadline_id, destination_id, stage, state, claim_token, attempts, next_at FROM garage_deliveries_m5 WHERE deadline_id IN (SELECT id FROM garage_deadlines);
DROP TABLE garage_deliveries_m5;
DROP TABLE garage_deadlines_m5;
CREATE UNIQUE INDEX garagedeadline_entity_id_occurrence_key ON garage_deadlines(entity_id, occurrence_key);
CREATE INDEX garagedeadline_wheel_measurement_id ON garage_deadlines(wheel_measurement_id);

CREATE UNIQUE INDEX garagedelivery_deadline_id_destination_id_stage ON garage_deliveries(deadline_id, destination_id, stage);
CREATE INDEX garagedelivery_state_next_at ON garage_deliveries(state, next_at);
CREATE INDEX garagedelivery_destination_id_claim_token ON garage_deliveries(destination_id, claim_token);

DROP TABLE garage_document_evidences;
DROP TABLE garage_coverage_terms;
DROP TABLE garage_plate_periods;
DROP TABLE garage_renewal_terms;
DROP TABLE garage_provenances;
DROP TABLE garage_documents;
