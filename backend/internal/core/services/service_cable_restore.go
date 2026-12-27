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
		{"superseded assertion", `SELECT 1 FROM cable_assertions a JOIN cable_assertions b ON b.supersedes_id=a.id WHERE a.group_id=? AND a.is_current`},
		{"active link", `SELECT 1 FROM cable_links l JOIN cable_ports port ON l.port_id=port.id JOIN cable_endpoints ep ON l.endpoint_id=ep.id
 JOIN cable_profiles p ON ep.profile_id=p.id JOIN entities e ON e.id IN (port.entity_id,p.entity_id)
 WHERE l.group_id=? AND l.disconnected_at IS NULL AND (e.archived OR e.sold_date IS NOT NULL OR e.garage_disposition_kind<>'')`},
		{"compound assertion", `SELECT 1 FROM cable_assertions a LEFT JOIN cable_values v ON v.assertion_id=a.id WHERE a.group_id=?
 GROUP BY a.id,a.status,a.value_kind HAVING CASE
 WHEN a.status IN ('unknown','absent','not_applicable','unreadable','not_attempted','error') THEN count(v.id)<>0
 WHEN a.value_kind='mode' THEN count(v.id)<>1 OR count(v.width_px)<>1 OR count(v.height_px)<>1 OR count(v.refresh_mhz)<>1
 WHEN a.value_kind='range' THEN count(v.id)<>1 OR count(v.lower_bound)<>1 OR count(v.upper_bound)<>1 OR count(v.lower_inclusive)<>1 OR count(v.upper_inclusive)<>1
 WHEN a.value_kind='set' THEN count(v.id)=0 OR count(DISTINCT v.member_key)<>count(v.id)
 ELSE count(v.id)<>0 END`},
		{"stock", `SELECT 1 FROM (SELECT operation,sequence_no,delta_mm,remaining_mm,waste_mm,corrects_id,
 lag(remaining_mm) OVER (PARTITION BY spool_id ORDER BY sequence_no) AS prior_mm,
 lag(id) OVER (PARTITION BY spool_id ORDER BY sequence_no) AS prior_id,
 row_number() OVER (PARTITION BY spool_id ORDER BY sequence_no) AS expected
 FROM cable_stock_movements WHERE group_id=? AND spool_id IS NOT NULL) m WHERE
 sequence_no<>expected OR (operation='correction' AND (prior_id IS NULL OR corrects_id IS NULL OR corrects_id<>prior_id))
 OR (operation IN ('waste','restock') AND (prior_mm IS NULL OR delta_mm IS NULL OR remaining_mm IS NULL))
 OR (operation IN ('cut','reversal') AND (delta_mm IS NULL OR (prior_mm IS NULL AND remaining_mm IS NOT NULL) OR (prior_mm IS NOT NULL AND remaining_mm IS NULL)))
 OR (operation='reversal' AND delta_mm<=0)
 OR (operation='cut' AND delta_mm>=-waste_mm) OR (operation='waste' AND (waste_mm=0 OR delta_mm<>-waste_mm))
 OR (operation='restock' AND delta_mm<=0)
 OR (prior_mm IS NOT NULL AND remaining_mm IS NOT NULL AND (delta_mm IS NULL OR prior_mm+delta_mm<>remaining_mm))
 OR (operation NOT IN ('cut','reversal') AND (prior_mm IS NULL OR remaining_mm IS NULL) AND delta_mm IS NOT NULL)`},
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

// Older Ent self-edges wrote a reciprocal pointer on correction. An archive
// made before migration 23 never ran through its repair. Only remove a reverse
// edge when the same spool sequence or superseded observation proves direction.
// All other cycles still fail validation before the import commits.
func repairLegacyCableCorrections(ctx context.Context, tx *sql.Tx, driver string, gid uuid.UUID) error {
	for _, query := range []string{
		`UPDATE cable_stock_movements AS prior SET corrects_id=NULL
 WHERE prior.group_id=? AND EXISTS (
 SELECT 1 FROM cable_stock_movements replacement
 WHERE replacement.id=prior.corrects_id AND replacement.corrects_id=prior.id
 AND replacement.spool_id=prior.spool_id AND replacement.sequence_no=prior.sequence_no+1
 AND replacement.operation IN ('correction','reversal'))`,
		`UPDATE cable_runs AS prior SET corrects_id=NULL
 WHERE prior.group_id=? AND EXISTS (
 SELECT 1 FROM cable_runs replacement
 JOIN cable_evidences ev ON ev.run_id=replacement.id
 JOIN cable_assertions a ON a.evidence_id=ev.id
 JOIN cable_assertions old ON old.id=a.supersedes_id
 JOIN cable_evidences old_ev ON old_ev.id=old.evidence_id
 WHERE replacement.id=prior.corrects_id AND replacement.corrects_id=prior.id
 AND replacement.profile_id=prior.profile_id AND old_ev.run_id=prior.id
 AND a.is_current AND NOT old.is_current)`,
		`UPDATE cable_assertions AS prior SET supersedes_id=NULL
 WHERE prior.group_id=? AND NOT prior.is_current AND EXISTS (
 SELECT 1 FROM cable_assertions replacement
 WHERE replacement.id=prior.supersedes_id AND replacement.supersedes_id=prior.id
 AND replacement.profile_id=prior.profile_id AND replacement.is_current)`,
	} {
		if _, err := tx.ExecContext(ctx, rebindPlaceholders(query, driver), gid); err != nil {
			return fmt.Errorf("repair legacy cable history: %w", err)
		}
	}
	return nil
}
