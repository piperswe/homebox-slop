package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceinvoice"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
)

// InvoiceCandidate describes a possible existing charge and its evidence state.
type InvoiceCandidate struct {
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
	Number   string    `json:"number"`
	Provider string    `json:"provider"`
	Date     string    `json:"date"`
	Currency string    `json:"currency"`
	Exponent int       `json:"exponent"`
	Amount   *int64    `json:"amount,omitempty" extensions:"x-nullable,x-omitempty"`
	Linked   bool      `json:"linked"`
}

// InvoiceCandidates contains one page of possible invoice matches.
type InvoiceCandidates struct {
	Total      int                `json:"total"`
	Candidates []InvoiceCandidate `json:"candidates"`
}

func invoiceVisits(db *ent.Client, gid, item uuid.UUID, number string) *ent.ServiceVisitQuery {
	return db.ServiceVisit.Query().Where(servicevisit.GroupID(gid), servicevisit.EntityID(item), servicevisit.HasEntryWith(maintenanceentry.EntityID(item)), func(s *sql.Selector) {
		s.Where(sql.P(func(b *sql.Builder) {
			b.WriteString("LOWER(TRIM(").Ident(s.C(servicevisit.FieldInvoiceNumber)).WriteString(")) = LOWER(").Arg(strings.TrimSpace(number)).WriteString(")")
		}))
	})
}

// InvoiceCandidates searches visits belonging to the captured item and collection.
func (r *GarageRepository) InvoiceCandidates(ctx context.Context, draft *ent.CaptureDraft, number, shop string, offset int) (InvoiceCandidates, error) {
	out := InvoiceCandidates{Candidates: []InvoiceCandidate{}}
	if strings.TrimSpace(number) == "" {
		return out, nil
	}
	query := invoiceVisits(r.db, draft.GroupID, draft.EntityID, number)
	count, err := query.Clone().Count(ctx)
	if err != nil {
		return out, err
	}
	out.Total = count
	if offset >= count {
		return out, nil
	}
	// Bound each page to ten results across the two provider partitions.
	read := func(q *ent.ServiceVisitQuery, skip, take int) ([]*ent.ServiceVisit, error) {
		return q.WithEntry().Order(servicevisit.ByEntryField(maintenanceentry.FieldDate, sql.OrderDesc()), ent.Asc(servicevisit.FieldID)).Offset(skip).Limit(take).All(ctx)
	}
	var rows []*ent.ServiceVisit
	if shop = strings.TrimSpace(shop); shop != "" {
		same := servicevisit.ProviderNameEqualFold(shop)
		preferred := query.Clone().Where(same)
		n, err := preferred.Clone().Count(ctx)
		if err != nil {
			return out, err
		}
		if offset < n {
			rows, err = read(preferred, offset, 10)
			if err != nil {
				return out, err
			}
		}
		offset = max(0, offset-n)
		query.Where(servicevisit.Not(same))
	}
	if len(rows) < 10 {
		rest, err := read(query, offset, 10-len(rows))
		if err != nil {
			return out, err
		}
		rows = append(rows, rest...)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, v := range rows {
		ids = append(ids, v.ID)
	}
	links, err := r.db.ServiceEvidence.Query().Where(serviceevidence.VisitIDIn(ids...), serviceevidence.AttachmentID(draft.AttachmentID)).Select(serviceevidence.FieldVisitID).All(ctx)
	if err != nil {
		return out, err
	}
	linked := map[uuid.UUID]bool{}
	for _, link := range links {
		if link.VisitID != nil {
			linked[*link.VisitID] = true
		}
	}
	for _, v := range rows {
		if v.Edges.Entry == nil {
			return out, &ent.NotFoundError{}
		}
		c := InvoiceCandidate{ID: v.ID, Revision: v.Revision, Number: v.InvoiceNumber, Provider: v.ProviderName, Date: v.Edges.Entry.Date.Format(time.DateOnly), Amount: v.TotalMinor, Exponent: v.CurrencyExponent, Linked: linked[v.ID]}
		c.Currency = visitStoredCost(v).Currency
		out.Candidates = append(out.Candidates, c)
	}
	return out, nil
}

// ReuseCaptureInvoice attaches the source to a matching visit without recording a second charge.
// The same scoped predicates run under the capture writer lock. The visit
// revision guards changes to cost, provider, date and existing evidence.
func ReuseCaptureInvoice(ctx context.Context, tx *ent.Tx, draft *ent.CaptureDraft, source CaptureAttachment, id uuid.UUID, revision int, number, key, location string, now time.Time) error {
	current, err := invoiceVisits(tx.Client(), draft.GroupID, draft.EntityID, number).Where(servicevisit.ID(id), servicevisit.Revision(revision)).Exist(ctx)
	if err != nil {
		return err
	}
	if !current {
		return ErrInvoiceMatchesChanged
	}
	prior, err := tx.CaptureSource.Query().Where(capturesource.GroupID(draft.GroupID), capturesource.EntityID(draft.EntityID), capturesource.SourceKey(key)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if prior != nil && (prior.ServiceVisitID == nil || *prior.ServiceVisitID != id) {
		return ErrCaptureAlreadyUsed
	}
	doc, err := IndexCaptureOriginal(ctx, tx, draft, source, now)
	if err != nil {
		return err
	}
	_, err = LinkGarageDocument(ctx, tx, draft.GroupID, draft.EntityID, doc, GarageDocumentTarget{Kind: garageVisitKind, ID: id, ExpectedRevision: revision}, now)
	if err != nil || prior != nil {
		return err
	}
	return SaveCaptureSource(ctx, tx, draft, doc, CaptureFact{Kind: captureVisitFact, ID: id, SourceKey: key, Location: location}, now)
}

// ErrInvoiceMatchesChanged indicates that a reviewed set of charges needs another decision.
var ErrInvoiceMatchesChanged = errors.New("invoice matches changed")

// InvoiceRejection records the version of a visit dismissed by the reviewer.
type InvoiceRejection struct {
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
}

// CheckNewInvoice checks the review against current visits before recording a charge.
// Check every page the reviewer dismissed against the locked state. A scan
// already used as evidence cannot create another charge even if its number
// is edited or cleared. Each independent scan also retains its content-based source key.
func CheckNewInvoice(ctx context.Context, tx *ent.Tx, draft *ent.CaptureDraft, number string, rejected []InvoiceRejection) error {
	used, err := tx.ServiceEvidence.Query().Where(serviceevidence.AttachmentID(draft.AttachmentID), serviceevidence.Or(
		serviceevidence.HasVisitWith(servicevisit.EntityID(draft.EntityID), servicevisit.GroupID(draft.GroupID)),
		serviceevidence.HasHistoricalEventWith(historicalevent.GroupID(draft.GroupID), historicalevent.EntityID(draft.EntityID)),
		serviceevidence.HasInvoiceWith(serviceinvoice.GroupID(draft.GroupID)),
	)).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return ErrCaptureAlreadyUsed
	}
	used, err = tx.GarageExpense.Query().Where(garageexpense.GroupID(draft.GroupID), garageexpense.EntityID(draft.EntityID), garageexpense.AttachmentID(draft.AttachmentID), garageexpense.Kind(garage.ExpenseCharge)).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return ErrCaptureAlreadyUsed
	}
	if strings.TrimSpace(number) == "" {
		if len(rejected) > 0 {
			return ErrInvoiceMatchesChanged
		}
		return nil
	}
	query := invoiceVisits(tx.Client(), draft.GroupID, draft.EntityID, number)
	matches, err := query.Select(servicevisit.FieldID, servicevisit.FieldRevision).Limit(len(rejected) + 1).All(ctx)
	if err != nil {
		return err
	}
	if len(matches) != len(rejected) {
		return ErrInvoiceMatchesChanged
	}
	seen := make(map[uuid.UUID]int, len(rejected))
	for _, r := range rejected {
		seen[r.ID] = r.Revision
	}
	for _, v := range matches {
		if rev, ok := seen[v.ID]; !ok || rev != v.Revision {
			return ErrInvoiceMatchesChanged
		}
	}
	return nil
}
