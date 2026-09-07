package model

import "testing"

func TestServiceAdapterTypes(t *testing.T) {
	tests := map[string]string{
		ServiceAdapterMCP: ServiceTypeMCP, ServiceAdapterTavily: ServiceTypeWeb,
		ServiceAdapterExa: ServiceTypeWeb, ServiceAdapterSearXNG: ServiceTypeWeb,
		ServiceAdapterE2B: ServiceTypeSandbox, ServiceAdapterCloudflare: ServiceTypeSandbox,
		ServiceAdapterBoxLite: ServiceTypeSandbox, ServiceAdapterBrowserbase: ServiceTypeBrowser,
	}
	for adapter, want := range tests {
		if got := ServiceAdapterType(adapter); got != want {
			t.Errorf("ServiceAdapterType(%q) = %q, want %q", adapter, got, want)
		}
	}
}

func TestServiceValidateRequiresMatchingAdapterAndHTTPAddress(t *testing.T) {
	valid := &Service{Name: "search-primary", ServiceType: ServiceTypeWeb, Adapter: ServiceAdapterTavily, BaseURL: "https://api.tavily.com"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid service rejected: %v", err)
	}

	wrongAdapter := *valid
	wrongAdapter.Adapter = ServiceAdapterE2B
	if err := wrongAdapter.Validate(); err == nil {
		t.Fatal("sandbox adapter must not validate as a web service")
	}

	badAddress := *valid
	badAddress.BaseURL = "localhost:8080"
	if err := badAddress.Validate(); err == nil {
		t.Fatal("relative service address must be rejected")
	}
}

func TestGenerationCatalogExcludesLegacyServiceModelTypes(t *testing.T) {
	for _, modelType := range []string{ModelTypeChat, ModelTypeImage, ModelTypeVideo, ModelTypeAudio, ModelTypeMusic} {
		if !IsGenerationModelType(modelType) {
			t.Errorf("%q should belong to the model catalog", modelType)
		}
	}
	for _, modelType := range []string{ModelTypeSearch, ModelTypeFetch, ModelTypeSandbox, ModelTypeBrowser} {
		if IsGenerationModelType(modelType) {
			t.Errorf("%q should belong to the service catalog", modelType)
		}
	}
}
