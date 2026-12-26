-- +goose Up
CREATE TABLE schedule_plans (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    name varchar(200) NOT NULL,
    basis varchar(20) NOT NULL CHECK (basis IN ('manufacturer','preventive','track')),
    enabled boolean NOT NULL DEFAULT false,
    severe_duty boolean NOT NULL DEFAULT false,
    active_from varchar(10) NOT NULL DEFAULT '',
    active_through varchar(10) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision >= 1),
    CHECK (active_through = '' OR active_from <= active_through)
);
CREATE INDEX scheduleplan_entity_id_id ON schedule_plans(entity_id, id);

CREATE TABLE schedule_rules (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    plan_id uuid NOT NULL REFERENCES schedule_plans(id) ON DELETE CASCADE,
    retired boolean NOT NULL DEFAULT false
);
CREATE INDEX schedulerule_plan_id_id ON schedule_rules(plan_id, id);

CREATE TABLE schedule_rule_revisions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    rule_id uuid NOT NULL REFERENCES schedule_rules(id) ON DELETE CASCADE,
    role_id uuid REFERENCES equipment_roles(id) ON DELETE RESTRICT,
    operation_revision_id uuid REFERENCES service_operation_revisions(id) ON DELETE RESTRICT,
    revision integer NOT NULL CHECK (revision >= 1),
    name varchar(200) NOT NULL,
    operation_key varchar(100) NOT NULL,
    operation_revision integer NOT NULL CHECK (operation_revision >= 1),
    effect varchar(60) NOT NULL,
    mode varchar(24) NOT NULL CHECK (mode IN ('rolling','once','fixed','condition','pre_ride','preparation','pre_session','post_event','storage_prep','storage_return')),
    confirmed boolean NOT NULL DEFAULT false,
    source_name varchar(255) NOT NULL DEFAULT '',
    source_reference varchar(500) NOT NULL DEFAULT '',
    effective_from varchar(10) NOT NULL DEFAULT '',
    eligible_from varchar(10) NOT NULL DEFAULT '',
    baseline_from varchar(10) NOT NULL DEFAULT '',
    baseline_through varchar(10) NOT NULL DEFAULT '',
    baseline_order integer NOT NULL DEFAULT 0 CHECK (baseline_order BETWEEN 0 AND 1000000),
    baseline_phase varchar(12) NOT NULL DEFAULT '' CHECK (baseline_phase IN ('','initial','subsequent')),
    fixed_first_slot integer NOT NULL DEFAULT 0 CHECK (fixed_first_slot BETWEEN 0 AND 1000000),
    fixed_early_days integer NOT NULL DEFAULT 0 CHECK (fixed_early_days BETWEEN 0 AND 36600),
    fixed_early_usage varchar(20) NOT NULL DEFAULT '',
    condition_signal varchar(120) NOT NULL DEFAULT '',
    condition_comparison varchar(25) NOT NULL DEFAULT '' CHECK (condition_comparison IN ('','at_or_below','at_or_above','reported_due')),
    condition_threshold varchar(20) NOT NULL DEFAULT '',
    condition_unit varchar(30) NOT NULL DEFAULT '',
    task_days integer NOT NULL DEFAULT 0 CHECK (task_days BETWEEN 0 AND 36600),
    riding_only boolean NOT NULL DEFAULT false,
    CHECK ((baseline_from = '') = (baseline_through = '')),
    CHECK (baseline_from <= baseline_through)
);
CREATE UNIQUE INDEX schedulerulerevision_rule_id_revision ON schedule_rule_revisions(rule_id, revision);

CREATE TABLE schedule_rule_limits (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    schedule_revision_id uuid NOT NULL REFERENCES schedule_rule_revisions(id) ON DELETE CASCADE,
    meter_id uuid REFERENCES usage_meters(id) ON DELETE RESTRICT,
    baseline_reading_id uuid REFERENCES usage_readings(id) ON DELETE RESTRICT,
    variant varchar(20) NOT NULL CHECK (variant IN ('initial','subsequent','severe_initial','severe_subsequent')),
    months integer NOT NULL DEFAULT 0 CHECK (months BETWEEN 0 AND 1200),
    days integer NOT NULL DEFAULT 0 CHECK (days BETWEEN 0 AND 36600),
    lead_days integer NOT NULL DEFAULT 0 CHECK (lead_days BETWEEN 0 AND 36600),
    amount varchar(20) NOT NULL DEFAULT '',
    unit varchar(10) NOT NULL DEFAULT '',
    lead_usage varchar(20) NOT NULL DEFAULT '',
    baseline_lifetime varchar(128) NOT NULL DEFAULT '',
    source_months integer NOT NULL DEFAULT 0 CHECK (source_months BETWEEN 0 AND 1200),
    source_days integer NOT NULL DEFAULT 0 CHECK (source_days BETWEEN 0 AND 36600),
    source_amount varchar(20) NOT NULL DEFAULT '',
    source_unit varchar(10) NOT NULL DEFAULT '',
    CHECK ((amount = '') = (meter_id IS NULL)),
    CHECK ((amount = '') = (unit = '')),
    CHECK (months > 0 OR days > 0 OR meter_id IS NOT NULL),
    CHECK (baseline_reading_id IS NULL OR (meter_id IS NOT NULL AND baseline_lifetime = '')),
    CHECK (baseline_lifetime = '' OR meter_id IS NOT NULL),
    CHECK ((source_amount = '') = (source_unit = ''))
);
CREATE UNIQUE INDEX schedulerulelimit_schedule_revision_id_variant ON schedule_rule_limits(schedule_revision_id, variant);

CREATE TABLE schedule_contexts (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    series_id uuid REFERENCES schedule_contexts(id) ON DELETE CASCADE,
    kind varchar(12) NOT NULL CHECK (kind IN ('track','storage','ride')),
    name varchar(200) NOT NULL,
    date varchar(10) NOT NULL,
    finish_date varchar(10) NOT NULL DEFAULT '',
    time_zone varchar(100) NOT NULL,
    occurrence integer NOT NULL DEFAULT 1 CHECK (occurrence BETWEEN 1 AND 1000000),
    repeat_months integer NOT NULL DEFAULT 0 CHECK (repeat_months BETWEEN 0 AND 1200),
    repeat_days integer NOT NULL DEFAULT 0 CHECK (repeat_days BETWEEN 0 AND 36600),
    series_date varchar(10) NOT NULL DEFAULT '',
    cancelled boolean NOT NULL DEFAULT false,
    session_count integer NOT NULL DEFAULT 0 CHECK (session_count BETWEEN 0 AND 100),
    sessions_opened integer NOT NULL DEFAULT 0,
    sessions_closed integer NOT NULL DEFAULT 0,
    distance varchar(20) NOT NULL DEFAULT '',
    distance_unit varchar(10) NOT NULL DEFAULT '',
    duration varchar(20) NOT NULL DEFAULT '',
    duration_unit varchar(10) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision >= 1),
    CHECK (sessions_closed >= 0 AND sessions_closed <= sessions_opened AND sessions_opened <= session_count),
    CHECK (series_id IS NULL OR (series_id <> id AND occurrence > 1 AND kind = 'track')),
    CHECK (finish_date = '' OR date <= finish_date),
    CHECK ((distance = '') = (distance_unit = '')),
    CHECK ((duration = '') = (duration_unit = ''))
);
CREATE INDEX schedulecontext_entity_id_kind_date_id ON schedule_contexts(entity_id, kind, date, id);
CREATE UNIQUE INDEX schedulecontext_series_id_occurrence ON schedule_contexts(series_id, occurrence);

CREATE TABLE schedule_condition_reports (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    role_id uuid REFERENCES equipment_roles(id) ON DELETE RESTRICT,
    visit_id uuid REFERENCES service_visits(id) ON DELETE SET NULL,
    signal varchar(120) NOT NULL,
    date varchar(10) NOT NULL,
    day_order integer NOT NULL DEFAULT 0 CHECK (day_order BETWEEN 0 AND 1000000),
    value varchar(20) NOT NULL DEFAULT '',
    unit varchar(30) NOT NULL DEFAULT '',
    method varchar(250) NOT NULL DEFAULT '',
    source varchar(250) NOT NULL DEFAULT '',
    indicated_due boolean NOT NULL DEFAULT false,
    after_service boolean NOT NULL DEFAULT false,
    verified boolean NOT NULL DEFAULT false,
    revision integer NOT NULL DEFAULT 1 CHECK (revision >= 1),
    CHECK ((value = '') = (unit = ''))
);
CREATE INDEX scheduleconditionreport_entity_id_signal_date_id ON schedule_condition_reports(entity_id, signal, date, id);

CREATE TABLE schedule_decisions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    schedule_revision_id uuid NOT NULL REFERENCES schedule_rule_revisions(id) ON DELETE CASCADE,
    baseline_line_id uuid REFERENCES service_lines(id) ON DELETE CASCADE,
    context_id uuid REFERENCES schedule_contexts(id) ON DELETE CASCADE,
    condition_report_id uuid REFERENCES schedule_condition_reports(id) ON DELETE CASCADE,
    until_meter_id uuid REFERENCES usage_meters(id) ON DELETE RESTRICT,
    starting_baseline boolean NOT NULL DEFAULT false,
    slot integer NOT NULL CHECK (slot BETWEEN 1 AND 1000000),
    phase varchar(24) NOT NULL DEFAULT '',
    session integer NOT NULL DEFAULT 0 CHECK (session BETWEEN 0 AND 100),
    kind varchar(12) NOT NULL CHECK (kind IN ('snooze','skip','clear')),
    reason varchar(800) NOT NULL DEFAULT '',
    until_date varchar(10) NOT NULL DEFAULT '',
    until_quantity varchar(128) NOT NULL DEFAULT '',
    until_continuity integer NOT NULL DEFAULT 0 CHECK (until_continuity >= 0),
    CHECK (NOT starting_baseline OR baseline_line_id IS NULL),
    CHECK (context_id IS NULL OR condition_report_id IS NULL),
    CHECK ((until_meter_id IS NULL) = (until_quantity = '')),
    CHECK (kind <> 'skip' OR reason <> ''),
    CHECK (kind <> 'snooze' OR until_date <> '' OR until_meter_id IS NOT NULL)
);
CREATE INDEX scheduledecision_schedule_revision_id_created_at_id ON schedule_decisions(schedule_revision_id, created_at, id);

CREATE TABLE schedule_completions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    schedule_revision_id uuid NOT NULL REFERENCES schedule_rule_revisions(id) ON DELETE CASCADE,
    context_id uuid NOT NULL REFERENCES schedule_contexts(id) ON DELETE CASCADE,
    line_id uuid NOT NULL REFERENCES service_lines(id) ON DELETE CASCADE,
    session integer NOT NULL DEFAULT 0 CHECK (session BETWEEN 0 AND 100),
    window_from varchar(10) NOT NULL DEFAULT '',
    window_through varchar(10) NOT NULL DEFAULT '',
    CHECK ((window_from = '') = (window_through = '')),
    CHECK (window_from <= window_through)
);
CREATE UNIQUE INDEX schedulecompletion_schedule_revision_id_context_id_session ON schedule_completions(schedule_revision_id, context_id, session);

-- +goose Down
DROP TABLE schedule_completions;
DROP TABLE schedule_decisions;
DROP TABLE schedule_condition_reports;
DROP TABLE schedule_contexts;
DROP TABLE schedule_rule_limits;
DROP TABLE schedule_rule_revisions;
DROP TABLE schedule_rules;
DROP TABLE schedule_plans;
