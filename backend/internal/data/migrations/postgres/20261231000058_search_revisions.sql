-- +goose Up
-- Committed inventory revisions invalidate search snapshots across processes.
-- Keep UUID/revision tombstones after deletion so reusing a group ID cannot
-- revive an old in-memory snapshot. No inventory text is retained here.
CREATE TABLE search_revisions (group_id uuid PRIMARY KEY, revision bigint NOT NULL);
INSERT INTO search_revisions (group_id, revision) SELECT id, 0 FROM groups;

-- +goose StatementBegin
CREATE FUNCTION search_revision_groups() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (OLD.id)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (NEW.id)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSE
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (OLD.id), (NEW.id)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER search_revision_groups AFTER INSERT OR UPDATE OR DELETE ON groups
FOR EACH ROW EXECUTE FUNCTION search_revision_groups();

-- +goose StatementBegin
CREATE FUNCTION search_revision_entities() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (OLD.group_entities)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (NEW.group_entities)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSE
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (OLD.group_entities), (NEW.group_entities)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER search_revision_entities AFTER INSERT OR UPDATE OR DELETE ON entities
FOR EACH ROW EXECUTE FUNCTION search_revision_entities();

-- +goose StatementBegin
CREATE FUNCTION search_revision_entity_types() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (OLD.group_entity_types)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (NEW.group_entity_types)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSE
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (OLD.group_entity_types), (NEW.group_entity_types)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER search_revision_entity_types AFTER INSERT OR UPDATE OR DELETE ON entity_types
FOR EACH ROW EXECUTE FUNCTION search_revision_entity_types();

-- +goose StatementBegin
CREATE FUNCTION search_revision_tags() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (OLD.group_tags)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (NEW.group_tags)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSE
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES (OLD.group_tags), (NEW.group_tags)) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER search_revision_tags AFTER INSERT OR UPDATE OR DELETE ON tags
FOR EACH ROW EXECUTE FUNCTION search_revision_tags();

-- +goose StatementBegin
CREATE FUNCTION search_revision_entity_fields() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=OLD.entity_fields FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=NEW.entity_fields FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSE
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=OLD.entity_fields FOR SHARE)), ((SELECT group_entities FROM entities WHERE id=NEW.entity_fields FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER search_revision_entity_fields AFTER INSERT OR UPDATE OR DELETE ON entity_fields
FOR EACH ROW EXECUTE FUNCTION search_revision_entity_fields();

-- +goose StatementBegin
CREATE FUNCTION search_revision_tag_entities() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=OLD.entity_id FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=NEW.entity_id FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSE
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=OLD.entity_id FOR SHARE)), ((SELECT group_entities FROM entities WHERE id=NEW.entity_id FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER search_revision_tag_entities AFTER INSERT OR UPDATE OR DELETE ON tag_entities
FOR EACH ROW EXECUTE FUNCTION search_revision_tag_entities();

-- +goose StatementBegin
CREATE FUNCTION search_revision_attachments() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=OLD.entity_attachments FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=NEW.entity_attachments FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    ELSE
        INSERT INTO search_revisions (group_id, revision)
        SELECT DISTINCT gid, 1 FROM (VALUES ((SELECT group_entities FROM entities WHERE id=OLD.entity_attachments FOR SHARE)), ((SELECT group_entities FROM entities WHERE id=NEW.entity_attachments FOR SHARE))) AS owners(gid) WHERE gid IS NOT NULL ORDER BY gid
        ON CONFLICT (group_id) DO UPDATE SET revision=search_revisions.revision+1;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER search_revision_attachments AFTER INSERT OR UPDATE OR DELETE ON attachments
FOR EACH ROW EXECUTE FUNCTION search_revision_attachments();

-- Row locks in child-owner lookups serialize a field/edge write with moves
-- between collections. TRUNCATE has no OLD rows; invalidate all snapshots.
-- +goose StatementBegin
CREATE FUNCTION search_revision_truncate() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE search_revisions SET revision=revision+1;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER search_revision_groups_truncate AFTER TRUNCATE ON groups
FOR EACH STATEMENT EXECUTE FUNCTION search_revision_truncate();
CREATE TRIGGER search_revision_entities_truncate AFTER TRUNCATE ON entities
FOR EACH STATEMENT EXECUTE FUNCTION search_revision_truncate();
CREATE TRIGGER search_revision_entity_types_truncate AFTER TRUNCATE ON entity_types
FOR EACH STATEMENT EXECUTE FUNCTION search_revision_truncate();
CREATE TRIGGER search_revision_tags_truncate AFTER TRUNCATE ON tags
FOR EACH STATEMENT EXECUTE FUNCTION search_revision_truncate();
CREATE TRIGGER search_revision_entity_fields_truncate AFTER TRUNCATE ON entity_fields
FOR EACH STATEMENT EXECUTE FUNCTION search_revision_truncate();
CREATE TRIGGER search_revision_tag_entities_truncate AFTER TRUNCATE ON tag_entities
FOR EACH STATEMENT EXECUTE FUNCTION search_revision_truncate();
CREATE TRIGGER search_revision_attachments_truncate AFTER TRUNCATE ON attachments
FOR EACH STATEMENT EXECUTE FUNCTION search_revision_truncate();

-- +goose Down
DROP TRIGGER search_revision_groups_truncate ON groups;
DROP TRIGGER search_revision_entities_truncate ON entities;
DROP TRIGGER search_revision_entity_types_truncate ON entity_types;
DROP TRIGGER search_revision_tags_truncate ON tags;
DROP TRIGGER search_revision_entity_fields_truncate ON entity_fields;
DROP TRIGGER search_revision_tag_entities_truncate ON tag_entities;
DROP TRIGGER search_revision_attachments_truncate ON attachments;
DROP FUNCTION search_revision_truncate();

DROP TRIGGER search_revision_attachments ON attachments;
DROP FUNCTION search_revision_attachments();
DROP TRIGGER search_revision_tag_entities ON tag_entities;
DROP FUNCTION search_revision_tag_entities();
DROP TRIGGER search_revision_entity_fields ON entity_fields;
DROP FUNCTION search_revision_entity_fields();
DROP TRIGGER search_revision_tags ON tags;
DROP FUNCTION search_revision_tags();
DROP TRIGGER search_revision_entity_types ON entity_types;
DROP FUNCTION search_revision_entity_types();
DROP TRIGGER search_revision_entities ON entities;
DROP FUNCTION search_revision_entities();
DROP TRIGGER search_revision_groups ON groups;
DROP FUNCTION search_revision_groups();
DROP TABLE search_revisions;
