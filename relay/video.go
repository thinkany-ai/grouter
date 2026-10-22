package relay

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

// VideoProvider is implemented by adapters that support video generation.
// Adapters without it are skipped during routing.
type VideoProvider interface {
	GenerateVideo(provider *model.Provider, req *VideoRequest) (*VideoResult, error)
}

// VideoTaskSubmitter is implemented by adapters that can prove a key/model
// works by submitting a job without waiting for the clip. Connectivity tests
// use it exclusively: rendering a real video costs money and takes minutes.
type VideoTaskSubmitter interface {
	SubmitVideoTask(provider *model.Provider, req *VideoRequest) error
}

// mediaProxyClient streams finished clips back to callers on
// GET /v1/videos/generations/{id}/content. Videos are large, so the timeout
// covers a whole download rather than a single API round trip.
var mediaProxyClient = &http.Client{Timeout: 10 * time.Minute}

// CreateVideo handles POST /v1/videos/generations. POST /v1/videos is retained
// as an OpenAI-compatible alias. Every request becomes a task so the clip
// stays retrievable by id afterwards; async: false blocks until it is ready.
func CreateVideo(c *gin.Context) {
	start := time.Now()

	appName, appURL := appInfo(c)
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	requestID := ensureRequestID(c)

	req, err := bindVideoRequest(c)
	if err != nil {
		mediaError(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.Model == "" || req.Prompt == "" {
		mediaError(c, http.StatusBadRequest, "model and prompt are required")
		return
	}
	if !modelAllowed(c, req.Model) {
		rejectModelAccess(c, req.Model)
		return
	}
	if err := normalizeVideoInputs(req); err != nil {
		mediaError(c, http.StatusBadRequest, err.Error())
		return
	}

	route, err := resolveRoute(c, req.Model)
	if err != nil || routeType(route) != model.ModelTypeVideo || len(route.Members) == 0 {
		mediaError(c, http.StatusNotFound, "no available video provider for model: "+req.Model)
		return
	}
	if err := preflightVideoRequest(req, route); err != nil {
		mediaErrorFrom(c, http.StatusBadRequest, err)
		return
	}

	taskID, err := model.NewGenerationTaskID("video")
	if err != nil {
		mediaError(c, http.StatusInternalServerError, "failed to create task id")
		return
	}
	reqJSON, _ := json.Marshal(req)
	task := &model.GenerationTask{
		ID:          taskID,
		CallType:    model.ModelTypeVideo,
		Model:       req.Model,
		Status:      model.TaskStatusQueued,
		RequestJSON: string(reqJSON),
		ApiKeyID:    toInt(apiKeyID),
		UserID:      c.GetInt("user_id"),
		ApiKeyName:  toString(apiKeyName),
		AppName:     appName,
		RequestID:   requestID,
	}
	if err := model.CreateGenerationTask(task); err != nil {
		mediaError(c, http.StatusInternalServerError, "failed to create task: "+err.Error())
		return
	}

	if req.IsAsync() {
		go runVideoTask(task, *req, route, apiKeyID, apiKeyName, appName, appURL, requestID)
		c.JSON(http.StatusOK, videoEnvelope(task))
		return
	}

	result, p, atomic, err := generateVideoThroughRoute(req, route)
	if err != nil {
		if failErr := model.FailGenerationTask(task.ID, encodeTaskError(err)); failErr != nil {
			log.Printf("relay: video task %s: failed to store failure: %v", task.ID, failErr)
		}
		logVideoFailure(*req, err.Error(), apiKeyID, apiKeyName, appName, appURL, start)
		mediaErrorFrom(c, http.StatusBadGateway, err)
		return
	}

	finalBody := maybeRehostVideos(result.Raw, requestID)
	if err := model.CompleteGenerationTask(task.ID, string(finalBody)); err != nil {
		log.Printf("relay: video task %s: failed to store result: %v", task.ID, err)
	}
	logVideoCall(*req, p, atomic, route, result, apiKeyID, apiKeyName, appName, appURL, requestID, start)

	completedAt := time.Now()
	task.Status, task.ResultJSON, task.CompletedAt = model.TaskStatusCompleted, string(finalBody), &completedAt
	c.JSON(http.StatusOK, videoEnvelope(task))
}

// GetVideo handles GET /v1/videos/generations/:id. Videos are only visible to the user
// whose API key created them.
func GetVideo(c *gin.Context) {
	task, ok := ownedVideoTask(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, videoEnvelope(task))
}

// ListVideos handles GET /v1/videos/generations, newest first.
func ListVideos(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	tasks, err := model.ListGenerationTasks(c.GetInt("user_id"), model.ModelTypeVideo, limit)
	if err != nil {
		mediaError(c, http.StatusInternalServerError, "failed to list videos: "+err.Error())
		return
	}
	data := make([]gin.H, 0, len(tasks))
	for i := range tasks {
		data = append(data, videoEnvelope(&tasks[i]))
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": data})
}

// DeleteVideo handles DELETE /v1/videos/generations/:id. It forgets the gateway's record
// of the job; files already rehosted to object storage are left in place.
func DeleteVideo(c *gin.Context) {
	task, ok := ownedVideoTask(c)
	if !ok {
		return
	}
	if err := model.DeleteGenerationTask(task.ID); err != nil {
		mediaError(c, http.StatusInternalServerError, "failed to delete video: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": task.ID, "object": "video.deleted", "deleted": true})
}

// GetVideoContent handles GET /v1/videos/generations/:id/content, streaming the finished
// clip through the gateway.
func GetVideoContent(c *gin.Context) {
	task, ok := ownedVideoTask(c)
	if !ok {
		return
	}
	streamTaskContent(c, task, "video")
}

// ownedVideoTask loads the video task named in the path, answering 404 when
// it does not exist or belongs to someone else.
func ownedVideoTask(c *gin.Context) (*model.GenerationTask, bool) {
	return ownedMediaTask(c, model.ModelTypeVideo, "video")
}

// bindVideoRequest reads the request as JSON or multipart/form-data. New
// multipart callers use first_image_url; the former first_frame and
// input_reference names remain accepted.
func bindVideoRequest(c *gin.Context) (*VideoRequest, error) {
	var req VideoRequest
	if !strings.HasPrefix(c.ContentType(), "multipart/form-data") {
		if err := c.ShouldBindJSON(&req); err != nil {
			return nil, fmt.Errorf("invalid request: %w", err)
		}
		return &req, nil
	}

	req.Model = c.PostForm("model")
	req.Prompt = c.PostForm("prompt")
	req.Mode = c.PostForm("mode")
	req.Size = c.PostForm("size")
	req.AspectRatio = c.PostForm("aspect_ratio")
	req.Resolution = c.PostForm("resolution")
	req.Quality = c.PostForm("quality")
	req.User = c.PostForm("user")
	value := c.PostForm("duration")
	if value == "" {
		value = c.PostForm("seconds") // compatibility with the former public key
	}
	if value != "" {
		if err := req.Seconds.UnmarshalJSON([]byte(strconv.Quote(value))); err != nil {
			return nil, err
		}
	}
	for _, field := range []struct {
		name   string
		target **int
	}{{"n", &req.N}, {"seed", &req.Seed}} {
		value := c.PostForm(field.name)
		if value == "" {
			continue
		}
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("%s must be an integer", field.name)
		}
		*field.target = &parsed
	}
	if value := c.PostForm("async"); value != "" {
		async := value == "true" || value == "1"
		req.Async = &async
	}
	if value := c.PostForm("generate_audio"); value != "" {
		generateAudio := value == "true" || value == "1"
		req.GenerateAudio = &generateAudio
	}
	if value := c.PostForm("input_reference"); value != "" {
		req.InputReference = value
	}
	firstFrame := c.PostForm("first_image_url")
	if firstFrame == "" {
		firstFrame = c.PostForm("first_frame")
	}
	if firstFrame == "" {
		firstFrame = c.PostForm("inputs.first_frame")
	}
	lastFrame := c.PostForm("last_image_url")
	if lastFrame == "" {
		lastFrame = c.PostForm("last_frame")
	}
	if lastFrame == "" {
		lastFrame = c.PostForm("inputs.last_frame")
	}
	if firstFrame != "" || lastFrame != "" {
		req.FirstImageURL, req.LastImageURL = firstFrame, lastFrame
	}
	for _, field := range []struct {
		name   string
		target *any
	}{
		{"reference_image_urls", &req.ReferenceImageURLs},
		{"reference_audio_urls", &req.ReferenceAudioURLs},
		{"reference_video_urls", &req.ReferenceVideoURLs},
	} {
		if values, ok := c.GetPostFormArray(field.name); ok && len(values) > 0 {
			if len(values) == 1 {
				*field.target = values[0]
			} else {
				*field.target = values
			}
		}
	}
	file, fileErr := c.FormFile("first_image_url")
	if fileErr != nil {
		file, fileErr = c.FormFile("first_frame")
	}
	if fileErr != nil {
		file, fileErr = c.FormFile("input_reference")
	}
	if fileErr == nil {
		dataURI, err := formFileDataURI(file)
		if err != nil {
			return nil, err
		}
		req.FirstImageURL = dataURI
	}
	return &req, nil
}

func normalizeVideoInputs(req *VideoRequest) error {
	firstFrameRaw, lastFrameRaw := req.FirstImageURL, req.LastImageURL
	imagesRaw, audioRaw, videosRaw := req.ReferenceImageURLs, req.ReferenceAudioURLs, req.ReferenceVideoURLs
	if req.Inputs != nil {
		if firstFrameRaw == nil {
			firstFrameRaw = req.Inputs.FirstFrame
		}
		if lastFrameRaw == nil {
			lastFrameRaw = req.Inputs.LastFrame
		}
		if imagesRaw == nil {
			imagesRaw = req.Inputs.ReferenceImages
		}
		if audioRaw == nil {
			audioRaw = req.Inputs.ReferenceAudio
		}
		if videosRaw == nil {
			videosRaw = req.Inputs.ReferenceVideos
		}
	}
	if firstFrameRaw == nil {
		firstFrameRaw = req.InputReference
	}
	if firstFrameRaw == nil {
		firstFrameRaw = req.Image
	}
	if firstFrameRaw == nil {
		firstFrameRaw = req.Params["image_url"]
	}
	if lastFrameRaw == nil {
		lastFrameRaw = req.Params["end_image_url"]
	}
	if req.References != nil {
		if imagesRaw == nil {
			imagesRaw = req.References.Images
		}
		if audioRaw == nil {
			audioRaw = req.References.Audio
		}
		if videosRaw == nil {
			videosRaw = req.References.Videos
		}
	}
	if imagesRaw == nil {
		imagesRaw = req.Params["reference_image_urls"]
	}
	if audioRaw == nil {
		audioRaw = req.Params["reference_audio_urls"]
	}
	if videosRaw == nil {
		videosRaw = req.Params["reference_video_urls"]
	}
	var err error
	if req.ImageList, err = normalizeURLInputs(firstFrameRaw, "first_image_url"); err != nil {
		return err
	}
	if (req.FirstImageURL != nil || req.Inputs != nil && req.Inputs.FirstFrame != nil) && len(req.ImageList) > 1 {
		return fmt.Errorf("first_image_url accepts only one URL or data URI")
	}
	lastFrames, err := normalizeURLInputs(lastFrameRaw, "last_image_url")
	if err != nil {
		return err
	}
	if len(lastFrames) > 1 {
		return fmt.Errorf("last_image_url accepts only one URL or data URI")
	}
	if len(lastFrames) > 0 {
		if len(req.ImageList) == 0 {
			return fmt.Errorf("last_image_url requires first_image_url")
		}
		req.LastFrame = lastFrames[0]
	}
	if req.ReferenceImageList, err = normalizeURLInputs(imagesRaw, "reference_image_urls"); err != nil {
		return err
	}
	if req.ReferenceAudioList, err = normalizeURLInputs(audioRaw, "reference_audio_urls"); err != nil {
		return err
	}
	if req.ReferenceVideoList, err = normalizeURLInputs(videosRaw, "reference_video_urls"); err != nil {
		return err
	}
	if len(req.ImageList) > 0 && hasVideoReferences(req) {
		return fmt.Errorf("first_image_url/last_image_url cannot be combined with reference inputs")
	}
	return nil
}

// generateVideoThroughRoute runs the priority/weight failover loop shared by
// the sync and async paths and returns the first successful result together
// with the provider and atomic model that served it.
func generateVideoThroughRoute(req *VideoRequest, route *model.ModelRoute) (*VideoResult, *model.Provider, *model.ProviderModel, error) {
	groups, memberByProvider := buildRouting(route.Members)

	routeErr := &RouteError{}
	plan := newRoutePlan(route)
	for _, tier := range plan.tiers() {
		for _, group := range groups {
			for _, p := range weightedShuffle(group) {
				if !plan.admit(tier, p.ID, memberByProvider[p.ID].ProviderModel.ID) {
					continue
				}
				adapter, ok := GetProvider(&p).(VideoProvider)
				if !ok {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{
						Provider: p.Name,
						Type:     "unsupported_provider",
						Message:  fmt.Sprintf("provider %s does not support video generation", p.Name),
					})
					continue
				}
				atomic := memberByProvider[p.ID].ProviderModel
				relayReq, variant, errorType, prepareErr := prepareVideoRequest(req, &atomic)
				if prepareErr != nil {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: errorType, Message: prepareErr.Error()})
					continue
				}
				sellingPricing, pricingErr := resolveRoutePricing(route, videoPricingContext(relayReq))
				if pricingErr != nil {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "selling_price_error", Message: pricingErr.Error()})
					continue
				}
				loses := videoLoses(relayReq, &atomic, route, variant.Pricing, sellingPricing)
				if skip, blocked := plan.deferLoss(tier, p.ID, loses); skip {
					if blocked {
						routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "loss_blocked", Message: (&blockedLossError{provider: p.Name}).Error()})
					}
					continue
				}

				log.Printf("relay: video model=%s mode=%s -> %s provider=%d(%s) priority=%d",
					req.Model, relayReq.Mode, variant.UpstreamModel, p.ID, p.Name, p.Priority)

				// Media calls are never retried on the same member: an upstream that
				// already accepted the job would generate (and bill) it twice.
				result, err := adapter.GenerateVideo(&p, relayReq)
				recordMemberOutcome(atomic.ID, err)
				if err != nil {
					attempt, ok := err.(*UpstreamError)
					if !ok {
						attempt = &UpstreamError{Type: "upstream_error", Message: err.Error()}
					}
					attempt.Provider = p.Name
					routeErr.Attempts = append(routeErr.Attempts, attempt)
					log.Printf("relay: video provider=%d(%s) failed: %v, trying next", p.ID, p.Name, err)
					continue
				}
				result.Pricing = variant.Pricing
				result.SellingPricing = sellingPricing
				result.UpstreamModel = variant.UpstreamModel
				result.LossRouted = loses
				return result, &p, &atomic, nil
			}
		}
	}

	return nil, nil, nil, routeErr
}

// preflightVideoRequest resolves defaults, request variants and their pricing
// before a task is persisted. A route is acceptable when at least one member
// can price the request; provider I/O remains in the background execution.
func preflightVideoRequest(req *VideoRequest, route *model.ModelRoute) error {
	routeErr := &RouteError{}
	for i := range route.Members {
		atomic := &route.Members[i].ProviderModel
		relayReq, variant, errorType, err := prepareVideoRequest(req, atomic)
		if err == nil {
			var selling *resolvedPricing
			selling, err = resolveRoutePricing(route, videoPricingContext(relayReq))
			if err != nil {
				errorType = "selling_price_error"
			} else if route.BlockLossRouting && videoLoses(relayReq, atomic, route, variant.Pricing, selling) {
				err, errorType = &blockedLossError{provider: atomic.Provider.Name}, "loss_blocked"
			}
		}
		if err == nil {
			return nil
		} else {
			routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{
				Provider: atomic.Provider.Name,
				Type:     errorType,
				Message:  err.Error(),
			})
		}
	}
	return routeErr
}

// prepareVideoRequest is the side-effect-free half of video routing. Both
// submission preflight and actual generation use it so pricing cannot drift
// between accepting a task and calling a provider.
func prepareVideoRequest(req *VideoRequest, atomic *model.ProviderModel) (*VideoRequest, *resolvedModelRule, string, error) {
	mode := effectiveVideoMode(req)
	fallbackModel, fallbackEditModel := atomic.UpstreamModel, atomic.EditUpstreamModel
	fallbackParams := parseExtraParams(atomic.ExtraParams)
	var err error
	if !modelRulesSelectEndpoints(atomic) {
		fallbackModel, fallbackEditModel, fallbackParams, err = resolveVideoUpstream(atomic, mode)
	}
	if err != nil {
		return nil, nil, "unsupported_mode", err
	}

	callerParams := copyRequestParams(req.Params)
	delete(callerParams, "mode")
	delete(callerParams, "reference_image_urls")
	delete(callerParams, "reference_audio_urls")
	delete(callerParams, "reference_video_urls")
	delete(callerParams, "image_url")
	delete(callerParams, "end_image_url")
	probeReq := *req
	probeReq.Mode = mode
	probeReq.Model = fallbackModel
	probeReq.EditModel = fallbackEditModel
	probeReq.AdapterParams, probeReq.ExtraParams = splitAdapterParams(fallbackParams)
	probeReq.ExtraParams = mergeRequestParams(probeReq.ExtraParams, callerParams)
	probeReq.Params = nil
	if err := applyVideoDefaultDuration(&probeReq.Seconds, probeReq.ExtraParams); err != nil {
		return nil, nil, "invalid_default_param", err
	}
	variant, err := resolveModelRule(atomic, videoPricingContext(&probeReq), fallbackModel, fallbackParams)
	if err != nil {
		return nil, nil, "request_variant_error", err
	}

	relayReq := *req
	relayReq.Mode = mode
	relayReq.Model = variant.UpstreamModel
	relayReq.EditModel = fallbackEditModel
	if variant.ExplicitEndpoint {
		relayReq.EditModel = variant.UpstreamModel
	}
	relayReq.AdapterParams, relayReq.ExtraParams = splitAdapterParams(variant.ConfiguredParams)
	relayReq.ExtraParams = mergeRequestParams(relayReq.ExtraParams, callerParams)
	relayReq.Params = nil
	relayReq.Async = nil
	if err := applyVideoDefaultDuration(&relayReq.Seconds, relayReq.ExtraParams); err != nil {
		return nil, nil, "invalid_default_param", err
	}
	// Canonical source fields were normalized into the internal lists.
	relayReq.InputReference, relayReq.Image = nil, nil
	relayReq.FirstImageURL, relayReq.LastImageURL = nil, nil
	relayReq.ReferenceImageURLs, relayReq.ReferenceAudioURLs, relayReq.ReferenceVideoURLs = nil, nil, nil
	relayReq.Inputs = nil
	relayReq.References = nil
	return &relayReq, variant, "", nil
}

func copyRequestParams(params map[string]any) map[string]any {
	if len(params) == 0 {
		return nil
	}
	copy := make(map[string]any, len(params))
	for key, value := range params {
		copy[key] = value
	}
	return copy
}

// effectiveVideoMode derives the mode from canonical source fields first so a
// stale compatibility mode cannot route a reference request to the wrong
// endpoint. Explicit mode values remain available for older clients that do
// not send a source field the gateway can inspect.
func effectiveVideoMode(req *VideoRequest) string {
	if hasVideoReferences(req) {
		return "reference-to-video"
	}
	if len(req.ImageList) > 0 {
		return "image-to-video"
	}
	if mode := model.NormalizeGenerationMode(req.Mode); mode != "" {
		return mode
	}
	if raw, ok := req.Params["mode"].(string); ok {
		if mode := model.NormalizeGenerationMode(raw); mode != "" {
			return mode
		}
	}
	return "text-to-video"
}

func hasVideoReferences(req *VideoRequest) bool {
	return len(req.ReferenceImageList) > 0 || len(req.ReferenceAudioList) > 0 || len(req.ReferenceVideoList) > 0
}

func videoAspectRatio(req *VideoRequest) string {
	if ratio := strings.TrimSpace(req.AspectRatio); ratio != "" {
		return ratio
	}
	return aspectRatioFromSize(req.Size)
}

// applyVideoReferenceParams maps the gateway's canonical reference content to
// provider-native fields. Atomic-model adapter directives can override every
// field name without exposing that difference to callers.
func applyVideoReferenceParams(input map[string]any, req *VideoRequest, imageDefault, audioDefault, videoDefault string) {
	if len(req.ReferenceImageList) > 0 {
		input[mediaParamField(req.AdapterParams, "reference_image_field", imageDefault)] = append([]string(nil), req.ReferenceImageList...)
	}
	if len(req.ReferenceAudioList) > 0 {
		input[mediaParamField(req.AdapterParams, "reference_audio_field", audioDefault)] = append([]string(nil), req.ReferenceAudioList...)
	}
	if len(req.ReferenceVideoList) > 0 {
		input[mediaParamField(req.AdapterParams, "reference_video_field", videoDefault)] = append([]string(nil), req.ReferenceVideoList...)
	}
}

func applyVideoLastFrameParam(input map[string]any, req *VideoRequest, fieldDefault string) {
	if req.LastFrame != "" {
		input[mediaParamField(req.AdapterParams, "last_frame_field", fieldDefault)] = req.LastFrame
	}
}

func applyCommonVideoParams(input map[string]any, req *VideoRequest) {
	if req.Quality != "" {
		input["quality"] = req.Quality
	}
	if req.GenerateAudio != nil {
		input["generate_audio"] = *req.GenerateAudio
	}
}

// resolveVideoUpstream combines model-wide and mode-specific parameters and
// selects the exact provider endpoint. The returned edit model equals the
// selected variant so adapters that historically switch on ImageList cannot
// accidentally jump to the legacy endpoint a second time.
func resolveVideoUpstream(atomic *model.ProviderModel, mode string) (upstreamModel, editModel string, configuredParams map[string]any, err error) {
	configuredParams = parseExtraParams(atomic.ExtraParams)
	variants, err := model.ParseUpstreamVariants(atomic.UpstreamVariants)
	if err != nil {
		return "", "", nil, fmt.Errorf("invalid upstream variants for model %s: %w", atomic.Name, err)
	}
	if len(variants) == 0 {
		return atomic.UpstreamModel, atomic.EditUpstreamModel, configuredParams, nil
	}
	variant, ok := model.MatchUpstreamVariant(variants, mode)
	if !ok {
		return "", "", nil, fmt.Errorf("model %s has no upstream endpoint for mode %s", atomic.Name, mode)
	}
	configuredParams = mergeRequestParams(configuredParams, variant.Params)
	return variant.UpstreamModel, variant.UpstreamModel, configuredParams, nil
}

// mergeRequestParams overlays supplied request values onto configured
// defaults. This same order is used for every modality: callers win whenever
// they explicitly provide a field.
func mergeRequestParams(defaults, request map[string]any) map[string]any {
	if len(defaults) == 0 && len(request) == 0 {
		return nil
	}
	merged := make(map[string]any, len(defaults)+len(request))
	for key, value := range defaults {
		merged[key] = value
	}
	for key, value := range request {
		merged[key] = value
	}
	return merged
}

// videoPricingContext describes the effective, billable request. Explicit
// gateway fields are normalized first and model/provider params only fill
// missing values, matching the provider body. Finally, gateway-derived usage
// dimensions are sealed against caller spoofing.
func videoPricingContext(req *VideoRequest) map[string]any {
	params := make(map[string]any, len(req.ExtraParams)+6)
	if req.Resolution != "" {
		params["resolution"] = req.Resolution
	}
	if req.Quality != "" {
		params["quality"] = req.Quality
	}
	if req.Size != "" {
		params["size"] = req.Size
	}
	if ratio := videoAspectRatio(req); ratio != "" {
		params["aspect_ratio"] = ratio
	}
	if req.N != nil {
		params["n"] = float64(*req.N)
	}
	if req.Seed != nil {
		params["seed"] = float64(*req.Seed)
	}
	if req.GenerateAudio != nil {
		params["generate_audio"] = *req.GenerateAudio
	}
	applyParamDefaults(params, req.ExtraParams)
	nestedParams := copyRequestParams(req.ExtraParams)
	params["prompt"] = req.Prompt
	inputs := make(map[string]any, 5)
	if len(req.ImageList) > 0 {
		images := append([]string(nil), req.ImageList...)
		inputs["first_frame"] = images[0]
		params["first_image_url"] = images[0]
		params["input_reference"] = images
		params["image"] = images
		params["image_url"] = images[0]
		if nestedParams == nil {
			nestedParams = make(map[string]any)
		}
		nestedParams["image_url"] = images[0]
	}
	if req.LastFrame != "" {
		inputs["last_frame"] = req.LastFrame
		params["last_image_url"] = req.LastFrame
		params["end_image_url"] = req.LastFrame
		if nestedParams == nil {
			nestedParams = make(map[string]any)
		}
		nestedParams["end_image_url"] = req.LastFrame
	}
	references := make(map[string]any, 3)
	if len(req.ReferenceImageList) > 0 {
		images := append([]string(nil), req.ReferenceImageList...)
		inputs["reference_images"] = images
		references["images"] = images
		params["reference_image_urls"] = images
		if nestedParams == nil {
			nestedParams = make(map[string]any)
		}
		nestedParams["reference_image_urls"] = images
	}
	if len(req.ReferenceAudioList) > 0 {
		audio := append([]string(nil), req.ReferenceAudioList...)
		inputs["reference_audio"] = audio
		references["audio"] = audio
		params["reference_audio_urls"] = audio
		if nestedParams == nil {
			nestedParams = make(map[string]any)
		}
		nestedParams["reference_audio_urls"] = audio
	}
	if len(req.ReferenceVideoList) > 0 {
		videos := append([]string(nil), req.ReferenceVideoList...)
		inputs["reference_videos"] = videos
		references["videos"] = videos
		params["reference_video_urls"] = videos
		if nestedParams == nil {
			nestedParams = make(map[string]any)
		}
		nestedParams["reference_video_urls"] = videos
	}
	if len(references) > 0 {
		params["references"] = references
	}
	if len(inputs) > 0 {
		params["inputs"] = inputs
	}
	params["params"] = nestedParams
	// These values are gateway-derived and cannot be spoofed through the
	// provider-specific params object used for upstream inputs.
	params["mode"] = effectiveVideoMode(req)
	if seconds := req.BillingSeconds(); seconds > 0 {
		params["duration"] = seconds
		// Compatibility alias for existing saved pricing rules. New rules use
		// duration and the model panel no longer suggests seconds.
		params["seconds"] = seconds
	}
	return params
}

// runVideoTask executes an async generation in the background: it drives the
// same failover loop as the sync path, then rehosts, bills and stores the
// final clip on the task.
func runVideoTask(task *model.GenerationTask, req VideoRequest, route *model.ModelRoute, apiKeyID, apiKeyName any, appName, appURL, requestID string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("relay: video task %s panicked: %v", task.ID, r)
			_ = model.FailGenerationTask(task.ID, "internal error while running task")
		}
	}()

	start := time.Now()
	if err := model.MarkGenerationTaskInProgress(task.ID); err != nil {
		log.Printf("relay: video task %s: failed to mark in progress: %v", task.ID, err)
	}

	result, p, atomic, err := generateVideoThroughRoute(&req, route)
	if err != nil {
		if failErr := model.FailGenerationTask(task.ID, encodeTaskError(err)); failErr != nil {
			log.Printf("relay: video task %s: failed to store failure: %v", task.ID, failErr)
		}
		logVideoFailure(req, err.Error(), apiKeyID, apiKeyName, appName, appURL, start)
		return
	}

	finalBody := maybeRehostVideos(result.Raw, requestID)
	if err := model.CompleteGenerationTask(task.ID, string(finalBody)); err != nil {
		log.Printf("relay: video task %s: failed to store result: %v", task.ID, err)
	}
	logVideoCall(req, p, atomic, route, result, apiKeyID, apiKeyName, appName, appURL, requestID, start)
}

// videoEnvelope renders a task as an OpenAI video object. The generated clips
// are additionally exposed under "data" (as the images API does) so callers
// get a usable URL without a second round trip to /content.
func videoEnvelope(task *model.GenerationTask) gin.H {
	envelope := gin.H{
		"id":         task.ID,
		"object":     "video",
		"model":      task.Model,
		"status":     task.Status,
		"progress":   0,
		"created_at": task.CreatedAt.Unix(),
	}

	var req VideoRequest
	if task.RequestJSON != "" {
		_ = json.Unmarshal([]byte(task.RequestJSON), &req)
	}
	if req.Size != "" {
		envelope["size"] = req.Size
	}
	if req.Resolution != "" {
		envelope["resolution"] = req.Resolution
	}
	if req.Seconds > 0 {
		envelope["seconds"] = req.Seconds.String()
	}
	if req.Quality != "" {
		envelope["quality"] = req.Quality
	}
	if task.CompletedAt != nil {
		envelope["completed_at"] = task.CompletedAt.Unix()
	}

	switch task.Status {
	case model.TaskStatusCompleted:
		envelope["progress"] = 100
		var result struct {
			Data    []json.RawMessage `json:"data"`
			Seconds float64           `json:"seconds"`
		}
		if json.Unmarshal([]byte(task.ResultJSON), &result) == nil && len(result.Data) > 0 {
			envelope["data"] = result.Data
			if result.Seconds > 0 {
				envelope["seconds"] = Seconds(result.Seconds).String()
			}
		}
	case model.TaskStatusFailed:
		envelope["error"] = decodeTaskError(task.ErrorMessage)
	}
	return envelope
}

// videoURLsToResult wraps hosted clip URLs in the gateway's video response
// shape. secondsPerClip is the generated length when the adapter knows it —
// the duration the upstream was asked for, or the one it reported back — and
// 0 when it does not.
func videoURLsToResult(urls []string, secondsPerClip float64) (*VideoResult, error) {
	data := make([]map[string]any, 0, len(urls))
	for _, u := range urls {
		data = append(data, map[string]any{"url": u})
	}
	payload := map[string]any{"created": time.Now().Unix(), "data": data}

	total := secondsPerClip * float64(len(urls))
	if total > 0 {
		payload["seconds"] = total
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &VideoResult{Raw: out, VideoCount: len(urls), Seconds: total}, nil
}

// collectMediaURLs pulls file URLs out of the shapes task APIs use for
// generated media: a bare URL, a list of URLs, an object with a "url" field
// (itself a string or a list), or a list of such objects. Video schemas vary
// far more than image ones, so the adapters share one tolerant reader.
func collectMediaURLs(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if text = strings.TrimSpace(text); text != "" {
			return []string{text}
		}
		return nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		urls := make([]string, 0, len(list))
		for _, item := range list {
			urls = append(urls, collectMediaURLs(item)...)
		}
		return urls
	}
	var object struct {
		URL json.RawMessage `json:"url"`
	}
	if json.Unmarshal(raw, &object) == nil {
		return collectMediaURLs(object.URL)
	}
	return nil
}

// firstMediaURL returns the first data[].url in a stored generation result.
func firstMediaURL(resultJSON string) string {
	var result struct {
		Data []struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(resultJSON), &result) != nil {
		return ""
	}
	for _, item := range result.Data {
		if item.URL != "" {
			return item.URL
		}
	}
	return ""
}

// videoDuration is the total generated length used for billing: what the
// upstream reported, otherwise the requested length times the clip count.
func videoDuration(req VideoRequest, result *VideoResult) float64 {
	if result.Seconds > 0 {
		return result.Seconds
	}
	if req.Seconds > 0 {
		count := result.VideoCount
		if count == 0 {
			count = 1
		}
		return float64(req.Seconds) * float64(count)
	}
	return 0
}

// videoAmountMicroUSD prices a generation against a per-clip and a per-second
// rate. Models normally configure one or the other.
func videoAmountMicroUSD(count int, seconds float64, perVideo, perSecond int64) int64 {
	return int64(count)*perVideo + int64(seconds*float64(perSecond))
}

// logVideoCall persists a CallLog for a successful generation. Cost uses the
// atomic model's prices; charged uses the route's selling prices.
func logVideoCall(req VideoRequest, p *model.Provider, atomic *model.ProviderModel, route *model.ModelRoute, result *VideoResult, apiKeyID, apiKeyName any, appName, appURL, requestID string, start time.Time) {
	seconds := videoDuration(req, result)
	entry := &model.CallLog{
		Model:                       req.Model,
		UpstreamModel:               result.UpstreamModel,
		RouteName:                   realRouteName(route),
		CallType:                    model.ModelTypeVideo,
		RequestID:                   requestID,
		ProviderID:                  p.ID,
		ProviderModelID:             atomic.ID,
		ProviderName:                p.Name,
		ApiKeyID:                    toInt(apiKeyID),
		ApiKeyName:                  toString(apiKeyName),
		AppName:                     appName,
		AppURL:                      appURL,
		Async:                       req.IsAsync(),
		VideoCount:                  result.VideoCount,
		VideoSeconds:                seconds,
		VideoPriceMicroUSD:          atomic.VideoPriceMicroUSD,
		VideoPriceMicroUSDPerSecond: atomic.VideoPriceMicroUSDPerSecond,
		DurationMs:                  time.Since(start).Milliseconds(),
		Status:                      "success",
		MarkupBPS:                   int(routeMarkupBPS(route)),
		LossRouted:                  result.LossRouted,
	}
	if entry.UpstreamModel == "" {
		entry.UpstreamModel = atomic.UpstreamModel
	}

	usage := model.PricingUsage{Requests: 1, Outputs: result.VideoCount, Seconds: seconds, InputCharacters: pricingCharacters(req.Prompt)}
	if result.Pricing == nil {
		entry.CostMicroUSD = videoAmountMicroUSD(result.VideoCount, seconds, atomic.VideoPriceMicroUSD, atomic.VideoPriceMicroUSDPerSecond)
	}
	if result.Usage != nil {
		entry.PromptTokens = result.Usage.InputTokens
		entry.CompletionTokens = result.Usage.OutputTokens
		entry.TotalTokens = result.Usage.TotalTokens
		usage.InputTokens, usage.OutputTokens = entry.PromptTokens, entry.CompletionTokens
		if result.Pricing == nil {
			entry.InputPriceMicroUSDPerM = atomic.InputPriceMicroUSDPerM
			entry.OutputPriceMicroUSDPerM = atomic.OutputPriceMicroUSDPerM
			entry.CostMicroUSD += tokenAmountMicroUSD(entry.PromptTokens, 0, entry.CompletionTokens, atomic.InputPriceMicroUSDPerM, 0, atomic.OutputPriceMicroUSDPerM)
		}
	}
	if result.Pricing != nil {
		result.Pricing.apply(entry, usage, model.ModelTypeVideo)
	}

	if result.SellingPricing != nil {
		result.SellingPricing.applySelling(entry, usage)
	} else if videoRouteUsesModelPrices(route) {
		entry.ChargedMicroUSD = markupAmountMicroUSD(entry.CostMicroUSD, route)
	} else {
		videoPrice, perSecond, inPrice, outPrice := videoSellingPrices(route, atomic)
		entry.ChargedMicroUSD = videoAmountMicroUSD(result.VideoCount, seconds, videoPrice, perSecond)
		if result.Usage != nil {
			entry.ChargedMicroUSD += tokenAmountMicroUSD(entry.PromptTokens, 0, entry.CompletionTokens, inPrice, 0, outPrice)
		}
	}

	go model.CreateCallLog(entry)
}

func logVideoFailure(req VideoRequest, errMsg string, apiKeyID, apiKeyName any, appName, appURL string, start time.Time) {
	go model.CreateCallLog(&model.CallLog{
		Model:        req.Model,
		CallType:     model.ModelTypeVideo,
		AppName:      appName,
		AppURL:       appURL,
		Async:        req.IsAsync(),
		DurationMs:   time.Since(start).Milliseconds(),
		Status:       "error",
		ErrorMessage: errMsg,
		ApiKeyID:     toInt(apiKeyID),
		ApiKeyName:   toString(apiKeyName),
	})
}
