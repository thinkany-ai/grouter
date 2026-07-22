package relay

import "testing"

func TestAPIEndpointURL(t *testing.T) {
	tests := []struct {
		name     string
		baseURL  string
		endpoint string
		want     string
	}{
		{
			name:     "OpenAI base without version",
			baseURL:  "https://api.openai.com",
			endpoint: "/v1/chat/completions",
			want:     "https://api.openai.com/v1/chat/completions",
		},
		{
			name:     "OpenRouter base with version",
			baseURL:  "https://openrouter.ai/api/v1",
			endpoint: "/v1/chat/completions",
			want:     "https://openrouter.ai/api/v1/chat/completions",
		},
		{
			name:     "base with trailing slash",
			baseURL:  "https://openrouter.ai/api/v1/",
			endpoint: "/v1/chat/completions",
			want:     "https://openrouter.ai/api/v1/chat/completions",
		},
		{
			name:     "full OpenAI endpoint",
			baseURL:  "https://example.com/v1/chat/completions",
			endpoint: "/v1/chat/completions",
			want:     "https://example.com/v1/chat/completions",
		},
		{
			name:     "Anthropic base with version",
			baseURL:  "https://api.anthropic.com/v1",
			endpoint: "/v1/messages",
			want:     "https://api.anthropic.com/v1/messages",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := apiEndpointURL(tt.baseURL, tt.endpoint); got != tt.want {
				t.Fatalf("apiEndpointURL(%q, %q) = %q, want %q", tt.baseURL, tt.endpoint, got, tt.want)
			}
		})
	}
}
