package services

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

var ErrCaptureReview = errors.New("review the original and select at least one complete, corrected record before confirming")

const captureVisitKind = "visit"

type CaptureAppointmentDecision struct {
	ID uuid.UUID `json:"id"`
	repo.ServiceAppointmentCompletion
}

type CaptureDecision struct {
	// Row is the original CSV line number. Document decisions use zero.
	Row         int                          `json:"row"`
	Reading     *garage.UsageObservation     `json:"reading,omitempty"     extensions:"x-nullable,x-omitempty"`
	Visit       *repo.ServiceVisitInput      `json:"visit,omitempty"       extensions:"x-nullable,x-omitempty"`
	History     *repo.HistoricalServiceInput `json:"history,omitempty"     extensions:"x-nullable,x-omitempty"`
	Disposition *repo.DispositionInput       `json:"disposition,omitempty" extensions:"x-nullable,x-omitempty"`
	Appointment *CaptureAppointmentDecision  `json:"appointment,omitempty" extensions:"x-nullable,x-omitempty"`
}

type CaptureConfirmation struct {
	ReviewedNumber *string                 `json:"reviewedNumber,omitempty" extensions:"x-nullable,x-omitempty"`
	Rejected       []repo.InvoiceRejection `json:"rejected,omitempty"       extensions:"x-nullable,x-omitempty"`
	Reuse          *InvoiceReuse           `json:"reuse,omitempty"          extensions:"x-nullable,x-omitempty"`
	RequestKey     string                  `json:"requestKey"`
	Reviewed       bool                    `json:"reviewed"`
	Decisions      []CaptureDecision       `json:"decisions"`
}

type CaptureAcceptance struct {
	ConfirmationID uuid.UUID `json:"confirmationId"`
	Count          int       `json:"count"`
}

type captureDecision struct {
	CaptureDecision
	key      string
	location string
	kind     string
}

func (d captureDecision) visitInput() *repo.ServiceVisitInput {
	if d.Appointment != nil {
		return &d.Appointment.Visit
	}
	return d.Visit
}

func (s *GarageService) ConfirmCapture(ctx Context, itemID, draftID uuid.UUID, in CaptureConfirmation, now time.Time) (CaptureAcceptance, error) {
	if (in.Reuse != nil && len(in.Rejected) > 0) || !in.Reviewed || (len(in.Decisions) == 0) == (in.Reuse == nil) || len(in.Decisions) > capture.MaxCSVRows {
		return CaptureAcceptance{}, ErrCaptureReview
	}
	bounded, done, err := s.capture.acquire(ctx)
	if err != nil {
		return CaptureAcceptance{}, err
	}
	defer done()
	ctx.Context = bounded

	// Read the blob before starting the database write transaction. An already
	// consumed draft can still replay its command receipt without the blob.
	var source repo.CaptureAttachment
	initial, err := s.repos.Garage.CaptureDraft(ctx, ctx.GID, itemID, draftID, now)
	switch {
	case err == nil:
		if err := s.checkCaptureFlow(ctx, initial); err != nil {
			return CaptureAcceptance{}, err
		}
		source, err = s.repos.Attachments.ReadCaptureAttachment(ctx, ctx.GID, itemID, initial.AttachmentID, initial.DocumentID, int64(docextract.GarageLimits.MaxFileBytes))
		if err != nil {
			return CaptureAcceptance{}, err
		}
		if captureDigest(source.Data) != initial.Digest {
			return CaptureAcceptance{}, repo.ErrCaptureSourceChanged
		}
	case !ent.IsNotFound(err):
		return CaptureAcceptance{}, err
	}

	id, err := s.usageCommand(ctx, now, "capture_confirm", in.RequestKey, struct {
		Item, Draft uuid.UUID
		Input       CaptureConfirmation
	}{itemID, draftID, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		draft, err := repo.ReadCaptureDraft(ctx, tx.Client(), ctx.GID, itemID, draftID, now)
		if err != nil {
			return uuid.Nil, err
		}
		if initial == nil || initial.Digest != draft.Digest || source.ID != draft.AttachmentID {
			return uuid.Nil, repo.ErrCaptureSourceChanged
		}
		if err := repo.CheckCaptureAttachment(ctx, tx.Client(), ctx.GID, itemID, source); err != nil {
			return uuid.Nil, err
		}
		if in.Reuse != nil {
			if err := reuseInvoice(ctx, tx, draft, source, *in.Reuse, now); err != nil {
				return uuid.Nil, err
			}
		} else {
			if draft.Task == config.CaptureInvoice {
				if err := checkInvoiceDecisions(ctx, tx, draft, in); err != nil {
					return uuid.Nil, err
				}
			}
			if err := s.applyCapture(ctx, tx, draft, source, in.Decisions, now); err != nil {
				return uuid.Nil, err
			}
		}
		if err := tx.CaptureDraft.DeleteOneID(draft.ID).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
		return uuid.New(), nil
	})
	if err != nil {
		return CaptureAcceptance{}, err
	}
	return CaptureAcceptance{ConfirmationID: id, Count: len(in.Decisions)}, nil
}

func (s *GarageService) applyCapture(ctx Context, tx *ent.Tx, draft *ent.CaptureDraft, source repo.CaptureAttachment, input []CaptureDecision, now time.Time) error {
	planned, linkInvoiceReading, err := prepareCaptureDecisions(ctx, tx, draft, input)
	if err != nil {
		return err
	}
	documentID, err := repo.IndexCaptureOriginal(ctx, tx, draft, source, now)
	if err != nil {
		return err
	}
	var linkedReading *uuid.UUID
	for _, d := range planned {
		id, err := s.applyCaptureDecision(ctx, tx, draft, d, linkedReading, now)
		if err != nil {
			if d.Row > 0 {
				return fmt.Errorf("CSV line %d: %w", d.Row, err)
			}
			return err
		}
		if linkInvoiceReading && d.Reading != nil {
			linkedReading = &id
		}
		if d.Reading == nil && d.Disposition == nil {
			target := repo.GarageDocumentTarget{Kind: captureVisitKind, ID: id, ExpectedRevision: 1}
			if d.History != nil {
				target.Kind = "historical_event"
			}
			if _, err := repo.LinkGarageDocument(ctx, tx, ctx.GID, draft.EntityID, documentID, target, now); err != nil {
				return err
			}
		}
		if err := repo.SaveCaptureSource(ctx, tx, draft, documentID, repo.CaptureFact{
			Kind: d.kind, ID: id, SourceKey: d.key, Location: d.location,
		}, now); err != nil {
			return err
		}
	}
	return nil
}

func prepareCaptureDecisions(ctx Context, tx *ent.Tx, draft *ent.CaptureDraft, input []CaptureDecision) ([]captureDecision, bool, error) {
	var payload CaptureDraftPayload
	if err := json.Unmarshal([]byte(draft.Payload), &payload); err != nil {
		return nil, false, ErrCaptureReview
	}
	rows := make(map[int]capture.CSVRow, len(payload.CSVRows))
	for _, row := range payload.CSVRows {
		rows[row.Number] = row
	}
	planned := make([]captureDecision, 0, len(input))
	seen := make(map[string]bool, len(input))
	consumed := make(map[int]bool, len(input))
	var hasDisposition bool
	var dispositionLastDay string
	var invoiceReading *garage.UsageObservation
	var invoiceVisit *repo.ServiceVisitInput
	for _, decision := range input {
		d, err := planCaptureDecision(draft, payload.Pages, rows, decision)
		if err != nil {
			return nil, false, err
		}
		if d.Disposition != nil {
			if hasDisposition || payload.ItemUpdatedAt == nil || !payload.ItemUpdatedAt.Equal(d.Disposition.ExpectedUpdatedAt) {
				return nil, false, ErrCaptureReview
			}
			if err := d.Disposition.Validate(); err != nil {
				return nil, false, err
			}
			bounds, err := d.Disposition.Bounds()
			if err != nil {
				return nil, false, err
			}
			dispositionLastDay = bounds.To
			hasDisposition = true
		}
		if seen[d.key] || (d.Row > 0 && consumed[d.Row]) {
			return nil, false, repo.ErrCaptureAlreadyUsed
		}
		seen[d.key] = true
		consumed[d.Row] = true
		exists, err := repo.CaptureSourceExists(ctx, tx, ctx.GID, draft.EntityID, d.key)
		if err != nil {
			return nil, false, err
		}
		if exists {
			return nil, false, repo.ErrCaptureAlreadyUsed
		}
		if d.Disposition != nil && len(rows[d.Row].Problems) != 0 {
			return nil, false, ErrCaptureReview
		}
		if draft.Task == config.CaptureInvoice {
			if d.Reading != nil {
				invoiceReading = d.Reading
			}
			if visit := d.visitInput(); visit != nil {
				invoiceVisit = visit
			}
		}
		planned = append(planned, d)
	}
	if err := checkCaptureDispositionChronology(planned, dispositionLastDay); err != nil {
		return nil, false, err
	}
	linkInvoiceReading := invoiceReading != nil && invoiceVisit != nil
	if linkInvoiceReading && (invoiceVisit.Date != invoiceReading.At.Date || invoiceVisit.Reading != nil) {
		return nil, false, fmt.Errorf("%w: a co-accepted odometer reading must match the visit date and be its only reading source", ErrCaptureReview)
	}
	// Readings are saved before visits so the co-accepted visit can use the
	// persisted reading ID. CSV readings are saved in observed order.
	slices.SortStableFunc(planned, func(a, b captureDecision) int {
		byKind := cmp.Compare(captureDecisionPhase(a.kind), captureDecisionPhase(b.kind))
		if byKind != 0 || a.Reading == nil {
			return byKind
		}
		return garage.CompareUsagePoints(a.Reading.At, b.Reading.At)
	})
	return planned, linkInvoiceReading, nil
}

func planCaptureDecision(draft *ent.CaptureDraft, pages []int, rows map[int]capture.CSVRow, d CaptureDecision) (captureDecision, error) {
	chosen := 0
	kind := ""
	if d.Reading != nil {
		kind, chosen = "reading", chosen+1
	}
	if d.Visit != nil {
		kind, chosen = captureVisitKind, chosen+1
	}
	if d.History != nil {
		kind, chosen = "history", chosen+1
	}
	if d.Appointment != nil {
		if d.Appointment.ID == uuid.Nil || d.Appointment.Performed == nil || d.Appointment.ExpectedRevision < 1 {
			return captureDecision{}, ErrCaptureReview
		}
		kind, chosen = captureVisitKind, chosen+1
	}
	if d.Disposition != nil {
		kind, chosen = capture.DispositionRow, chosen+1
	}
	if chosen != 1 {
		return captureDecision{}, ErrCaptureReview
	}
	out := captureDecision{CaptureDecision: d, kind: kind}
	if draft.Task == "csv" {
		row, ok := rows[d.Row]
		if !ok || kind == captureVisitKind || ((row.Kind == capture.DispositionRow) != (kind == capture.DispositionRow)) {
			return captureDecision{}, ErrCaptureReview
		}
		out.location = "row:" + strconv.Itoa(row.Number)
		out.key = captureCSVKey(row, draft.Digest)
	} else {
		if d.Disposition != nil || d.Row != 0 || len(pages) == 0 || (draft.Task == config.CaptureOdometer && d.Reading == nil) {
			return captureDecision{}, ErrCaptureReview
		}
		labels := make([]string, len(pages))
		for i, page := range pages {
			labels[i] = strconv.Itoa(page)
		}
		out.location = "pages:" + strings.Join(labels, ",")
		channel := kind
		if channel == "history" {
			channel = captureVisitKind
		}
		out.key = captureDigest([]byte("document:" + channel + ":" + draft.Digest))
	}
	return out, nil
}

// The original source row identifies the fact even if the reviewer changes
// its record kind. A supplied ID survives edits to the original CSV itself.
func captureCSVKey(row capture.CSVRow, digest string) string {
	if row.SourceID != "" {
		return captureDigest([]byte("csv:source:" + row.SourceID))
	}
	if row.Kind == capture.DispositionRow {
		id, _ := captureKey([]any{"csv", row.Kind, row.DispositionKind, row.DatePrecision, row.Date, row.Notes, row.ProceedsMinor})
		return id
	}
	if row.Date == "" && row.Title == "" && row.Value == "" {
		return captureDigest([]byte("csv:row:" + digest + ":" + strconv.Itoa(row.Number)))
	}
	id, _ := captureKey([]any{"csv", row.Date, row.Order, row.Value, row.Unit, row.Title, row.Notes})
	return id
}

func checkCaptureDispositionChronology(planned []captureDecision, dispositionLastDay string) error {
	if dispositionLastDay != "" {
		for _, decision := range planned {
			if decision.Reading != nil && decision.Reading.At.Date > dispositionLastDay {
				return fmt.Errorf("%w: the observation follows the known disposition period", garage.ErrUsageInput)
			}
			if decision.History != nil && decision.History.DateFrom > dispositionLastDay {
				return fmt.Errorf("%w: the reported work follows the item's disposition", garage.ErrServiceInput)
			}
			if visit := decision.visitInput(); visit != nil && visit.Date > dispositionLastDay {
				return fmt.Errorf("%w: the visit follows the known disposition period", garage.ErrServiceInput)
			}
		}
	}
	return nil
}

func captureDecisionPhase(kind string) int {
	switch kind {
	case "reading":
		return 0
	case "history":
		return 1
	case captureVisitKind:
		return 2
	default:
		return 3
	}
}

func (s *GarageService) applyCaptureDecision(ctx Context, tx *ent.Tx, draft *ent.CaptureDraft, d captureDecision, linkedReading *uuid.UUID, now time.Time) (uuid.UUID, error) {
	if d.Disposition != nil {
		return s.applyDisposition(ctx, tx, draft.EntityID, *d.Disposition, now, true)
	}
	if d.Reading != nil {
		change := repo.UsageReadingChange{ItemID: draft.EntityID, Odometer: true, Source: "capture", ReviewedCapture: true,
			Update: repo.ReadingUpdate{UsageObservation: *d.Reading, SourceKey: d.key}}
		if err := prepareUsageReading(ctx, &change); err != nil {
			return uuid.Nil, err
		}
		return s.repos.Garage.ApplyUsageReading(ctx, tx, ctx.GID, change, now)
	}
	if d.History != nil {
		update := *d.History
		normalizeServiceCurrency(&update.ServiceCost)
		exponent, err := s.decimalExponent(update.Currency)
		if err != nil {
			return uuid.Nil, err
		}
		return s.repos.Garage.SaveHistoricalService(ctx, tx, ctx.GID, draft.EntityID, uuid.Nil, update, exponent, now)
	}
	update := *d.visitInput()
	if linkedReading != nil {
		update.Reading = &repo.VisitReading{ReadingID: linkedReading}
	}
	if update.LegacyEntryID != nil {
		return uuid.Nil, ErrCaptureReview
	}
	normalizeServiceCurrency(&update.ServiceCost)
	exponent, err := s.decimalExponent(update.Currency)
	if err != nil {
		return uuid.Nil, err
	}
	settings := repo.ServicePartSettings{Actor: installationActor(ctx), AutoIncrementAssetID: s.autoIncrementAssetID}
	if d.Appointment != nil {
		appointment := d.Appointment.ServiceAppointmentCompletion
		appointment.Visit = update
		return s.repos.Garage.ApplyAppointmentCompletion(ctx, tx, ctx.GID, draft.EntityID, d.Appointment.ID, appointment, exponent, settings, now)
	}
	return s.repos.Garage.ApplyServiceVisit(ctx, tx, ctx.GID, draft.EntityID, uuid.Nil, update, exponent, settings, now)
}

// InvoiceSearch describes the invoice identity supplied by the capture reviewer.
type InvoiceSearch struct {
	Number   string `json:"number"`
	Provider string `json:"provider"`
	Offset   int    `json:"offset"`
}

// InvoiceReuse identifies the existing visit selected for the captured evidence.
type InvoiceReuse struct {
	VisitID      uuid.UUID `json:"visitId"`
	Revision     int       `json:"revision"`
	Number       string    `json:"number"`
	AttachmentID uuid.UUID `json:"attachmentId"`
}

// CaptureMatches finds prior visits for a capture in the active collection.
func (s *GarageService) CaptureMatches(ctx Context, itemID, draftID uuid.UUID, in InvoiceSearch, now time.Time) (repo.InvoiceCandidates, error) {
	if err := s.captureEnabled(ctx); err != nil {
		return repo.InvoiceCandidates{}, err
	}
	draft, err := s.repos.Garage.CaptureDraft(ctx, ctx.GID, itemID, draftID, now)
	if err != nil {
		return repo.InvoiceCandidates{}, err
	}
	if draft.Task != config.CaptureInvoice || in.Offset < 0 || len(in.Number) > 800 || len(in.Provider) > 1020 || strings.ContainsRune(in.Number+in.Provider, 0) {
		return repo.InvoiceCandidates{}, ErrCaptureReview
	}
	return s.repos.Garage.InvoiceCandidates(ctx, draft, in.Number, in.Provider, in.Offset)
}

func reuseInvoice(ctx Context, tx *ent.Tx, draft *ent.CaptureDraft, source repo.CaptureAttachment, match InvoiceReuse, now time.Time) error {
	if draft.Task != config.CaptureInvoice || match.AttachmentID != draft.AttachmentID || match.VisitID == uuid.Nil || match.Revision < 1 || strings.TrimSpace(match.Number) == "" || len(match.Number) > 800 || strings.ContainsRune(match.Number, 0) {
		return ErrCaptureReview
	}
	var payload CaptureDraftPayload
	if json.Unmarshal([]byte(draft.Payload), &payload) != nil {
		return ErrCaptureReview
	}
	planned, err := planCaptureDecision(draft, payload.Pages, nil, CaptureDecision{Visit: &repo.ServiceVisitInput{}})
	if err != nil {
		return err
	}
	return repo.ReuseCaptureInvoice(ctx, tx, draft, source, match.VisitID, match.Revision, match.Number, planned.key, planned.location, now)
}

func checkInvoiceDecisions(ctx Context, tx *ent.Tx, draft *ent.CaptureDraft, in CaptureConfirmation) error {
	for _, decision := range in.Decisions {
		var number string
		switch visit := (captureDecision{CaptureDecision: decision}).visitInput(); {
		case visit != nil:
			number = visit.InvoiceNumber
		case decision.History != nil:
			if in.ReviewedNumber != nil {
				number = *in.ReviewedNumber
			} else {
				// Clients predating the comparison UI may omit this field. Never
				// interpret omission as the reviewer deliberately clearing a number.
				var payload CaptureDraftPayload
				if json.Unmarshal([]byte(draft.Payload), &payload) != nil {
					return ErrCaptureReview
				}
				for _, field := range payload.Fields {
					if field.Kind == config.CaptureInvoice {
						number = field.Value
						break
					}
				}
			}
		default:
			continue
		}
		if len(number) > 800 || strings.ContainsRune(number, 0) {
			return ErrCaptureReview
		}
		if err := repo.CheckNewInvoice(ctx, tx, draft, number, in.Rejected); err != nil {
			return err
		}
	}
	return nil
}
