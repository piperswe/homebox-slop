package repo

import (
	"errors"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

var (
	ErrServiceRevision       = errors.New("service record changed; reload it and try again")
	ErrStructuredMaintenance = errors.New("this entry has a structured service visit; use the service visit editor")
	ErrServiceInvoice        = errors.New("edit the shared invoice and its allocations together")
	ErrServiceReconciled     = errors.New("undo reconciliation before deleting or changing the historical service lines")
	ErrServiceReading        = errors.New("review the matching reading or confirm the order of a separate same-day observation")
)

type ServiceCommand struct {
	RequestKey       string `json:"requestKey"       schema:"requestKey"`
	ExpectedRevision int    `json:"expectedRevision" schema:"expectedRevision"`
}

type ProviderUpdate struct {
	ServiceCommand
	Name     string `json:"name"`
	Contact  string `json:"contact"`
	Location string `json:"location"`
	Notes    string `json:"notes"`
	DIY      bool   `json:"diy"`
	Retired  bool   `json:"retired"`
}

type ServiceProvider struct {
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
	Name     string    `json:"name"`
	Contact  string    `json:"contact,omitempty"  extensions:"x-nullable,x-omitempty"`
	Location string    `json:"location,omitempty" extensions:"x-nullable,x-omitempty"`
	Notes    string    `json:"notes,omitempty"    extensions:"x-nullable,x-omitempty"`
	DIY      bool      `json:"diy"`
	Retired  bool      `json:"retired"`
}

type EquipmentRoleUpdate struct {
	ServiceCommand
	Name      string `json:"name"`
	Component string `json:"component"`
	Position  string `json:"position"`
	Retired   bool   `json:"retired"`
}

type ServiceRole struct {
	ID        uuid.UUID `json:"id"`
	Revision  int       `json:"revision"`
	Name      string    `json:"name"`
	Component string    `json:"component"`
	Position  string    `json:"position,omitempty" extensions:"x-nullable,x-omitempty"`
	Retired   bool      `json:"retired"`
}

type OperationUpdate struct {
	ServiceCommand
	Definition garage.OperationDefinition `json:"definition"`
	Retired    bool                       `json:"retired"`
}

type ServiceOperationLabel struct {
	DisplayLabel string `json:"displayLabel,omitempty" extensions:"x-nullable,x-omitempty"`
	LabelVariant string `json:"labelVariant,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ServiceOperation struct {
	garage.OperationDefinition
	ServiceOperationLabel
	Aliases   []string `json:"aliases,omitempty" extensions:"x-nullable,x-omitempty"`
	Retired   bool     `json:"retired"`
	Custom    bool     `json:"custom"`
	Suggested bool     `json:"suggested"`
}

type EvidenceLink struct {
	ItemID       *uuid.UUID `json:"itemId,omitempty" extensions:"x-nullable,x-omitempty"`
	AttachmentID uuid.UUID  `json:"attachmentId"`
	Kind         string     `json:"kind"`
}

type ServiceLineInput struct {
	RelatedLine       *ServiceLineRelation            `json:"relatedLine,omitempty"    extensions:"x-nullable,x-omitempty"`
	LineID            *uuid.UUID                      `json:"lineId,omitempty"         extensions:"x-nullable,x-omitempty"`
	OperationKey      string                          `json:"operationKey"`
	OperationRevision int                             `json:"operationRevision"`
	RoleID            *uuid.UUID                      `json:"roleId,omitempty"         extensions:"x-nullable,x-omitempty"`
	Answers           map[string]garage.ServiceAnswer `json:"answers"`
	FollowUp          bool                            `json:"followUp"`
	Notes             string                          `json:"notes"`
	Stock             *[]ServiceStockUse              `json:"stock,omitempty"          extensions:"x-nullable,x-omitempty"`
	PartActions       []ServicePartAction             `json:"partActions,omitempty"    extensions:"x-nullable,x-omitempty"`
	PhysicalTarget    *ServiceComponentTarget         `json:"physicalTarget,omitempty" extensions:"x-nullable,x-omitempty"`
	garage.ServiceBreakdown
}

type ServiceLineRelation struct {
	Index *int `json:"index,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ServiceLineView struct {
	ServiceOperationLabel
	Order int `json:"order"`
	ServiceLineInput
	LineKind      string                     `json:"lineKind"`
	RelatedLineID *uuid.UUID                 `json:"relatedLineId,omitempty" extensions:"x-nullable,x-omitempty"`
	ID            uuid.UUID                  `json:"id"`
	Definition    garage.OperationDefinition `json:"definition"`
}

type VisitReading struct {
	ReadingID      *uuid.UUID               `json:"readingId,omitempty"   extensions:"x-nullable,x-omitempty"`
	MeterID        *uuid.UUID               `json:"meterId,omitempty"     extensions:"x-nullable,x-omitempty"`
	Observation    *garage.UsageObservation `json:"observation,omitempty" extensions:"x-nullable,x-omitempty"`
	ConfirmSameDay bool                     `json:"confirmSameDay"`
}

type ServiceVisitInput struct {
	ReplaceReceiptLines bool `json:"replaceReceiptLines,omitempty" extensions:"x-nullable,x-omitempty"`
	// EditFields is set by the MCP edit adapter to preserve omitted fields.
	// REST replacements leave it nil.
	EditFields map[string]bool `json:"-" swaggerignore:"true"`
	ServiceCommand
	LegacyEntryID     *uuid.UUID `json:"legacyEntryId,omitempty" extensions:"x-nullable,x-omitempty"`
	ConfirmLegacyDate bool       `json:"confirmLegacyDate"`
	Title             string     `json:"title"`
	Notes             string     `json:"notes"`
	Date              string     `json:"date"`
	ProviderID        *uuid.UUID `json:"providerId,omitempty"    extensions:"x-nullable,x-omitempty"`
	InvoiceNumber     string     `json:"invoiceNumber"`
	garage.ServiceCost
	Reading  *VisitReading      `json:"reading,omitempty" extensions:"x-nullable,x-omitempty"`
	Lines    []ServiceLineInput `json:"lines"`
	Evidence []EvidenceLink     `json:"evidence"`
}

type HistoricalServiceInput struct {
	ReplaceReceiptLines bool `json:"replaceReceiptLines,omitempty" extensions:"x-nullable,x-omitempty"`
	ServiceCommand
	Title string `json:"title"`
	Notes string `json:"notes"`
	garage.HistoricalDate
	garage.ServiceCost
	Confidence      string             `json:"confidence"`
	Provenance      string             `json:"provenance"`
	ReportedReading string             `json:"reportedReading"`
	ReadingUnit     string             `json:"readingUnit"`
	ProviderID      *uuid.UUID         `json:"providerId,omitempty" extensions:"x-nullable,x-omitempty"`
	Lines           []ServiceLineInput `json:"lines"`
	Evidence        []EvidenceLink     `json:"evidence"`
}

type ServiceVisit struct {
	ID              uuid.UUID  `json:"id"`
	ItemID          uuid.UUID  `json:"itemId"`
	EntryID         uuid.UUID  `json:"entryId"`
	Revision        int        `json:"revision"`
	Title           string     `json:"title"`
	Notes           string     `json:"notes"`
	Date            string     `json:"date"`
	ProviderID      *uuid.UUID `json:"providerId,omitempty"      extensions:"x-nullable,x-omitempty"`
	ProviderName    string     `json:"providerName,omitempty"    extensions:"x-nullable,x-omitempty"`
	InvoiceID       *uuid.UUID `json:"invoiceId,omitempty"       extensions:"x-nullable,x-omitempty"`
	InvoiceNumber   string     `json:"invoiceNumber,omitempty"   extensions:"x-nullable,x-omitempty"`
	SourceHistoryID *uuid.UUID `json:"sourceHistoryId,omitempty" extensions:"x-nullable,x-omitempty"`
	garage.ServiceCost
	CurrencyExponent int                 `json:"currencyExponent"`
	UnallocatedMinor *int64              `json:"unallocatedMinor,omitempty" extensions:"x-nullable,x-omitempty"`
	Reading          *ServiceReadingView `json:"reading,omitempty"          extensions:"x-nullable,x-omitempty"`
	Lines            []ServiceLineView   `json:"lines"`
	Evidence         []EvidenceLink      `json:"evidence"`
}

type ServiceReadingView struct {
	ID        uuid.UUID `json:"id"`
	MeterID   uuid.UUID `json:"meterId"`
	Value     string    `json:"value"`
	Unit      string    `json:"unit"`
	Dimension string    `json:"dimension"`
}

type HistoricalService struct {
	ID       uuid.UUID `json:"id"`
	ItemID   uuid.UUID `json:"itemId"`
	Revision int       `json:"revision"`
	Title    string    `json:"title"`
	Notes    string    `json:"notes"`
	garage.HistoricalDate
	garage.ServiceCost
	CurrencyExponent  int               `json:"currencyExponent"`
	Confidence        string            `json:"confidence"`
	Provenance        string            `json:"provenance"`
	ReportedReading   string            `json:"reportedReading,omitempty"   extensions:"x-nullable,x-omitempty"`
	ReadingUnit       string            `json:"readingUnit,omitempty"       extensions:"x-nullable,x-omitempty"`
	ProviderID        *uuid.UUID        `json:"providerId,omitempty"        extensions:"x-nullable,x-omitempty"`
	ProviderName      string            `json:"providerName,omitempty"      extensions:"x-nullable,x-omitempty"`
	ReconciledVisitID *uuid.UUID        `json:"reconciledVisitId,omitempty" extensions:"x-nullable,x-omitempty"`
	Lines             []ServiceLineView `json:"lines"`
	Evidence          []EvidenceLink    `json:"evidence"`
}

type ReconcileServiceInput struct {
	ServiceCommand
	Date    string        `json:"date"`
	Reading *VisitReading `json:"reading,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ServiceInvoiceItem struct {
	ItemID  uuid.UUID         `json:"itemId"`
	VisitID *uuid.UUID        `json:"visitId,omitempty" extensions:"x-nullable,x-omitempty"`
	Visit   ServiceVisitInput `json:"visit"`
}

type ServiceInvoiceInput struct {
	Details *[]InvoiceReceiptInput `json:"details,omitempty" extensions:"x-nullable,x-omitempty"`
	ServiceCommand
	Currency   string               `json:"currency"`
	TotalMinor int64                `json:"totalMinor"`
	Number     string               `json:"number"`
	ProviderID *uuid.UUID           `json:"providerId,omitempty" extensions:"x-nullable,x-omitempty"`
	Items      []ServiceInvoiceItem `json:"items"`
	Evidence   []EvidenceLink       `json:"evidence"`
}

type ServiceInvoiceView struct {
	Details          []InvoiceReceiptView `json:"details"`
	ID               uuid.UUID            `json:"id"`
	Revision         int                  `json:"revision"`
	Currency         string               `json:"currency"`
	TotalMinor       int64                `json:"totalMinor"`
	CurrencyExponent int                  `json:"currencyExponent"`
	Number           string               `json:"number"`
	ProviderID       *uuid.UUID           `json:"providerId,omitempty"   extensions:"x-nullable,x-omitempty"`
	ProviderName     string               `json:"providerName,omitempty" extensions:"x-nullable,x-omitempty"`
	Visits           []ServiceVisit       `json:"visits"`
	Evidence         []EvidenceLink       `json:"evidence"`
}
