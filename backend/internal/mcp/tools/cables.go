package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func cableFailure(err error) error {
	var history *repo.CableHistoryError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &history):
		// The same change fails again, so there is nothing to refresh or retry.
		return NewStructuredError("conflict", history.Error(), map[string]any{"historyCode": history.Code})
	case errors.Is(err, repo.ErrCableAccess), errors.Is(err, repo.ErrCableDisabled):
		return NewStructuredError("forbidden", "Cable library access required")
	case ent.IsNotFound(err):
		return NewStructuredError("not_found", "Item or cable record not found")
	case errors.Is(err, repo.ErrCableConflict), errors.Is(err, repo.ErrCableAsset), ent.IsConstraintError(err):
		return NewStructuredError("conflict", "Refresh the revision, references and request key before retrying")
	default:
		return NewStructuredError("invalid_request", "Cable command could not be completed")
	}
}

func cableSchema[T any]() map[string]any {
	schema, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[uuid.UUID](): {Type: "string", Format: "uuid"},
		reflect.TypeFor[time.Time](): {Type: "string", Format: "date-time"},
	}})
	if err != nil {
		panic(err)
	}
	// The domain validator enforces conditional fields. Optional fields use
	// Go zero values, just as they do on the REST endpoints.
	optionalCableFields(schema)
	raw, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	var obj map[string]any
	if err = json.Unmarshal(raw, &obj); err != nil {
		panic(err)
	}
	return obj
}
func optionalCableFields(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	s.Required = nil
	for k, p := range s.Properties {
		if k == serviceRequestKey || k == catalogExpectedRevision {
			s.Required = append(s.Required, k)
		}
		optionalCableFields(p)
	}
	optionalCableFields(s.Items)
	for _, sub := range s.AnyOf {
		optionalCableFields(sub)
	}
}

func cableTool[T any](name, description string, item, write bool, run func(services.Context, uuid.UUID, T) (any, error)) ToolDef {
	fields := map[string]any{}
	var required []string
	if item {
		fields["id"] = propSafeID("Inventory item UUID")
		required = append(required, "id")
	}
	hasInput := reflect.TypeFor[T]() != reflect.TypeFor[struct{}]()
	if hasInput {
		fields["input"] = cableSchema[T]()
		required = append(required, "input")
	}
	if write {
		fields[keyDryRun] = propBool("Preview in a rolled-back transaction. Set false explicitly to persist.")
		required = append(required, keyDryRun)
	}
	return ToolDef{Name: name, Description: description, Write: write, InputSchema: schemaObj(fields, required...), Handler: func(ctx context.Context, args map[string]any) (any, error) {
		sc, err := authContext(ctx)
		if err != nil {
			return nil, err
		}
		var id uuid.UUID
		if item {
			id, err = requireUUID(args, "id")
			if err != nil || id == uuid.Nil {
				return nil, NewStructuredError("invalid_request", "Item UUID required")
			}
		}
		var input T
		if hasInput {
			raw, err := json.Marshal(args["input"])
			if err != nil || len(raw) > 512*1024 || len(raw) == 0 || raw[0] != '{' {
				return nil, NewStructuredError("invalid_request", "Expected bounded input object")
			}
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if err = decoder.Decode(&input); err != nil {
				return nil, NewStructuredError("invalid_request", "Invalid cable input")
			}
		}
		if write {
			preview, ok := args[keyDryRun].(bool)
			if !ok {
				return nil, NewStructuredError("invalid_request", "Specify dryRun")
			}
			if preview {
				sc.Context = repo.WithCablePreview(sc.Context)
			}
		}
		out, err := run(sc, id, input)
		if err != nil {
			return nil, cableFailure(err)
		}
		return out, nil
	}}
}

func cableTools(env *Env) []ToolDef {
	return []ToolDef{
		cableTool("cable_definitions_list", "Read connector definitions, property units, methods and presets.", false, false, func(sc services.Context, _ uuid.UUID, _ struct{}) (any, error) {
			return env.Repos.Entities.CableCatalog(sc, sc.GID)
		}),
		cableTool("cable_definition_save", "Save a collection definition as an owner.", false, true, func(sc services.Context, _ uuid.UUID, in repo.CableDefinitionInput) (any, error) {
			return env.Repos.Entities.SaveCableDefinition(sc, sc.GID, in)
		}),
		cableTool("cables_query", "Search inventory with exact path and evidence predicates. Set stock to true for uncut spools. Use offset and limit (1–100). Optional rankText may contact a configured provider.", false, false, func(sc services.Context, _ uuid.UUID, in repo.CableQuery) (any, error) {
			if in.Limit == 0 {
				in.Limit = 25
			}
			return env.Repos.Entities.SearchCables(sc, sc.GID, in)
		}),
		cableTool("cables_counts", "Read Cable Library counts.", false, false, func(sc services.Context, _ uuid.UUID, _ struct{}) (any, error) {
			return env.Repos.Entities.CableCounts(sc, sc.GID)
		}),
		cableTool("cables_export", "Export one profile with evidence, installation history and spool ledger. Use collection backups for a consistent snapshot with attachments and linked records.", true, false, func(sc services.Context, id uuid.UUID, _ struct{}) (any, error) {
			e := env.Repos.Entities
			detail, err := e.CableProfile(sc, sc.GID, id)
			if err != nil {
				return nil, err
			}
			history, err := e.CableHistory(sc, sc.GID, id)
			if err != nil {
				return nil, err
			}
			if history.Revision != detail.Revision {
				return nil, repo.ErrCableConflict
			}
			links, err := e.CableConnections(sc, sc.GID, id)
			if err != nil {
				return nil, err
			}
			out := map[string]any{"version": 1, "detail": detail, "history": history, "connections": links}
			if detail.Profile.Kind == cables.Spool {
				stock, err := e.CableStock(sc, sc.GID, id)
				if err != nil {
					return nil, err
				}
				if stock.Revision != detail.Revision {
					return nil, repo.ErrCableConflict
				}
				out["stock"] = stock
			}
			return out, nil
		}),
		cableTool("cables_get", "Read the revision, endpoints, configurations, channels and paths of one cable.", true, false, func(sc services.Context, id uuid.UUID, _ struct{}) (any, error) {
			return env.Repos.Entities.CableProfile(sc, sc.GID, id)
		}),
		cableTool("cables_profile_save", "Save a complete profile including configurations and paths. Use revision zero for initial creation.", true, true, func(sc services.Context, id uuid.UUID, in repo.CableSave) (any, error) {
			return env.Services.Entities.SaveCable(sc, id, in)
		}),
		cableTool("cables_profile_delete", "Remove a mistaken profile while preserving the item and attachments. Requires expectedRevision and requestKey. Refuses connected or historical profiles.", true, true, func(sc services.Context, id uuid.UUID, in repo.CableProfileDelete) (any, error) {
			err := env.Repos.Entities.DeleteCableProfile(sc, sc.GID, id, in)
			return map[string]any{"id": id}, err
		}),
		cableTool("cables_tests_list", "Read evidence and correction history including private test details.", true, false, func(sc services.Context, id uuid.UUID, _ struct{}) (any, error) {
			return env.Repos.Entities.CableHistory(sc, sc.GID, id)
		}),
		cableTool("cables_test_record", "Record a test or documented claim. Correct a run using correctsId and replacement observation references.", true, true, func(sc services.Context, id uuid.UUID, in repo.CableTestInput) (any, error) {
			return env.Repos.Entities.RecordCableTest(sc, sc.GID, id, in)
		}),
		cableTool("cables_batch_create", "Create units from a template or set split to convert a lot. Omit confirm for preview. Return the unchanged plan as confirm to commit.", true, true, func(sc services.Context, id uuid.UUID, in repo.CableBatch) (any, error) {
			return env.Services.Entities.BatchCables(sc, id, in)
		}),
		cableTool("wire_stock_get", "Read spool balance, measurements and cuts.", true, false, func(sc services.Context, id uuid.UUID, _ struct{}) (any, error) {
			return env.Repos.Entities.CableStock(sc, sc.GID, id)
		}),
		cableTool("wire_stock_record", "Measure remaining millimetres, restock or correct the last measurement.", true, true, func(sc services.Context, id uuid.UUID, in repo.CableMeasurement) (any, error) {
			return env.Repos.Entities.MeasureCable(sc, sc.GID, id, in)
		}),
		cableTool("wire_stock_cut", "Preview a cut or reversal without confirm. Return the unchanged plan as confirm to commit.", true, true, func(sc services.Context, id uuid.UUID, in repo.CableCut) (any, error) {
			return env.Services.Entities.CutCable(sc, id, in)
		}),
		cableTool("cable_ports_list", "Read device ports and connection history for one item.", true, false, func(sc services.Context, id uuid.UUID, _ struct{}) (any, error) {
			return env.Repos.Entities.CableConnections(sc, sc.GID, id)
		}),
		cableTool("cable_ports_delete", "Remove an unused device port using delete_port.", true, true, func(sc services.Context, id uuid.UUID, in repo.ConnectionCommand) (any, error) {
			if in.Action != "delete_port" {
				return nil, cables.ErrInvalid
			}
			return env.Repos.Entities.ChangeConnection(sc, sc.GID, id, in)
		}),
		cableTool("cables_import_preview", "Validate a single profile import using the destination item and revision. Always rolls back. Use collection backups to restore full history.", true, true, func(sc services.Context, id uuid.UUID, in repo.CableSave) (any, error) {
			sc.Context = repo.WithCablePreview(sc.Context)
			return env.Services.Entities.SaveCable(sc, id, in)
		}),
		cableTool("cable_ports_save", "Create or update a device port using save_port.", true, true, func(sc services.Context, id uuid.UUID, in repo.ConnectionCommand) (any, error) {
			if in.Action != "save_port" {
				return nil, cables.ErrInvalid
			}
			return env.Repos.Entities.ChangeConnection(sc, sc.GID, id, in)
		}),
		cableTool("cable_connections_record", "Use connect or disconnect to update an installation without changing inventory location.", true, true, func(sc services.Context, id uuid.UUID, in repo.ConnectionCommand) (any, error) {
			if in.Action != "connect" && in.Action != "disconnect" {
				return nil, cables.ErrInvalid
			}
			return env.Repos.Entities.ChangeConnection(sc, sc.GID, id, in)
		}),
		cableTool("cables_find_compatible", "Find bounded available routes between two sockets. Does not install anything or certify safety.", false, false, func(sc services.Context, _ uuid.UUID, in cables.Finder) (any, error) {
			return env.Repos.Entities.FindCables(sc, sc.GID, in)
		}),
	}
}
