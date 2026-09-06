package relay

import (
	"io"

	"github.com/grouter/grouter/model"
)

// Provider adapts requests to a specific LLM provider's API format
type Provider interface {
	// Send sends a non-streaming request and returns an OpenAI-compatible response
	Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error)

	// Stream sends a streaming request and writes SSE events to the writer.
	// Returns the captured token usage, if the upstream reported any.
	Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error)
}

// GetProvider selects the adapter based on api_type, with fallback to provider type
func GetProvider(p *model.Provider) Provider {
	adapter := chatAdapterFor(p)
	if p.Type == model.ProviderTypeMiniMax {
		// MiniMax serves speech and music on its own endpoints while chat keeps
		// whichever dialect api_type selected above.
		return &MiniMaxProvider{chat: adapter}
	}
	return adapter
}

// chatAdapterFor resolves the adapter that speaks a provider's request format.
func chatAdapterFor(p *model.Provider) Provider {
	// Web-tool providers have their own protocols. Resolve them by provider
	// type before api_type so a stale/default OpenAI dialect cannot mask the
	// search/fetch adapter.
	switch p.Type {
	case model.ProviderTypeTavily:
		return &TavilyProvider{}
	case model.ProviderTypeExa:
		return &ExaProvider{}
	case model.ProviderTypeSearXNG:
		return &SearXNGProvider{}
	case model.ProviderTypeBrowserbase:
		return &BrowserbaseProvider{}
	}

	// api_type takes precedence
	switch p.APIType {
	case model.APITypeAnthropic:
		return &AnthropicProvider{}
	case model.APITypeOpenAI, model.APITypeOther, model.APITypeOpenAIImage:
		// For Azure and Gemini, use their specific adapters
		switch p.Type {
		case model.ProviderTypeAzure:
			return &AzureProvider{}
		case model.ProviderTypeGemini:
			return &GeminiProvider{}
		case model.ProviderTypeFal:
			return &FalProvider{}
		case model.ProviderTypeKie:
			return &KieProvider{}
		case model.ProviderTypeAPIMart:
			return &APIMartProvider{}
		case model.ProviderTypeReplicate:
			return &ReplicateProvider{}
		case model.ProviderTypeElevenLabs:
			return &ElevenLabsProvider{}
		default:
			return &OpenAIProvider{}
		}
	}

	// Fallback by provider type (backward compat)
	switch p.Type {
	case model.ProviderTypeAnthropic:
		return &AnthropicProvider{}
	case model.ProviderTypeAzure:
		return &AzureProvider{}
	case model.ProviderTypeGemini:
		return &GeminiProvider{}
	case model.ProviderTypeFal:
		return &FalProvider{}
	case model.ProviderTypeKie:
		return &KieProvider{}
	case model.ProviderTypeAPIMart:
		return &APIMartProvider{}
	case model.ProviderTypeReplicate:
		return &ReplicateProvider{}
	case model.ProviderTypeElevenLabs:
		return &ElevenLabsProvider{}
	default:
		return &OpenAIProvider{}
	}
}
