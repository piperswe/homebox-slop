-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION hb_natural(name text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
AS $$
    SELECT CASE WHEN name !~ '[0-9]' THEN lower(name)
    ELSE (
        SELECT string_agg(d[1] || CASE WHEN d[2] || d[3] = '' THEN ''
          ELSE lpad(length(d[3])::text, 3, '0') || d[3] END, '' ORDER BY i)
        FROM regexp_matches(lower(name), '([^0-9]*)(0*)([0-9]*)', 'g')
        WITH ORDINALITY AS part(d, i)
    ) END
$$;
-- +goose StatementEnd
CREATE INDEX entities_group_natural_asc ON entities (group_entities, hb_natural(name), lower(name), id);
CREATE INDEX entities_group_natural_desc ON entities (group_entities, hb_natural(name) DESC, lower(name) DESC, id);

-- +goose Down
DROP INDEX entities_group_natural_desc;
DROP INDEX entities_group_natural_asc;
DROP FUNCTION hb_natural(text);
