package sources

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Recall is a possible campaign match for a vehicle model year.
type Recall struct {
	Campaign  string `json:"campaign"`
	Component string `json:"component"`
	Summary   string `json:"summary"`
	URL       string `json:"url"`
}

var campaignID = regexp.MustCompile(`^[A-Za-z0-9-]{1,24}$`)

// Recalls accepts a model tuple only. Never use it to infer individual eligibility.
func Recalls(ctx context.Context, r Requester, makeName, model string, year int) ([]Recall, error) {
	makeName, model = strings.TrimSpace(makeName), strings.TrimSpace(model)
	if makeName == "" || model == "" || year < 1950 || year > time.Now().Year()+1 {
		return nil, nil
	}
	if offlineResearch && makeName == "Fictum" && model == "X10" && year == 2024 {
		return []Recall{{Campaign: "DEMO-24", Component: "Exterior lighting", Summary: "The rear lamp may flicker in wet weather. Check the campaign details for affected vehicles.", URL: "https://www.nhtsa.gov/recalls?nhtsaId=DEMO-24"}}, nil
	}
	q := url.Values{"make": {makeName}, "model": {model}, "modelYear": {strconv.Itoa(year)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.nhtsa.gov/recalls/recallsByVehicle?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.Do("nhtsa_recalls", req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var data struct {
		Results []struct{ NHTSACampaignNumber, Component, Summary string }
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&data) != nil {
		return nil, errors.New("NHTSA recall search unavailable")
	}
	var out []Recall
	for _, row := range data.Results {
		if !campaignID.MatchString(row.NHTSACampaignNumber) {
			continue
		}
		summary := []rune(strings.TrimSpace(row.Summary))
		component := []rune(strings.TrimSpace(row.Component))
		out = append(out, Recall{Campaign: row.NHTSACampaignNumber, Summary: string(summary[:min(len(summary), 300)]), Component: string(component[:min(len(component), 120)]), URL: "https://www.nhtsa.gov/recalls?nhtsaId=" + row.NHTSACampaignNumber})
		if len(out) == 10 {
			break
		}
	}
	return out, nil
}
