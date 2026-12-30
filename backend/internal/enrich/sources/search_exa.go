package sources

import (
	"encoding/json"
	"strings"
)

// NewExa requests highlights for the search snippets.
func NewExa(client Requester, secrets Secrets) SearchBackend {
	return search{"exa", "https://api.exa.ai/search", client, secrets, func(query string, n int) any {
		return map[string]any{"query": query, "numResults": n, "contents": map[string]bool{"highlights": true}}
	}, decodeExa}
}

func decodeExa(data []byte) ([]SearchHit, error) {
	var response struct {
		Results []struct {
			Title, URL string
			Highlights []string
		}
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, err
	}
	hits := make([]SearchHit, 0, len(response.Results))
	for _, r := range response.Results {
		hits = append(hits, SearchHit{r.Title, r.URL, strings.Join(r.Highlights, " ")})
	}
	return hits, nil
}
