-- +goose Up
-- The amended historical entity merge records only a child's explicit old
-- location FK when its parent and location belonged to the same group.
-- An already-upgraded database has no evidence; do not guess from ancestry.
CREATE TABLE IF NOT EXISTS _homebox_legacy_location_evidence (
    entity_id uuid PRIMARY KEY NOT NULL,
    parent_id uuid NOT NULL,
    location_id uuid NOT NULL,
    group_id uuid NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL
);

-- Preserve containment and any newer explicit location. Confirm the original
-- item identity/revision and the same-group non-location parent and location
-- still exist. Walk the proposed location edges as well as existing ones to
-- avoid adding a placement cycle if locations were moved later.
UPDATE entities AS e
SET entity_location_entities=ev.location_id
FROM _homebox_legacy_location_evidence ev
JOIN entities p ON p.id=ev.parent_id AND p.group_entities=ev.group_id
JOIN entity_types pt ON pt.id=p.entity_type_entities AND pt.group_entity_types=ev.group_id AND NOT pt.is_location
JOIN entities l ON l.id=ev.location_id AND l.group_entities=ev.group_id
JOIN entity_types lt ON lt.id=l.entity_type_entities AND lt.group_entity_types=ev.group_id AND lt.is_location
JOIN entity_types et ON et.group_entity_types=ev.group_id AND NOT et.is_location
WHERE e.id=ev.entity_id AND e.group_entities=ev.group_id AND e.entity_type_entities=et.id
  AND e.entity_children=ev.parent_id AND e.entity_location_entities IS NULL
  AND e.created_at=CASE
        WHEN typeof(ev.created_at)='text' AND ev.created_at GLOB '????-??-??T??:??:??*Z'
        THEN replace(substr(ev.created_at,1,length(ev.created_at)-1),'T',' ') || '+00:00'
        ELSE ev.created_at END
  AND e.updated_at=CASE
        WHEN typeof(ev.updated_at)='text' AND ev.updated_at GLOB '????-??-??T??:??:??*Z'
        THEN replace(substr(ev.updated_at,1,length(ev.updated_at)-1),'T',' ') || '+00:00'
        ELSE ev.updated_at END
  AND NOT EXISTS (
      WITH RECURSIVE ancestors(id,parent_id,location_id) AS (
          SELECT l.id,l.entity_children,l.entity_location_entities
          UNION
          SELECT n.id,n.entity_children,COALESCE(n.entity_location_entities,pending.location_id)
          FROM ancestors a JOIN entities n ON n.id=a.parent_id OR n.id=a.location_id
          LEFT JOIN _homebox_legacy_location_evidence pending ON pending.entity_id=n.id
              AND pending.parent_id=n.entity_children AND pending.group_id=n.group_entities
          WHERE n.group_entities=ev.group_id
      )
      SELECT 1 FROM ancestors WHERE id=e.id
  );

DROP TABLE _homebox_legacy_location_evidence;

-- +goose Down
-- There is no safe way to distinguish a recovered override from one edited
-- subsequently. Retain the recovered data on downgrade.
SELECT 1;
