-- +goose Up
CREATE TABLE service_appointments (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    entry_id uuid NOT NULL UNIQUE REFERENCES maintenance_entries(id) ON DELETE CASCADE,
    state varchar(12) NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','completed','cancelled')),
    revision integer NOT NULL DEFAULT 1 CHECK (revision >= 1)
);
CREATE INDEX serviceappointment_entity_id_state_id ON service_appointments(entity_id, state, id);

CREATE TABLE service_appointment_targets (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    appointment_id uuid NOT NULL REFERENCES service_appointments(id) ON DELETE CASCADE,
    schedule_revision_id uuid NOT NULL REFERENCES schedule_rule_revisions(id) ON DELETE RESTRICT,
    baseline_line_id uuid REFERENCES service_lines(id) ON DELETE SET NULL,
    context_id uuid REFERENCES schedule_contexts(id) ON DELETE SET NULL,
    condition_report_id uuid REFERENCES schedule_condition_reports(id) ON DELETE SET NULL,
    baseline_kind varchar(8) NOT NULL DEFAULT 'none' CHECK (baseline_kind IN ('none','starting','line')),
    slot integer NOT NULL CHECK (slot >= 1),
    phase varchar(24) NOT NULL DEFAULT '',
    session integer NOT NULL DEFAULT 0 CHECK (session >= 0),
    target_order integer NOT NULL CHECK (target_order >= 0),
    outcome varchar(10) NOT NULL DEFAULT 'pending' CHECK (outcome IN ('pending','performed','deferred','cancelled')),
    performed_line_id uuid REFERENCES service_lines(id) ON DELETE SET NULL,
    CHECK (baseline_line_id IS NULL OR baseline_kind = 'line'),
    CHECK (context_id IS NULL OR phase NOT IN ('','condition')),
    CHECK (condition_report_id IS NULL OR phase = 'condition'),
    CHECK (performed_line_id IS NULL OR outcome = 'performed')
);
CREATE UNIQUE INDEX serviceappointmenttarget_appointment_id_target_order ON service_appointment_targets(appointment_id, target_order);
CREATE INDEX serviceappointmenttarget_schedule_revision_id_outcome ON service_appointment_targets(schedule_revision_id, outcome);
CREATE INDEX serviceappointmenttarget_performed_line_id ON service_appointment_targets(performed_line_id);

CREATE TABLE garage_deadlines (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    appointment_id uuid REFERENCES service_appointments(id) ON DELETE CASCADE,
    schedule_revision_id uuid REFERENCES schedule_rule_revisions(id) ON DELETE CASCADE,
    baseline_line_id uuid REFERENCES service_lines(id) ON DELETE CASCADE,
    context_id uuid REFERENCES schedule_contexts(id) ON DELETE CASCADE,
    condition_report_id uuid REFERENCES schedule_condition_reports(id) ON DELETE CASCADE,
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
CREATE UNIQUE INDEX garagedeadline_entity_id_occurrence_key ON garage_deadlines(entity_id, occurrence_key);

CREATE TABLE garage_deliveries (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    deadline_id uuid NOT NULL REFERENCES garage_deadlines(id) ON DELETE CASCADE,
    destination_id uuid NOT NULL REFERENCES notifiers(id) ON DELETE CASCADE,
    stage varchar(16) NOT NULL CHECK (stage IN ('check_reading','approaching','due')),
    state varchar(12) NOT NULL CHECK (state IN ('sending','delivered','retry','dormant','uncertain')),
    claim_token uuid,
    attempts integer NOT NULL CHECK (attempts >= 1),
    next_at timestamptz,
    CHECK ((next_at IS NOT NULL) = (state IN ('sending','retry'))),
    CHECK (state <> 'sending' OR claim_token IS NOT NULL),
    CHECK (claim_token IS NULL OR state IN ('sending','uncertain'))
);
CREATE UNIQUE INDEX garagedelivery_deadline_id_destination_id_stage ON garage_deliveries(deadline_id, destination_id, stage);
CREATE INDEX garagedelivery_state_next_at ON garage_deliveries(state, next_at);
CREATE INDEX garagedelivery_destination_id_claim_token ON garage_deliveries(destination_id, claim_token);

CREATE TABLE garage_reminder_runs (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL UNIQUE REFERENCES groups(id) ON DELETE CASCADE,
    last_evaluated_at timestamptz,
    next_calendar_at timestamptz,
    last_failure_at timestamptz,
    restore_review boolean NOT NULL DEFAULT false,
    desired_generation bigint NOT NULL DEFAULT 0 CHECK (desired_generation >= 0),
    evaluated_generation bigint NOT NULL DEFAULT 0 CHECK (evaluated_generation BETWEEN 0 AND desired_generation)
);

-- +goose Down
DROP TABLE garage_reminder_runs;
DROP TABLE garage_deliveries;
DROP TABLE garage_deadlines;
DROP TABLE service_appointment_targets;
DROP TABLE service_appointments;
