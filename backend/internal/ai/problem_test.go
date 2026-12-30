package ai

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	testModel    = "vendor/model"
	endpointPath = "connections[0].endpoint"
)

func realDraft() Settings {
	return Settings{
		Connections: []Connection{{ID: "one", Name: "Main", Provider: protocolOpenAI, Endpoint: "https://api.example.com/v1", Source: sourceSecret, Enabled: true, Timeout: 30, Attempts: 1, Concurrency: 1}},
		Profiles:    []Profile{{ID: "p1", Name: "Text", Connection: "one", Model: testModel, Operation: opEmbed, Dimensions: 8, BatchSize: 8}},
		Assignments: map[string]Assignment{FeatureSearch: {Mode: ModeAssigned, Profile: "p1", Data: []string{fieldQuery, "name"}}},
	}
}

func validateDraft(o Options, s, prior Settings) error {
	gid := uuid.New()
	if err := o.validateConnections(gid, s, prior); err != nil {
		return err
	}
	return o.validateProfiles(gid, s)
}

func TestProblemsNameTheSetting(t *testing.T) {
	require.NoError(t, validateDraft(Options{}, realDraft(), Settings{}))
	half := 3.0
	cases := []struct {
		name   string
		edit   func(*Settings)
		code   string
		path   string
		base   error
		params map[string]string
	}{
		{"name", func(s *Settings) { s.Connections[0].Name = " " }, "connection.name", "connections[0].name", ErrInvalid, nil},
		{"timeout", func(s *Settings) { s.Connections[0].Timeout = 999 }, "connection.timeout", "connections[0].timeout", ErrPolicy, map[string]string{"min": "1", "max": "300"}},
		{"attempts", func(s *Settings) { s.Connections[0].Attempts = 0 }, "connection.attempts", "connections[0].attempts", ErrPolicy, map[string]string{"min": "1", "max": "3"}},
		{"slash", func(s *Settings) { s.Connections[0].Endpoint += "/" }, "connection.endpoint.slash", endpointPath, ErrInvalid, nil},
		{"scheme", func(s *Settings) { s.Connections[0].Endpoint = "ftp://api.example.com/v1" }, "connection.endpoint.scheme", endpointPath, ErrInvalid, nil},
		{"http", func(s *Settings) { s.Connections[0].Endpoint = "http://api.example.com/v1" }, "connection.endpoint.http", endpointPath, ErrInvalid, nil},
		{fieldQuery, func(s *Settings) { s.Connections[0].Endpoint += "?key=1" }, "connection.endpoint.query", endpointPath, ErrInvalid, nil},
		{"user", func(s *Settings) { s.Connections[0].Endpoint = "https://u:p@api.example.com/v1" }, "connection.endpoint.user", endpointPath, ErrInvalid, nil},
		{"private", func(s *Settings) { s.Connections[0].Endpoint = "https://192.168.1.4/v1" }, "connection.endpoint.private", endpointPath, ErrInvalid, nil},
		{"local", func(s *Settings) { s.Connections[0].Local = true }, "connection.local_unavailable", "connections[0].local", ErrPolicy, nil},
		{"provider", func(s *Settings) { s.Connections[0].Provider = "nobody" }, "connection.provider", "connections[0].provider", ErrInvalid, nil},
		{"price", func(s *Settings) { n := int64(-1); s.Connections[0].Prices = map[string]Price{"m": {Request: &n}} }, "connection.price", "connections[0].prices", ErrInvalid, nil},
		{"negative", func(s *Settings) { s.WarningMicros = -1 }, "limits.negative", "warningMicros", ErrInvalid, nil},
		{"warning", func(s *Settings) { s.MonthlyMicros, s.WarningMicros = 10, 11 }, "limits.warning_above_cap", "warningMicros", ErrInvalid, nil},
		{"profile name", func(s *Settings) { s.Profiles[0].Name = "" }, "profile.name", "profiles[0].name", ErrInvalid, nil},
		{"profile connection", func(s *Settings) { s.Profiles[0].Connection = "gone" }, "profile.connection", "profiles[0].connection", ErrMissing, nil},
		{"model", func(s *Settings) { s.Profiles[0].Model = "" }, "profile.model", "profiles[0].model", ErrPolicy, nil},
		{"denied model", func(s *Settings) { s.Connections[0].Deny = []string{testModel} }, "profile.model_not_allowed", "profiles[0].model", ErrPolicy, nil},
		{"batch", func(s *Settings) { s.Profiles[0].BatchSize = 500 }, "profile.range", "profiles[0].batchSize", ErrInvalid, map[string]string{"option": "batchSize", "min": "1", "max": "128"}},
		{"daily", func(s *Settings) { s.Profiles[0].Daily = 20000000 }, "profile.range", "profiles[0].daily", ErrInvalid, map[string]string{"option": "daily", "min": "0", "max": "10000000"}},
		{"temperature", func(s *Settings) {
			s.Profiles[0] = Profile{ID: "p1", Name: "Read", Connection: "one", Model: testModel, Operation: opChat, OutputLimit: 10, OutputMode: "json_object", Temperature: &half}
			s.Assignments = nil
		}, "profile.range", "profiles[0].temperature", ErrInvalid, map[string]string{"option": "temperature", "min": "0", "max": "2"}},
		{"stray option", func(s *Settings) { s.Profiles[0].Regions = 2 }, "profile.unknown_option", "profiles[0]", ErrInvalid, nil},
		{"no profile", func(s *Settings) { s.Assignments[FeatureSearch] = Assignment{Mode: ModeAssigned} }, "assignment.profile", "assignments.search.profile", ErrInvalid, nil},
		{"wrong use", func(s *Settings) { s.Assignments[FeatureTags] = Assignment{Mode: ModeAssigned, Profile: "p1"} }, "assignment.operation", "assignments.tags.profile", ErrInvalid, nil},
		{"data", func(s *Settings) {
			s.Assignments[FeatureSearch] = Assignment{Mode: ModeAssigned, Profile: "p1", Data: []string{classDocuments}}
		}, "assignment.data", "assignments.search.data", ErrPolicy, nil},
		{"off with data", func(s *Settings) {
			s.Assignments[FeatureSearch] = Assignment{Mode: ModeDisabled, Data: []string{fieldQuery}}
		}, "assignment.disabled_data", "assignments.search.mode", ErrInvalid, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := realDraft()
			c.edit(&s)
			err := validateDraft(Options{}, s, Settings{})
			var p *Problem
			require.ErrorAs(t, err, &p)
			require.Equal(t, c.code, p.Code)
			require.Equal(t, c.path, p.Path)
			require.ErrorIs(t, err, c.base)
			if c.params != nil {
				require.Equal(t, c.params, p.Params)
			}
			require.Contains(t, problems, p.Code)
			require.Equal(t, problems[p.Code], err.Error())
		})
	}
}

// The destination of a saved connection stays bound, and says so.
func TestDestinationStaysLocked(t *testing.T) {
	saved := realDraft()
	for _, edit := range []func(*Connection){
		func(c *Connection) { c.Endpoint = "https://other.example.com/v1" },
		func(c *Connection) { c.Source = sourceKeyless },
		func(c *Connection) { c.Provider = providerRouter; c.Endpoint = "https://openrouter.ai/api/v1" },
	} {
		next := realDraft()
		edit(&next.Connections[0])
		err := validateDraft(Options{}, next, saved)
		var p *Problem
		require.ErrorAs(t, err, &p)
		require.Equal(t, "connection.destination_locked", p.Code)
		require.Equal(t, endpointPath, p.Path)
		require.ErrorIs(t, err, ErrConflict)
	}
	// A new ID is a new connection, which is how a mistyped address is fixed.
	next := realDraft()
	next.Connections = append(next.Connections, next.Connections[0])
	next.Connections[1].ID, next.Connections[1].Endpoint = "two", "https://other.example.com/v1"
	require.NoError(t, validateDraft(Options{}, next, saved))
}

// Nothing a caller submits may appear in a problem.
func TestProblemsNeverEchoInput(t *testing.T) {
	const marker = "sk-SECRETMARKER"
	edits := []func(*Settings){
		func(s *Settings) { s.Connections[0].Name = marker + "\n" },
		func(s *Settings) { s.Connections[0].Endpoint = "https://" + marker + ":pw@api.example.com/v1" },
		func(s *Settings) { s.Connections[0].Endpoint = "https://api.example.com/v1?key=" + marker },
		func(s *Settings) { s.Connections[0].Endpoint = "https://" + marker + "/v1/" },
		func(s *Settings) { s.Connections[0].Account = marker },
		func(s *Settings) { s.Connections[0].Source = marker },
		func(s *Settings) { s.Connections[0].Provider = marker },
		func(s *Settings) { s.Connections[0].Allow = []string{marker + "\n"} },
		func(s *Settings) { s.Connections[0].Deny = []string{marker + "\n"} },
		func(s *Settings) { s.Connections[0].Prices = map[string]Price{marker + "\n": {}} },
		func(s *Settings) { s.Profiles[0].Name = marker + "\n" },
		func(s *Settings) { s.Profiles[0].Model = marker + "\n" },
		func(s *Settings) { s.Profiles[0].Connection = marker },
		func(s *Settings) { s.Profiles[0].Operation = marker },
		func(s *Settings) { s.Profiles[0].QueryTask = strings.Repeat(marker, 20) },
		func(s *Settings) { s.Profiles[0].Reasoning = marker },
		func(s *Settings) { s.Assignments[marker] = Assignment{Mode: ModeAssigned} },
		func(s *Settings) { s.Assignments[FeatureSearch] = Assignment{Mode: marker} },
		func(s *Settings) { s.Assignments[FeatureSearch] = Assignment{Mode: ModeAssigned, Profile: marker} },
		func(s *Settings) {
			s.Assignments[FeatureSearch] = Assignment{Mode: ModeAssigned, Profile: "p1", Data: []string{marker}}
		},
	}
	for i, edit := range edits {
		s := realDraft()
		edit(&s)
		err := validateDraft(Options{}, s, Settings{})
		require.Error(t, err, "case %d", i)
		text := err.Error()
		var p *Problem
		if errors.As(err, &p) {
			raw, _ := json.Marshal([]any{p.Code, p.Path, p.Params, p.Error()})
			text += string(raw)
			for k := range p.Params {
				require.Contains(t, problemParams, k)
			}
		}
		require.NotContains(t, text, marker, "case %d", i)
	}
	store := NewStore(fixtureDB(t, config.DriverSqlite3), Options{})
	scope := Scope{Group: uuid.New(), Actor: uuid.New()}
	for _, err := range []error{
		func() error { _, err := store.SetCredential(t.Context(), scope, 0, "one", " "+marker); return err }(),
		func() error {
			_, err := store.SetOverride(t.Context(), scope, 0, "p1", signalVision, marker, "why")
			return err
		}(),
		func() error {
			_, err := store.SetOverride(t.Context(), scope, 0, "p1", marker, marker, "why")
			return err
		}(),
		func() error {
			_, err := store.SetOverride(t.Context(), scope, 0, "p1", signalVision, "unknown", marker+"\n")
			return err
		}(),
	} {
		var p *Problem
		require.ErrorAs(t, err, &p)
		raw, _ := json.Marshal([]any{p.Code, p.Path, p.Params, p.Error()})
		require.NotContains(t, string(raw), marker)
	}
}

func TestOverrideProblems(t *testing.T) {
	store := NewStore(fixtureDB(t, config.DriverSqlite3), Options{})
	scope := Scope{Group: uuid.New(), Actor: uuid.New()}
	for field, expects := range map[string]string{signalVision: "capability", "contextLength": "number", "effectiveDate": "date"} {
		_, err := store.SetOverride(t.Context(), scope, 0, "p1", field, "nonsense", "why")
		var p *Problem
		require.ErrorAs(t, err, &p)
		require.Equal(t, "override.value", p.Code)
		require.Equal(t, expects, p.Params["expects"])
	}
}

func TestChangesAreStableAndValueFree(t *testing.T) {
	active := realDraft()
	require.Empty(t, changes(active, realDraft()))
	// Generated data and equivalent empties are not changes.
	same := realDraft()
	same.Approvals, same.Spaces, same.Destinations, same.Reactivate = map[string]string{"a": "b"}, map[string]Space{"search": {}}, map[string]string{"one": "x"}, []string{"one"}
	same.Connections[0].Allow, same.Connections[0].Prices = []string{}, map[string]Price{}
	require.Empty(t, changes(active, same))

	next := realDraft()
	price := int64(5)
	next.Connections[0].Prices = map[string]Price{testModel: {Request: &price}}
	next.Connections[0].CredentialVersion = 7
	next.Connections = append(next.Connections, Connection{ID: "two", Name: "Main"}, Connection{ID: "0", Name: "Main"})
	next.Profiles[0].BatchSize = 16
	next.Overrides = map[string]map[string]Annotation{"p1": {signalVision: {Value: "supported"}}}
	next.Profiles = append(next.Profiles, Profile{ID: "p2", Name: "Other"})
	next.Assignments[FeatureSearch] = Assignment{Mode: ModeAssigned, Profile: "p1", Data: []string{"name", fieldQuery, "notes"}}
	next.Assignments[FeatureTags] = Assignment{Mode: ModeAssigned, Profile: "p2"}
	next.MonthlyMicros = 9
	got := changes(active, next)
	require.Equal(t, []Change{
		{sectionConnection, kindAdded, "0", "Main", []string{}},
		{sectionConnection, kindChanged, "one", "Main", []string{"credentialVersion", "prices"}},
		{sectionConnection, kindAdded, "two", "Main", []string{}},
		{sectionProfile, kindAdded, "p2", "Other", []string{}},
		{sectionProfile, kindChanged, "p1", "Text", []string{"batchSize", "overrides"}},
		{sectionAssignment, kindChanged, FeatureSearch, FeatureSearch, []string{"data"}},
		{sectionAssignment, kindAdded, FeatureTags, FeatureTags, []string{}},
		{sectionLimits, kindChanged, "", "", []string{"monthlyMicros"}},
	}, got)
	for range 20 {
		require.Equal(t, got, changes(active, next))
	}
	// Pointers are compared by what they hold.
	other := int64(5)
	again := realDraft()
	again.Connections[0].Prices = map[string]Price{testModel: {Request: &other}}
	withPrice := realDraft()
	withPrice.Connections[0].Prices = next.Connections[0].Prices
	require.Empty(t, changes(withPrice, again))
	// Removal, and a reordered data list is not a change.
	gone := realDraft()
	gone.Assignments[FeatureSearch] = Assignment{Mode: ModeAssigned, Profile: "p1", Data: []string{"name", fieldQuery}}
	require.Empty(t, changes(active, gone))
	gone.Assignments = nil
	gone.Profiles = nil
	require.Equal(t, []Change{{sectionProfile, kindRemoved, "p1", "Text", []string{}}, {sectionAssignment, kindRemoved, FeatureSearch, FeatureSearch, []string{}}}, changes(active, gone))
}

func TestUnpricedRequestIsNotAReachedLimit(t *testing.T) {
	require.ErrorIs(t, errUnpriced, ErrBudget)
	require.Equal(t, "unpriced", failureCode(errUnpriced))
	require.Equal(t, "budget", failureCode(ErrBudget))
	require.Equal(t, "daily", failureCode(ErrQuota))
	require.Equal(t, "quota", failureCode(ErrCapacity))
	// Only a limit that refused a request is a used-up allowance.
	for _, err := range []error{reservationRollover, reservationExhausted, reservationMismatch, errPending, &accountingError{op: opReserve}} {
		require.NotErrorIs(t, err, ErrQuota)
		require.NotContains(t, failureCode(err), "daily")
	}
}
