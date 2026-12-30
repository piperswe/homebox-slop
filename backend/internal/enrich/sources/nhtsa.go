package sources

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// VINAccess combines source settings, the effective model grant and caller access.
type VINAccess struct{ Enabled, Serials, Identifiers bool }

// VINRecord is the allowlist of decoded fields suitable for stage inputs.
type VINRecord struct{ Make, Model, ModelYear, Trim, BodyClass, FuelType, PlantCountry string }

var vinPattern = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)

// ValidVIN checks the international VIN alphabet and length.
func ValidVIN(s string) bool { return vinPattern.MatchString(s) }

// DecodeVIN exempts the guarded vehicle's VIN only for the fixed NHTSA URL.
// No redirect, returned identifier, or provider diagnostic reaches the stage.
func DecodeVIN(ctx context.Context, client *Client, vin string, access VINAccess) (VINRecord, error) {
	if !access.Enabled || !access.Serials || !access.Identifiers || !ValidVIN(vin) || !strings.EqualFold(vin, client.guard.vin) {
		return VINRecord{}, ErrPrivateOutbound
	}
	endpoint := "https://vpic.nhtsa.dot.gov/api/vehicles/DecodeVinValues/" + vin + "?format=json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return VINRecord{}, err
	}
	copyClient := *client
	copyClient.guard.vin = ""
	first := true
	resp, err := copyClient.do("nhtsa", req, func(_ context.Context, u *url.URL) error {
		if !first || u.String() != endpoint {
			return ErrPrivateOutbound
		}
		first = false
		return nil
	})
	if err != nil {
		return VINRecord{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var response struct {
		Results []struct {
			VINRecord
			FuelTypePrimary string
		}
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&response) != nil || len(response.Results) == 0 {
		return VINRecord{}, errors.New("NHTSA could not decode vehicle")
	}
	row := response.Results[0]
	result := row.VINRecord
	result.FuelType = row.FuelTypePrimary
	for _, field := range []*string{&result.Make, &result.Model, &result.ModelYear, &result.Trim, &result.BodyClass, &result.FuelType, &result.PlantCountry} {
		if client.guard.Check(*field) != nil {
			*field = ""
		}
	}
	return result, nil
}
