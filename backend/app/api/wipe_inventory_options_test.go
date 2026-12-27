package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const wipeOptionsPath = "/actions/wipe-inventory"

func TestWipeInventoryRejectsMalformedOptionsBody(t *testing.T) {
	tests := map[string]string{
		"truncated":        `{"wipeTags":true`,
		"wrong type":       `{"wipeLocations":"yes"}`,
		"array":            `[]`,
		"null":             `null`,
		"null option":      `{"wipeTags":null}`,
		"scalar":           `true`,
		"multiple values":  `{"wipeTags":true} {"wipeLocations":true}`,
		"trailing junk":    `{} garbage`,
		"whitespace only":  " \n\t",
		"duplicate option": `{"wipeTags":true,"wipeTags":false}`,
		"duplicate case":   `{"wipeTags":true,"WIPETAGS":false}`,
		"unknown option":   `{"wipeTag":true}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			o := newContactOwner(t)
			ctx := t.Context()
			location := o.location("Synthetic shelf", uuid.Nil)
			item := o.item("Synthetic drill", location)
			tag, err := o.a.repos.Tags.Create(ctx, o.gid, repo.TagCreate{Name: "Synthetic tag"})
			require.NoError(t, err)
			rec := garageRequest(o, o.token, http.MethodPost, wipeOptionsPath, "application/json", strings.NewReader(body))
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			_, err = o.a.repos.Entities.GetOneByGroup(ctx, o.gid, item)
			require.NoError(t, err, "invalid options must not delete items")
			_, err = o.a.repos.Entities.GetOneByGroup(ctx, o.gid, location)
			require.NoError(t, err, "invalid options must not delete locations")
			_, err = o.a.repos.Tags.GetOneByGroup(ctx, o.gid, tag.ID)
			require.NoError(t, err, "invalid options must not delete tags")
		})
	}
}

func TestWipeInventoryStillAcceptsValidOptions(t *testing.T) {
	for name, tc := range map[string]struct {
		body                                     string
		wipeLocations, wipeTags, wipeMaintenance bool
	}{
		"empty body":           {},
		"empty object":         {body: `{}`},
		"explicit booleans":    {body: ` {"wipeTags":true,"wipeLocations":true,"wipeMaintenance":false} `, wipeLocations: true, wipeTags: true},
		"selective":            {body: `{"wipeTags":true,"wipeLocations":false}`, wipeTags: true},
		"maintenance":          {body: `{"wipeMaintenance":true}`, wipeMaintenance: true},
		"legacy case matching": {body: `{"WIPETAGS":true}`, wipeTags: true},
	} {
		t.Run(name, func(t *testing.T) {
			o := newContactOwner(t)
			ctx := t.Context()
			location := o.location("Synthetic shelf", uuid.Nil)
			item := o.item("Synthetic drill", location)
			tag, err := o.a.repos.Tags.Create(ctx, o.gid, repo.TagCreate{Name: "Synthetic tag"})
			require.NoError(t, err)
			_, err = o.a.repos.MaintEntry.Create(ctx, o.gid, location, repo.MaintenanceEntryCreate{Name: "Location upkeep", CompletedDate: types.DateFromTime(time.Now())})
			require.NoError(t, err)
			other, err := o.a.repos.Groups.GroupCreate(ctx, "Other collection", o.uid)
			require.NoError(t, err)
			protected, err := o.a.repos.Entities.Create(ctx, other.ID, repo.EntityCreate{Name: "Other group's item", Quantity: 1})
			require.NoError(t, err)
			rec := garageRequest(o, o.token, http.MethodPost, wipeOptionsPath, "application/json", strings.NewReader(tc.body))
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			_, err = o.a.repos.Entities.GetOneByGroup(ctx, o.gid, item)
			require.Error(t, err)
			_, err = o.a.repos.Entities.GetOneByGroup(ctx, o.gid, location)
			if tc.wipeLocations {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			_, err = o.a.repos.Tags.GetOneByGroup(ctx, o.gid, tag.ID)
			if tc.wipeTags {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			entries, err := o.a.repos.MaintEntry.GetMaintenanceByItemID(ctx, o.gid, location, repo.MaintenanceFilters{})
			require.NoError(t, err)
			if tc.wipeMaintenance || tc.wipeLocations {
				require.Empty(t, entries)
			} else {
				require.Len(t, entries, 1)
			}
			_, err = o.a.repos.Entities.GetOneByGroup(ctx, other.ID, protected.ID)
			require.NoError(t, err, "other collection must be untouched")
		})
	}
}

func TestWipeInventoryOwnerAndDemoGuards(t *testing.T) {
	t.Run("member", func(t *testing.T) {
		o := newContactOwner(t)
		_, member := o.member("wipe-non-owner@example.test")
		item := o.item("Synthetic drill", uuid.Nil)
		rec := garageRequest(o, member, http.MethodPost, wipeOptionsPath, "application/json", strings.NewReader(`{"wipeTags":true}`))
		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		_ = o.entity(item)
	})
	t.Run("demo", func(t *testing.T) {
		o := newContactOwner(t, func(c *config.Config) { c.Demo = true })
		item := o.item("Synthetic drill", uuid.Nil)
		rec := garageRequest(o, o.token, http.MethodPost, wipeOptionsPath, "application/json", strings.NewReader(`{}`))
		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		_ = o.entity(item)
	})
}

func TestWipeInventoryRejectsUnboundedOrInterruptedBody(t *testing.T) {
	for name, tc := range map[string]struct {
		body   io.Reader
		status int
	}{
		"oversize":    {body: strings.NewReader(strings.Repeat(" ", 64*1024) + `{}`), status: http.StatusRequestEntityTooLarge},
		"interrupted": {body: io.MultiReader(strings.NewReader(`{"wipeTags":true}`), iotest.ErrReader(errors.New("connection interrupted"))), status: http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			o := newContactOwner(t)
			item := o.item("Synthetic drill", uuid.Nil)
			rec := garageRequest(o, o.token, http.MethodPost, wipeOptionsPath, "application/json", tc.body)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			_ = o.entity(item)
		})
	}
}
