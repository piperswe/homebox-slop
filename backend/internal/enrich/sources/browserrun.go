package sources

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
)

// BrowserRun sends only the final, permitted page URL to Cloudflare.
type BrowserRun struct {
	AccountID string
	Secrets   Secrets
	Client    Requester
}

var accountID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func (br *BrowserRun) render(ctx context.Context, page string) (string, error) {
	if !accountID.MatchString(br.AccountID) {
		return "", errors.New("invalid Browser Run account")
	}
	endpoint := "https://api.cloudflare.com/client/v4/accounts/" + br.AccountID + "/browser-run/markdown"
	data, err := post(ctx, br.Client, br.Secrets, "browser_run", endpoint, map[string]string{"url": page})
	if err != nil {
		return "", err
	}
	var result struct {
		Success bool
		Result  string
	}
	if json.Unmarshal(data, &result) != nil || !result.Success {
		return "", errors.New("could not render the page with Browser Run")
	}
	return result.Result, nil
}
