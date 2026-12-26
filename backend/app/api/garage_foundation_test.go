package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A real price-bearing record first ships with structured visits. The fixture
// uses the same restrictive currency reference through the owner REST route.
func TestGarageOwnerCurrencyProtection(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	_, err := o.a.db.Sql().ExecContext(ctx, "CREATE TABLE garage_fixture_price (gid uuid NOT NULL, currency text NOT NULL, FOREIGN KEY(gid, currency) REFERENCES groups(id, currency) ON UPDATE RESTRICT)")
	require.NoError(t, err)
	_, err = o.a.db.Sql().ExecContext(ctx, "INSERT INTO garage_fixture_price VALUES (?, 'usd')", o.gid.String())
	require.NoError(t, err)

	request := httptest.NewRequest(http.MethodPut, "/api/v1/groups", strings.NewReader(`{"name":"Renamed","currency":"EUR"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+o.token)
	response := httptest.NewRecorder()
	o.r.ServeHTTP(response, request)
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "currency cannot change")

	g, err := o.a.repos.Groups.GroupByID(ctx, o.gid)
	require.NoError(t, err)
	require.Equal(t, "USD", g.Currency)
	require.NotEqual(t, "Renamed", g.Name)
}
