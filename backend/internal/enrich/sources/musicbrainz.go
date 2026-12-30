package sources

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

// MediaRecord contains catalog facts only.
type MediaRecord struct {
	Source, Kind, Title, Creator, Publisher, Year, Format, Edition, CatalogNumber, URL string
	Codes                                                                              []string
}

// LookupMusicBrainz uses release search and verifies the returned barcode.
// Requester enforces the process-wide one-request-per-second catalog limit.
func LookupMusicBrainz(ctx context.Context, r Requester, code string) (MediaRecord, bool, error) {
	if !gtin.ValidLabel(code) {
		return MediaRecord{}, false, nil
	}
	query := url.Values{"query": {"barcode:" + code}, "fmt": {"json"}, "limit": {"5"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://musicbrainz.org/ws/2/release/?"+query.Encode(), nil)
	if err != nil {
		return MediaRecord{}, false, err
	}
	req.Header.Set("User-Agent", "HomeBox/1.0 ( https://github.com/sysadminsmedia/homebox )")
	resp, err := r.Do("musicbrainz", req)
	if err != nil {
		return MediaRecord{}, false, err
	}
	defer func() { _ = resp.Body.Close() }()
	var data struct {
		Releases []struct {
			ID, Title, Date, Barcode string
			Artists                  []struct{ Name string } `json:"artist-credit"`
			Labels                   []struct {
				Number string `json:"catalog-number"`
				Label  struct{ Name string }
			} `json:"label-info"`
		}
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&data) != nil {
		return MediaRecord{}, false, errors.New("music catalog unavailable")
	}
	for _, release := range data.Releases {
		id, err := uuid.Parse(release.ID)
		if release.Barcode != code || err != nil {
			continue
		}
		year, _, _ := strings.Cut(release.Date, "-")
		record := MediaRecord{Source: "musicbrainz", Kind: "release", Title: release.Title, Year: year, Codes: []string{code}, URL: "https://musicbrainz.org/release/" + id.String()}
		if len(release.Artists) > 0 {
			record.Creator = release.Artists[0].Name
		}
		if len(release.Labels) > 0 {
			record.CatalogNumber = release.Labels[0].Number
			record.Publisher = release.Labels[0].Label.Name
		}
		return record, true, nil
	}
	return MediaRecord{}, false, nil
}
