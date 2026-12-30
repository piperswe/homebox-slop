package stages

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func verify() enrich.Definition {
	return enrich.Definition{Stage: spec.StageVerify, Run: runVerify}
}

// Read history and the item under one lock. Finalize builds the persisted
// outcome after this verdict is recorded, including blocked and off stages.
func runVerify(ctx context.Context, rc *enrich.RunContext) (enrich.Result, error) {
	var result enrich.Result
	err := rc.Repos.Enrich.Apply(ctx, rc.GroupID, rc.RunID, rc.Token, func(tx *repo.EnrichWrite) error {
		if rc.DryRun {
			run, err := tx.Run()
			if err != nil {
				return err
			}
			return simulatedVerdict(run, &result)
		}
		item, err := tx.Item()
		if err != nil {
			return err
		}
		rows, err := tx.History()
		if err != nil {
			return err
		}
		count, err := tx.OpenQuestionCount()
		if err != nil {
			return err
		}
		result, err = readBack(item, rows, tx.NewestChange, count)
		return err
	})
	if err != nil {
		return enrich.Result{}, err
	}
	if rc.Guard.Check(result.Reason) != nil {
		result.Reason = "The saved field could not be verified"
	}
	return result, nil
}

func simulatedVerdict(run repo.EnrichRun, result *enrich.Result) error {
	stages := make([]spec.StageResult, 0, len(run.Stages))
	for _, row := range run.Stages {
		s := spec.StageResult{Stage: spec.Stage(row.Stage), State: spec.State(row.State), Reason: row.Reason, Level: row.Level}
		if len(row.Decision) > 0 {
			if err := json.Unmarshal(row.Decision, &s.Decision); err != nil {
				return err
			}
		}
		stages = append(stages, s)
	}
	*result = verdict(spec.BuildOutcome(stages).Questions)
	return nil
}

func verdict(count int) enrich.Result {
	return enrich.Result{State: spec.StateVerified, Notes: map[string]string{"openQuestions": strconv.Itoa(count)}}
}

type newestChange func(string, uuid.UUID) (repo.ItemChange, bool, error)

func readBack(item repo.EntityOut, rows []repo.ItemChange, newest newestChange, count int) (enrich.Result, error) {
	type key struct {
		field string
		ref   uuid.UUID
	}
	seen := map[key]bool{}
	result := verdict(count)
	for i := len(rows) - 1; i >= 0; i-- {
		h := rows[i]
		if h.Imported || h.Actor.Kind != repo.ActorEnrichment {
			continue
		}
		k := key{field: repo.ChangeField(h.Kind, h.Field)}
		if h.RefID != nil {
			k.ref = *h.RefID
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		if enrich.MatchesHistory(item, h) {
			continue
		}
		latest, ok, err := newest(k.field, k.ref)
		if err != nil {
			return enrich.Result{}, err
		}
		if ok && latest.ID != h.ID && !latest.Imported && (latest.Actor.Kind == repo.ActorUser || latest.Actor.Kind == repo.ActorAPIKey) {
			continue
		}
		result.State = spec.StateRetry
		result.Reason = "Read-back mismatch for " + k.field
		return result, nil
	}
	return result, nil
}
