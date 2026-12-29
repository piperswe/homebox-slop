-- +goose Up
-- Tag the live deployment indexes in place. Legacy writers continue to
-- maintain generation zero while managed generations are staged separately.
ALTER TABLE entity_embeddings ADD COLUMN generation bigint NOT NULL DEFAULT 0 CHECK (generation=0);
ALTER TABLE grounded_photo_vectors ADD COLUMN generation bigint NOT NULL DEFAULT 0 CHECK (generation=0);

CREATE TABLE IF NOT EXISTS ai_text_vectors (
    generation bigint NOT NULL,
    entity_id    uuid        NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    group_id     uuid        NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    provider     text        NOT NULL,
    model        text        NOT NULL,
    dimensions   integer     NOT NULL,
    content_hash text        NOT NULL,
    vector       bytea       NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(group_id,generation,entity_id)
);
CREATE INDEX IF NOT EXISTS idx_ai_text_vectors_group_id ON ai_text_vectors(group_id);


CREATE TABLE IF NOT EXISTS ai_photo_vectors (
    generation bigint NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    attachment_id uuid NOT NULL REFERENCES attachments(id) ON DELETE CASCADE,
    cache_key text NOT NULL,
    vector bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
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
CREATE FUNCTION ai_epoch_entities() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_entities);
    ELSIF TG_OP = 'INSERT' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (NEW.group_entities);
    ELSE
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_entities, NEW.group_entities);
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER ai_epoch_entities AFTER INSERT OR UPDATE OR DELETE ON entities
FOR EACH ROW EXECUTE FUNCTION ai_epoch_entities();

-- +goose StatementBegin
CREATE FUNCTION ai_epoch_entity_types() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_entity_types);
    ELSIF TG_OP = 'INSERT' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (NEW.group_entity_types);
    ELSE
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_entity_types, NEW.group_entity_types);
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER ai_epoch_entity_types AFTER INSERT OR UPDATE OR DELETE ON entity_types
FOR EACH ROW EXECUTE FUNCTION ai_epoch_entity_types();

-- +goose StatementBegin
CREATE FUNCTION ai_epoch_tags() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_tags);
    ELSIF TG_OP = 'INSERT' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (NEW.group_tags);
    ELSE
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN (OLD.group_tags, NEW.group_tags);
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER ai_epoch_tags AFTER INSERT OR UPDATE OR DELETE ON tags
FOR EACH ROW EXECUTE FUNCTION ai_epoch_tags();

-- +goose StatementBegin
CREATE FUNCTION ai_epoch_attachments() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_attachments));
    ELSIF TG_OP = 'INSERT' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=NEW.entity_attachments));
    ELSE
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_attachments), (SELECT group_entities FROM entities WHERE id=NEW.entity_attachments));
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER ai_epoch_attachments AFTER INSERT OR UPDATE OR DELETE ON attachments
FOR EACH ROW EXECUTE FUNCTION ai_epoch_attachments();

-- +goose StatementBegin
CREATE FUNCTION ai_epoch_entity_fields() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_fields));
    ELSIF TG_OP = 'INSERT' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=NEW.entity_fields));
    ELSE
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_fields), (SELECT group_entities FROM entities WHERE id=NEW.entity_fields));
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER ai_epoch_entity_fields AFTER INSERT OR UPDATE OR DELETE ON entity_fields
FOR EACH ROW EXECUTE FUNCTION ai_epoch_entity_fields();

-- +goose StatementBegin
CREATE FUNCTION ai_epoch_tag_entities() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_id));
    ELSIF TG_OP = 'INSERT' THEN
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=NEW.entity_id));
    ELSE
        UPDATE ai_settings SET mutation_epoch=mutation_epoch+1 WHERE pending_revision>0 AND group_id IN ((SELECT group_entities FROM entities WHERE id=OLD.entity_id), (SELECT group_entities FROM entities WHERE id=NEW.entity_id));
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER ai_epoch_tag_entities AFTER INSERT OR UPDATE OR DELETE ON tag_entities
FOR EACH ROW EXECUTE FUNCTION ai_epoch_tag_entities();

-- +goose Down
ALTER TABLE entity_embeddings DROP COLUMN generation;
ALTER TABLE grounded_photo_vectors DROP COLUMN generation;
DROP TRIGGER ai_epoch_entities ON entities;
DROP FUNCTION ai_epoch_entities();
DROP TRIGGER ai_epoch_entity_types ON entity_types;
DROP FUNCTION ai_epoch_entity_types();
DROP TRIGGER ai_epoch_tags ON tags;
DROP FUNCTION ai_epoch_tags();
DROP TRIGGER ai_epoch_attachments ON attachments;
DROP FUNCTION ai_epoch_attachments();
DROP TRIGGER ai_epoch_entity_fields ON entity_fields;
DROP FUNCTION ai_epoch_entity_fields();
DROP TRIGGER ai_epoch_tag_entities ON tag_entities;
DROP FUNCTION ai_epoch_tag_entities();
DROP TABLE ai_job_commands;
ALTER TABLE ai_settings DROP COLUMN mutation_epoch;
DROP TABLE ai_photo_vectors;
DROP TABLE ai_text_vectors;
