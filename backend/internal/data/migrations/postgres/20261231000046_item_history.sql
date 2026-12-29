-- +goose Up
CREATE TABLE item_histories (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT item_histories_groups_group REFERENCES "groups"(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL CONSTRAINT item_histories_entities_entity REFERENCES entities(id) ON DELETE CASCADE,
    change_set uuid NOT NULL,
    actor_kind varchar(16) NOT NULL,
    actor_origin varchar(16) NOT NULL DEFAULT 'system',
    -- No foreign key: archives carry no user IDs and a deleted user keeps its label.
    actor_user_id uuid,
    actor_label varchar(255) NOT NULL DEFAULT '',
    run_id uuid,
    attempt_id uuid,
    kind varchar(24) NOT NULL,
    field text NOT NULL DEFAULT '',
    old_value text NOT NULL DEFAULT 'null',
    new_value text NOT NULL DEFAULT 'null',
    ref_id uuid,
    ref_label text NOT NULL DEFAULT '',
    basis varchar(32) NOT NULL DEFAULT '',
    source text NOT NULL DEFAULT '',
    imported boolean NOT NULL DEFAULT false
);
CREATE INDEX item_history_entity ON item_histories (entity_id, created_at, id);
CREATE INDEX item_history_run ON item_histories (group_id, run_id);

-- +goose Down
DROP TABLE item_histories;
