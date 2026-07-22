package relay

import "strings"

// apiEndpointURL appends an API endpoint without duplicating its version prefix.
// It accepts base URLs both with and without a trailing /v1, as commonly copied
// from provider documentation.
func apiEndpointURL(baseURL, endpoint string) string {
	base := strings.TrimRight(baseURL, "/")
	endpoint = "/" + strings.TrimLeft(endpoint, "/")

	if strings.HasSuffix(base, endpoint) {
		return base
	}

	if strings.HasPrefix(endpoint, "/v1/") && strings.HasSuffix(base, "/v1") {
		return base + strings.TrimPrefix(endpoint, "/v1")
	}

	return base + endpoint
}
