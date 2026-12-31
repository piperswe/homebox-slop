package enrich

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

type writerFixture struct {
	*testing.T
	context.Context
	*Writer
	*RunContext
	db         *ent.Client
	uid, photo uuid.UUID
	def        Definition
	in         Inputs
}

func writerDB(t *testing.T, pg bool) *ent.Client {
	t.Helper()
	if !pg {
		db, err := ent.Open("sqlite3", "file:"+uuid.NewString()+"?mode=memory&cache=shared&_fk=1&_time_format=sqlite")
		require.NoError(t, err)
		return db
	}
	dsn := os.Getenv("TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_URL unset")
	}
	admin, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close() })
	name := "writer_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.ExecContext(t.Context(), "CREATE DATABASE "+name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.ExecContext(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		require.NoError(t, err)
	})
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + name
	db, err := sql.Open("pgx", u.String())
	require.NoError(t, err)
	return ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}

func writerTest(t *testing.T, stage Stage, dry bool, fn func(*writerFixture)) {
	t.Helper()
	for _, driver := range []string{"sqlite3", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			db := writerDB(t, driver == "postgres")
			t.Cleanup(func() { _ = db.Close() })
			ctx := t.Context()
			require.NoError(t, db.Schema.Create(ctx))
			bus := eventbus.New()
			go func() { _ = bus.Run(ctx) }()
			r := repo.New(db, bus, config.Storage{PrefixPath: "/", ConnString: "file://" + t.TempDir()}, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
			g, err := r.Groups.GroupCreate(ctx, "Workshop", uuid.Nil)
			require.NoError(t, err)
			u, err := r.Users.Create(ctx, repo.UserCreate{Name: "Mira", Email: "mira@example.test", DefaultGroupID: g.ID, Password: new("fictional-password")})
			require.NoError(t, err)
			shelf, err := r.EntityTypes.GetDefault(ctx, g.ID, true)
			require.NoError(t, err)
			typ, err := r.EntityTypes.GetDefault(ctx, g.ID, false)
			require.NoError(t, err)
			parent, err := r.Entities.Create(repo.WithoutHistory(ctx), g.ID, repo.EntityCreate{Name: "Shelf", EntityTypeID: shelf.ID})
			require.NoError(t, err)
			item, err := r.Entities.Create(repo.WithoutHistory(ctx), g.ID, repo.EntityCreate{Name: "Camera", ParentID: parent.ID, EntityTypeID: typ.ID})
			require.NoError(t, err)
			b, err := r.Enrich.CreateBatch(ctx, g.ID, repo.EnrichInitiator{UserID: u.ID, CredentialKind: "session"}, repo.EnrichBatchCreate{ItemIDs: []uuid.UUID{item.ID}, DryRun: dry})
			require.NoError(t, err)
			claim, ok, err := r.Enrich.ClaimRun(ctx, time.Now(), time.Minute)
			require.NoError(t, err)
			require.True(t, ok)
			aid, err := r.Enrich.StartAttempt(ctx, g.ID, claim.Run.ID, claim.Token, string(stage), "demo", false, time.Now())
			require.NoError(t, err)
			rc := &RunContext{Repos: r, RunID: claim.Run.ID, GroupID: g.ID, EntityID: item.ID, BatchID: b.ID, Token: claim.Token, AttemptID: aid, Retrieved: &Retrieved{}, DryRun: dry}
			f := &writerFixture{T: t, Context: ctx, Writer: NewWriter(r), RunContext: rc, db: db, uid: u.ID, photo: uuid.New(), def: Definition{Stage: stage, Owns: []string{brandField, modelField, serial, barcode}}}
			if stage == StageRecord {
				f.def.Owns = []string{"name", "tags", "custom:*", aiText}
			}
			rc.Retrieved.AddImage(f.photo)
			f.snapshot()
			fn(f)
		})
	}
}

func (f *writerFixture) item() repo.EntityOut {
	x, err := f.Repos.Entities.GetOneByGroup(f.Context, f.GroupID, f.EntityID)
	require.NoError(f.T, err)
	return x
}

func (f *writerFixture) snapshot() {
	x := f.item()
	f.in = Inputs{Revision: x.UpdatedAt, Values: map[string]json.RawMessage{"name": wj(x.Name), descriptionField: wj(x.Description), brandField: wj(x.Manufacturer), modelField: wj(x.ModelNumber), serial: wj(x.SerialNumber), barcode: wj(x.ProductBarcode), aiText: wj(x.AIDescription), "tags": wj(map[string]string{})}}
	for _, v := range x.Fields {
		f.in.Values["custom:"+v.ID.String()] = wj(projectedField{v.ID, v.Name, v.Type, v.PrintableValue()})
	}
}

func (f *writerFixture) edit(fn func(*repo.EntityUpdate)) {
	d, err := f.item().AsUpdate()
	require.NoError(f.T, err)
	fn(&d)
	_, err = f.Repos.Entities.UpdateByGroup(repo.WithActor(f.Context, repo.Actor{Kind: repo.ActorUser, UserID: f.uid}), f.GroupID, d)
	require.NoError(f.T, err)
}

func wj(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func (f *writerFixture) change(key, value string) Change {
	return Change{Field: key, Value: wj(value), Basis: "observed", Source: Evidence{Kind: heldItem, AttachmentID: &f.photo}}
}

func (f *writerFixture) apply(c ...Change) Decision {
	return f.result(Result{State: StateVerified, Changes: c})
}

func (f *writerFixture) result(res Result) Decision {
	d, err := f.Apply(f.Context, f.RunContext, f.def, f.in, res)
	require.NoError(f.T, err)
	return d
}

func (f *writerFixture) questions() []repo.EnrichQuestion {
	qs, err := f.Repos.Enrich.Questions(f.Context, f.GroupID, repo.EnrichQuestionFilter{State: "open"})
	require.NoError(f.T, err)
	return qs
}

func (f *writerFixture) history() []repo.ItemChange {
	h, err := f.Repos.ItemHistory.ByRun(f.Context, f.GroupID, f.RunID)
	require.NoError(f.T, err)
	return h
}

func (f *writerFixture) undo() UndoReport {
	r, err := f.Undo(f.Context, f.GroupID, f.uid, f.RunID)
	require.NoError(f.T, err)
	return r
}

func (f *writerFixture) brand(s string) {
	f.edit(func(x *repo.EntityUpdate) { x.Manufacturer = s })
	f.snapshot()
}

func TestWriter_FillsEmptyField(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		require.Len(f.T, f.apply(f.change(brandField, "Luma")).Applied, 1)
		require.Equal(f.T, "Luma", f.item().Manufacturer)
		h := f.history()
		require.Len(f.T, h, 1)
		require.Equal(f.T, repo.ActorEnrichment, h[0].Actor.Kind)
		require.Equal(f.T, f.AttemptID, h[0].Actor.AttemptID)
		require.Equal(f.T, "observed", h[0].Basis)
		require.Contains(f.T, string(h[0].Source), f.photo.String())
	})
}

func TestWriter_NonEmptyBecomesQuestion(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.brand("Lumma")
		require.Len(f.T, f.apply(f.change(brandField, "Luma")).Asked, 1)
		q := f.questions()[0]
		require.JSONEq(f.T, `"Lumma"`, string(q.Current))
		require.JSONEq(f.T, `"Luma"`, string(q.Proposed))
		require.Contains(f.T, string(q.Evidence), f.photo.String())
		require.Equal(f.T, "Lumma", f.item().Manufacturer)
	})
}

func TestWriter_ReplacesItsOwnEarlierValue(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.apply(f.change(brandField, "Luma"))
		f.snapshot()
		require.Len(f.T, f.apply(f.change(brandField, "Lumi")).Applied, 1)
		require.Equal(f.T, "Lumi", f.item().Manufacturer)
		require.Len(f.T, f.undo().Restored, 1)
		require.Empty(f.T, f.item().Manufacturer)
		require.Empty(f.T, f.undo().Restored)
		require.Len(f.T, f.history(), 3)
	})
}

func TestWriter_UserEditAfterEnrichmentBecomesQuestion(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.apply(f.change(brandField, "Luma"))
		f.brand("Other")
		require.Len(f.T, f.apply(f.change(brandField, "Lumi")).Asked, 1)
		require.Len(f.T, f.undo().Skipped, 1)
		require.Equal(f.T, "Other", f.item().Manufacturer)
	})
}

func TestWriter_RenameAlwaysQuestion(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		c := f.change("name", "Luma Camera")
		c.Source = Evidence{Kind: heldItem, Field: "name"}
		c.Basis = "inferred"
		require.Len(f.T, f.apply(c).Asked, 1)
		q := f.questions()[0]
		require.Equal(f.T, "rename:name", q.Key)
		require.Equal(f.T, "Camera", f.item().Name)
	})
}

// A suggested tag name longer than a tag can hold is refused on its own; the
// stage's other changes still apply. A long but valid one is still asked.
func TestWriter_RejectsTagSuggestionOverLimit(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		c := f.change(aiText, "A reading lamp")
		d := f.result(Result{State: StateVerified, Changes: []Change{c}, Asks: []Ask{
			{Kind: spec.QuestionNewTag, Subject: strings.Repeat("a", 256), Evidence: []Evidence{c.Source}},
			{Kind: spec.QuestionNewTag, Subject: strings.Repeat("a", 255), Evidence: []Evidence{c.Source}},
		}})
		require.Len(f.T, d.Rejected, 1)
		require.Len(f.T, d.Asked, 1)
		require.Equal(f.T, "A reading lamp", f.item().AIDescription)
	})
}

func TestWriter_ExistingTagsApplyNewTagAsks(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		id := f.db.Tag.Create().SetName("Optics").SetGroupID(f.GroupID).SaveX(f.Context).ID
		c := f.change("tags", id.String())
		c.Ref = id
		d := f.result(Result{State: StateVerified, Changes: []Change{c, f.change("tags", uuid.NewString())}, Asks: []Ask{{Kind: spec.QuestionNewTag, Subject: "Travel", Evidence: []Evidence{c.Source}}}})
		require.Len(f.T, d.Applied, 1)
		require.Len(f.T, d.Rejected, 1)
		require.Len(f.T, d.Asked, 1)
		require.Len(f.T, f.item().Tags, 1)
		_, err := f.Answer(f.Context, f.GroupID, f.uid, f.questions()[0].ID, repo.AnswerInput{Choice: "create"})
		require.NoError(f.T, err)
		require.Len(f.T, f.item().Tags, 2)
		f.undo()
		require.Len(f.T, f.item().Tags, 1)
	})
}

// Two items can each ask to create the same missing tag before either is
// answered. The second approval joins the tag the first one created.
func TestWriter_ApprovedTagSuggestionReusesExistingTag(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		ask := Ask{Kind: spec.QuestionNewTag, Subject: "Travel", Evidence: []Evidence{f.change("tags", "x").Source}}
		require.Len(f.T, f.result(Result{State: StateVerified, Asks: []Ask{ask}}).Asked, 1)
		other := f.db.Tag.Create().SetName("travel").SetGroupID(f.GroupID).SaveX(f.Context).ID
		_, err := f.Answer(f.Context, f.GroupID, f.uid, f.questions()[0].ID, repo.AnswerInput{Choice: "create"})
		require.NoError(f.T, err)
		tags := f.item().Tags
		require.Len(f.T, tags, 1)
		require.Equal(f.T, other, tags[0].ID)
		require.Equal(f.T, 1, f.db.Tag.Query().CountX(f.Context))
	})
}

func TestWriter_RejectsUnownedRetiredAndUnsourced(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.Settings.RetiredFields = []string{modelField}
		c := f.change(brandField, "Luma")
		c.Source = Evidence{}
		d := f.apply(f.change("name", "New"), f.change(modelField, "X"), c)
		require.Len(f.T, d.Rejected, 3)
		require.Empty(f.T, f.history())
		require.Empty(f.T, f.questions())
	})
}

func TestWriter_RejectsURLNotRetrieved(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		c := f.change(brandField, "Luma")
		c.Basis = brandField
		c.Source = Evidence{Kind: "retrieved", URL: "https://example.test/spec"}
		f.Retrieved.Attempted(c.Source.URL)
		require.Len(f.T, f.apply(c).Rejected, 1)
		f.Retrieved.Fetched(c.Source.URL)
		require.Len(f.T, f.apply(c).Applied, 1)
	})
}

func TestWriter_RejectsBadBarcodeKeepsLeadingZeros(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		require.Len(f.T, f.apply(f.change(barcode, "1234")).Rejected, 1)
		f.apply(f.change(barcode, "0123 4567 8905"))
		require.Equal(f.T, "012345678905", f.item().ProductBarcode)
	})
}

func TestWriter_StaleFieldBecomesQuestion(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		f.edit(func(x *repo.EntityUpdate) { x.Name = "Edited" })
		require.Len(f.T, f.apply(f.change("name", "New")).Asked, 1)
		require.JSONEq(f.T, `"Edited"`, string(f.questions()[0].Current))
	})
}

func TestWriter_StaleInputRerunsOnce(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		for _, s := range []string{"first", "second"} {
			f.edit(func(x *repo.EntityUpdate) { x.Description = s })
			_, err := f.Apply(f.Context, f.RunContext, f.def, f.in, Result{State: StateVerified, Changes: []Change{f.change(aiText, "Generated")}})
			if s == "first" {
				require.ErrorIs(f.T, err, ErrStaleInput)
				require.Empty(f.T, f.questions())
			} else {
				require.NoError(f.T, err)
				require.Len(f.T, f.questions(), 1)
			}
			f.snapshot()
		}
		require.Empty(f.T, f.item().AIDescription)
	})
}

func TestWriter_SerialFromPhotoFillsEmpty(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		const fakeSerial = "ZX99-FICTION-72"
		f.Guard = NewGuard(fakeSerial, "", "", "", nil, nil)
		c := f.change(serial, fakeSerial)
		c.Source.Note = fakeSerial
		c.Source.Title = fakeSerial
		c.Note = fakeSerial
		f.result(Result{State: StateVerified, Changes: []Change{c}, Reason: fakeSerial, Notes: map[string]string{"reason": fakeSerial}})
		require.Equal(f.T, fakeSerial, f.item().SerialNumber)
		require.NotContains(f.T, string(f.history()[0].Source), fakeSerial)
		run, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		for _, s := range run.Stages {
			require.NotContains(f.T, s.Reason, fakeSerial)
			require.NotContains(f.T, string(s.Result), fakeSerial)
		}
	})
}

func TestWriter_SameValueIsAgreedNotAsked(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.brand("Luma")
		require.Len(f.T, f.apply(f.change(brandField, "Luma ")).Agreed, 1)
		require.Empty(f.T, f.history())
		require.Empty(f.T, f.questions())
	})
}

func TestWriter_NoPathToStructuralFields(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		var cs []Change
		for _, k := range []string{"parent", "location", "quantity", "archived", "soldTime", descriptionField} {
			f.def.Owns = append(f.def.Owns, k)
			cs = append(cs, f.change(k, "bad"))
		}
		require.Len(f.T, f.apply(cs...).Rejected, len(cs))
		require.Empty(f.T, f.history())
	})
}

func TestWriter_DryRunWritesNothing(t *testing.T) {
	writerTest(t, StageIdentify, true, func(f *writerFixture) {
		f.brand("Old")
		d := f.apply(f.change(brandField, "New"), f.change(modelField, "X"))
		require.True(f.T, d.Simulated)
		require.Len(f.T, d.Applied, 1)
		require.Len(f.T, d.Asked, 1)
		require.Empty(f.T, f.questions())
		require.Empty(f.T, f.history())
		require.Equal(f.T, f.in.Revision, f.item().UpdatedAt)
		run, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		require.JSONEq(f.T, string(wj(d)), string(run.Stages[0].Decision))
	})
}

func TestWriter_ApplyAnswerApplyAndKeep(t *testing.T) {
	for _, choice := range []string{applyChoice, "keep"} {
		t.Run(choice, func(t *testing.T) {
			writerTest(t, StageIdentify, false, func(f *writerFixture) {
				f.brand("Old")
				f.apply(f.change(brandField, "New"))
				q := f.questions()[0]
				for _, action := range []string{choice, "keep"} {
					a, err := f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: action})
					require.NoError(f.T, err)
					require.Equal(f.T, choice, a.Answer)
				}
				expected := "Old"
				if choice == applyChoice {
					expected = "New"
					h := f.history()[0]
					require.Equal(f.T, repo.ActorUser, h.Actor.Kind)
					require.Equal(f.T, "enrich_answer", h.Basis)
					require.Contains(f.T, string(h.Source), f.photo.String())
				}
				require.Empty(f.T, f.undo().Restored)
				require.Equal(f.T, expected, f.item().Manufacturer)
				r, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
				require.NoError(f.T, err)
				require.True(f.T, r.RequeuePending)
				var id Identity
				require.NoError(f.T, json.Unmarshal(r.Identity, &id))
				require.Equal(f.T, expected, id.Brand)
			})
		})
	}
}

func TestSplitAIResearched(t *testing.T) {
	rest, sec, ok := SplitAIResearched("My notes.\n\nAI Researched:\n- 30 h battery\n")
	require.True(t, ok)
	require.Equal(t, "My notes.\n\n", rest)
	require.Equal(t, "AI Researched:\n- 30 h battery\n", sec)
	_, _, ok = SplitAIResearched("no marker here")
	require.False(t, ok)
}

const writerPrefix = "Notes  \r\n\r\n"
const writerBody = "First paragraph.\r\n\r\nSecond paragraph.\r\n"

func (f *writerFixture) description(s string) {
	f.edit(func(x *repo.EntityUpdate) { x.Description = s })
	f.snapshot()
}

func writerMove(t *testing.T, generated string) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		original := writerPrefix + "## **AI Researched:**\r\n" + writerBody
		f.description(original)
		f.apply(f.change(aiText, generated))
		x := f.item()
		require.Equal(f.T, writerPrefix, x.Description)
		require.Equal(f.T, generated+"\n\n"+writerBody, x.AIDescription)
		h := f.history()
		require.Len(f.T, h, 2)
		require.Equal(f.T, h[0].ChangeSet, h[1].ChangeSet)
		for _, row := range h {
			require.Equal(f.T, "move_ai_researched", row.Basis)
		}
		require.Len(f.T, f.undo().Restored, 2)
		require.Equal(f.T, original, f.item().Description)
		require.Empty(f.T, f.item().AIDescription)
	})
}

func TestWriter_MoveAIResearchedLeavesRestExact(t *testing.T) { writerMove(t, "New summary") }

func TestWriter_MoveAIResearchedOmittedParagraph(t *testing.T) { writerMove(t, "First paragraph.") }

func TestWriter_MoveAIResearchedPartialCopy(t *testing.T) {
	writerMove(t, writerBody[:len(writerBody)/2])
}

// An AI description no enrichment run on record wrote, such as an imported
// one, is not replaced by the move without asking.
func TestWriter_MoveAIResearchedKeepsForeignText(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		original := "AI Researched:\nBody"
		f.edit(func(x *repo.EntityUpdate) { x.Description = original })
		f.db.Entity.UpdateOneID(f.item().ID).SetAiDescription("Imported text").ExecX(repo.WithoutHistory(f.Context))
		f.snapshot()
		f.apply(f.change(aiText, "New summary"))
		require.Equal(f.T, original, f.item().Description)
		require.Equal(f.T, "Imported text", f.item().AIDescription)
		require.Equal(f.T, spec.QuestionMoveAIResearched, f.questions()[0].Kind)
	})
}

// The identity columns limit bytes, so 100 three-byte characters are refused
// as a proposal and never reach storage, where they would fail the stage.
func TestWriter_RejectsValueOverByteLimit(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		d := f.apply(f.change(modelField, strings.Repeat("型", 100)), f.change(brandField, "Fictum"))
		require.Len(f.T, d.Rejected, 1)
		require.Equal(f.T, "value too long", d.Rejected[0].Reason)
		require.Empty(f.T, f.item().ModelNumber)
		require.Equal(f.T, "Fictum", f.item().Manufacturer)
	})
}

func TestWriter_MoveAIResearchedTwoMarkersAsks(t *testing.T) {
	for _, suffix := range []string{"AI Researched:\nMore", "## Personal notes\nMore", ""} {
		writerTest(t, StageRecord, false, func(f *writerFixture) {
			s := "AI Researched:\nBody\n" + suffix
			f.description(s)
			v := "summary"
			if suffix == "" {
				v = strings.Repeat("é", 20000)
			}
			f.apply(f.change(aiText, v))
			require.Equal(f.T, s, f.item().Description)
			require.Empty(f.T, f.item().AIDescription)
			require.Equal(f.T, spec.QuestionMoveAIResearched, f.questions()[0].Kind)
		})
	}
}

func TestWriter_MoveAIResearchedFailedDryOrEdited(t *testing.T) {
	for _, mode := range []string{"dry", "failed", "edit"} {
		writerTest(t, StageRecord, mode == "dry", func(f *writerFixture) {
			s := "AI Researched:\nBody"
			f.description(s)
			state := StateVerified
			if mode == "failed" {
				state = StateRetry
			}
			if mode == "edit" {
				s += " edit"
				f.edit(func(x *repo.EntityUpdate) { x.Description = s })
			}
			_, err := f.Apply(f.Context, f.RunContext, f.def, f.in, Result{State: state})
			if mode == "edit" {
				require.ErrorIs(f.T, err, ErrStaleInput)
			} else {
				require.NoError(f.T, err)
			}
			require.Equal(f.T, s, f.item().Description)
			require.Empty(f.T, f.item().AIDescription)
		})
	}
}

func TestWriter_HeldFieldEvidence(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		for _, k := range []string{serial, barcode, brandField} {
			c := f.change(k, "012345678905")
			c.Source = Evidence{Kind: heldItem, Field: "name"}
			if k == brandField {
				delete(f.in.Values, "name")
			}
			require.Len(f.T, f.apply(c).Rejected, 1)
		}
	})
}

func TestWriter_CustomRef(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		f.edit(func(x *repo.EntityUpdate) {
			x.Fields = []repo.EntityFieldData{{Name: "Tone", Type: "text", TextValue: "Blue"}, {Name: "Tone", Type: "text"}}
		})
		f.snapshot()
		c := f.change("custom:Tone", "Green")
		for _, v := range f.item().Fields {
			if v.TextValue == "" {
				c.Ref = v.ID
			}
		}
		require.Len(f.T, f.apply(c).Applied, 1)
		for _, v := range f.item().Fields {
			if v.ID == c.Ref {
				require.Equal(f.T, "Green", v.TextValue)
			} else {
				require.Equal(f.T, "Blue", v.TextValue)
			}
		}
		require.Len(f.T, f.undo().Restored, 1)
	})
}

func TestWriter_StaleAnswer(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.brand("Old")
		f.apply(f.change(brandField, "New"))
		f.brand("Edited")
		_, err := f.Answer(f.Context, f.GroupID, f.uid, f.questions()[0].ID, repo.AnswerInput{Choice: applyChoice})
		require.Error(f.T, err)
		require.Equal(f.T, "Edited", f.item().Manufacturer)
	})
}

func TestWriter_Rollback(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.def.Stage = "missing"
		_, err := f.Apply(f.Context, f.RunContext, f.def, f.in, Result{State: StateVerified, Changes: []Change{f.change(brandField, "Luma")}})
		require.Error(f.T, err)
		require.Empty(f.T, f.history())
		require.Empty(f.T, f.item().Manufacturer)
	})
}

func TestWriter_ReopensWaitingRun(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.brand("Old")
		f.apply(f.change(brandField, "New"))
		for _, stage := range spec.Stages() {
			if stage == StageIdentify {
				continue
			}
			u := repo.EnrichStageUpdate{State: string(StateNotApplicable)}
			if stage == StageRecord {
				u.State = string(StateBlocked)
				u.Reason = "waiting:identify"
			}
			if stage == StageVerify {
				u.State = string(StateVerified)
			}
			require.NoError(f.T, f.Repos.Enrich.SaveStage(f.Context, f.GroupID, f.RunID, f.Token, string(stage), u))
		}
		require.NoError(f.T, f.Repos.Enrich.ReleaseRun(f.Context, f.GroupID, f.RunID, f.Token, "waiting"))
		b, err := f.Repos.Enrich.Batch(f.Context, f.GroupID, f.BatchID)
		require.NoError(f.T, err)
		require.Equal(f.T, "finished", b.State)
		_, err = f.Answer(f.Context, f.GroupID, f.uid, f.questions()[0].ID, repo.AnswerInput{Choice: "keep"})
		require.NoError(f.T, err)
		b, err = f.Repos.Enrich.Batch(f.Context, f.GroupID, f.BatchID)
		require.NoError(f.T, err)
		require.Equal(f.T, "running", b.State)
		r, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		require.Equal(f.T, "queued", r.State)
		for _, v := range r.Stages {
			switch Stage(v.Stage) {
			default:
				continue
			case StageIdentify:
				require.Equal(f.T, "verified", v.State)
			case StageRecord, StageVerify:
				require.Equal(f.T, "queued", v.State)
			}
		}
	})
}

func TestWriter_RejectsFabricatedSecondarySource(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		c := f.change("name", "Luma camera")
		a := Ask{Kind: spec.QuestionRename, Subject: "model-defined-action", Change: &c, Evidence: []Evidence{{Kind: "retrieved", URL: "https://fake.example.test"}}}
		d := f.result(Result{State: StateVerified, Asks: []Ask{a}})
		require.Len(f.T, d.Rejected, 1)
		require.Empty(f.T, f.questions())
		a.Evidence = []Evidence{{Kind: heldItem, Field: "name"}}
		f.result(Result{State: StateVerified, Asks: []Ask{a}})
		q := f.questions()[0]
		require.Equal(f.T, "rename:name", q.Key)
		require.NotContains(f.T, q.Prompt, a.Subject)
		_, err := f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: "create"})
		require.Error(f.T, err)
		_, err = f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: applyChoice})
		require.NoError(f.T, err)
		require.Equal(f.T, "Luma camera", f.item().Name)
	})
}

func TestWriter_UndoSecondDescriptionClearsMemory(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		require.NoError(f.T, f.Repos.Entities.SetAIDescription(repo.WithActor(f.Context, repo.Actor{Kind: repo.ActorEnrichment, RunID: f.RunID}), f.GroupID, f.EntityID, "First"))
		f.snapshot()
		f.apply(f.change(aiText, "Second"))
		require.Equal(f.T, "Second", f.item().AIDescription)
		m, err := f.Repos.Enrich.Memory(f.Context, f.GroupID, f.EntityID)
		require.NoError(f.T, err)
		require.Contains(f.T, m, string(StageRecord))
		require.Len(f.T, f.undo().Restored, 1)
		require.Empty(f.T, f.item().AIDescription)
		m, err = f.Repos.Enrich.Memory(f.Context, f.GroupID, f.EntityID)
		require.NoError(f.T, err)
		require.Empty(f.T, m)
	})
}

func TestWriter_StaleApprovalRoundTrip(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.brand("Old")
		f.apply(f.change(brandField, "Luma"))
		q := f.questions()[0]
		f.brand("Other")
		f.brand("Old")
		_, err := f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: applyChoice})
		require.Error(f.T, err)
		require.Equal(f.T, "Old", f.item().Manufacturer)
	})
}

func TestWriter_GuardReasonAndMemory(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		const secret = "FX-SYNTHETIC-288"
		f.Guard = NewGuard(secret, "", "", "", nil, nil)
		f.result(Result{State: StateVerified, Reason: "Identified " + secret, Identity: &Identity{Brand: "Luma", Variant: secret}, Notes: map[string]string{"note": secret}})
		m, err := f.Repos.Enrich.Memory(f.Context, f.GroupID, f.EntityID)
		require.NoError(f.T, err)
		require.Contains(f.T, m, string(StageIdentify))
		require.NotContains(f.T, string(wj(m)), secret)
		r, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		require.NotContains(f.T, string(wj(r)), secret)
	})
}

func TestWriter_LookupAndImageEvidence(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.Retrieved.AddLookup("catalog", modelField)
		c := f.change(modelField, "L-90")
		c.Source = Evidence{Kind: "lookup:catalog"}
		c.Basis = brandField
		bad := c
		bad.Field = brandField
		id := uuid.New()
		f.Retrieved.AddID(id)
		sn := f.change(serial, "FAKE-9842")
		sn.Source.AttachmentID = &id
		d := f.apply(c, bad, sn)
		require.Len(f.T, d.Applied, 1)
		require.Len(f.T, d.Rejected, 1)
		require.Len(f.T, d.Asked, 1)
		require.Empty(f.T, f.item().SerialNumber)
	})
}

func TestWriter_LongGeneratedMoveAsks(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		original := "AI Researched:\nNever lose this."
		f.description(original)
		d := f.apply(f.change(aiText, strings.Repeat("x", repo.MaxAIDescriptionRunes+1)))
		require.Len(f.T, d.Asked, 1)
		require.Equal(f.T, original, f.item().Description)
		require.Empty(f.T, f.item().AIDescription)
	})
}

func TestWriter_AnswerRechecksRetirement(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.brand("Old")
		f.apply(f.change(brandField, "Luma"))
		q := f.questions()[0]
		settings, err := f.Repos.Enrich.Settings(f.Context, f.GroupID)
		require.NoError(f.T, err)
		settings.RetiredFields = []string{brandField}
		_, err = f.Repos.Enrich.SaveSettings(f.Context, f.GroupID, settings.Version, settings)
		require.NoError(f.T, err)
		_, err = f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: applyChoice})
		require.Error(f.T, err)
		require.Equal(f.T, "Old", f.item().Manufacturer)
		require.Len(f.T, f.questions(), 1)
	})
}

func TestWriter_MoveApprovedPreservesFollowingHeading(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		suffix := "## Personal\nMy notes.\n"
		f.description(writerPrefix + "AI Researched:\n" + writerBody + suffix)
		f.apply(f.change(aiText, "Summary"))
		_, err := f.Answer(f.Context, f.GroupID, f.uid, f.questions()[0].ID, repo.AnswerInput{Choice: applyChoice})
		require.NoError(f.T, err)
		require.Equal(f.T, writerPrefix+suffix, f.item().Description)
		require.Equal(f.T, "Summary\n\n"+writerBody, f.item().AIDescription)
		require.Empty(f.T, f.undo().Restored)
	})
}

func TestWriter_AtomicFailureAfterChanges(t *testing.T) {
	writerTest(t, StageRecord, false, func(f *writerFixture) {
		f.description("Notes\nAI Researched:\nBody")
		f.db.EnrichStageRow.Use(func(ent.Mutator) ent.Mutator {
			return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return nil, context.Canceled })
		})
		_, err := f.Apply(f.Context, f.RunContext, f.def, f.in, Result{State: StateVerified, Changes: []Change{f.change(aiText, "Summary"), f.change("name", "Luma")}})
		require.ErrorIs(f.T, err, context.Canceled)
		require.Empty(f.T, f.history())
		require.Empty(f.T, f.questions())
		require.Equal(f.T, "Notes\nAI Researched:\nBody", f.item().Description)
		require.Empty(f.T, f.item().AIDescription)
	})
}

func TestWriter_UndoMarketValue(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.edit(func(x *repo.EntityUpdate) {
			x.EstimatedMarketValue = new(19.50)
			x.EstimatedMarketValueDate = types.DateFromString("2025-03-01")
			x.EstimatedMarketValueJustification = "Earlier estimate"
		})
		old := f.item()
		d, err := old.AsUpdate()
		require.NoError(f.T, err)
		d.EstimatedMarketValue = new(31.25)
		d.EstimatedMarketValueDate = types.DateFromString("2026-03-12")
		d.EstimatedMarketValueJustification = "Later estimate"
		_, err = f.Repos.Entities.UpdateByGroup(repo.WithActor(f.Context, repo.Actor{Kind: repo.ActorEnrichment, RunID: f.RunID}), f.GroupID, d)
		require.NoError(f.T, err)
		require.Equal(f.T, []string{repo.HistoryFieldMarketValue}, f.undo().Restored)
		got := f.item()
		require.Equal(f.T, old.EstimatedMarketValue, got.EstimatedMarketValue)
		require.Equal(f.T, old.EstimatedMarketValueDate, got.EstimatedMarketValueDate)
		require.Equal(f.T, old.EstimatedMarketValueJustification, got.EstimatedMarketValueJustification)
	})
}

func TestWriter_KnownZeroPrice(t *testing.T) {
	for name, known := range map[string]bool{"unknown": false, "known": true} {
		t.Run(name, func(t *testing.T) {
			writerTest(t, StagePurchase, false, func(f *writerFixture) {
				id := seedReceipt(f, "paid_receipt")
				if known {
					f.edit(func(x *repo.EntityUpdate) { x.SetPurchasePriceKnown = new(true) })
				}
				f.snapshot()
				f.in.Values[repo.HistoryFieldPurchasePrice] = wj(map[string]any{"amount": 0, "known": known})
				d := f.result(selection(id))
				if known {
					require.Len(f.T, d.Asked, 1)
					require.Zero(f.T, f.item().PurchasePrice)
					return
				}
				require.Len(f.T, d.Applied, 3)
				require.InDelta(f.T, 13.50, f.item().PurchasePrice, 0.001)
				require.Len(f.T, f.undo().Restored, 3)
				require.False(f.T, f.item().PurchasePriceKnown)
				require.Zero(f.T, f.item().PurchasePrice)
			})
		})
	}
}

func TestWriter_SimulatedMatchesReal(t *testing.T) {
	var liveDecision Decision
	for _, dry := range []bool{false, true} {
		writerTest(t, StageIdentify, dry, func(f *writerFixture) {
			f.brand("Old")
			source := "https://example.test/camera"
			f.Retrieved.Fetched(source)
			changes := []Change{f.change(brandField, "New"), f.change(modelField, "Camera One"), f.change(barcode, "bad")}
			for i := range changes {
				changes[i].Source = Evidence{Kind: "retrieved", URL: source}
				changes[i].Basis = "manufacturer"
			}
			d := f.apply(changes...)
			require.Equal(f.T, dry, d.Simulated)
			if dry {
				d.Simulated = false
				require.Equal(f.T, liveDecision, d)
				return
			}
			liveDecision = d
		})
	}
}

func TestWriter_AnswerDuringRecordRequeuesOnce(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		f.brand("Old")
		f.apply(f.change(brandField, "New"))
		q := f.questions()[0]
		r := f.Repos.Enrich
		_, err := r.StartAttempt(f.Context, f.GroupID, f.RunID, f.Token, string(StageRecord), "demo", false, time.Now())
		require.NoError(f.T, err)
		_, err = f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: "keep"})
		require.NoError(f.T, err)
		run, err := r.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		require.True(f.T, run.RequeuePending)
		require.Equal(f.T, "running", run.State)
		require.NoError(f.T, r.SaveStage(f.Context, f.GroupID, f.RunID, f.Token, string(StageRecord), repo.EnrichStageUpdate{State: string(StateBlocked), Reason: "waiting:identify"}))
		require.NoError(f.T, r.ReleaseRun(f.Context, f.GroupID, f.RunID, f.Token, "waiting"))
		run, err = r.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		require.False(f.T, run.RequeuePending)
		require.Equal(f.T, "queued", run.State)
		for _, row := range run.Stages {
			if row.Stage == string(StageRecord) || row.Stage == string(StageVerify) {
				require.Equal(f.T, "queued", row.State)
			}
		}
		_, err = f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: applyChoice})
		require.NoError(f.T, err)
		require.Equal(f.T, "Old", f.item().Manufacturer)
	})
}

func TestWriter_RejectsDuplicateAsk(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		decision := f.result(Result{State: StateVerified, Asks: []Ask{{Kind: spec.QuestionDuplicate, Subject: uuid.NewString()}}})
		require.Len(f.T, decision.Rejected, 1)
		require.Empty(f.T, decision.Asked)
	})
}

func TestWriter_AnswersADuplicateQuestionSavedBeforeTheNotice(t *testing.T) {
	writerTest(t, StageIdentify, false, func(f *writerFixture) {
		require.Len(f.T, f.result(Result{State: StateVerified, Asks: []Ask{{Kind: spec.QuestionPackaging, Subject: "item"}}}).Asked, 1)
		q := f.questions()[0]
		_, choices := wording(spec.QuestionDuplicate)
		f.db.EnrichQuestion.UpdateOneID(q.ID).SetKind(string(spec.QuestionDuplicate)).SetChoices(string(writerJSON(choices))).ExecX(f.Context)
		_, err := f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: "no"})
		require.NoError(f.T, err)
		require.Empty(f.T, f.questions())
	})
}
