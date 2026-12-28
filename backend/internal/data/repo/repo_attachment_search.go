package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

type AttachmentSearch struct {
	Query        string `json:"query,omitempty"`
	Category     string `json:"category,omitempty"`
	Description  string `json:"description,omitempty"`
	DateFrom     string `json:"dateFrom,omitempty"`
	DateTo       string `json:"dateTo,omitempty"`
	Version      string `json:"version,omitempty"`
	Vendor       string `json:"vendor,omitempty"`
	Platform     string `json:"platform,omitempty"`
	OS           string `json:"os,omitempty"`
	OSVersion    string `json:"osVersion,omitempty"`
	Architecture string `json:"architecture,omitempty"`
	Offset       int    `json:"offset,omitempty"`
	Limit        int    `json:"limit,omitempty"`
}

type AttachmentSearchHit struct {
	ItemAttachment
	EntityID   uuid.UUID `json:"entityId"`
	IsLocation bool      `json:"isLocation"`
}

type AttachmentSearchResult struct {
	Items      []AttachmentSearchHit `json:"items"`
	Total      int                   `json:"total"`
	Categories map[string]int        `json:"categories"`
}

func (r *AttachmentRepo) Search(ctx context.Context, gid, entityID uuid.UUID, filter AttachmentSearch) (AttachmentSearchResult, error) {
	if filter.Offset < 0 || filter.Limit < 0 || filter.Limit > 100 {
		return AttachmentSearchResult{}, ErrInvalidAttachmentDetails
	}
	query := r.db.Attachment.Query().Where(attachment.TypeNEQ(attachment.TypeThumbnail),
		attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
	if entityID != uuid.Nil {
		query.Where(attachment.HasEntityWith(entity.ID(entityID)))
	}
	predicates, err := attachmentSearchPredicates(filter)
	if err != nil {
		return AttachmentSearchResult{}, err
	}
	query.Where(predicates...)
	var facets []struct {
		Type             string     `json:"type"`
		CustomCategoryID *uuid.UUID `json:"custom_category_id"`
		Count            int        `json:"count"`
	}
	if err := query.Clone().GroupBy(attachment.FieldType, attachment.FieldCustomCategoryID).Aggregate(ent.Count()).Scan(ctx, &facets); err != nil {
		return AttachmentSearchResult{}, err
	}
	result := AttachmentSearchResult{Items: []AttachmentSearchHit{}, Categories: map[string]int{}}
	for _, facet := range facets {
		key := facet.Type
		if facet.CustomCategoryID != nil {
			key = facet.CustomCategoryID.String()
		}
		result.Categories[key] = facet.Count
	}
	category, err := attachmentCategoryPredicates(filter)
	if err != nil {
		return AttachmentSearchResult{}, err
	}
	query.Where(category...)
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return AttachmentSearchResult{}, err
	}
	result.Total = total
	limit := filter.Limit
	if limit == 0 {
		limit = 50
	}
	rows, err := query.WithEntity(func(q *ent.EntityQuery) { q.Select(entity.FieldID).WithEntityType() }).WithThumbnail(WithThumbnailRelationships).WithCustomCategory().
		Order(ent.Desc(attachment.FieldCreatedAt), ent.Asc(attachment.FieldID)).Offset(filter.Offset).Limit(limit).All(ctx)
	if err != nil {
		return AttachmentSearchResult{}, err
	}
	for _, row := range rows {
		result.Items = append(result.Items, AttachmentSearchHit{ItemAttachment: ToItemAttachment(row), EntityID: row.Edges.Entity.ID,
			IsLocation: row.Edges.Entity.Edges.EntityType != nil && row.Edges.Entity.Edges.EntityType.IsLocation})
	}
	return result, nil
}

func attachmentSearchPredicates(filter AttachmentSearch) ([]predicate.Attachment, error) {
	var predicates []predicate.Attachment
	apply := func(items ...predicate.Attachment) { predicates = append(predicates, items...) }
	if filter.Query != "" {
		apply(attachment.Or(attachment.TitleContainsFold(filter.Query), attachment.FilenameContainsFold(filter.Query),
			attachment.LegacyFilenameContainsFold(filter.Query), attachment.DescriptionContainsFold(filter.Query)))
	}
	if filter.Description != "" {
		apply(attachment.DescriptionContainsFold(filter.Description))
	}
	if filter.Version != "" {
		apply(attachment.VersionEqualFold(filter.Version))
	}
	if filter.DateFrom != "" || filter.DateTo != "" {
		apply(attachment.DocumentDateNEQ(""))
	}
	for _, bound := range []string{filter.DateFrom, filter.DateTo} {
		if err := attachmentcatalog.ValidateCommon("", bound, "", ""); err != nil {
			return nil, fmt.Errorf("%w: invalid date range", ErrInvalidAttachmentDetails)
		}
	}
	if filter.DateFrom != "" {
		apply(attachment.DocumentDateGTE(filter.DateFrom))
	}
	if filter.DateTo != "" {
		apply(attachment.DocumentDateLTE(filter.DateTo))
	}
	if filter.Vendor != "" {
		apply(func(s *entsql.Selector) {
			s.Where(entsql.P(func(b *entsql.Builder) {
				if s.Dialect() == dialect.Postgres {
					b.WriteString("LOWER(CAST(").Ident(s.C(attachment.FieldMetadata)).WriteString(" AS jsonb)->>'vendor')")
				} else {
					b.WriteString("LOWER(json_extract(").Ident(s.C(attachment.FieldMetadata)).WriteString(", '$.vendor'))")
				}
				b.WriteOp(entsql.OpEQ).Arg(strings.ToLower(filter.Vendor))
			}))
		})
	}
	platform, os, arch := attachmentcatalog.Normalize(filter.Platform), attachmentcatalog.Normalize(filter.OS), attachmentcatalog.Normalize(filter.Architecture)
	switch arch {
	case "amd64", "x64", "x86-64":
		arch = "x86_64"
	case "aarch64":
		arch = "arm64"
	}
	for _, dimension := range []struct {
		value   string
		allowed []string
	}{
		{platform, attachmentcatalog.Platforms}, {os, attachmentcatalog.OperatingSystems}, {arch, attachmentcatalog.Architectures},
	} {
		if dimension.value != "" && !slices.Contains(dimension.allowed, dimension.value) {
			return nil, ErrInvalidAttachmentDetails
		}
	}
	if platform != "" || os != "" || arch != "" || filter.OSVersion != "" {
		apply(func(s *entsql.Selector) {
			table := entsql.Table(attachmenttarget.Table)
			t := entsql.Select(table.C(attachmenttarget.FieldAttachmentID)).From(table)
			for _, field := range []struct{ column, value string }{
				{attachmenttarget.FieldPlatform, platform}, {attachmenttarget.FieldOs, os}, {attachmenttarget.FieldArchitecture, arch},
			} {
				if field.value != "" {
					t.Where(entsql.In(table.C(field.column), field.value, "universal"))
				}
			}
			if filter.OSVersion != "" {
				t.Where(entsql.EQ(table.C(attachmenttarget.FieldOsVersion), attachmentcatalog.Normalize(filter.OSVersion)))
			}
			s.Where(entsql.In(s.C(attachment.FieldID), t))
		})
	}
	return predicates, nil
}

func attachmentCategoryPredicates(filter AttachmentSearch) ([]predicate.Attachment, error) {
	var predicates []predicate.Attachment
	apply := func(items ...predicate.Attachment) { predicates = append(predicates, items...) }
	if filter.Category != "" {
		if _, ok := attachmentcatalog.Get(filter.Category); ok {
			apply(attachment.TypeEQ(attachment.Type(filter.Category)), attachment.CustomCategoryIDIsNil())
		} else if id, err := uuid.Parse(filter.Category); err == nil {
			apply(attachment.CustomCategoryIDEQ(id))
		} else {
			return nil, ErrInvalidAttachmentDetails
		}
	}
	return predicates, nil
}

type AttachmentSuggestionInput struct {
	Filename string     `json:"filename,omitempty"`
	MIME     string     `json:"mimeType,omitempty"`
	EntityID *uuid.UUID `json:"entityId,omitempty"`
}

type AttachmentSuggestion struct {
	Category   string `json:"category"`
	Reason     string `json:"reason"`
	Evidence   string `json:"evidence"`
	Confidence string `json:"confidence"`
}

func suggestionTokens(text string) string {
	return " " + strings.Join(strings.FieldsFunc(attachmentcatalog.Normalize(text), func(r rune) bool {
		return r == '_' || r == '-' || r == '.' || r == '/' || r == ' '
	}), " ") + " "
}

func (r *AttachmentRepo) Suggest(ctx context.Context, gid, userID uuid.UUID, input AttachmentSuggestionInput) ([]AttachmentSuggestion, error) {
	custom, err := r.Categories(ctx, gid, false)
	if err != nil {
		return nil, err
	}
	if input.EntityID != nil {
		exists, err := r.db.Entity.Query().Where(entity.ID(*input.EntityID), entity.HasGroupWith(group.ID(gid))).Exist(ctx)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, &ent.NotFoundError{}
		}
	}
	var hidden []string
	if userID != uuid.Nil {
		preferences, err := r.Preferences(ctx, gid, userID)
		if err != nil {
			return nil, err
		}
		hidden = preferences.Hidden
	}
	tokenized := suggestionTokens(input.Filename)
	result := []AttachmentSuggestion{}
	add := func(id, reason, evidence, confidence string) {
		if !slices.Contains(hidden, id) && !slices.ContainsFunc(result, func(candidate AttachmentSuggestion) bool { return candidate.Category == id }) {
			result = append(result, AttachmentSuggestion{id, reason, evidence, confidence})
		}
	}
	for _, row := range custom {
		if strings.Contains(tokenized, suggestionTokens(row.Name)) {
			add(row.ID.String(), "category_name_match", row.Name, "high")
		}
	}
	for _, rule := range []struct{ category, token string }{
		{"pcb_design", "kicad_pcb"}, {"schematic", "kicad_sch"}, {string(attachment.TypeDriver), ""}, {string(attachment.TypeInvoice), ""},
		{string(attachment.TypeReceipt), ""}, {string(attachment.TypeFirmware), ""}, {string(attachment.TypeDatasheet), ""}, {string(attachment.TypeManual), ""},
		{string(attachment.TypeWarranty), ""}, {string(attachment.TypeBackup), ""}, {string(attachment.TypeScreenshot), ""},
	} {
		token := rule.token
		if token == "" {
			token = rule.category
		}
		if strings.Contains(tokenized, suggestionTokens(token)) {
			add(rule.category, "filename_match", token, "high")
		}
	}
	for _, kind := range []struct{ prefix, category string }{{"audio/", "audio"}, {"image/", "photo"}, {"video/", "video"}} {
		if strings.HasPrefix(strings.ToLower(input.MIME), kind.prefix) {
			add(kind.category, "mime_match", input.MIME, "medium")
		}
	}
	return result, nil
}
