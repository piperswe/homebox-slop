package services

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestCatalogDraftPreservesFixedEarlyUsage(t *testing.T) {
	const severeRepeat = "severe_subsequent"
	const oldUnit = "mi"
	const newUnit = "km"
	const lead = "100"
	const convertedLead = "160.9344"
	const operationKey = "drivetrain.inspect"
	limit := func(variant, unit, amount string) catalog.Limit {
		return catalog.Limit{Variant: variant, Dimension: garage.Distance, Usage: []catalog.Value{{Amount: amount, Unit: unit}}}
	}
	mi := limit(catalogRepeat, oldUnit, "1000")
	km := limit(catalogRepeat, newUnit, "2000")
	severeMI := limit(severeRepeat, oldUnit, "800")
	severeKM := limit(severeRepeat, newUnit, "1600")
	cases := []struct {
		name                              string
		old, new                          []catalog.Limit
		baseline                          string
		updateOverride                    *repo.CatalogLimitOverride
		wantUnit, wantEarly, wantBaseline string
		wantReject                        bool
		wantError                         error
	}{
		{name: "fixed early usage", old: []catalog.Limit{mi}, new: []catalog.Limit{km}, baseline: "400", wantUnit: newUnit, wantEarly: convertedLead, wantBaseline: "643.7376"},
		{name: "fixed converted window exceeds new threshold", old: []catalog.Limit{mi}, new: []catalog.Limit{limit(catalogRepeat, newUnit, "100")}, wantReject: true, wantError: garage.ErrServiceInterval},
		{name: "fixed early usage all variants", old: []catalog.Limit{mi, severeMI}, new: []catalog.Limit{km, severeKM}, wantUnit: newUnit, wantEarly: convertedLead},
		{name: "fixed early mixed variant units reject", old: []catalog.Limit{mi, severeMI}, new: []catalog.Limit{km, severeMI}, wantReject: true},
		{name: "fixed final effective override unit", old: []catalog.Limit{mi}, new: []catalog.Limit{km}, updateOverride: &repo.CatalogLimitOverride{Amount: "1200", Unit: oldUnit}, wantUnit: oldUnit, wantEarly: lead},
		{name: "fixed explicit unit override", old: []catalog.Limit{mi}, new: []catalog.Limit{mi}, updateOverride: &repo.CatalogLimitOverride{Amount: "2000", Unit: newUnit}, wantUnit: newUnit, wantEarly: convertedLead},
	}
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		for _, tc := range cases {
			t.Run(dialect+"/"+tc.name, func(t *testing.T) {
				f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
				sc, item := usageFixture(t, f)
				_, err := f.client.Entity.UpdateOneID(item.ID).SetManufacturer("Draft Fixture Cycles").SetModelNumber("Synthetic Road").Save(repo.FixtureCtx(sc))
				require.NoError(t, err)
				_, err = f.svc.Garage.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "draft-profile", VehicleDescription: repo.VehicleDescription{Market: "US", ModelYear: new(2024)}}, usageTestNow)
				require.NoError(t, err)
				meter, err := f.svc.Garage.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: "draft-meter", MeterSettings: repo.MeterSettings{Name: "Fixture distance", Dimension: garage.Distance, DisplayUnit: oldUnit, Primary: true, Mode: garage.Counter, PriorKnown: true}}, usageTestNow)
				require.NoError(t, err)
				_, err = f.svc.Garage.RecordReading(sc, testCounterReading(item.ID, meter.ID, "2026-06-01", "500", oldUnit, "draft-reading"), usageTestNow)
				require.NoError(t, err)
				const key = "local.draft-window-fixture"
				index := func(revision int, limits []catalog.Limit) *catalog.Catalog {
					return loadTestCatalog(t, catalog.Bundle{Schema: 1, Version: map[int]string{1: "one", 2: "two"}[revision], Namespace: catalog.LocalNamespace, Identities: []catalog.Identity{}, Rules: []catalog.Rule{{Key: key, Revision: revision, Operation: operationKey, OperationRevision: 1, Effect: catalogInspectionEffect, Mode: string(garage.ServiceFixed), Applies: catalog.Scope{Kind: catalogBicycle, Make: "Draft Fixture Cycles", Model: "Synthetic Road", Market: "US", Years: []int{2024}}, Limits: limits, Sources: []catalog.FactSource{{Publisher: "Fixture shop", Document: "Synthetic catalog draft", Edition: "1", URL: testCatalogSourceURL, Locator: "Fixture interval"}}}}})
				}
				old := New(f.repos, WithScheduleCatalog(index(1, tc.old))).Garage
				updated := New(f.repos, WithScheduleCatalog(index(2, tc.new))).Garage
				match := repo.CatalogMatchInput{Duty: catalog.Normal}
				matches, err := old.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
				require.NoError(t, err)
				choices := make([]repo.CatalogLimitChoice, 0, len(tc.old))
				for _, source := range tc.old {
					choice := repo.CatalogLimitChoice{Variant: source.Variant, MeterID: &meter.ID, BaselineLifetime: tc.baseline}
					choices = append(choices, choice)
				}
				in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: matches.CatalogHash, NewPlanName: "Draft intervals", RequestKey: "draft-adopt", Selections: []repo.CatalogSelection{{Key: key, Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay}, BaselinePhase: garage.ServicePhaseInitial, Limits: choices}}}
				preview, err := old.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
				require.NoError(t, err)
				in.PreviewToken = preview.Token
				_, err = old.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
				require.NoError(t, err)
				read := func(g *GarageService) repo.ServiceScheduleSnapshot {
					t.Helper()
					snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
					require.NoError(t, err)
					require.Len(t, snapshot.Plans, 1)
					require.Len(t, snapshot.Plans[0].Rules, 1)
					return snapshot
				}
				before := read(old)
				plan := before.Plans[0]
				previous := plan.Rules[0]
				edit := repo.ScheduleRuleUpdate{ScheduleRuleDefinition: previous.ScheduleRuleDefinition, ExpectedRevision: previous.Revision, RequestKey: "draft-personal-edit"}
				edit.FixedEarlyUsage = lead
				_, err = old.SaveScheduleRule(sc, item.ID, plan.ID, previous.ID, edit, usageTestNow)
				require.NoError(t, err)
				before = read(old)
				plan = before.Plans[0]
				previous = plan.Rules[0]
				nextMatch, err := updated.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
				require.NoError(t, err)
				selection := repo.CatalogSelection{Key: key, RuleID: &previous.ID, ExpectedRevision: previous.Revision}
				if tc.updateOverride != nil {
					selection.Limits = []repo.CatalogLimitChoice{{Variant: catalogRepeat, Override: tc.updateOverride}}
				}
				in = repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: nextMatch.CatalogHash, PlanID: &plan.ID, ExpectedPlanRevision: plan.Revision, RequestKey: "draft-update", Selections: []repo.CatalogSelection{selection}}
				change, err := updated.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
				if tc.wantReject {
					expected := tc.wantError
					if expected == nil {
						expected = catalog.ErrInput
					}
					require.ErrorIs(t, err, expected)
					require.Equal(t, before, read(old))
					// A stale valid-format token must not permit the invalid
					// update to create a revision or alter existing evidence.
					in.PreviewToken = preview.Token
					_, err = updated.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
					if errors.Is(expected, catalog.ErrInput) {
						require.ErrorIs(t, err, expected)
					} else {
						require.Error(t, err)
					}
					require.Equal(t, before, read(old))
					return
				}
				require.NoError(t, err)
				require.Len(t, change.Changes, 1)
				verify := func(rule repo.ScheduleRuleView) {
					t.Helper()
					i := slices.IndexFunc(rule.Limits, func(l repo.ScheduleLimitSettings) bool { return l.Variant == catalogRepeat })
					require.GreaterOrEqual(t, i, 0)
					next := rule.Limits[i]
					require.Equal(t, tc.wantUnit, next.Unit)
					require.Equal(t, &meter.ID, next.MeterID)
					require.Equal(t, tc.wantEarly, rule.FixedEarlyUsage)
					require.Equal(t, tc.wantBaseline, next.BaselineTotal)
					require.Equal(t, 2, rule.CatalogSource.Rule.Revision)
				}
				verify(change.Changes[0].New)
				require.Equal(t, before, read(old))
				in.PreviewToken = change.Token
				_, err = updated.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
				require.NoError(t, err)
				after := read(updated)
				verify(after.Plans[0].Rules[0])
				require.Equal(t, previous.ID, after.Plans[0].Rules[0].ID)
				history, err := updated.ScheduleRuleRevisions(sc, item.ID, plan.ID, previous.ID, 0, 10)
				require.NoError(t, err)
				require.Len(t, history.Rules, 3)
				require.Equal(t, previous, history.Rules[1])
			})
		}
	}
}
