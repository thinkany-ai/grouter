package relay

import (
	"io"

	"github.com/grouter/grouter/model"
)

// Provider adapts requests to a specific LLM provider's API format
type Provider interface {
	// Send sends a non-streaming request and returns an OpenAI-compatible response
	Send(channel *model.Channel, req *ChatRequest) (*ChatResponse, error)

	// Stream sends a streaming request and writes SSE events to the writer
	Stream(channel *model.Channel, req *ChatRequest, writer io.Writer, flusher func()) error
}

// GetProvider selects the adapter based on api_type, with fallback to channel type
func GetProvider(ch *model.Channel) Provider {
	// api_type takes precedence
	switch ch.APIType {
	case model.APITypeAnthropic:
		return &AnthropicProvider{}
	case model.APITypeOpenAI:
		// For Azure and Gemini, use their specific adapters
		switch ch.Type {
		case model.ChannelTypeAzure:
			return &AzureProvider{}
		case model.ChannelTypeGemini:
			return &GeminiProvider{}
		default:
			return &OpenAIProvider{}
		}
	}

	// Fallback by channel type (backward compat)
	switch ch.Type {
	case model.ChannelTypeAnthropic:
		return &AnthropicProvider{}
	case model.ChannelTypeAzure:
		return &AzureProvider{}
	case model.ChannelTypeGemini:
		return &GeminiProvider{}
	default:
		return &OpenAIProvider{}
	}
}
