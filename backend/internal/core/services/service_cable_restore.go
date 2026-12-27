package services

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
)

// The archive remapper verifies table membership. These checks also enforce
// relationships between rows that belong to the same collection.
func validateRestoredCables(ctx context.Context, tx *sql.Tx, driver string, gid uuid.UUID) error {
	checks := []struct{ label, query string }{
		{"profile", `SELECT 1 FROM cable_profiles p JOIN entities e ON p.entity_id=e.id
 LEFT JOIN entity_types t ON e.entity_type_entities=t.id
 WHERE p.group_id=? AND (e.group_entities<>p.group_id OR e.quantity<>1 OR t.is_location
 OR EXISTS (SELECT 1 FROM vehicle_profiles v WHERE v.entity_id=e.id)
 OR (e.asset_id<>0 AND EXISTS (SELECT 1 FROM entities other WHERE other.group_entities=p.group_id AND other.id<>e.id AND other.asset_id=e.asset_id)))`},
		{"path", `SELECT 1 FROM cable_paths p JOIN cable_endpoints a ON p.from_id=a.id JOIN cable_endpoints b ON p.to_id=b.id
 LEFT JOIN cable_configurations c ON p.configuration_id=c.id
 WHERE p.group_id=? AND (a.profile_id<>p.profile_id OR b.profile_id<>p.profile_id OR c.profile_id<>p.profile_id)`},
		{"tip", `SELECT 1 FROM cable_tips t JOIN cable_configurations c ON t.configuration_id=c.id JOIN cable_endpoints e ON t.interface_id=e.id WHERE t.group_id=? AND c.profile_id<>e.profile_id`},
		{"link", `SELECT 1 FROM cable_links l JOIN cable_endpoints e ON l.endpoint_id=e.id JOIN cable_configurations c ON l.configuration_id=c.id WHERE l.group_id=? AND c.profile_id<>e.profile_id`},
		{"run", `SELECT 1 FROM cable_runs r JOIN cable_runs old ON r.corrects_id=old.id WHERE r.group_id=? AND r.profile_id<>old.profile_id`},
		{"evidence", `SELECT 1 FROM cable_evidences e JOIN cable_runs r ON e.run_id=r.id WHERE e.group_id=? AND r.profile_id<>e.profile_id`},
		{"assertion", `SELECT 1 FROM cable_assertions a JOIN cable_evidences e ON a.evidence_id=e.id
 LEFT JOIN cable_paths p ON a.path_id=p.id LEFT JOIN cable_endpoints x ON a.endpoint_id=x.id
 LEFT JOIN cable_configurations c ON a.configuration_id=c.id LEFT JOIN cable_channels h ON a.channel_id=h.id
 LEFT JOIN cable_assertions old ON a.supersedes_id=old.id
 WHERE a.group_id=? AND (a.profile_id<>e.profile_id OR p.profile_id<>a.profile_id OR x.profile_id<>a.profile_id
 OR c.profile_id<>a.profile_id OR (p.configuration_id IS NOT NULL AND (c.id IS NULL OR p.configuration_id<>c.id))
 OR (h.id IS NOT NULL AND (p.id IS NULL OR h.path_id<>p.id)) OR old.profile_id<>a.profile_id OR old.property_key<>a.property_key)`},
		{"stock", `SELECT 1 FROM (SELECT operation,delta_mm,remaining_mm,lag(remaining_mm) OVER (PARTITION BY spool_id ORDER BY occurred_at,id) AS prior_mm
 FROM cable_stock_movements WHERE group_id=? AND spool_id IS NOT NULL) m WHERE operation='cut' AND (prior_mm IS NULL OR delta_mm IS NULL OR delta_mm>=0 OR remaining_mm IS NULL OR prior_mm+delta_mm<>remaining_mm)`},
	}
	for _, check := range checks {
		var invalid bool
		if err := tx.QueryRowContext(ctx, rebindPlaceholders("SELECT EXISTS ("+check.query+")", driver), gid).Scan(&invalid); err != nil {
			return err
		}
		if invalid {
			return fmt.Errorf("invalid cable %s", check.label)
		}
	}
	for _, q := range []string{
		"SELECT id,corrects_id FROM cable_runs WHERE group_id=? AND corrects_id IS NOT NULL",
		"SELECT id,supersedes_id FROM cable_assertions WHERE group_id=? AND supersedes_id IS NOT NULL",
		"SELECT id,corrects_id FROM cable_stock_movements WHERE group_id=? AND corrects_id IS NOT NULL",
	} {
		if err := checkCableCorrections(ctx, tx, rebindPlaceholders(q, driver), gid); err != nil {
			return err
		}
	}
	return nil
}

func checkCableCorrections(ctx context.Context, tx *sql.Tx, q string, gid uuid.UUID) error {
	rows, err := tx.QueryContext(ctx, q, gid)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	parent := map[uuid.UUID]uuid.UUID{}
	for rows.Next() {
		var id, prev uuid.UUID
		if err := rows.Scan(&id, &prev); err != nil {
			return err
		}
		parent[id] = prev
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// Remove each traversed edge once, so long histories stay linear.
	for start := range parent {
		seen := map[uuid.UUID]bool{}
		for id := start; ; {
			if seen[id] {
				return fmt.Errorf("cyclic cable correction")
			}
			prev, ok := parent[id]
			if !ok {
				break
			}
			seen[id] = true
			delete(parent, id)
			id = prev
		}
	}
	return nil
}
