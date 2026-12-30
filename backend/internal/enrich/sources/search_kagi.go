package sources

import "encoding/json"

// NewKagi uses the v1 search endpoint.
func NewKagi(client Requester, secrets Secrets) SearchBackend {
	return search{"kagi", "https://kagi.com/api/v1/search", client, secrets, func(query string, n int) any {
		return map[string]any{"query": query, "limit": n}
	}, decodeKagi}
}

func decodeKagi(data []byte) ([]SearchHit, error) {
	var response struct{ Data struct{ Search []SearchHit } }
	err := json.Unmarshal(data, &response)
	return response.Data.Search, err
}
