-- +goose Up
-- Earlier self-referential Ent edges also wrote the reverse pointer.
-- Only clear reciprocal links whose direction is established by the ledger
-- sequence or by the current and replaced observations.
UPDATE cable_stock_movements AS prior SET corrects_id = NULL
WHERE EXISTS (
    SELECT 1 FROM cable_stock_movements AS replacement
    WHERE replacement.id = prior.corrects_id AND replacement.corrects_id = prior.id
      AND replacement.group_id = prior.group_id
      AND replacement.sequence_no = prior.sequence_no + 1
      AND replacement.operation IN ('correction', 'reversal')
);

UPDATE cable_runs AS prior SET corrects_id = NULL
WHERE EXISTS (
    SELECT 1 FROM cable_runs AS replacement
    JOIN cable_evidences AS ev ON ev.run_id = replacement.id
    JOIN cable_assertions AS a ON a.evidence_id = ev.id
    JOIN cable_assertions AS old ON old.id = a.supersedes_id
    JOIN cable_evidences AS old_ev ON old_ev.id = old.evidence_id
    WHERE replacement.id = prior.corrects_id AND replacement.corrects_id = prior.id
      AND replacement.profile_id = prior.profile_id AND old_ev.run_id = prior.id
      AND a.is_current AND NOT old.is_current
);

UPDATE cable_assertions AS prior SET supersedes_id = NULL
WHERE NOT prior.is_current AND EXISTS (
    SELECT 1 FROM cable_assertions AS replacement
    WHERE replacement.id = prior.supersedes_id AND replacement.supersedes_id = prior.id
      AND replacement.profile_id = prior.profile_id AND replacement.is_current
);

-- +goose Down
-- The schema is unchanged. Do not recreate invalid cycles.
SELECT 1;
