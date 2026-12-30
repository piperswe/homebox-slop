-- +goose Up
CREATE TABLE inbox_dismissals (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT inbox_dismissals_groups_group REFERENCES "groups"(id) ON DELETE CASCADE,
    dismissed_by uuid NOT NULL,
    entry_id varchar(96) NOT NULL
);
CREATE UNIQUE INDEX inbox_dismissals_member_entry ON inbox_dismissals (group_id, dismissed_by, entry_id);

-- +goose Down
DROP TABLE inbox_dismissals;
