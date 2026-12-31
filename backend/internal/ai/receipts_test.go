package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestReceiptBindings(t *testing.T) {
	for _, op := range []string{opChat, opResponses, opEmbed} {
		t.Run(op, func(t *testing.T) {
			ctx := t.Context()
			provider := &aitest.Provider{}
			rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
				if op != opEmbed {
					provider.ServeHTTP(w, r)
					return
				}
				var req struct{ Input []string }
				_ = json.NewDecoder(r.Body).Decode(&req)
				if len(req.Input) == 1 {
					_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[0,1]}]}`)
					return
				}
				_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[1,0]},{"index":1,"embedding":[0,1]}]}`)
			})
			scope := addScope(t, rt.db)
			d := testDraft()
			feature := FeatureReceiptsIndex
			if op != opEmbed {
				feature = FeatureReceipts
				d.Profiles[0] = Profile{ID: "p1", Name: "Reader", Connection: "one", Model: "private/reader", Operation: op, OutputMode: schemaMode, OutputLimit: 2000}
			}
			r, _ := requirement(feature)
			target := &rt.options.TestTargets[0]
			target.Source, target.Features, target.Data = sourceKeyless, []string{feature}, r.Data
			d.Assignments = map[string]Assignment{feature: {Mode: ModeAssigned, Profile: "p1", Data: r.Data}}
			v, err := rt.SaveDraft(ctx, scope, 0, d)
			require.NoError(t, err)
			if op != opEmbed {
				for _, bad := range []string{"{}", `{"code":"wrong"}`} {
					provider.Respond = func(int, []byte) aitest.Step { return aitest.Step{Text: bad, Input: 10, Output: 2} }
					e, err := rt.Probe(ctx, scope, v, feature, "p1", true)
					require.NoError(t, err)
					require.NotEqual(t, supportedStatus, e.Status)
				}
				provider.Respond = nil
			}
			e, err := rt.Probe(ctx, scope, v, feature, "p1", true)
			require.NoError(t, err)
			require.Equal(t, supportedStatus, e.Status)
			f := enrichFixture{rt: rt, scope: scope, version: v}
			plan := f.publish(t)
			require.Empty(t, plan.Rebuild)
			b, err := f.lookup(t, feature, "")
			require.NoError(t, err)
			require.Equal(t, op != opEmbed, b.Model().Vision)
			require.False(t, b.Allows(FeaturePhotos))
			for _, field := range r.Data {
				b.data = []string{field}
				require.False(t, b.validData())
			}
		})
	}
}

func TestStoredWarranty(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			const feature = FeatureEnrichWarranty
			f := newEnrichFixture(t, driver, func(_ *Target, d *Settings) {
				d.Assignments = map[string]Assignment{feature: {Mode: ModeAssigned, Profile: "fast", Data: []string{"name", classPurchaseDate, classPurchaseSeller}}}
			})
			f.probe(t, FeatureEnrichDefault, "fast")
			f.publish(t)
			rt, scope := f.rt, f.scope
			st, err := rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			require.Equal(t, []string{"name"}, st.Draft.Assignments[feature].Data)
			legacy := func(st State) {
				s := st.Active
				a := s.Assignments[feature]
				a.Data = []string{"name", classPurchaseDate, classPurchaseSeller}
				s.Assignments[feature] = a
				b, err := rt.binding(scope, s, st.ActiveRevision, feature, "fast")
				require.NoError(t, err)
				s.Approvals[feature+"/fast"] = b.FlowID()
				s.Spaces = map[string]Space{FeatureSearch: {Generation: 1}}
				raw, err := json.Marshal(s)
				require.NoError(t, err)
				_, err = rt.db.ExecContext(ctx, "UPDATE ai_revisions SET config=$1 WHERE group_id=$2 AND revision=$3", string(raw), scope.Group, st.ActiveRevision)
				require.NoError(t, err)
			}
			legacy(st)
			b, err := f.lookup(t, feature, "")
			require.NoError(t, err)
			require.Equal(t, []string{"name"}, b.OrderedData())
			rt.index = func(context.Context, *sql.Tx, uuid.UUID, Settings) error { return nil }
			st, err = rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			view, err := rt.Administration(ctx, scope)
			require.NoError(t, err)
			require.True(t, view.CanRebuild)
			require.NoError(t, rt.buildReady(ctx, rt.db, scope, st.Active, st.ActiveRevision, nil))
			_, err = rt.Command(ctx, scope, JobCommand{Version: st.Version, Action: "rebuild", Key: "rebuild-old"})
			require.NoError(t, err)
			pending, epoch, err := rt.claimBuild(ctx)
			require.NoError(t, err)
			require.NoError(t, rt.activateBuild(ctx, pending, epoch, JobProgress{}))
			for _, rollback := range []bool{true, false} {
				st, err = rt.Read(ctx, scope.Group)
				require.NoError(t, err)
				legacy(st)
				if !rollback {
					// Simulate an unsaved pre-upgrade edit as well as a stored revision.
					draft := st.Draft
					draft.Assignments[feature] = st.Active.Assignments[feature]
					raw, err := json.Marshal(draft)
					require.NoError(t, err)
					_, err = rt.db.ExecContext(ctx, "UPDATE ai_settings SET draft=$1 WHERE group_id=$2", string(raw), scope.Group)
					require.NoError(t, err)
				}
				plan, err := rt.Plan(ctx, scope, st.Version, rollback)
				require.NoError(t, err)
				require.Empty(t, plan.Blocked)
				require.Empty(t, plan.Changes)
				require.Len(t, plan.Flows, 1)
				require.False(t, plan.Flows[0].Changed)
				_, err = rt.Apply(ctx, scope, Approval{Version: st.Version, Digest: plan.Digest}, rollback)
				require.NoError(t, err)
			}
		})
	}
}

func TestFenceTransactions(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			f := newEnrichFixture(t, driver, nil).ready(t)
			snap, err := f.rt.Resolve(ctx, f.scope)
			require.NoError(t, err)
			client := ent.NewClient(ent.Driver(entsql.OpenDB(driver, f.rt.db)))
			check := func(want error) {
				tx, err := f.rt.db.BeginTx(ctx, nil)
				require.NoError(t, err)
				err = snap.Fence(ctx, SQLFenceTx{tx}, FeatureEnrichDefault)
				require.NoError(t, tx.Rollback())
				require.ErrorIs(t, err, want)
				etx, err := client.Tx(ctx)
				require.NoError(t, err)
				err = snap.Fence(ctx, ent.FenceTx{Tx: etx}, FeatureEnrichDefault)
				require.NoError(t, etx.Rollback())
				require.ErrorIs(t, err, want)
			}
			check(nil)
			_, err = f.rt.Disable(ctx, f.scope, f.version, "one")
			require.NoError(t, err)
			check(ErrPolicy)
			snap.Revision++
			check(ErrConflict)
		})
	}
}
