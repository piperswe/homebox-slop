package tools

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	garageImportSource       = "source"
	garageImportReading      = "reading"
	garageImportCategory     = "category"
	garageImportAttachmentID = "attachmentId"
	garageImportAmountMinor  = "amountMinor"
)

// Import writes use the same revision and caller-scoped retry-key contract as
// the Garage UI. They intentionally do not fetch URLs or upload file bytes.
func garageImportSave[T any, R any](env *Env, name, description string, fields map[string]any, required []string, save func(*services.GarageService, services.Context, uuid.UUID, uuid.UUID, T, time.Time) (R, error)) ToolDef {
	fields = maps.Clone(fields)
	fields[serviceRequestKey] = garageRequestKeySchema("Stable, unique retry key; reuse only for an identical request")
	fields[serviceExpectedRevision] = propInt("0 to create, current revision to edit", intPtr(0), nil)
	required = append(required, serviceRequestKey, serviceExpectedRevision)
	settings := schemaObj(fields, required...)
	settings[schemaKeyAdditionalProperties] = false
	return ToolDef{
		Name: name, Description: description + " Omit recordId to create; supply it and the current revision to replace the record's metadata. Omitted optional fields are cleared.",
		Write: true,
		InputSchema: schemaObj(map[string]any{
			"id":              propSafeID("Vehicle item UUID"),
			scheduleRecordArg: propSafeID("Existing record UUID for edit"),
			"settings":        settings,
		}, "id", "settings"),
		Handler: func(ctx context.Context, args map[string]any) (any, error) {
			sc, item, record, err := serviceArgs(ctx, args)
			if err != nil {
				return nil, err
			}
			in, err := decodeUsagePayload[T](args, "settings")
			if err != nil {
				return nil, err
			}
			out, err := save(env.Services.Garage, sc, item, record, in, time.Now())
			return out, garageImportError(err)
		},
	}
}

func garageRequestKeySchema(description string) map[string]any {
	key := propStr(description)
	key["minLength"], key["maxLength"] = 1, 255
	key["pattern"] = `\S`
	return key
}

func garageImportError(err error) error {
	switch {
	case ent.IsNotFound(err):
		return NewStructuredError(errCodeNotFound, "Garage item, record or attachment not found in the active collection")
	case errors.Is(err, repo.ErrOwnershipRevision), errors.Is(err, repo.ErrServiceRevision), errors.Is(err, repo.ErrOwnershipConflict),
		errors.Is(err, repo.ErrGarageRequestConflict), errors.Is(err, repo.ErrServiceReconciled), errors.Is(err, repo.ErrGarageIdentity),
		errors.Is(err, repo.ErrGarageDisabled), errors.Is(err, repo.ErrGarageEmergencyStop), errors.Is(err, garage.ErrStockConflict),
		errors.Is(err, repo.ErrCableIdentity),
		errors.Is(err, repo.ErrVehicleRevision), errors.Is(err, repo.ErrVehicleReview), errors.Is(err, repo.ErrVehicleKind), errors.Is(err, repo.ErrVehicleIneligible):
		return NewStructuredError(errCodeConflict, err.Error())
	case errors.Is(err, garage.ErrOwnershipInput), errors.Is(err, garage.ErrServiceInput),
		errors.Is(err, garage.ErrOwnershipCost), errors.Is(err, garage.ErrUsageInput), errors.Is(err, garage.ErrInstallationInput), errors.Is(err, services.ErrVehicleInput):
		return NewStructuredError(errCodeValidation, err.Error())
	default:
		return err
	}
}

func garageDocumentCategoriesSchema() map[string]any {
	return propEnum("Garage document category", issueTitleField, "purchase_agreement", "build_sheet", "window_sticker",
		"registration", "inspection", "emissions", "service_contract", "recall", "invoice", "manual", "photo", "other")
}

func garageDateFields(fields map[string]any) {
	fields["precision"] = propEnum("Known date precision; do not invent a specific day", "day", "month", "year", "range", "unknown")
	fields["dateFrom"] = propStr("Earliest documented date YYYY-MM-DD")
	fields["dateTo"] = propStr("Latest documented date YYYY-MM-DD")
}

func garageImportTools(env *Env) []ToolDef {
	plate := map[string]any{
		"jurisdiction": propStr("Issuing jurisdiction"), "plate": propStr("Plate identifier"),
		"effectiveOn": propStr("Effective date YYYY-MM-DD"),
	}
	provenance := map[string]any{
		keyPartID: propSafeID("Optional related part UUID"),
		"kind":    propEnum("Type", "previous_owner", "matching_numbers", "originality", "configuration", "other"),
		"subject": propStr("Provenance subject"), garageImportSource: propStr("Source of the evidence"),
		"originality": propEnum("Originality", "original", "restored", "period_correct", "modified", "unknown"),
		"confidence":  propEnum("Confidence", "verified", "reported", "uncertain"),
		"description": propStr("Documented details"),
	}
	garageDateFields(provenance)
	historical := serviceVisitSchema()[schemaKeyProperties].(map[string]any)
	for _, key := range []string{"legacyEntryId", "confirmLegacyDate", "date", "invoiceNumber", garageImportReading, "converted", "conversionSource"} {
		delete(historical, key)
	}
	// Historical records describe evidence, never apply installation or stock changes.
	line := historical["lines"].(map[string]any)[keyItems].(map[string]any)[schemaKeyProperties].(map[string]any)
	delete(line, "stock")
	delete(line, "partActions")
	historical["lines"].(map[string]any)[keyItems].(map[string]any)[schemaKeyAdditionalProperties] = false
	garageDateFields(historical)
	historical["confidence"] = propEnum("Confidence", "verified", "reported", "uncertain")
	historical["provenance"] = propEnum("Source type", "invoice", "service_book", "seller", "recollection", "other")
	historical["reportedReading"] = propStr("Reported reading, exact decimal as text; do not create an authoritative odometer reading")
	historical["readingUnit"] = propStr("Unit of reported reading")
	return []ToolDef{
		{
			Name: "vehicles_ownership_get", Description: "Read private ownership, warranty, registration, provenance and document-link target metadata for a vehicle in the active collection. User authentication required.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Vehicle item UUID")}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.GarageOwnership(sc, id, time.Now())
				return out, garageImportError(err)
			},
		},
		{
			Name: "vehicles_documents_list", Description: "List indexed Garage document metadata and evidence links, with category/search filters and pagination. Does not return document bytes. User authentication required.",
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Vehicle item UUID"), serviceCursor: propSafeID("Next cursor"),
				garageImportCategory: garageDocumentCategoriesSchema(), "search": propStr("Title search"),
				usageLimit: propInt("Page size (1-100)", intPtr(1), intPtr(100)),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				category, _ := getString(args, garageImportCategory)
				search, _ := getString(args, "search")
				limit, _ := getInt(args, usageLimit)
				out, err := env.Services.Garage.GarageDocuments(sc, id, cursor, category, search, limit)
				return out, garageImportError(err)
			},
		},
		garageImportSave(env, "vehicles_document_save", "Index an existing same-collection attachment as vehicle evidence; do not upload duplicates. The original attachment cannot change during an edit.", map[string]any{
			garageImportAttachmentID: propSafeID("Existing attachment UUID"), garageImportCategory: garageDocumentCategoriesSchema(),
			issueTitleField: propStr("Document title"), "documentOn": propStr("Document date YYYY-MM-DD, if known"), keyNotes: propStr("Document notes"),
		}, []string{garageImportAttachmentID, garageImportCategory, issueTitleField}, (*services.GarageService).SaveGarageDocument),
		{
			Name: "vehicles_document_link", Description: "Link an indexed document to an existing Garage record on the same vehicle using its current revision. Reuse requestKey only for identical retries.",
			Write: true,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Vehicle item UUID"), scheduleRecordArg: propSafeID("Garage document UUID"),
				"settings": schemaObj(map[string]any{
					serviceRequestKey: garageRequestKeySchema("Stable unique retry key"),
					"target": schemaObj(map[string]any{
						"kind": propEnum("Evidence target type", "visit", "invoice", "historical_event", "provenance", "renewal", "coverage", "component_observation"),
						"id":   propSafeID("Target record UUID"), serviceExpectedRevision: propInt("Target's current revision", intPtr(0), nil),
					}, "kind", "id", serviceExpectedRevision),
				}, serviceRequestKey, "target"),
			}, "id", scheduleRecordArg, "settings"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, item, record, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.GarageDocumentLinkUpdate](args, "settings")
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.LinkGarageDocument(sc, item, record, in, time.Now())
				return out, garageImportError(err)
			},
		},
		garageImportSave(env, "vehicles_renewal_save", "Record registration, inspection or emissions history.", map[string]any{
			"kind":         propEnum("Renewal type", "registration", "inspection", "emissions"),
			"jurisdiction": propStr("Issuing jurisdiction"), "reference": propStr("Document reference"),
			"effectiveOn": propStr("Effective date YYYY-MM-DD"), "expiresOn": propStr("Expiry date YYYY-MM-DD"),
			keyNotes: propStr("Notes"), "remind": propBool("Enable renewal reminder"),
			"previousId": propSafeID("Previous term for a renewal"), "plate": schemaObj(plate, "jurisdiction", "plate", "effectiveOn"),
		}, []string{"kind", "jurisdiction", "effectiveOn"}, (*services.GarageService).SaveGarageRenewal),
		garageImportSave(env, "vehicles_plate_save", "Record historical license plate periods.", plate,
			[]string{"jurisdiction", "plate", "effectiveOn"}, (*services.GarageService).SaveGaragePlate),
		garageImportSave(env, "vehicles_warranty_save", "Record documented warranty or service-contract terms (not legacy enrollment or wheel warranty adoption).", map[string]any{
			"kind": propEnum("Coverage kind", "factory", "powertrain", "tire", "extended", "aftermarket", "other"),
			"name": propStr("Coverage name"), "provider": propStr("Provider"), "reference": propStr("Contract reference"),
			"claimContact": propStr("Claim contact"), "exclusions": propStr("Exclusions"), keyNotes: propStr("Notes"),
			"remind": propBool("Enable warranty reminder"), "previousId": propSafeID("Previous term"),
			"startsOn": propStr("Start date YYYY-MM-DD"), "expiresOn": propStr("Expiry date YYYY-MM-DD"),
			"durationMonths": propInt("Contract duration months", intPtr(0), nil), "durationDays": propInt("Contract duration days", intPtr(0), nil),
			"lifetime": propBool("Lifetime coverage"), "usageLimit": propStr("Exact decimal usage limit"),
			"usageUnit": propStr("Contract unit"), "usageMode": propEnum("Usage mode", "absolute", "relative"),
			"usageSource": propEnum("Usage source", "meter", "mounted"), "usageInclusive": propBool("Inclusive usage limit"),
			catalogMeterID: propSafeID("Meter UUID"), "baselineReadingId": propSafeID("Baseline reading UUID"),
		}, []string{"kind", "name"}, (*services.GarageService).SaveGarageCoverage),
		garageImportSave(env, "vehicles_provenance_save", "Record sourced ownership or configuration history, preserving uncertainty.", provenance,
			[]string{"kind", "subject", garageImportSource, "originality", "confidence", "precision"}, (*services.GarageService).SaveGarageProvenance),
		{
			Name: "vehicles_historical_service_get", Description: "Read an existing historical service record and its evidence by vehicle item and record UUID.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Vehicle item UUID"), scheduleRecordArg: propSafeID("Historical event UUID")}, "id", scheduleRecordArg),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, item, record, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.HistoricalService(sc, item, record)
				return out, garageImportError(err)
			},
		},
		garageImportSave(env, "vehicles_expense_save", "Record a documented standalone expense or credit. Do not duplicate costs already represented by a service visit, invoice or item purchase.", map[string]any{
			"date": propStr("Documented local date YYYY-MM-DD"), garageImportCategory: propEnum("Cost category", "maintenance", "repair", "modification", "consumables", "registration", "fuel", "charging", "other"),
			"kind": propEnum("Expense kind", "expense", "credit"), issueTitleField: propStr("Expense title"), keyNotes: propStr("Notes"),
			garageImportAmountMinor: propInt("Amount in minor units", intPtr(0), nil), "currency": propStr("Transaction currency"),
			"convertedMinor": propInt("Confirmed amount in collection currency minor units", intPtr(0), nil), "conversionSource": propStr("Source of conversion"),
			garageImportAttachmentID: propSafeID("Existing attachment UUID"), "creditVisitId": propSafeID("Credited visit UUID"),
			"renewalTermId": propSafeID("Related renewal UUID"), "coverageTermId": propSafeID("Related warranty UUID"),
			"projectId": propSafeID("Related project UUID"), "purchaseItemId": propSafeID("Related purchased item UUID"),
		}, []string{"date", garageImportCategory, "kind", issueTitleField}, (*services.GarageService).SaveGarageExpense),
		garageImportSave(env, "vehicles_valuation_save", "Record a dated valuation in the collection currency without changing ownership lifecycle.", map[string]any{
			"date": propStr("Valuation date YYYY-MM-DD"), garageImportAmountMinor: propInt("Amount in collection currency minor units", intPtr(0), nil), garageImportSource: propStr("Valuation evidence or source"),
		}, []string{"date", garageImportAmountMinor, garageImportSource}, (*services.GarageService).OwnershipValuationSave),
		garageImportSave(env, "vehicles_historical_service_save", "Record historical service evidence without inventing exact dates, costs, or meter readings. Does not consume stock or alter installed components.", historical,
			[]string{issueTitleField, "precision", "confidence", "provenance", "payer", "costKind"}, (*services.GarageService).SaveHistoricalService),
	}
}

func vehicleImportProfileTools(env *Env) []ToolDef {
	capabilities := map[string]any{
		"identifierFormat": propEnum("Identifier format", "vin", "frame", "none"),
		"wheelLayout":      propEnum("Wheel arrangement", "none", "inline", "four", "two_front", "two_rear"),
		"propulsion":       propEnum("Propulsion", "combustion", "electric", "hybrid", "human", "electric_assist", "other"),
		"finalDrive":       propEnum("Final drive", "chain", "belt", "shaft", "direct", "other", "none"),
		"suspension":       propEnum("Suspension", "front", "rear", "front_rear", "none", "other"),
		"battery":          propEnum("Battery type", "starter", "traction", "starter_and_traction", "none", "other"),
		"distanceUnit":     propEnum("Distance unit", "mi", "km", "none"),
		"registration":     propBool("Registration applicable"), "ridingHours": propBool("Track riding hours"),
	}
	profile := schemaObj(map[string]any{
		"kind":                  propEnum("Vehicle kind", "automobile", "motorcycle", "bicycle"),
		serviceRequestKey:       garageRequestKeySchema("Stable unique retry key"),
		serviceExpectedRevision: propInt("0 to enable Garage, current revision to edit", intPtr(0), nil),
		"modelYear":             propInt("Documented model year", intPtr(1800), intPtr(2200)),
		"market":                propStr("Market"), "generation": propStr("Generation"), "trim": propStr("Trim"),
		"powertrain": propStr("Powertrain"), "drivetrain": propStr("Drivetrain"), "paintCode": propStr("Paint code"),
		"vin":               propStr("VIN, explicitly empty only if unknown or clearing"),
		"frameNumber":       propStr("Frame number, explicitly empty only if unknown or clearing"),
		"reviewIdentifiers": propBool("Confirm reviewed identifier warnings"),
		"capabilities":      schemaObj(capabilities, "identifierFormat", "wheelLayout", "propulsion", "finalDrive", "suspension", "battery", "distanceUnit", "registration", "ridingHours"),
	}, "kind", serviceRequestKey, serviceExpectedRevision, "vin", "frameNumber")
	profile[schemaKeyAdditionalProperties] = false
	input := schemaObj(map[string]any{"id": propSafeID("Existing inventory item UUID"), "settings": profile}, "id", "settings")
	return []ToolDef{
		{
			Name: "vehicles_definitions", Description: "List available vehicle kinds, default capabilities and capability options.",
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				if _, err := authContext(ctx); err != nil {
					return nil, err
				}
				return env.Services.Garage.VehicleDefinitions(), nil
			},
		},
		{
			Name: "vehicles_profile_preview", Description: "Validate a proposed complete vehicle profile, including identifier warnings, without committing any changes. Read existing identifiers first before editing.",
			InputSchema: input,
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.VehicleUpdate](args, "settings")
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.PreviewVehicle(sc, id, in)
				return out, garageImportError(err)
			},
		},
		{
			Name: "vehicles_profile_save", Description: "Enable Garage for an existing eligible inventory item, or replace a vehicle's full profile with current revision. Preview first, preserve identifiers and all known fields, omit capabilities only for creation. Does not change lifecycle.",
			Write: true, InputSchema: input,
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.VehicleUpdate](args, "settings")
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.SaveVehicle(sc, id, in, time.Now())
				return out, garageImportError(err)
			},
		},
	}
}
