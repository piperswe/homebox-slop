-- +goose Up
CREATE TABLE garage_inspection_checklists (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    name varchar(200) NOT NULL,
    checks jsonb NOT NULL,
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0)
);
CREATE INDEX garage_inspection_checklists_owner ON garage_inspection_checklists(entity_id, id);

CREATE TABLE garage_inspections (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    checklist_id uuid NOT NULL REFERENCES garage_inspection_checklists(id) ON DELETE RESTRICT,
    visit_id uuid REFERENCES service_visits(id) ON DELETE SET NULL,
    checklist_revision integer NOT NULL CHECK (checklist_revision > 0),
    name varchar(200) NOT NULL,
    date varchar(10) NOT NULL,
    private_notes varchar(4000) NOT NULL DEFAULT '',
    results jsonb NOT NULL
);
CREATE INDEX garage_inspections_owner ON garage_inspections(entity_id, date, created_at, id);
CREATE INDEX garage_inspections_checklist ON garage_inspections(checklist_id);
CREATE INDEX garage_inspections_visit ON garage_inspections(visit_id);

CREATE TABLE garage_issues (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    inspection_id uuid REFERENCES garage_inspections(id) ON DELETE RESTRICT,
    inspection_check integer CHECK (inspection_check >= 0),
    title varchar(200) NOT NULL,
    symptoms varchar(4000) NOT NULL DEFAULT '',
    severity varchar(12) NOT NULL CHECK (severity IN ('low', 'moderate', 'high', 'critical')),
    state varchar(16) NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'investigating', 'monitoring', 'resolved', 'reopened')),
    first_date varchar(10) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    timeline_sequence integer NOT NULL DEFAULT 1 CHECK (timeline_sequence > 0),
    CHECK ((inspection_id IS NULL) = (inspection_check IS NULL)),
    UNIQUE (inspection_id, inspection_check)
);
CREATE INDEX garage_issues_owner ON garage_issues(entity_id, id);
CREATE INDEX garage_issues_state ON garage_issues(entity_id, state);

CREATE TABLE garage_issue_transitions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    issue_id uuid NOT NULL REFERENCES garage_issues(id) ON DELETE CASCADE,
    revision integer NOT NULL CHECK (revision > 0),
    state varchar(16) NOT NULL CHECK (state IN ('open', 'investigating', 'monitoring', 'resolved', 'reopened')),
    date varchar(10) NOT NULL,
    timeline_sequence integer NOT NULL CHECK (timeline_sequence > 0),
    notes varchar(4000) NOT NULL DEFAULT '',
    UNIQUE (issue_id, revision)
);
CREATE INDEX garage_issue_transitions_timeline ON garage_issue_transitions(issue_id, date, timeline_sequence);

CREATE TABLE garage_observations (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    issue_id uuid NOT NULL REFERENCES garage_issues(id) ON DELETE CASCADE,
    reading_id uuid REFERENCES usage_readings(id) ON DELETE SET NULL,
    date varchar(10) NOT NULL,
    timeline_sequence integer NOT NULL CHECK (timeline_sequence > 0),
    source varchar(100) NOT NULL,
    symptoms varchar(4000) NOT NULL DEFAULT '',
    finding varchar(4000) NOT NULL DEFAULT '',
    private_notes varchar(4000) NOT NULL DEFAULT '',
    codes jsonb NOT NULL
);
CREATE INDEX garage_observations_timeline ON garage_observations(issue_id, date, timeline_sequence);
CREATE INDEX garage_observations_reading ON garage_observations(reading_id);

CREATE TABLE garage_issue_visits (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    issue_id uuid NOT NULL REFERENCES garage_issues(id) ON DELETE CASCADE,
    visit_id uuid REFERENCES service_visits(id) ON DELETE SET NULL,
    date varchar(10) NOT NULL,
    timeline_sequence integer NOT NULL CHECK (timeline_sequence > 0),
    title varchar(255) NOT NULL,
    notes varchar(4000) NOT NULL DEFAULT '',
    UNIQUE (issue_id, visit_id)
);
CREATE INDEX garage_issue_visits_visit ON garage_issue_visits(visit_id);
CREATE INDEX garage_issue_visits_timeline ON garage_issue_visits(issue_id, date, timeline_sequence);

CREATE TABLE garage_issue_followups (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    issue_id uuid NOT NULL REFERENCES garage_issues(id) ON DELETE CASCADE,
    title varchar(200) NOT NULL,
    due_date varchar(10) NOT NULL,
    closed_date varchar(10) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0)
);
CREATE INDEX garage_issue_followups_due ON garage_issue_followups(issue_id, closed_date, due_date, id);

CREATE TABLE garage_restoration_projects (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    name varchar(200) NOT NULL,
    status varchar(16) NOT NULL CHECK (status IN ('planned', 'active', 'blocked', 'completed')),
    private_notes varchar(4000) NOT NULL DEFAULT '',
    budget_minor bigint CHECK (budget_minor >= 0),
    budget_currency varchar(10) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK ((budget_minor IS NULL) = (budget_currency = ''))
);
CREATE INDEX garage_restoration_projects_owner ON garage_restoration_projects(entity_id, id);

CREATE TABLE garage_restoration_tasks (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    project_id uuid NOT NULL REFERENCES garage_restoration_projects(id) ON DELETE CASCADE,
    issue_id uuid REFERENCES garage_issues(id) ON DELETE SET NULL,
    visit_id uuid REFERENCES service_visits(id) ON DELETE SET NULL,
    part_id uuid REFERENCES entities(id) ON DELETE SET NULL,
    location_id uuid REFERENCES entities(id) ON DELETE SET NULL,
    name varchar(200) NOT NULL,
    position integer NOT NULL CHECK (position >= 0),
    phase varchar(20) NOT NULL CHECK (phase IN ('teardown', 'storage', 'sourcing', 'work', 'reassembly', 'verification')),
    status varchar(16) NOT NULL CHECK (status IN ('planned', 'active', 'blocked', 'completed')),
    progress integer NOT NULL CHECK (progress BETWEEN 0 AND 100),
    storage_label varchar(200) NOT NULL DEFAULT '',
    part_wanted varchar(200) NOT NULL DEFAULT '',
    sourcing varchar(600) NOT NULL DEFAULT '',
    reversal varchar(4000) NOT NULL DEFAULT '',
    private_notes varchar(4000) NOT NULL DEFAULT '',
    estimate_minor bigint CHECK (estimate_minor >= 0),
    commitment_minor bigint CHECK (commitment_minor >= 0),
    planning_currency varchar(10) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK ((estimate_minor IS NULL AND commitment_minor IS NULL) = (planning_currency = '')),
    CHECK ((status = 'completed') = (progress = 100))
);
CREATE INDEX garage_restoration_tasks_ordered ON garage_restoration_tasks(project_id, position, id);
CREATE INDEX garage_restoration_tasks_issue ON garage_restoration_tasks(issue_id);
CREATE INDEX garage_restoration_tasks_visit ON garage_restoration_tasks(visit_id);
CREATE INDEX garage_restoration_tasks_part ON garage_restoration_tasks(part_id);
CREATE INDEX garage_restoration_tasks_location ON garage_restoration_tasks(location_id);

CREATE TABLE garage_issue_evidences (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    observation_id uuid REFERENCES garage_observations(id) ON DELETE CASCADE,
    inspection_id uuid REFERENCES garage_inspections(id) ON DELETE CASCADE,
    task_id uuid REFERENCES garage_restoration_tasks(id) ON DELETE CASCADE,
    attachment_id uuid NOT NULL REFERENCES attachments(id) ON DELETE RESTRICT,
    kind varchar(12) NOT NULL CHECK (kind IN ('evidence', 'before', 'after')),
    CHECK (
        (CASE WHEN observation_id IS NULL THEN 0 ELSE 1 END) +
        (CASE WHEN inspection_id IS NULL THEN 0 ELSE 1 END) +
        (CASE WHEN task_id IS NULL THEN 0 ELSE 1 END) = 1
    ),
    UNIQUE (observation_id, attachment_id, kind),
    UNIQUE (inspection_id, attachment_id, kind),
    UNIQUE (task_id, attachment_id, kind)
);
CREATE INDEX garage_issue_evidences_attachment ON garage_issue_evidences(attachment_id);

CREATE TABLE garage_work_documents (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    issue_id uuid REFERENCES garage_issues(id) ON DELETE CASCADE,
    project_id uuid REFERENCES garage_restoration_projects(id) ON DELETE CASCADE,
    document_id uuid NOT NULL REFERENCES garage_documents(id) ON DELETE RESTRICT,
    CONSTRAINT garage_work_document_owner CHECK ((CASE WHEN issue_id IS NOT NULL THEN 1 ELSE 0 END) + (CASE WHEN project_id IS NOT NULL THEN 1 ELSE 0 END) = 1),
    UNIQUE (issue_id, document_id),
    UNIQUE (project_id, document_id)
);
CREATE INDEX garageworkdocument_document_id ON garage_work_documents(document_id);

ALTER TABLE garage_deadlines ADD COLUMN issue_followup_id uuid REFERENCES garage_issue_followups(id) ON DELETE CASCADE;
ALTER TABLE garage_deadlines DROP CONSTRAINT garage_deadline_source;
ALTER TABLE garage_deadlines ADD CONSTRAINT garage_deadline_source CHECK ((CASE WHEN appointment_id IS NOT NULL THEN 1 ELSE 0 END)
        + (CASE WHEN schedule_revision_id IS NOT NULL THEN 1 ELSE 0 END)
        + (CASE WHEN renewal_term_id IS NOT NULL THEN 1 ELSE 0 END)
        + (CASE WHEN coverage_term_id IS NOT NULL THEN 1 ELSE 0 END)
        + (CASE WHEN issue_followup_id IS NOT NULL THEN 1 ELSE 0 END) = 1);
CREATE INDEX garagedeadline_issue_followup_id ON garage_deadlines(issue_followup_id);

-- +goose Down
DELETE FROM garage_deadlines WHERE issue_followup_id IS NOT NULL;
DROP INDEX garagedeadline_issue_followup_id;
ALTER TABLE garage_deadlines DROP CONSTRAINT garage_deadline_source;
ALTER TABLE garage_deadlines DROP COLUMN issue_followup_id;
ALTER TABLE garage_deadlines ADD CONSTRAINT garage_deadline_source CHECK ((CASE WHEN appointment_id IS NOT NULL THEN 1 ELSE 0 END)
        + (CASE WHEN schedule_revision_id IS NOT NULL THEN 1 ELSE 0 END)
        + (CASE WHEN renewal_term_id IS NOT NULL THEN 1 ELSE 0 END)
        + (CASE WHEN coverage_term_id IS NOT NULL THEN 1 ELSE 0 END) = 1);

DROP TABLE garage_work_documents;
DROP TABLE garage_issue_evidences;
DROP TABLE garage_restoration_tasks;
DROP TABLE garage_restoration_projects;
DROP TABLE garage_issue_followups;
DROP TABLE garage_issue_visits;
DROP TABLE garage_observations;
DROP TABLE garage_issue_transitions;
DROP TABLE garage_issues;
DROP TABLE garage_inspections;
DROP TABLE garage_inspection_checklists;
