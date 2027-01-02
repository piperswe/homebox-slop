-- +goose Up
-- Committed inventory revisions invalidate search snapshots across processes.
-- Keep UUID/revision tombstones after deletion so reusing a group ID cannot
-- revive an old in-memory snapshot. No inventory text is retained here.
CREATE TABLE search_revisions (group_id text PRIMARY KEY, revision bigint NOT NULL);
INSERT INTO search_revisions (group_id, revision) SELECT id, 0 FROM groups;

-- +goose StatementBegin
CREATE TRIGGER search_revision_groups_insert AFTER INSERT ON groups
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT NEW.id, 1 WHERE NEW.id IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_groups_update AFTER UPDATE ON groups
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT OLD.id, 1 WHERE OLD.id IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    INSERT INTO search_revisions (group_id, revision) SELECT NEW.id, 1 WHERE NEW.id IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_groups_delete AFTER DELETE ON groups
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT OLD.id, 1 WHERE OLD.id IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entities_insert AFTER INSERT ON entities
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT NEW.group_entities, 1 WHERE NEW.group_entities IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entities_update AFTER UPDATE ON entities
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT OLD.group_entities, 1 WHERE OLD.group_entities IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    INSERT INTO search_revisions (group_id, revision) SELECT NEW.group_entities, 1 WHERE NEW.group_entities IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entities_delete AFTER DELETE ON entities
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT OLD.group_entities, 1 WHERE OLD.group_entities IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entity_types_insert AFTER INSERT ON entity_types
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT NEW.group_entity_types, 1 WHERE NEW.group_entity_types IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entity_types_update AFTER UPDATE ON entity_types
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT OLD.group_entity_types, 1 WHERE OLD.group_entity_types IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    INSERT INTO search_revisions (group_id, revision) SELECT NEW.group_entity_types, 1 WHERE NEW.group_entity_types IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entity_types_delete AFTER DELETE ON entity_types
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT OLD.group_entity_types, 1 WHERE OLD.group_entity_types IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_tags_insert AFTER INSERT ON tags
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT NEW.group_tags, 1 WHERE NEW.group_tags IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_tags_update AFTER UPDATE ON tags
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT OLD.group_tags, 1 WHERE OLD.group_tags IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    INSERT INTO search_revisions (group_id, revision) SELECT NEW.group_tags, 1 WHERE NEW.group_tags IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_tags_delete AFTER DELETE ON tags
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT OLD.group_tags, 1 WHERE OLD.group_tags IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entity_fields_insert AFTER INSERT ON entity_fields
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=NEW.entity_fields), 1 WHERE (SELECT group_entities FROM entities WHERE id=NEW.entity_fields) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entity_fields_update AFTER UPDATE ON entity_fields
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=OLD.entity_fields), 1 WHERE (SELECT group_entities FROM entities WHERE id=OLD.entity_fields) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=NEW.entity_fields), 1 WHERE (SELECT group_entities FROM entities WHERE id=NEW.entity_fields) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_entity_fields_delete AFTER DELETE ON entity_fields
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=OLD.entity_fields), 1 WHERE (SELECT group_entities FROM entities WHERE id=OLD.entity_fields) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_tag_entities_insert AFTER INSERT ON tag_entities
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=NEW.entity_id), 1 WHERE (SELECT group_entities FROM entities WHERE id=NEW.entity_id) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_tag_entities_update AFTER UPDATE ON tag_entities
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=OLD.entity_id), 1 WHERE (SELECT group_entities FROM entities WHERE id=OLD.entity_id) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=NEW.entity_id), 1 WHERE (SELECT group_entities FROM entities WHERE id=NEW.entity_id) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_tag_entities_delete AFTER DELETE ON tag_entities
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=OLD.entity_id), 1 WHERE (SELECT group_entities FROM entities WHERE id=OLD.entity_id) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_attachments_insert AFTER INSERT ON attachments
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=NEW.entity_attachments), 1 WHERE (SELECT group_entities FROM entities WHERE id=NEW.entity_attachments) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_attachments_update AFTER UPDATE ON attachments
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=OLD.entity_attachments), 1 WHERE (SELECT group_entities FROM entities WHERE id=OLD.entity_attachments) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=NEW.entity_attachments), 1 WHERE (SELECT group_entities FROM entities WHERE id=NEW.entity_attachments) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER search_revision_attachments_delete AFTER DELETE ON attachments
BEGIN
    INSERT INTO search_revisions (group_id, revision) SELECT (SELECT group_entities FROM entities WHERE id=OLD.entity_attachments), 1 WHERE (SELECT group_entities FROM entities WHERE id=OLD.entity_attachments) IS NOT NULL
    ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER search_revision_attachments_insert;
DROP TRIGGER search_revision_attachments_update;
DROP TRIGGER search_revision_attachments_delete;
DROP TRIGGER search_revision_tag_entities_insert;
DROP TRIGGER search_revision_tag_entities_update;
DROP TRIGGER search_revision_tag_entities_delete;
DROP TRIGGER search_revision_entity_fields_insert;
DROP TRIGGER search_revision_entity_fields_update;
DROP TRIGGER search_revision_entity_fields_delete;
DROP TRIGGER search_revision_tags_insert;
DROP TRIGGER search_revision_tags_update;
DROP TRIGGER search_revision_tags_delete;
DROP TRIGGER search_revision_entity_types_insert;
DROP TRIGGER search_revision_entity_types_update;
DROP TRIGGER search_revision_entity_types_delete;
DROP TRIGGER search_revision_entities_insert;
DROP TRIGGER search_revision_entities_update;
DROP TRIGGER search_revision_entities_delete;
DROP TRIGGER search_revision_groups_insert;
DROP TRIGGER search_revision_groups_update;
DROP TRIGGER search_revision_groups_delete;
DROP TABLE search_revisions;
