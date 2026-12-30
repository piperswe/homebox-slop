package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"github.com/google/uuid"
)

func itemRead(_ context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	if rc.Mode == ModePublic {
		return ToolOutput{Value: PublicView(rc).Values}, nil
	}
	// The runner projected the evaluated snapshot. Never read a newer, unprojected item.
	// Only the photo phase, which has no network tools, may see the serial
	// and the member's notes.
	public := maps.Clone(rc.Item.Values)
	maps.DeleteFunc(public, func(key string, _ json.RawMessage) bool { return strings.HasPrefix(key, "files:") })
	if rc.PhaseOne {
		return ToolOutput{Value: public}, nil
	}
	delete(public, serial)
	delete(public, "notes")
	return ToolOutput{Value: public}, nil
}

func tagsTree(ctx context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	tags, err := rc.Repos.Tags.GetAll(ctx, rc.GroupID)
	out := make([]map[string]any, 0, len(tags))
	for _, tag := range tags {
		if rc.Guard.Check(tag.Name) == nil {
			out = append(out, map[string]any{"id": tag.ID, "parentId": tag.ParentID, "name": tag.Name})
		}
	}
	return ToolOutput{Value: out}, err
}

func customFields(ctx context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	names, err := rc.Repos.Entities.GetAllCustomFieldNames(ctx, rc.GroupID)
	var out []string
	for _, name := range names {
		if !privateField.MatchString(name) && !vehicleField.MatchString(name) && rc.Guard.Check(name) == nil {
			out = append(out, name)
		}
	}
	return ToolOutput{Value: out}, err
}

func attachmentsList(ctx context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	rows, err := rc.Repos.Attachments.ListOriginals(ctx, rc.GroupID, rc.EntityID)
	var out []uuid.UUID
	for _, row := range rows {
		if rc.Repos.Attachments.ProductPhoto(ctx, rc.GroupID, row) {
			out = append(out, row.ID)
			rc.Retrieved.AddID(row.ID)
		}
	}
	return ToolOutput{Value: out}, err
}

func photoFull(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	var a struct{ ID uuid.UUID }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	if rc.Repos == nil || rc.Repos.Attachments == nil {
		return ToolOutput{}, errors.New("photo unavailable")
	}
	attachments := rc.Repos.Attachments
	row, err := attachments.GetForEntity(ctx, rc.GroupID, rc.EntityID, a.ID)
	if err != nil || !attachments.ProductPhoto(ctx, rc.GroupID, row) {
		return ToolOutput{}, errors.New("photo unavailable")
	}
	photo, err := attachments.ReadCaptureAttachment(ctx, rc.GroupID, rc.EntityID, a.ID, nil, 32<<20)
	if err != nil || photo.Path != row.Path {
		return ToolOutput{}, errors.New("photo unavailable")
	}
	return ToolOutput{Value: map[string]uuid.UUID{"id": a.ID}, ImageIDs: []uuid.UUID{a.ID}, Images: [][]byte{photo.Data}}, nil
}
