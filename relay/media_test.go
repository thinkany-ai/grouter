package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

// Audio schemas differ per model far more than image ones, so the output
// reader has to cope with the file sitting at several depths and under
// several names.
func TestMediaOutputURLsFindsFilesAcrossSchemas(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"fal object", `{"audio":{"url":"https://x/a.mp3"}}`, "https://x/a.mp3"},
		{"fal audio_file", `{"audio_file":{"url":"https://x/b.wav"}}`, "https://x/b.wav"},
		{"bare string", `{"audio_url":"https://x/c.mp3"}`, "https://x/c.mp3"},
		{"replicate output", `{"output":["https://x/d.mp3"]}`, "https://x/d.mp3"},
		{"suno nested list", `{"data":[{"id":"1","audio_url":"https://x/e.mp3"}]}`, "https://x/e.mp3"},
		{"list of objects", `{"audios":[{"url":"https://x/f.mp3"}]}`, "https://x/f.mp3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			urls := mediaOutputURLs(json.RawMessage(tc.body), nil)
			if len(urls) != 1 || urls[0] != tc.want {
				t.Errorf("mediaOutputURLs(%s) = %v, want [%s]", tc.body, urls, tc.want)
			}
		})
	}
}

func TestMediaOutputURLsHonorsOutputFieldOverride(t *testing.T) {
	body := json.RawMessage(`{"audio":{"url":"https://x/wrong.mp3"},"result_track":"https://x/right.mp3"}`)
	urls := mediaOutputURLs(body, map[string]any{"output_field": "result_track"})
	if len(urls) != 1 || urls[0] != "https://x/right.mp3" {
		t.Errorf("output_field override ignored: got %v", urls)
	}
}

func TestMediaOutputURLsReturnsNothingWhenAbsent(t *testing.T) {
	for _, body := range []string{`{"status":"ok"}`, `{"data":[]}`, `not json`, `null`} {
		if urls := mediaOutputURLs(json.RawMessage(body), nil); len(urls) != 0 {
			t.Errorf("mediaOutputURLs(%s) = %v, want none", body, urls)
		}
	}
}

func TestMediaRequestOmitsUnsetParams(t *testing.T) {
	body, err := json.Marshal(MediaRequest{Model: "m", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"model":"m","prompt":"p"}`; string(body) != want {
		t.Errorf("unexpected body: got %s, want %s", body, want)
	}
}

func TestMediaRequestUsesDurationAndAcceptsLegacySeconds(t *testing.T) {
	body, err := json.Marshal(MediaRequest{Model: "m", Prompt: "p", Seconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"model":"m","prompt":"p","duration":"30"}` {
		t.Fatalf("canonical request = %s", body)
	}
	for _, tc := range []struct {
		body string
		want Seconds
	}{
		{`{"model":"m","prompt":"p","duration":20}`, 20},
		{`{"model":"m","prompt":"p","seconds":15}`, 15},
		{`{"model":"m","prompt":"p","duration":10,"seconds":25}`, 10},
	} {
		var req MediaRequest
		if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
			t.Fatal(err)
		}
		if req.Seconds != tc.want {
			t.Fatalf("request %s duration = %v, want %v", tc.body, req.Seconds, tc.want)
		}
	}
}

func TestMediaRequestDefaultsToAsync(t *testing.T) {
	var req MediaRequest
	if err := json.Unmarshal([]byte(`{"model":"m","prompt":"p"}`), &req); err != nil {
		t.Fatal(err)
	}
	if !req.IsAsync() {
		t.Error("an unset async field should mean background execution")
	}
	if err := json.Unmarshal([]byte(`{"model":"m","prompt":"p","async":false}`), &req); err != nil {
		t.Fatal(err)
	}
	if req.IsAsync() {
		t.Error("async: false should mean blocking execution")
	}
}

// A model that produces a fixed length of its own has nothing for a
// per-second price to multiply unless default_seconds fills it in.
func TestMediaBillingSecondsFallsBackToDefault(t *testing.T) {
	req := MediaRequest{AdapterParams: map[string]any{"default_seconds": float64(30)}}
	if got := req.BillingSeconds(); got != 30 {
		t.Errorf("BillingSeconds with no request length = %v, want 30", got)
	}
	req.Seconds = 12
	if got := req.BillingSeconds(); got != 12 {
		t.Errorf("BillingSeconds with a requested length = %v, want 12", got)
	}
}

func TestMediaPricingContextUsesCanonicalDuration(t *testing.T) {
	context := mediaPricingContext(audioKind, &MediaRequest{Seconds: 12})
	if context["duration"] != float64(12) {
		t.Fatalf("duration pricing path = %#v", context["duration"])
	}
	if context["seconds"] != float64(12) {
		t.Fatalf("legacy seconds pricing alias = %#v", context["seconds"])
	}
}

func TestMediaDurationPrefersUpstreamReport(t *testing.T) {
	req := MediaRequest{Seconds: 10}
	if got := mediaDuration(req, &MediaResult{Count: 1, Seconds: 9.5}); got != 9.5 {
		t.Errorf("duration = %v, want the reported 9.5", got)
	}
	// Without a report, the requested length applies to every file
	if got := mediaDuration(req, &MediaResult{Count: 2}); got != 20 {
		t.Errorf("duration = %v, want 20", got)
	}
	if got := mediaDuration(MediaRequest{}, &MediaResult{Count: 1}); got != 0 {
		t.Errorf("duration with nothing to go on = %v, want 0", got)
	}
}

func TestMediaAmountChargesPerFileAndPerSecond(t *testing.T) {
	// 2 tracks at $0.10 each plus 60s at $0.002/s
	if got := mediaAmountMicroUSD(2, 60, 100_000, 2_000); got != 320_000 {
		t.Errorf("amount = %d, want 320000", got)
	}
}

func TestProviderCreditsConvertToCostAndMarkup(t *testing.T) {
	// ElevenLabs v3: 287 credits at $0.10 / 1K = $0.0287.
	cost := creditsAmountMicroUSD(287, 100_000)
	if cost != 28_700 {
		t.Fatalf("credit cost = %d, want 28700 micro-USD", cost)
	}
	// A 1.20x route charges $0.03444.
	charged := markupAmountMicroUSD(cost, &model.ModelRoute{MarkupBPS: 12_000})
	if charged != 34_440 {
		t.Fatalf("marked-up charge = %d, want 34440 micro-USD", charged)
	}
}

func TestUnitBillingIgnoresFlatPrices(t *testing.T) {
	atomic := &model.ProviderModel{
		AudioPriceMicroUSD:          100_000,
		AudioPriceMicroUSDPerSecond: 2_000,
		BillingMode:                 model.BillingModeProviderCredits,
	}
	mode, perFile, perSecond, perKCredits := mediaCostPrices(
		audioKind,
		&model.Provider{Type: model.ProviderTypeElevenLabs},
		atomic,
	)
	if mode != model.BillingModeProviderCredits || perFile != 0 || perSecond != 0 || perKCredits != 100_000 {
		t.Fatalf("ElevenLabs cost config = (%s, %d, %d, %d), want (provider_credits, 0, 0, 100000)", mode, perFile, perSecond, perKCredits)
	}

	atomic.CreditPriceMicroUSDPerK = 75_000
	_, _, _, perKCredits = mediaCostPrices(audioKind, &model.Provider{Type: model.ProviderTypeElevenLabs}, atomic)
	if perKCredits != 75_000 {
		t.Fatalf("custom credit price = %d, want 75000", perKCredits)
	}

	// The provider type only supplies a backward-compatible default. Once an
	// operator selects a mode, even direct ElevenLabs obeys that selection.
	atomic.BillingMode = model.BillingModeMedia
	mode, perFile, perSecond, perKCredits = mediaCostPrices(audioKind, &model.Provider{Type: model.ProviderTypeElevenLabs}, atomic)
	if mode != model.BillingModeMedia || perFile != 100_000 || perSecond != 2_000 || perKCredits != 0 {
		t.Fatalf("explicit media cost config = (%s, %d, %d, %d)", mode, perFile, perSecond, perKCredits)
	}
}

func TestInputCharacterBillingCountsUnicodeText(t *testing.T) {
	req := MediaRequest{Prompt: "你好", Lyrics: "abc", Instructions: "✨"}
	if got := mediaInputCharacters(audioKind, req); got != 2 {
		t.Fatalf("audio input characters = %d, want 2", got)
	}
	if got := mediaInputCharacters(musicKind, req); got != 5 {
		t.Fatalf("music input characters = %d, want 5", got)
	}

	atomic := &model.ProviderModel{
		BillingMode:                 model.BillingModeInputCharacters,
		AudioPriceMicroUSD:          100_000,
		AudioPriceMicroUSDPerSecond: 2_000,
		CreditPriceMicroUSDPerK:     100_000,
	}
	mode, perFile, perSecond, perK := mediaCostPrices(audioKind, &model.Provider{Type: model.ProviderTypeFal}, atomic)
	if mode != model.BillingModeInputCharacters || perFile != 0 || perSecond != 0 || perK != 100_000 {
		t.Fatalf("character cost config = (%s, %d, %d, %d)", mode, perFile, perSecond, perK)
	}
	if got := creditsAmountMicroUSD(mediaInputCharacters(audioKind, req), perK); got != 200 {
		t.Fatalf("character cost = %d micro-USD, want 200", got)
	}

	result := &MediaResult{Credits: 99, CreditsEstimated: true}
	if units, estimated := mediaBillingUsage(audioKind, model.BillingModeInputCharacters, req, result); units != 2 || estimated {
		t.Fatalf("character usage = (%d, %v), want (2, false)", units, estimated)
	}
	if units, estimated := mediaBillingUsage(audioKind, model.BillingModeProviderCredits, req, result); units != 99 || !estimated {
		t.Fatalf("provider usage = (%d, %v), want (99, true)", units, estimated)
	}
	if units, estimated := mediaBillingUsage(audioKind, model.BillingModeMedia, req, result); units != 0 || estimated {
		t.Fatalf("media usage = (%d, %v), want (0, false)", units, estimated)
	}
}

func TestMediaCostMarkupOnlyWhenSellingPricesAreEmpty(t *testing.T) {
	inherited := &model.ModelRoute{MarkupBPS: 12_000}
	if !mediaRouteUsesModelPrices(audioKind, inherited) {
		t.Fatal("an empty route must use provider cost and markup")
	}
	explicit := &model.ModelRoute{AudioPriceMicroUSD: 20_000, MarkupBPS: 12_000}
	if mediaRouteUsesModelPrices(audioKind, explicit) {
		t.Fatal("an explicit selling price must override cost-based markup")
	}
	synthetic := &model.ModelRoute{AudioPriceMicroUSD: 20_000, InheritPrices: true}
	if !mediaRouteUsesModelPrices(audioKind, synthetic) {
		t.Fatal("a directly called atomic model must inherit its calculated provider cost")
	}
}

// A route with no media prices of its own bills at the served model's, the
// same rule chat and image routes follow.
func TestMediaSellingPricesFallBackToModel(t *testing.T) {
	atomic := &model.ProviderModel{
		MusicPriceMicroUSD:          100_000,
		MusicPriceMicroUSDPerSecond: 2_000,
		InputPriceMicroUSDPerM:      5,
		OutputPriceMicroUSDPerM:     7,
	}

	perFile, perSecond, in, out := mediaSellingPrices(musicKind, &model.ModelRoute{}, atomic)
	if perFile != 100_000 || perSecond != 2_000 || in != 5 || out != 7 {
		t.Errorf("unconfigured route = (%d, %d, %d, %d), want the model's prices", perFile, perSecond, in, out)
	}

	// Any non-zero field makes the route authoritative as a group, so a
	// deliberately free per-second rate stays free.
	route := &model.ModelRoute{MusicPriceMicroUSD: 250_000}
	perFile, perSecond, _, _ = mediaSellingPrices(musicKind, route, atomic)
	if perFile != 250_000 || perSecond != 0 {
		t.Errorf("configured route = (%d, %d), want (250000, 0)", perFile, perSecond)
	}
}

// Each family must read and write its own columns; a music route's price
// must never be charged for an audio call.
func TestMediaKindsUseTheirOwnPriceColumns(t *testing.T) {
	atomic := &model.ProviderModel{
		AudioPriceMicroUSD: 11,
		MusicPriceMicroUSD: 22,
	}
	if perFile, _ := audioKind.modelPrices(atomic); perFile != 11 {
		t.Errorf("audio per-file price = %d, want 11", perFile)
	}
	if perFile, _ := musicKind.modelPrices(atomic); perFile != 22 {
		t.Errorf("music per-file price = %d, want 22", perFile)
	}

	route := &model.ModelRoute{AudioPriceMicroUSD: 33, MusicPriceMicroUSD: 44}
	if perFile, _ := audioKind.routePrices(route); perFile != 33 {
		t.Errorf("audio route price = %d, want 33", perFile)
	}
	if perFile, _ := musicKind.routePrices(route); perFile != 44 {
		t.Errorf("music route price = %d, want 44", perFile)
	}

	entry := &model.CallLog{}
	audioKind.setLogUsage(entry, 1, 10, 11, 1)
	musicKind.setLogUsage(entry, 2, 30, 22, 2)
	if entry.AudioCount != 1 || entry.AudioSeconds != 10 || entry.AudioPriceMicroUSD != 11 {
		t.Errorf("audio log columns = (%d, %v, %d)", entry.AudioCount, entry.AudioSeconds, entry.AudioPriceMicroUSD)
	}
	if entry.MusicCount != 2 || entry.MusicSeconds != 30 || entry.MusicPriceMicroUSD != 22 {
		t.Errorf("music log columns = (%d, %v, %d)", entry.MusicCount, entry.MusicSeconds, entry.MusicPriceMicroUSD)
	}
}

func TestMediaURLsToResultTotalsDuration(t *testing.T) {
	result, err := mediaURLsToResult([]string{"https://x/a.mp3", "https://x/b.mp3"}, 15)
	if err != nil {
		t.Fatal(err)
	}
	if result.Count != 2 || result.Seconds != 30 {
		t.Errorf("result = (count %d, seconds %v), want (2, 30)", result.Count, result.Seconds)
	}
	var body struct {
		Data []struct {
			URL string `json:"url"`
		} `json:"data"`
		Seconds float64 `json:"seconds"`
	}
	if err := json.Unmarshal(result.Raw, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 2 || body.Data[0].URL != "https://x/a.mp3" || body.Seconds != 30 {
		t.Errorf("unexpected payload: %s", result.Raw)
	}
}

// A result already stored by the adapter must not be sent through the
// rehosting pass, which would download the gateway's own file and upload it
// again under a second key.
func TestRehostSkipsAlreadyStoredResults(t *testing.T) {
	raw := []byte(`{"data":[{"url":"https://cdn.example.com/a/x.mp3"}]}`)
	got := rehostUnlessStored(&MediaResult{Raw: raw, Stored: true}, "req_1", model.ModelTypeAudio)
	if string(got) != string(raw) {
		t.Errorf("a stored result must pass through untouched, got %s", got)
	}
}

// Inline bytes have nowhere to live without object storage, and the failure
// has to name the fix rather than surfacing as an empty result.
func TestStoreInlineMediaRequiresConfiguredStorage(t *testing.T) {
	result := &MediaResult{
		Inline: []InlineMedia{{Data: []byte("audio"), ContentType: "audio/mpeg"}},
	}
	err := storeInlineMediaTo(&model.StorageConfig{}, result, "req_1", model.ModelTypeAudio)
	if err == nil {
		t.Fatal("inline audio without storage configured must fail")
	}
	if !strings.Contains(err.Error(), "object storage") {
		t.Errorf("error should point at the missing storage, got %q", err)
	}
	// The bytes are left untouched so nothing half-converted escapes
	if result.Stored || len(result.Inline) != 1 {
		t.Errorf("a failed store must not mutate the result: %+v", result)
	}
}

// The happy path: bytes land in storage and the result turns into the same
// hosted-URL shape a URL-returning upstream would have produced.
func TestStoreInlineMediaUploadsAndRewrites(t *testing.T) {
	var gotPath, gotContentType, gotBody string
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotContentType = r.URL.Path, r.Header.Get("Content-Type")
		body := make([]byte, r.ContentLength)
		r.Body.Read(body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer store.Close()

	cfg := &model.StorageConfig{
		Endpoint:        store.URL,
		Region:          "auto",
		Bucket:          "media",
		AccessKeyID:     "AKID",
		SecretAccessKey: "SECRET",
		PublicBaseURL:   "https://cdn.example.com",
		PathPrefix:      "grouter",
	}
	result := &MediaResult{
		Inline:  []InlineMedia{{Data: []byte("fake-mp3"), ContentType: "audio/mpeg"}},
		Seconds: 12,
	}

	if err := storeInlineMediaTo(cfg, result, "req_abc", model.ModelTypeAudio); err != nil {
		t.Fatal(err)
	}
	if gotBody != "fake-mp3" || gotContentType != "audio/mpeg" {
		t.Errorf("uploaded %q as %q", gotBody, gotContentType)
	}
	// The extension follows the content type, not the media family default
	if !strings.HasSuffix(gotPath, "/req_abc-0.mp3") {
		t.Errorf("upload path = %q", gotPath)
	}

	if !result.Stored || len(result.Inline) != 0 || result.Count != 1 {
		t.Errorf("result not converted: %+v", result)
	}
	var body struct {
		Data []struct {
			URL string `json:"url"`
		} `json:"data"`
		Seconds float64 `json:"seconds"`
	}
	if err := json.Unmarshal(result.Raw, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 || !strings.HasPrefix(body.Data[0].URL, "https://cdn.example.com/grouter/") {
		t.Errorf("unexpected payload: %s", result.Raw)
	}
	// The duration the adapter knew must survive into the billed result
	if body.Seconds != 12 || result.Seconds != 12 {
		t.Errorf("duration lost: payload %v, result %v", body.Seconds, result.Seconds)
	}
}

// The gateway directives must never reach the upstream body, where an
// unknown field can fail schema validation outright.
func TestMediaAdapterParamsAreSplitOff(t *testing.T) {
	adapter, upstream := splitAdapterParams(map[string]any{
		"prompt_field": "text",
		"audio_field":  "reference_url",
		"output_field": "result",
		"group_id":     "123",
		"sample_rate":  44100,
	})
	for _, key := range []string{"prompt_field", "audio_field", "output_field", "group_id"} {
		if _, ok := adapter[key]; !ok {
			t.Errorf("%s should configure the adapter", key)
		}
		if _, ok := upstream[key]; ok {
			t.Errorf("%s must not be forwarded upstream", key)
		}
	}
	if upstream["sample_rate"] != 44100 {
		t.Error("a model's own params must still be forwarded")
	}
}
