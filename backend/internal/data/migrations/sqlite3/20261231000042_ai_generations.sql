-- +goose Up
-- Tag the live deployment indexes in place. Legacy writers continue to
-- maintain generation zero while managed generations are staged separately.
ALTER TABLE entity_embeddings ADD COLUMN generation bigint NOT NULL DEFAULT 0 CHECK (generation=0);
ALTER TABLE grounded_photo_vectors ADD COLUMN generation bigint NOT NULL DEFAULT 0 CHECK (generation=0);

CREATE TABLE IF NOT EXISTS ai_text_vectors (
    generation bigint NOT NULL,
    entity_id    text     NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    group_id     text     NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    provider     text     NOT NULL,
    model        text     NOT NULL,
    dimensions   integer  NOT NULL,
    content_hash text     NOT NULL,
    vector       blob     NOT NULL,
    updated_at   datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY(group_id,generation,entity_id)
);
CREATE INDEX IF NOT EXISTS idx_ai_text_vectors_group_id ON ai_text_vectors(group_id);


CREATE TABLE IF NOT EXISTS ai_photo_vectors (
    generation bigint NOT NULL,
    group_id text NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id text NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    attachment_id text NOT NULL REFERENCES attachments(id) ON DELETE CASCADE,
    cache_key text NOT NULL,
    vector blob NOT NULL,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (group_id, generation, cache_key)
);
CREATE INDEX IF NOT EXISTS idx_ai_photo_vectors_group_date ON ai_photo_vectors(group_id, generation, updated_at);

ALTER TABLE ai_settings ADD COLUMN mutation_epoch bigint NOT NULL DEFAULT 0;
CREATE TABLE ai_job_commands (
    group_id uuid NOT NULL REFERENCES ai_settings(group_id) ON DELETE CASCADE,
    request_key text NOT NULL,
    command text NOT NULL,
    version bigint NOT NULL,
    PRIMARY KEY(group_id,request_key)
);

-- Every mutation affecting a pending generation advances its fence in the
-- writer's transaction, even when the writer runs on a different replica.

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entities_insert AFTER INSERT ON entities
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (NEW.group_entities);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entities_update AFTER UPDATE ON entities
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_entities, NEW.group_entities);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entities_delete AFTER DELETE ON entities
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_entities);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entity_types_insert AFTER INSERT ON entity_types
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (NEW.group_entity_types);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entity_types_update AFTER UPDATE ON entity_types
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_entity_types, NEW.group_entity_types);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entity_types_delete AFTER DELETE ON entity_types
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_entity_types);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_tags_insert AFTER INSERT ON tags
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (NEW.group_tags);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_tags_update AFTER UPDATE ON tags
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_tags, NEW.group_tags);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_tags_delete AFTER DELETE ON tags
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_tags);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_attachments_insert AFTER INSERT ON attachments
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=NEW.entity_attachments));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_attachments_update AFTER UPDATE ON attachments
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_attachments), (SELECT group_entities FROM entities WHERE id=NEW.entity_attachments));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_attachments_delete AFTER DELETE ON attachments
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_attachments));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entity_fields_insert AFTER INSERT ON entity_fields
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=NEW.entity_fields));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entity_fields_update AFTER UPDATE ON entity_fields
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_fields), (SELECT group_entities FROM entities WHERE id=NEW.entity_fields));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_entity_fields_delete AFTER DELETE ON entity_fields
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_fields));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_tag_entities_insert AFTER INSERT ON tag_entities
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=NEW.entity_id));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_tag_entities_update AFTER UPDATE ON tag_entities
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_id), (SELECT group_entities FROM entities WHERE id=NEW.entity_id));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER ai_epoch_tag_entities_delete AFTER DELETE ON tag_entities
BEGIN
    UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_id));
END;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE entity_embeddings DROP COLUMN generation;
ALTER TABLE grounded_photo_vectors DROP COLUMN generation;
DROP TRIGGER ai_epoch_entities_insert;
DROP TRIGGER ai_epoch_entities_update;
DROP TRIGGER ai_epoch_entities_delete;
DROP TRIGGER ai_epoch_entity_types_insert;
DROP TRIGGER ai_epoch_entity_types_update;
DROP TRIGGER ai_epoch_entity_types_delete;
DROP TRIGGER ai_epoch_tags_insert;
DROP TRIGGER ai_epoch_tags_update;
DROP TRIGGER ai_epoch_tags_delete;
DROP TRIGGER ai_epoch_attachments_insert;
DROP TRIGGER ai_epoch_attachments_update;
DROP TRIGGER ai_epoch_attachments_delete;
DROP TRIGGER ai_epoch_entity_fields_insert;
DROP TRIGGER ai_epoch_entity_fields_update;
DROP TRIGGER ai_epoch_entity_fields_delete;
DROP TRIGGER ai_epoch_tag_entities_insert;
DROP TRIGGER ai_epoch_tag_entities_update;
DROP TRIGGER ai_epoch_tag_entities_delete;
DROP TABLE ai_job_commands;
ALTER TABLE ai_settings DROP COLUMN mutation_epoch;
DROP TABLE ai_photo_vectors;
DROP TABLE ai_text_vectors;
