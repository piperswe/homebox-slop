package sources

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

// Snapshot distinguishes the archive viewer from the original bytes.
type Snapshot struct{ Original, ArchivedURL, RawURL, Timestamp string }

// FindSnapshot queries availability only. The caller must separately authorize
// and stage a download from the archive.
func FindSnapshot(ctx context.Context, r Requester, rawURL string) (Snapshot, bool, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || !PublicHost(u.Hostname()) || (u.Scheme != httpsScheme && u.Scheme != "http") {
		return Snapshot{}, false, httputil.ErrDestination
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://archive.org/wayback/available?url="+url.QueryEscape(rawURL), nil)
	if err != nil {
		return Snapshot{}, false, err
	}
	resp, err := r.Do("wayback", req)
	if err != nil {
		return Snapshot{}, false, err
	}
	defer func() { _ = resp.Body.Close() }()
	var result struct {
		Snapshots struct {
			Closest struct {
				Available              bool
				URL, Timestamp, Status string
			}
		} `json:"archived_snapshots"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&result) != nil {
		return Snapshot{}, false, errors.New("archive lookup failed")
	}
	closest := result.Snapshots.Closest
	if !closest.Available || closest.Status != "200" {
		return Snapshot{}, false, nil
	}
	viewer, err := url.Parse(closest.URL)
	_, dateErr := time.Parse("20060102150405", closest.Timestamp)
	if err != nil || dateErr != nil || viewer.Host != "web.archive.org" || viewer.User != nil || (viewer.Scheme != httpsScheme && viewer.Scheme != "http") {
		return Snapshot{}, false, errors.New("invalid archive snapshot")
	}
	return Snapshot{rawURL, closest.URL, "https://web.archive.org/web/" + closest.Timestamp + "id_/" + rawURL, closest.Timestamp}, true, nil
}
