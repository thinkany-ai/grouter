package relay

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

func TestSecondsAcceptsNumbersAndStrings(t *testing.T) {
	cases := map[string]float64{"8": 8, `"8"`: 8, `"8s"`: 8, "4.5": 4.5, `""`: 0}
	for input, want := range cases {
		var seconds Seconds
		if err := json.Unmarshal([]byte(input), &seconds); err != nil {
			t.Fatalf("unmarshal %s: %v", input, err)
		}
		if float64(seconds) != want {
			t.Errorf("seconds %s = %v, want %v", input, float64(seconds), want)
		}
	}
	var seconds Seconds
	if err := json.Unmarshal([]byte(`"eight"`), &seconds); err == nil {
		t.Error("expected an error for a non-numeric string")
	}
	// Rendered back as a string, the way OpenAI's videos API reports it
	if out, _ := json.Marshal(Seconds(8)); string(out) != `"8"` {
		t.Errorf("marshal = %s, want \"8\"", out)
	}
}

func TestVideoRequestOmitsUnsetParams(t *testing.T) {
	body, err := json.Marshal(VideoRequest{Model: "sora-2", Prompt: "a cat"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"model":"sora-2","prompt":"a cat"}`; string(body) != want {
		t.Errorf("unexpected body: got %s, want %s", body, want)
	}
}

func TestVideoRequestUsesDurationAndAcceptsLegacySeconds(t *testing.T) {
	body, err := json.Marshal(VideoRequest{Model: "m", Prompt: "p", Seconds: 8})
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"model":"m","prompt":"p","duration":"8"}` {
		t.Fatalf("canonical request = %s", body)
	}
	for _, tc := range []struct {
		body string
		want Seconds
	}{
		{`{"model":"m","prompt":"p","duration":12}`, 12},
		{`{"model":"m","prompt":"p","seconds":9}`, 9},
		{`{"model":"m","prompt":"p","duration":7,"seconds":10}`, 7},
	} {
		var req VideoRequest
		if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
			t.Fatal(err)
		}
		if req.Seconds != tc.want {
			t.Fatalf("request %s duration = %v, want %v", tc.body, req.Seconds, tc.want)
		}
	}
}

func TestVideoRequestDefaultsToAsync(t *testing.T) {
	var req VideoRequest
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
		t.Error("async:false should mean blocking execution")
	}
}

func TestCollectMediaURLs(t *testing.T) {
	cases := map[string][]string{
		`"https://a/1.mp4"`:                         {"https://a/1.mp4"},
		`["https://a/1.mp4","https://a/2.mp4"]`:     {"https://a/1.mp4", "https://a/2.mp4"},
		`{"url":"https://a/1.mp4"}`:                 {"https://a/1.mp4"},
		`{"url":["https://a/1.mp4"]}`:               {"https://a/1.mp4"},
		`[{"url":["https://a/1.mp4"]},{"url":"b"}]`: {"https://a/1.mp4", "b"},
		`{"other":"x"}`:                             {},
		`null`:                                      {},
		`""`:                                        {},
	}
	for input, want := range cases {
		got := collectMediaURLs(json.RawMessage(input))
		if len(got) != len(want) {
			t.Errorf("collectMediaURLs(%s) = %v, want %v", input, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("collectMediaURLs(%s) = %v, want %v", input, got, want)
				break
			}
		}
	}
}

func TestSplitAdapterParamsKeepsDirectivesOffTheWire(t *testing.T) {
	adapter, upstream := splitAdapterParams(map[string]any{
		"duration_format":  "seconds",
		"image_field":      "start_image",
		"last_frame_field": "end_image",
		"default_seconds":  float64(5),
		"resolution":       "720p",
		"generate_audio":   true,
	})
	if len(adapter) != 4 || adapter["duration_format"] != "seconds" || adapter["image_field"] != "start_image" || adapter["last_frame_field"] != "end_image" {
		t.Errorf("adapter directives: %v", adapter)
	}
	if len(upstream) != 2 || upstream["resolution"] != "720p" || upstream["generate_audio"] != true {
		t.Errorf("upstream params: %v", upstream)
	}
	if _, leaked := upstream["default_seconds"]; leaked {
		t.Error("a billing directive must never be forwarded upstream")
	}
	if adapter, upstream := splitAdapterParams(nil); adapter != nil || upstream != nil {
		t.Errorf("empty config should split into nothing, got %v / %v", adapter, upstream)
	}
}

func TestBillingSecondsFallsBackToModelDefault(t *testing.T) {
	// A caller that names a length is billed for it
	req := VideoRequest{Seconds: 10, AdapterParams: map[string]any{"default_seconds": float64(5)}}
	if got := req.BillingSeconds(); got != 10 {
		t.Errorf("requested length = %v, want 10", got)
	}
	// A caller that names none gets the model's own fixed length, so a
	// per-second price still has something to multiply
	req = VideoRequest{AdapterParams: map[string]any{"default_seconds": float64(5)}}
	if got := req.BillingSeconds(); got != 5 {
		t.Errorf("default length = %v, want 5", got)
	}
	// Quoted numbers are accepted too
	req = VideoRequest{AdapterParams: map[string]any{"default_seconds": "8"}}
	if got := req.BillingSeconds(); got != 8 {
		t.Errorf("quoted default = %v, want 8", got)
	}
	if got := (&VideoRequest{}).BillingSeconds(); got != 0 {
		t.Errorf("unconfigured = %v, want 0", got)
	}
}

func TestVideoPricingContextUsesCanonicalDuration(t *testing.T) {
	context := videoPricingContext(&VideoRequest{Seconds: 8})
	if context["duration"] != float64(8) {
		t.Fatalf("duration pricing path = %#v", context["duration"])
	}
	if context["seconds"] != float64(8) {
		t.Fatalf("legacy seconds pricing alias = %#v", context["seconds"])
	}
}

func TestVideoParameterizedCostUsesEffectiveRequest(t *testing.T) {
	atomic := &model.ProviderModel{
		Name: "minimax-h3",
		PricingRules: `[
			{"name":"768p i2v","when":{"mode":"image-to-video","resolution":"768p"},"rates":{"per_second_micro_usd":160000}},
			{"name":"2K i2v","when":{"mode":"image-to-video","resolution":"2K","generate_audio":true},"rates":{"per_second_micro_usd":260000}}
		]`,
	}
	req := &VideoRequest{
		Resolution:  "2k",
		ImageList:   []string{"https://example.com/frame.png"},
		ExtraParams: map[string]any{"generate_audio": true, "mode": "text-to-video"},
	}
	pricing, err := resolveModelPricing(atomic, videoPricingContext(req))
	if err != nil {
		t.Fatal(err)
	}
	if pricing.Rates.PerSecondMicroUSD == nil || *pricing.Rates.PerSecondMicroUSD != 260000 || pricing.RuleName != "2K i2v" {
		t.Fatalf("resolved pricing = %#v", pricing)
	}
	if !strings.Contains(pricing.Params, `"resolution":"2k"`) || !strings.Contains(pricing.Params, `"generate_audio":true`) {
		t.Fatalf("pricing params = %s", pricing.Params)
	}

	// Model params are defaults: a caller's canonical top-level value still
	// wins for pricing and for the eventual provider request.
	req.ExtraParams = map[string]any{"resolution": "768p", "generate_audio": true}
	pricing, err = resolveModelPricing(atomic, videoPricingContext(req))
	if err != nil || pricing.Rates.PerSecondMicroUSD == nil || *pricing.Rates.PerSecondMicroUSD != 260000 || pricing.RuleName != "2K i2v" {
		t.Fatalf("caller resolution pricing = %#v, %v", pricing, err)
	}

	req.ExtraParams = nil
	req.Resolution = "1080p"
	if _, err := resolveModelPricing(atomic, videoPricingContext(req)); err == nil {
		t.Fatal("an unpriced resolution must be rejected before submission")
	}
}

func TestVideoFlatCostRemainsCompatible(t *testing.T) {
	atomic := &model.ProviderModel{Name: "legacy-video", VideoPriceMicroUSD: 10, VideoPriceMicroUSDPerSecond: 20}
	pricing, err := resolveModelPricing(atomic, videoPricingContext(&VideoRequest{}))
	if err != nil || pricing != nil {
		t.Fatalf("legacy flat pricing should use scalar fields, got %#v, %v", pricing, err)
	}
}

func TestMergeVideoRequestParamsLetsCallerWin(t *testing.T) {
	merged := mergeRequestParams(
		map[string]any{"resolution": "768p"},
		map[string]any{"resolution": "2K", "generate_audio": true},
	)
	if merged["resolution"] != "2K" || merged["generate_audio"] != true {
		t.Fatalf("merged params = %#v", merged)
	}
}

func TestApplyVideoDefaultDurationPromotesConfiguredValue(t *testing.T) {
	params := map[string]any{"duration": "5s", "resolution": "720p"}
	var seconds Seconds
	if err := applyVideoDefaultDuration(&seconds, params); err != nil {
		t.Fatal(err)
	}
	if seconds != 5 {
		t.Fatalf("duration = %v, want 5", seconds)
	}
	if _, exists := params["duration"]; exists {
		t.Fatalf("canonicalized duration must not remain in provider defaults: %#v", params)
	}
	if params["resolution"] != "720p" {
		t.Fatalf("unrelated defaults changed: %#v", params)
	}

	seconds = 8
	params["duration"] = float64(5)
	if err := applyVideoDefaultDuration(&seconds, params); err != nil {
		t.Fatal(err)
	}
	if seconds != 8 {
		t.Fatalf("caller duration = %v, want 8", seconds)
	}
}

func TestFalVideoDefaultDurationAndCallerPrecedence(t *testing.T) {
	configured := &VideoRequest{
		Model:       "fal-ai/veo3",
		Prompt:      "a harbor",
		ExtraParams: map[string]any{"duration": float64(5)},
	}
	if err := applyVideoDefaultDuration(&configured.Seconds, configured.ExtraParams); err != nil {
		t.Fatal(err)
	}
	_, body, err := falBuildVideoRequest(configured)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["duration"] != "5s" {
		t.Fatalf("configured duration = %#v, want 5s", payload["duration"])
	}

	caller := &VideoRequest{
		Model:       "fal-ai/veo3",
		Prompt:      "a harbor",
		Seconds:     8,
		ExtraParams: map[string]any{"duration": float64(5)},
	}
	if err := applyVideoDefaultDuration(&caller.Seconds, caller.ExtraParams); err != nil {
		t.Fatal(err)
	}
	_, body, err = falBuildVideoRequest(caller)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["duration"] != "8s" {
		t.Fatalf("caller duration = %#v, want 8s", payload["duration"])
	}
}

func TestEffectiveVideoModeAndUpstreamVariants(t *testing.T) {
	if got := effectiveVideoMode(&VideoRequest{Mode: "I2V", Params: map[string]any{"mode": "r2v"}}); got != "image-to-video" {
		t.Fatalf("explicit mode = %q", got)
	}
	if got := effectiveVideoMode(&VideoRequest{Params: map[string]any{"mode": "R2V"}}); got != "reference-to-video" {
		t.Fatalf("legacy params mode = %q", got)
	}
	if got := effectiveVideoMode(&VideoRequest{ImageList: []string{"frame.png"}}); got != "image-to-video" {
		t.Fatalf("derived image mode = %q", got)
	}
	if got := effectiveVideoMode(&VideoRequest{ReferenceAudioList: []string{"voice.mp3"}}); got != "reference-to-video" {
		t.Fatalf("derived reference mode = %q", got)
	}
	if got := effectiveVideoMode(&VideoRequest{Mode: "t2v", ReferenceImageList: []string{"subject.png"}}); got != "reference-to-video" {
		t.Fatalf("canonical references must win over compatibility mode = %q", got)
	}
	if got := effectiveVideoMode(&VideoRequest{}); got != "text-to-video" {
		t.Fatalf("derived text mode = %q", got)
	}

	atomic := &model.ProviderModel{
		Name:        "minimax-h3",
		ExtraParams: `{"resolution":"768p","generate_audio":false}`,
		UpstreamVariants: `[
			{"mode":"text-to-video","upstream_model":"minimax/h3/text-to-video"},
			{"mode":"image-to-video","upstream_model":"minimax/h3/image-to-video"},
			{"mode":"reference-to-video","upstream_model":"minimax/h3/reference-to-video","params":{"resolution":"2K","image_field":"reference_image_urls"}}
		]`,
	}
	upstream, edit, params, err := resolveVideoUpstream(atomic, "r2v")
	if err != nil {
		t.Fatal(err)
	}
	if upstream != "minimax/h3/reference-to-video" || edit != upstream {
		t.Fatalf("selected endpoints = %q / %q", upstream, edit)
	}
	if params["resolution"] != "2K" || params["generate_audio"] != false || params["image_field"] != "reference_image_urls" {
		t.Fatalf("effective variant params = %#v", params)
	}
	if _, _, _, err := resolveVideoUpstream(atomic, "video-to-video"); err == nil {
		t.Fatal("an unconfigured mode must be rejected")
	}
}

func TestCanonicalFlatVideoReferencesNormalizeAndExposePricingPaths(t *testing.T) {
	req := &VideoRequest{
		ReferenceImageURLs: []any{"https://example.com/front.png", "https://example.com/side.png"},
		ReferenceAudioURLs: "https://example.com/voice.mp3",
		ReferenceVideoURLs: []string{"https://example.com/motion.mp4"},
	}
	if err := normalizeVideoInputs(req); err != nil {
		t.Fatal(err)
	}
	if len(req.ReferenceImageList) != 2 || len(req.ReferenceAudioList) != 1 || len(req.ReferenceVideoList) != 1 {
		t.Fatalf("normalized inputs = %#v / %#v / %#v", req.ReferenceImageList, req.ReferenceAudioList, req.ReferenceVideoList)
	}
	if got := effectiveVideoMode(req); got != "reference-to-video" {
		t.Fatalf("derived mode = %q", got)
	}

	context := videoPricingContext(req)
	if images, ok := context["reference_image_urls"].([]string); !ok || len(images) != 2 {
		t.Fatalf("canonical reference pricing path = %#v", context["reference_image_urls"])
	}
	inputs, ok := context["inputs"].(map[string]any)
	if !ok || len(inputs["reference_images"].([]string)) != 2 {
		t.Fatalf("compatibility input pricing paths = %#v", context["inputs"])
	}
	references, ok := context["references"].(map[string]any)
	if !ok || len(references["images"].([]string)) != 2 || len(references["audio"].([]string)) != 1 || len(references["videos"].([]string)) != 1 {
		t.Fatalf("canonical pricing paths = %#v", context["references"])
	}
	params, ok := context["params"].(map[string]any)
	if !ok || len(params["reference_image_urls"].([]string)) != 2 {
		t.Fatalf("legacy pricing aliases = %#v", context["params"])
	}
	legacy := &VideoRequest{Inputs: &VideoInputs{ReferenceAudio: []any{"https://example.com/legacy.mp3"}}}
	if err := normalizeVideoInputs(legacy); err != nil {
		t.Fatal(err)
	}
	if len(legacy.ReferenceAudioList) != 1 || effectiveVideoMode(legacy) != "reference-to-video" {
		t.Fatalf("legacy references were not normalized: %#v", legacy.ReferenceAudioList)
	}
}

func TestCanonicalVideoKeyframesNormalizeAndExposePricingPaths(t *testing.T) {
	req := &VideoRequest{
		FirstImageURL: "https://example.com/first.png",
		LastImageURL:  "https://example.com/last.png",
	}
	if err := normalizeVideoInputs(req); err != nil {
		t.Fatal(err)
	}
	if len(req.ImageList) != 1 || req.LastFrame != "https://example.com/last.png" || effectiveVideoMode(req) != "image-to-video" {
		t.Fatalf("normalized keyframes = %#v / %q", req.ImageList, req.LastFrame)
	}
	context := videoPricingContext(req)
	if context["first_image_url"] != "https://example.com/first.png" || context["last_image_url"] != "https://example.com/last.png" {
		t.Fatalf("canonical keyframe pricing paths = %#v / %#v", context["first_image_url"], context["last_image_url"])
	}
	inputs, ok := context["inputs"].(map[string]any)
	if !ok || inputs["first_frame"] != "https://example.com/first.png" || inputs["last_frame"] != "https://example.com/last.png" {
		t.Fatalf("keyframe pricing paths = %#v", context["inputs"])
	}
}

func TestVideoInputsRequireFirstFrameBeforeLastFrame(t *testing.T) {
	req := &VideoRequest{LastImageURL: "https://example.com/last.png"}
	if err := normalizeVideoInputs(req); err == nil || !strings.Contains(err.Error(), "requires first_image_url") {
		t.Fatalf("expected a last-frame validation error, got %v", err)
	}
}

func TestVideoInputsRejectMixedKeyframesAndReferences(t *testing.T) {
	req := &VideoRequest{
		FirstImageURL:      "https://example.com/first.png",
		ReferenceImageURLs: []string{"https://example.com/subject.png"},
	}
	if err := normalizeVideoInputs(req); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("expected an ambiguous-input validation error, got %v", err)
	}
}

func TestFalVideoVariantCanMapMultipleReferenceImages(t *testing.T) {
	req := &VideoRequest{
		Model:         "minimax/h3/reference-to-video",
		EditModel:     "minimax/h3/reference-to-video",
		Prompt:        "keep the character identity",
		ImageList:     []string{"https://example.com/front.png", "https://example.com/side.png"},
		AdapterParams: map[string]any{"image_field": "reference_image_urls"},
	}
	upstream, body, err := falBuildVideoRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if upstream != req.Model {
		t.Fatalf("selected upstream = %q", upstream)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	references, ok := payload["reference_image_urls"].([]any)
	if !ok || len(references) != 2 {
		t.Fatalf("reference images = %#v", payload["reference_image_urls"])
	}
	if _, leaked := payload["image_url"]; leaked {
		t.Fatalf("default image field leaked: %#v", payload)
	}
}

func TestFalVideoMapsCanonicalReferences(t *testing.T) {
	generateAudio := true
	req := &VideoRequest{
		Model:              "minimax/h3/reference-to-video",
		Prompt:             "keep the character identity",
		AspectRatio:        "16:9",
		Resolution:         "2K",
		GenerateAudio:      &generateAudio,
		ReferenceImageList: []string{"https://example.com/front.png"},
		ReferenceAudioList: []string{"https://example.com/voice.mp3"},
		ReferenceVideoList: []string{"https://example.com/motion.mp4"},
	}
	_, body, err := falBuildVideoRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"reference_image_urls", "reference_audio_urls", "reference_video_urls"} {
		values, ok := payload[field].([]any)
		if !ok || len(values) != 1 {
			t.Fatalf("%s = %#v", field, payload[field])
		}
	}
	if payload["aspect_ratio"] != "16:9" || payload["resolution"] != "2K" || payload["generate_audio"] != true {
		t.Fatalf("common canonical fields = %#v", payload)
	}
}

func TestFalVideoBillsModelDefaultLengthWithoutForwardingIt(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{"video":{"url":"https://v3.fal.media/clip.mp4"}}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeFal, Key: "k", BaseURL: server.URL}
	// A 480p model that always renders 5s clips: resolution goes upstream,
	// default_seconds only prices the result.
	req := &VideoRequest{
		Model:         "fal-ai/wan/v2.2-a14b/text-to-video",
		Prompt:        "a quiet harbor",
		ExtraParams:   map[string]any{"resolution": "480p"},
		AdapterParams: map[string]any{"default_seconds": float64(5)},
	}
	result, err := (&FalProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if gotBody["resolution"] != "480p" {
		t.Errorf("model input not forwarded: %v", gotBody)
	}
	if _, leaked := gotBody["default_seconds"]; leaked {
		t.Errorf("billing directive leaked upstream: %v", gotBody)
	}
	if _, sent := gotBody["duration"]; sent {
		t.Errorf("an unrequested duration must not be forwarded: %v", gotBody)
	}
	if result.Seconds != 5 {
		t.Errorf("billable seconds = %v, want 5", result.Seconds)
	}
	// 5s × $0.08/s = $0.40
	if cost := videoAmountMicroUSD(result.VideoCount, videoDuration(*req, result), 0, 80_000); cost != 400_000 {
		t.Errorf("cost = %d µ$, want 400000", cost)
	}
}

func TestVideoBillingAmounts(t *testing.T) {
	// Upstream reported no duration: fall back to requested seconds × clips
	req := VideoRequest{Seconds: 8}
	if got := videoDuration(req, &VideoResult{VideoCount: 2}); got != 16 {
		t.Errorf("fallback duration = %v, want 16", got)
	}
	// A reported duration always wins
	if got := videoDuration(req, &VideoResult{VideoCount: 2, Seconds: 10}); got != 10 {
		t.Errorf("reported duration = %v, want 10", got)
	}
	if got := videoDuration(VideoRequest{}, &VideoResult{VideoCount: 1}); got != 0 {
		t.Errorf("unknown duration = %v, want 0", got)
	}
	// $0.50 per clip + $0.40 per second over 8 seconds = $3.70
	if got := videoAmountMicroUSD(1, 8, 500_000, 400_000); got != 3_700_000 {
		t.Errorf("cost = %d, want 3700000", got)
	}
}

func TestVideoSellingPricesFallBackToModel(t *testing.T) {
	atomic := &model.ProviderModel{VideoPriceMicroUSD: 100, VideoPriceMicroUSDPerSecond: 200}
	video, perSecond, _, _ := videoSellingPrices(&model.ModelRoute{}, atomic)
	if video != 100 || perSecond != 200 {
		t.Errorf("unpriced route should bill at the model's prices, got %d/%d", video, perSecond)
	}
	route := &model.ModelRoute{VideoPriceMicroUSDPerSecond: 900}
	video, perSecond, _, _ = videoSellingPrices(route, atomic)
	if video != 0 || perSecond != 900 {
		t.Errorf("a priced route is authoritative as a group, got %d/%d", video, perSecond)
	}
}

func TestVideoEnvelope(t *testing.T) {
	created := time.Unix(1753420000, 0)
	completed := time.Unix(1753420120, 0)
	task := &model.GenerationTask{
		ID:          "video_abc",
		CallType:    model.ModelTypeVideo,
		Model:       "veo-3",
		Status:      model.TaskStatusQueued,
		RequestJSON: `{"model":"veo-3","prompt":"a cat","seconds":"8","size":"1280x720"}`,
		CreatedAt:   created,
	}

	queued := videoEnvelope(task)
	if queued["object"] != "video" || queued["status"] != model.TaskStatusQueued || queued["progress"] != 0 {
		t.Errorf("queued envelope: %v", queued)
	}
	if queued["seconds"] != "8" || queued["size"] != "1280x720" {
		t.Errorf("request parameters not echoed: %v", queued)
	}
	if _, ok := queued["data"]; ok {
		t.Errorf("a queued video should carry no data: %v", queued)
	}

	task.Status = model.TaskStatusCompleted
	task.ResultJSON = `{"created":1753420120,"data":[{"url":"https://cdn.example/clip.mp4"}],"seconds":8}`
	task.CompletedAt = &completed
	done := videoEnvelope(task)
	if done["progress"] != 100 || done["completed_at"] != completed.Unix() {
		t.Errorf("completed envelope: %v", done)
	}
	if url := firstMediaURL(task.ResultJSON); url != "https://cdn.example/clip.mp4" {
		t.Errorf("content url = %q", url)
	}
	data, _ := done["data"].([]json.RawMessage)
	if len(data) != 1 || !strings.Contains(string(data[0]), "clip.mp4") {
		t.Errorf("clips not exposed under data: %v", done["data"])
	}

	task.Status = model.TaskStatusFailed
	task.ErrorMessage = `{"message":"content flagged","type":"content_policy_violation","provider":"fal"}`
	failed := videoEnvelope(task)
	errPayload, _ := failed["error"].(map[string]any)
	if errPayload["message"] != "content flagged" || errPayload["provider"] != "fal" {
		t.Errorf("failed envelope: %v", failed)
	}
}

func TestBindVideoRequestJSON(t *testing.T) {
	body := `{"model":"m","prompt":"p","duration":8,"size":"1280x720","resolution":"2K","params":{"generate_audio":true},"first_image_url":"https://a.com/f.png","last_image_url":"https://a.com/l.png"}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/videos", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	req, err := bindVideoRequest(c)
	if err != nil {
		t.Fatal(err)
	}
	if req.Model != "m" || req.Prompt != "p" || req.Seconds != 8 || req.Size != "1280x720" || req.Resolution != "2K" {
		t.Errorf("request not bound: %+v", req)
	}
	if req.Params["generate_audio"] != true {
		t.Errorf("provider params not bound: %+v", req.Params)
	}
	if req.FirstImageURL != "https://a.com/f.png" || req.LastImageURL != "https://a.com/l.png" {
		t.Errorf("canonical inputs not bound: %+v", req)
	}
}

func TestBindVideoRequestMultipartFileUpload(t *testing.T) {
	// Multipart callers can upload the canonical first_image_url directly.
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for field, value := range map[string]string{"model": "m", "mode": "r2v", "prompt": "p", "duration": "8", "async": "false"} {
		writer.WriteField(field, value)
	}
	part, err := writer.CreateFormFile("first_image_url", "frame.png")
	if err != nil {
		t.Fatal(err)
	}
	part.Write([]byte("fake-png-bytes"))
	writer.Close()

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/videos", &buf)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())

	req, err := bindVideoRequest(c)
	if err != nil {
		t.Fatal(err)
	}
	if req.Model != "m" || req.Mode != "r2v" || req.Seconds != 8 {
		t.Errorf("form fields not bound: %+v", req)
	}
	if req.IsAsync() {
		t.Error("async=false in the form should mean blocking execution")
	}
	source, _ := req.FirstImageURL.(string)
	if source == "" {
		t.Fatal("multipart first_image_url was not bound")
	}
	if !strings.HasPrefix(source, "data:image/") || !strings.Contains(source, base64.StdEncoding.EncodeToString([]byte("fake-png-bytes"))) {
		t.Errorf("uploaded frame not converted to a data URI: %q", source)
	}
	// The uploaded frame must survive normalization into the adapter input
	if err := normalizeVideoInputs(req); err != nil || len(req.ImageList) != 1 {
		t.Errorf("normalizeVideoInputs(%q) = %v, %v", source, req.ImageList, err)
	}
}

func TestFalDurationValue(t *testing.T) {
	// The Veo family wants "8s"; everything else a plain number
	if got := falDurationValue("fal-ai/veo3", 8, nil); got != "8s" {
		t.Errorf("veo duration = %v, want \"8s\"", got)
	}
	if got := falDurationValue("fal-ai/kling-video/v2.5-turbo/pro/text-to-video", 5, nil); got != float64(5) {
		t.Errorf("kling duration = %v, want 5", got)
	}
	if got := falDurationValue("some/model", 5, map[string]any{"duration_format": "string"}); got != "5" {
		t.Errorf("override = %v, want \"5\"", got)
	}
}

func TestFalGenerateVideo(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	// A custom base URL keeps the direct (non-queue) call
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Header.Get("Authorization") != "Key fal-secret" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{"video":{"url":"https://v3.fal.media/clip.mp4","content_type":"video/mp4"}}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeFal, Key: "fal-secret", BaseURL: server.URL}
	req := &VideoRequest{
		Model:       "fal-ai/kling-video/v2.5-turbo/pro/text-to-video",
		EditModel:   "fal-ai/kling-video/v2.5-turbo/pro/image-to-video",
		Prompt:      "a cat on a skateboard",
		Seconds:     5,
		Size:        "1920x1080",
		Resolution:  "2K",
		ImageList:   []string{"https://a.com/frame.png"},
		LastFrame:   "https://a.com/last.png",
		ExtraParams: map[string]any{"generate_audio": true},
	}
	result, err := (&FalProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}

	if gotPath != "/fal-ai/kling-video/v2.5-turbo/pro/image-to-video" {
		t.Errorf("image-to-video model not used: %s", gotPath)
	}
	if gotBody["prompt"] != "a cat on a skateboard" || gotBody["duration"] != float64(5) {
		t.Errorf("fields not forwarded: %v", gotBody)
	}
	if gotBody["aspect_ratio"] != "16:9" {
		t.Errorf("size not translated to an aspect ratio: %v", gotBody)
	}
	if gotBody["resolution"] != "2K" || gotBody["generate_audio"] != true {
		t.Errorf("billable provider params not forwarded: %v", gotBody)
	}
	if gotBody["image_url"] != "https://a.com/frame.png" {
		t.Errorf("source frame not forwarded: %v", gotBody)
	}
	if gotBody["end_image_url"] != "https://a.com/last.png" {
		t.Errorf("last frame not forwarded: %v", gotBody)
	}
	if result.VideoCount != 1 || result.Seconds != 5 {
		t.Errorf("result = %+v", result)
	}
	if url := firstMediaURL(string(result.Raw)); url != "https://v3.fal.media/clip.mp4" {
		t.Errorf("response not in the gateway's video shape: %s", result.Raw)
	}
}

func TestFalVideoRequiresImageToVideoModel(t *testing.T) {
	p := &model.Provider{Type: model.ProviderTypeFal, Key: "k", BaseURL: "https://example.invalid"}
	req := &VideoRequest{Model: "fal-ai/veo3", Prompt: "x", ImageList: []string{"https://a.com/x.png"}}
	_, err := (&FalProvider{}).GenerateVideo(p, req)
	if err == nil || !strings.Contains(err.Error(), "image-to-video model") {
		t.Errorf("expected a configuration error, got %v", err)
	}
}

func TestKieGenerateVideo(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		var req kieCreateTaskRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "veo3-fast" {
			t.Errorf("unexpected model: %s", req.Model)
		}
		if req.Input["prompt"] != "a quiet harbor" || req.Input["duration"] != float64(8) {
			t.Errorf("fields not forwarded: %v", req.Input)
		}
		if req.Input["aspect_ratio"] != "4:3" {
			t.Errorf("aspect ratio not forwarded: %v", req.Input)
		}
		if req.Input["resolution"] != "2K" || req.Input["generate_audio"] != true {
			t.Errorf("billable provider params not forwarded: %v", req.Input)
		}
		if references, ok := req.Input["reference_audio_urls"].([]any); !ok || len(references) != 1 {
			t.Errorf("canonical audio references not mapped: %v", req.Input)
		}
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_v1"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_v1","state":"success","resultJson":"{\"resultUrls\":[\"https://kie.example/v.mp4\"]}"}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeKie, Key: "kie-secret", BaseURL: server.URL}
	generateAudio := true
	req := &VideoRequest{Model: "veo3-fast", Prompt: "a quiet harbor", Seconds: 8, AspectRatio: "4:3", Resolution: "2K", GenerateAudio: &generateAudio, ReferenceAudioList: []string{"https://example.com/voice.mp3"}}
	result, err := (&KieProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.VideoCount != 1 || result.Seconds != 8 {
		t.Errorf("result = %+v", result)
	}
	if url := firstMediaURL(string(result.Raw)); url != "https://kie.example/v.mp4" {
		t.Errorf("clip url missing: %s", result.Raw)
	}
}

func TestAPIMartGenerateVideo(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/videos/generations", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if req["model"] != "veo3.1-fast" || req["duration"] != float64(8) || req["aspect_ratio"] != "16:9" {
			t.Errorf("fields not forwarded: %v", req)
		}
		if req["resolution"] != "2K" || req["generate_audio"] != true {
			t.Errorf("billable provider params not forwarded: %v", req)
		}
		if references, ok := req["reference_video_urls"].([]any); !ok || len(references) != 1 {
			t.Errorf("canonical video references not mapped: %v", req)
		}
		w.Write([]byte(`{"code":200,"data":[{"status":"submitted","task_id":"task_v"}]}`))
	})
	mux.HandleFunc("/v1/tasks/task_v", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":{"id":"task_v","status":"completed","result":{"images":[],"videos":[{"url":["https://am.example/v.mp4"]}]}}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeAPIMart, Key: "am", BaseURL: server.URL}
	generateAudio := true
	req := &VideoRequest{Model: "veo3.1-fast", Prompt: "dolphins", Seconds: 8, Size: "1920x1080", Resolution: "2K", GenerateAudio: &generateAudio, ReferenceVideoList: []string{"https://example.com/motion.mp4"}}
	result, err := (&APIMartProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.VideoCount != 1 {
		t.Errorf("video count = %d, want 1", result.VideoCount)
	}
	if url := firstMediaURL(string(result.Raw)); url != "https://am.example/v.mp4" {
		t.Errorf("clip url missing: %s", result.Raw)
	}
}

func TestReplicateGenerateVideo(t *testing.T) {
	polls := 0
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/models/google/veo-3-fast/predictions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer r8-secret" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		var body struct {
			Input map[string]any `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.Input["prompt"] != "a quiet harbor" || body.Input["duration"] != float64(8) {
			t.Errorf("input not forwarded: %v", body.Input)
		}
		if body.Input["aspect_ratio"] != "16:9" {
			t.Errorf("size not translated: %v", body.Input)
		}
		if body.Input["resolution"] != "2K" || body.Input["generate_audio"] != true {
			t.Errorf("billable provider params not forwarded: %v", body.Input)
		}
		if references, ok := body.Input["reference_images"].([]any); !ok || len(references) != 1 {
			t.Errorf("canonical image references not mapped: %v", body.Input)
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":"pred_1","status":"starting","urls":{"get":"` + server.URL + `/v1/predictions/pred_1"}}`))
	})
	mux.HandleFunc("/v1/predictions/pred_1", func(w http.ResponseWriter, r *http.Request) {
		polls++
		if polls < 2 {
			w.Write([]byte(`{"id":"pred_1","status":"processing"}`))
			return
		}
		w.Write([]byte(`{"id":"pred_1","status":"succeeded","output":"https://replicate.delivery/clip.mp4"}`))
	})

	p := &model.Provider{Type: model.ProviderTypeReplicate, Key: "r8-secret", BaseURL: server.URL}
	generateAudio := true
	req := &VideoRequest{Model: "google/veo-3-fast", Prompt: "a quiet harbor", Seconds: 8, Size: "1920x1080", Resolution: "2K", GenerateAudio: &generateAudio, ReferenceImageList: []string{"https://example.com/subject.png"}}
	result, err := (&ReplicateProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.VideoCount != 1 || result.Seconds != 8 {
		t.Errorf("result = %+v", result)
	}
	if url := firstMediaURL(string(result.Raw)); url != "https://replicate.delivery/clip.mp4" {
		t.Errorf("clip url missing: %s", result.Raw)
	}
}

func TestReplicateVideoReferenceFieldCanBeOverridden(t *testing.T) {
	_, input := replicateVideoInput(&VideoRequest{
		Model:              "owner/reference-video",
		ReferenceImageList: []string{"https://example.com/subject.png"},
		AdapterParams:      map[string]any{"reference_image_field": "subject_images"},
	})
	if _, leaked := input["reference_images"]; leaked {
		t.Fatalf("default reference field leaked: %#v", input)
	}
	if references, ok := input["subject_images"].([]string); !ok || len(references) != 1 {
		t.Fatalf("configured reference field = %#v", input)
	}
	_, keyframeInput := replicateVideoInput(&VideoRequest{
		Model:         "owner/keyframe-video",
		ImageList:     []string{"https://example.com/first.png"},
		LastFrame:     "https://example.com/last.png",
		AdapterParams: map[string]any{"last_frame_field": "ending_frame"},
	})
	if keyframeInput["ending_frame"] != "https://example.com/last.png" {
		t.Fatalf("configured last-frame field = %#v", keyframeInput)
	}
}

func TestReplicatePinnedVersionUsesPredictionsEndpoint(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/predictions", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["version"] != "owner/name:abc123" {
			t.Errorf("version not sent in the body: %v", body)
		}
		w.Write([]byte(`{"id":"pred_2","status":"succeeded","output":["https://replicate.delivery/i.png"]}`))
	})

	p := &model.Provider{Type: model.ProviderTypeReplicate, Key: "k", BaseURL: server.URL}
	result, err := (&ReplicateProvider{}).GenerateImage(p, &ImageRequest{Model: "owner/name:abc123", Prompt: "a cat"})
	if err != nil {
		t.Fatal(err)
	}
	if result.ImageCount != 1 {
		t.Errorf("image count = %d, want 1", result.ImageCount)
	}
}

func TestReplicatePredictionFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"pred_3","status":"failed","error":"NSFW content detected"}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeReplicate, Key: "k", BaseURL: server.URL}
	_, err := (&ReplicateProvider{}).GenerateVideo(p, &VideoRequest{Model: "google/veo-3", Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "NSFW content detected") {
		t.Errorf("expected the upstream failure message, got %v", err)
	}
}

func TestReplicateImageField(t *testing.T) {
	if got := replicateImageField("kwaivgi/kling-v2.1", nil); got != "start_image" {
		t.Errorf("kling: got %s", got)
	}
	if got := replicateImageField("minimax/hailuo-02", nil); got != "first_frame_image" {
		t.Errorf("minimax: got %s", got)
	}
	if got := replicateImageField("google/veo-3", nil); got != "image" {
		t.Errorf("default: got %s", got)
	}
	if got := replicateImageField("google/veo-3", map[string]any{"image_field": "input_image"}); got != "input_image" {
		t.Errorf("override: got %s", got)
	}
}

func TestVideoProviderCoverage(t *testing.T) {
	// Every provider a video model can be configured on must implement both
	// the generation and the submit-only (connectivity test) interface.
	for _, provider := range []Provider{&FalProvider{}, &KieProvider{}, &APIMartProvider{}, &ReplicateProvider{}, &YirProvider{}, &TokenRouterProvider{}} {
		if _, ok := provider.(VideoProvider); !ok {
			t.Errorf("%T does not implement VideoProvider", provider)
		}
		if _, ok := provider.(VideoTaskSubmitter); !ok {
			t.Errorf("%T does not implement VideoTaskSubmitter", provider)
		}
	}
	// Chat-only adapters stay out of video routing
	if _, ok := any(&AnthropicProvider{}).(VideoProvider); ok {
		t.Error("the Anthropic adapter should not claim video support")
	}
}
