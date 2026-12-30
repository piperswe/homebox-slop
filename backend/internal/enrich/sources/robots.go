package sources

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/temoto/robotstxt"
)

// ErrRobots identifies a denial by robots rules or a forbidden robots redirect.
var ErrRobots = errors.New("page disallowed by robots.txt")

type robotsEntry struct {
	rules   *robotstxt.RobotsData
	expires time.Time
}

func (r *Reader) allowed(ctx context.Context, u *url.URL) error {
	origin := u.Scheme + "://" + u.Host
	r.mu.Lock()
	entry := r.cache[origin]
	r.mu.Unlock()
	if time.Now().After(entry.expires) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/robots.txt", nil)
		if err != nil {
			return err
		}
		source := "fetch"
		if r.client.robotsOnly {
			source = "download"
		}
		resp, err := r.client.Do(source, req)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		rules, err := robotstxt.FromResponse(resp)
		if err != nil {
			return err
		}
		entry = robotsEntry{rules, time.Now().Add(time.Hour)}
		r.mu.Lock()
		r.cache[origin] = entry
		r.mu.Unlock()
	}
	if !entry.rules.TestAgent(u.RequestURI(), UserAgent) || (u.RawPath != "" && !entry.rules.TestAgent(u.Path, UserAgent)) {
		return ErrRobots
	}
	return nil
}
