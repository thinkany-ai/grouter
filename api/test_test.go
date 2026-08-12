package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
	"github.com/grouter/grouter/relay"
)

func TestValidateTestResponseWarnsInsteadOfFailingOnNameMismatch(t *testing.T) {
	reply := []relay.Choice{{Index: 0}}

	// An aggregator answering under its own internal id is usable, so the
	// test passes and only flags the difference.
	warning, err := validateTestResponse("glm-5.2", &relay.ChatResponse{Model: "mint-1e01f8", Choices: reply})
	if err != nil {
		t.Fatalf("a name mismatch must not fail the test: %v", err)
	}
	if !strings.Contains(warning, "mint-1e01f8") || !strings.Contains(warning, "glm-5.2") {
		t.Errorf("warning should name both models, got %q", warning)
	}

	// A matching (or date-suffixed) name is silent
	for _, served := range []string{"glm-5.2", "glm-5.2-20260701", ""} {
		warning, err := validateTestResponse("glm-5.2", &relay.ChatResponse{Model: served, Choices: reply})
		if err != nil || warning != "" {
			t.Errorf("served %q: got warning %q, err %v", served, warning, err)
		}
	}
}

// A provider that cannot serve a family at all is reported as untestable for
// it rather than being sent a request it will reject.
func TestRunMediaModelTestRejectsProvidersWithoutMediaSupport(t *testing.T) {
	p := &model.Provider{Type: model.ProviderTypeAnthropic, APIType: model.APITypeAnthropic}
	provider := relay.GetProvider(p)

	for _, modelType := range []string{model.ModelTypeAudio, model.ModelTypeMusic} {
		_, err := runMediaModelTest(provider, p, "some-model", modelType)
		if err == nil {
			t.Fatalf("%s: an adapter without media support should fail the test", modelType)
		}
		if !strings.Contains(err.Error(), "does not support") {
			t.Errorf("%s: unhelpful error %q", modelType, err)
		}
	}
}

// Task-based providers must pass on submission alone — waiting for the file
// would cost money and take minutes.
func TestRunModelTestPrefersTaskSubmissionForMedia(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		w.Write([]byte(`{"request_id":"r"}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeFal, APIType: model.APITypeOther, Key: "k", BaseURL: server.URL}
	for _, modelType := range []string{model.ModelTypeAudio, model.ModelTypeMusic} {
		requests = nil
		if _, err := runModelTest(relay.GetProvider(p), p, "fal-ai/stable-audio", modelType); err != nil {
			t.Fatalf("%s: submission should be enough to pass: %v", modelType, err)
		}
		if len(requests) != 1 {
			t.Errorf("%s: a test must submit once and never poll, got %v", modelType, requests)
		}
	}
}

func TestValidateTestResponseFailsWhenNothingWasGenerated(t *testing.T) {
	if _, err := validateTestResponse("m", nil); err == nil {
		t.Error("an empty response should fail")
	}
	if _, err := validateTestResponse("m", &relay.ChatResponse{Model: "m"}); err == nil {
		t.Error("a response without choices should fail")
	}
}
