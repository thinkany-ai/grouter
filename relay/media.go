package relay

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

// Audio and music generation. The two families are the same pipeline — a
// prompt becomes a background task, the task yields hosted files, and billing
// is a per-file price plus a per-second one — so they share every handler
// here and differ only in the mediaKind descriptor they are dispatched with.

// AudioProvider is implemented by adapters that support audio generation
// (speech, sound effects, ambience). Adapters without it are skipped during
// routing.
type AudioProvider interface {
	GenerateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error)
}

// MusicProvider is implemented by adapters that support music generation.
type MusicProvider interface {
	GenerateMusic(provider *model.Provider, req *MediaRequest) (*MediaResult, error)
}

// AudioTaskSubmitter and MusicTaskSubmitter prove a key/model works by
// queueing a job without waiting for the file. Connectivity tests use them
// exclusively: generating real audio costs money and takes time.
type AudioTaskSubmitter interface {
	SubmitAudioTask(provider *model.Provider, req *MediaRequest) error
}

type MusicTaskSubmitter interface {
	SubmitMusicTask(provider *model.Provider, req *MediaRequest) error
}

// StorageBackedProvider is implemented by adapters whose upstream answers with
// the audio bytes rather than a hosted URL. They can only serve a result once
// object storage is configured, so a connectivity test flags a missing
// configuration instead of reporting a provider that cannot deliver as fine.
type StorageBackedProvider interface {
	RequiresObjectStorage() bool
}

// mediaKind is everything that differs between the audio and music endpoints:
// how their tasks are named and rendered, which adapter method serves them,
// and which price and log columns they bill against.
type mediaKind struct {
	callType string // model.ModelTypeAudio / model.ModelTypeMusic
	idPrefix string // task id prefix, e.g. "audiogen_1a2b…"
	object   string // "object" field of the response envelope
	label    string // noun used in error messages

	// generate runs one generation. served is false when the adapter does not
	// serve this family at all, which routing reports as an unusable provider
	// rather than an upstream failure.
	generate func(adapter Provider, p *model.Provider, req *MediaRequest) (result *MediaResult, served bool, err error)

	// modelPrices and routePrices read this family's per-file and per-second
	// rates off an atomic model (cost) and a route (selling price).
	modelPrices func(*model.ProviderModel) (perFile, perSecond int64)
	routePrices func(*model.ModelRoute) (perFile, perSecond int64)
	// setLogUsage fills in this family's columns on a call log
	setLogUsage func(entry *model.CallLog, count int, seconds float64, perFile, perSecond int64)
}

var audioKind = &mediaKind{
	callType: model.ModelTypeAudio,
	idPrefix: "audiogen",
	object:   "audio.generation",
	label:    "audio",
	generate: func(adapter Provider, p *model.Provider, req *MediaRequest) (*MediaResult, bool, error) {
		audio, ok := adapter.(AudioProvider)
		if !ok {
			return nil, false, nil
		}
		result, err := audio.GenerateAudio(p, req)
		return result, true, err
	},
	modelPrices: func(m *model.ProviderModel) (int64, int64) {
		return m.AudioPriceMicroUSD, m.AudioPriceMicroUSDPerSecond
	},
	routePrices: func(r *model.ModelRoute) (int64, int64) {
		return r.AudioPriceMicroUSD, r.AudioPriceMicroUSDPerSecond
	},
	setLogUsage: func(entry *model.CallLog, count int, seconds float64, perFile, perSecond int64) {
		entry.AudioCount, entry.AudioSeconds = count, seconds
		entry.AudioPriceMicroUSD, entry.AudioPriceMicroUSDPerSecond = perFile, perSecond
	},
}

var musicKind = &mediaKind{
	callType: model.ModelTypeMusic,
	idPrefix: "musicgen",
	object:   "music.generation",
	label:    "music",
	generate: func(adapter Provider, p *model.Provider, req *MediaRequest) (*MediaResult, bool, error) {
		music, ok := adapter.(MusicProvider)
		if !ok {
			return nil, false, nil
		}
		result, err := music.GenerateMusic(p, req)
		return result, true, err
	},
	modelPrices: func(m *model.ProviderModel) (int64, int64) {
		return m.MusicPriceMicroUSD, m.MusicPriceMicroUSDPerSecond
	},
	routePrices: func(r *model.ModelRoute) (int64, int64) {
		return r.MusicPriceMicroUSD, r.MusicPriceMicroUSDPerSecond
	},
	setLogUsage: func(entry *model.CallLog, count int, seconds float64, perFile, perSecond int64) {
		entry.MusicCount, entry.MusicSeconds = count, seconds
		entry.MusicPriceMicroUSD, entry.MusicPriceMicroUSDPerSecond = perFile, perSecond
	},
}

// CreateAudio handles the canonical POST /v1/audios/generations endpoint.
func CreateAudio(c *gin.Context) { createMedia(c, audioKind) }

// ListAudio handles GET /v1/audios/generations, newest first.
func ListAudio(c *gin.Context) { listMedia(c, audioKind) }

// GetAudio handles GET /v1/audios/generations/:id.
func GetAudio(c *gin.Context) { getMedia(c, audioKind) }

// DeleteAudio handles DELETE /v1/audios/generations/:id.
func DeleteAudio(c *gin.Context) { deleteMedia(c, audioKind) }

// GetAudioContent handles GET /v1/audios/generations/:id/content.
func GetAudioContent(c *gin.Context) { getMediaContent(c, audioKind) }

// CreateMusic handles POST /v1/music/generations.
func CreateMusic(c *gin.Context) { createMedia(c, musicKind) }

// ListMusic handles GET /v1/music/generations, newest first.
func ListMusic(c *gin.Context) { listMedia(c, musicKind) }

// GetMusic handles GET /v1/music/generations/:id.
func GetMusic(c *gin.Context) { getMedia(c, musicKind) }

// DeleteMusic handles DELETE /v1/music/generations/:id.
func DeleteMusic(c *gin.Context) { deleteMedia(c, musicKind) }

// GetMusicContent handles GET /v1/music/generations/:id/content.
func GetMusicContent(c *gin.Context) { getMediaContent(c, musicKind) }

// createMedia accepts one generation. Every request becomes a task so the
// file stays retrievable by id afterwards; async: false (a gateway extension,
// as on the videos endpoint) blocks until it is ready instead of returning the
// queued object immediately.
func createMedia(c *gin.Context, kind *mediaKind) {
	start := time.Now()

	appName, appURL := appInfo(c)
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	requestID := ensureRequestID(c)

	var req MediaRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		mediaError(c, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Model == "" {
		mediaError(c, http.StatusBadRequest, "model is required")
		return
	}
	if !modelAllowed(c, req.Model) {
		rejectModelAccess(c, req.Model)
		return
	}
	// Music models can be driven by lyrics alone (an instrumental style prompt
	// is optional there), so either field satisfies the requirement.
	if req.Prompt == "" && req.Lyrics == "" {
		mediaError(c, http.StatusBadRequest, "prompt is required")
		return
	}
	if kind == audioKind && req.Speed != nil && (*req.Speed < 0.25 || *req.Speed > 4) {
		mediaError(c, http.StatusBadRequest, "speed must be between 0.25 and 4.0")
		return
	}
	sources, err := normalizeURLInputs(req.Audio, "audio")
	if err != nil {
		mediaError(c, http.StatusBadRequest, err.Error())
		return
	}
	req.AudioList = sources

	route, err := resolveRoute(c, req.Model)
	if err != nil || routeType(route) != kind.callType || len(route.Members) == 0 {
		mediaError(c, http.StatusNotFound, "no available "+kind.label+" provider for model: "+req.Model)
		return
	}
	if err := preflightMediaRequest(kind, &req, route); err != nil {
		mediaErrorFrom(c, http.StatusBadRequest, err)
		return
	}

	taskID, err := model.NewGenerationTaskID(kind.idPrefix)
	if err != nil {
		mediaError(c, http.StatusInternalServerError, "failed to create task id")
		return
	}
	reqJSON, _ := json.Marshal(req)
	task := &model.GenerationTask{
		ID:          taskID,
		CallType:    kind.callType,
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
		go runMediaTask(kind, task, req, route, apiKeyID, apiKeyName, appName, appURL, requestID)
		c.JSON(http.StatusOK, mediaEnvelope(kind, task))
		return
	}

	result, p, atomic, err := generateMediaThroughRoute(kind, &req, route, requestID)
	if err != nil {
		if failErr := model.FailGenerationTask(task.ID, encodeTaskError(err)); failErr != nil {
			log.Printf("relay: %s task %s: failed to store failure: %v", kind.label, task.ID, failErr)
		}
		logMediaFailure(kind, req, err.Error(), apiKeyID, apiKeyName, appName, appURL, start)
		mediaErrorFrom(c, http.StatusBadGateway, err)
		return
	}

	finalBody := rehostUnlessStored(result, requestID, kind.callType)
	if err := model.CompleteGenerationTask(task.ID, string(finalBody)); err != nil {
		log.Printf("relay: %s task %s: failed to store result: %v", kind.label, task.ID, err)
	}
	logMediaCall(kind, req, p, atomic, route, result, apiKeyID, apiKeyName, appName, appURL, requestID, start)

	completedAt := time.Now()
	task.Status, task.ResultJSON, task.CompletedAt = model.TaskStatusCompleted, string(finalBody), &completedAt
	c.JSON(http.StatusOK, mediaEnvelope(kind, task))
}

func getMedia(c *gin.Context, kind *mediaKind) {
	task, ok := ownedMediaTask(c, kind.callType, kind.label)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, mediaEnvelope(kind, task))
}

func listMedia(c *gin.Context, kind *mediaKind) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	tasks, err := model.ListGenerationTasks(c.GetInt("user_id"), kind.callType, limit)
	if err != nil {
		mediaError(c, http.StatusInternalServerError, "failed to list "+kind.label+": "+err.Error())
		return
	}
	data := make([]gin.H, 0, len(tasks))
	for i := range tasks {
		data = append(data, mediaEnvelope(kind, &tasks[i]))
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": data})
}

// deleteMedia forgets the gateway's record of the job; files already rehosted
// to object storage are left in place.
func deleteMedia(c *gin.Context, kind *mediaKind) {
	task, ok := ownedMediaTask(c, kind.callType, kind.label)
	if !ok {
		return
	}
	if err := model.DeleteGenerationTask(task.ID); err != nil {
		mediaError(c, http.StatusInternalServerError, "failed to delete "+kind.label+": "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": task.ID, "object": kind.callType + ".deleted", "deleted": true})
}

// getMediaContent streams the finished file through the gateway, the way the
// videos endpoint does, so clients get bytes rather than a redirect.
func getMediaContent(c *gin.Context, kind *mediaKind) {
	task, ok := ownedMediaTask(c, kind.callType, kind.label)
	if !ok {
		return
	}
	streamTaskContent(c, task, kind.label)
}

// ownedMediaTask loads the task named in the path, answering 404 when it does
// not exist, is of another call type, or belongs to someone else. A missing
// task and another user's task are indistinguishable on purpose.
func ownedMediaTask(c *gin.Context, callType, label string) (*model.GenerationTask, bool) {
	task, err := model.GetGenerationTask(c.Param("id"))
	if err != nil || task.UserID != c.GetInt("user_id") || task.CallType != callType {
		mediaError(c, http.StatusNotFound, "no "+label+" found with id: "+c.Param("id"))
		return nil, false
	}
	return task, true
}

// streamTaskContent proxies a finished task's first output file to the client.
// Upstreams hand back hosted URLs rather than bytes, so the gateway streams
// the file through — which is what OpenAI's SDKs expect from a /content
// endpoint. Range requests are forwarded so players can seek.
func streamTaskContent(c *gin.Context, task *model.GenerationTask, label string) {
	if task.Status != model.TaskStatusCompleted {
		mediaError(c, http.StatusConflict, label+" "+task.ID+" is not ready yet (status: "+task.Status+")")
		return
	}
	src := firstMediaURL(task.ResultJSON)
	if src == "" {
		mediaError(c, http.StatusNotFound, label+" "+task.ID+" has no downloadable content")
		return
	}

	upstreamReq, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, src, nil)
	if err != nil {
		mediaError(c, http.StatusBadGateway, "failed to fetch "+label+" content: "+err.Error())
		return
	}
	if rangeHeader := c.GetHeader("Range"); rangeHeader != "" {
		upstreamReq.Header.Set("Range", rangeHeader)
	}
	resp, err := mediaProxyClient.Do(upstreamReq)
	if err != nil {
		mediaError(c, http.StatusBadGateway, "failed to fetch "+label+" content: "+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		mediaError(c, http.StatusBadGateway, fmt.Sprintf("failed to fetch %s content (status %d)", label, resp.StatusCode))
		return
	}

	for _, header := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if value := resp.Header.Get(header); value != "" {
			c.Header(header, value)
		}
	}
	c.Status(resp.StatusCode)
	if _, err := io.Copy(c.Writer, resp.Body); err != nil {
		log.Printf("relay: %s %s: content stream interrupted: %v", label, task.ID, err)
	}
}

// generateMediaThroughRoute runs the priority/weight failover loop shared by
// the sync and async paths and returns the first successful result together
// with the provider and atomic model that served it.
func generateMediaThroughRoute(kind *mediaKind, req *MediaRequest, route *model.ModelRoute, requestID string) (*MediaResult, *model.Provider, *model.ProviderModel, error) {
	groups, memberByProvider := buildRouting(route.Members)

	routeErr := &RouteError{}
	plan := newRoutePlan(route)
	for _, tier := range plan.tiers() {
		for _, group := range groups {
			for _, p := range weightedShuffle(group) {
				if !plan.admit(tier, p.ID, memberByProvider[p.ID].ProviderModel.ID) {
					continue
				}
				atomic := memberByProvider[p.ID].ProviderModel
				relayReq, variant, prepareErr := prepareMediaRequest(kind, req, &atomic)
				if prepareErr != nil {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "request_variant_error", Message: prepareErr.Error()})
					continue
				}
				sellingPricing, pricingErr := resolveRoutePricing(route, mediaPricingContext(kind, relayReq))
				if pricingErr != nil {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "selling_price_error", Message: pricingErr.Error()})
					continue
				}
				loses := mediaLoses(kind, relayReq, &p, &atomic, route, variant.Pricing, sellingPricing)
				if skip, blocked := plan.deferLoss(tier, p.ID, loses); skip {
					if blocked {
						routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "loss_blocked", Message: (&blockedLossError{provider: p.Name}).Error()})
					}
					continue
				}

				log.Printf("relay: %s model=%s -> %s provider=%d(%s) priority=%d",
					kind.label, req.Model, variant.UpstreamModel, p.ID, p.Name, p.Priority)

				result, served, err := kind.generate(GetProvider(&p), &p, relayReq)
				if served {
					// Recorded before storage: a storage failure is not the upstream's
					recordMemberOutcome(atomic.ID, err)
				}
				if err == nil && served && len(result.Inline) > 0 {
					// This upstream answered with the audio itself. Landing it in
					// storage here, inside the loop, means a storage failure is
					// just another failed attempt and routing moves on.
					err = storeInlineMedia(result, requestID, kind.callType)
				}
				if !served {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{
						Provider: p.Name,
						Type:     "unsupported_provider",
						Message:  fmt.Sprintf("provider %s does not support %s generation", p.Name, kind.label),
					})
					continue
				}
				if err != nil {
					attempt, ok := err.(*UpstreamError)
					if !ok {
						attempt = &UpstreamError{Type: "upstream_error", Message: err.Error()}
					}
					attempt.Provider = p.Name
					routeErr.Attempts = append(routeErr.Attempts, attempt)
					log.Printf("relay: %s provider=%d(%s) failed: %v, trying next", kind.label, p.ID, p.Name, err)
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

func preflightMediaRequest(kind *mediaKind, req *MediaRequest, route *model.ModelRoute) error {
	routeErr := &RouteError{}
	for i := range route.Members {
		atomic := &route.Members[i].ProviderModel
		relayReq, variant, err := prepareMediaRequest(kind, req, atomic)
		if err == nil {
			var selling *resolvedPricing
			selling, err = resolveRoutePricing(route, mediaPricingContext(kind, relayReq))
			if err == nil && route.BlockLossRouting && mediaLoses(kind, relayReq, &atomic.Provider, atomic, route, variant.Pricing, selling) {
				err = &blockedLossError{provider: atomic.Provider.Name}
			}
		}
		if err == nil {
			return nil
		} else {
			routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: atomic.Provider.Name, Type: "pricing_error", Message: err.Error()})
		}
	}
	return routeErr
}

func prepareMediaRequest(kind *mediaKind, req *MediaRequest, atomic *model.ProviderModel) (*MediaRequest, *resolvedModelRule, error) {
	baseConfig := parseExtraParams(atomic.ExtraParams)
	probeReq := *req
	probeReq.AdapterParams, probeReq.ExtraParams = splitAdapterParams(baseConfig)
	probeReq.ExtraParams = mergeRequestParams(probeReq.ExtraParams, req.Params)
	probeReq.Params = nil
	variant, err := resolveModelRule(atomic, mediaPricingContext(kind, &probeReq), atomic.UpstreamModel, baseConfig)
	if err != nil {
		return nil, nil, err
	}

	relayReq := *req
	relayReq.Model = variant.UpstreamModel
	relayReq.EditModel = atomic.EditUpstreamModel
	if variant.ExplicitEndpoint {
		relayReq.EditModel = variant.UpstreamModel
	}
	relayReq.AdapterParams, relayReq.ExtraParams = splitAdapterParams(variant.ConfiguredParams)
	relayReq.ExtraParams = mergeRequestParams(relayReq.ExtraParams, req.Params)
	relayReq.Params = nil
	relayReq.Async = nil
	relayReq.Audio = nil // normalized into AudioList; never forwarded as-is
	return &relayReq, variant, nil
}

// runMediaTask executes an async generation in the background: it drives the
// same failover loop as the sync path, then rehosts, bills and stores the
// final file on the task.
func runMediaTask(kind *mediaKind, task *model.GenerationTask, req MediaRequest, route *model.ModelRoute, apiKeyID, apiKeyName any, appName, appURL, requestID string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("relay: %s task %s panicked: %v", kind.label, task.ID, r)
			_ = model.FailGenerationTask(task.ID, "internal error while running task")
		}
	}()

	start := time.Now()
	if err := model.MarkGenerationTaskInProgress(task.ID); err != nil {
		log.Printf("relay: %s task %s: failed to mark in progress: %v", kind.label, task.ID, err)
	}

	result, p, atomic, err := generateMediaThroughRoute(kind, &req, route, requestID)
	if err != nil {
		if failErr := model.FailGenerationTask(task.ID, encodeTaskError(err)); failErr != nil {
			log.Printf("relay: %s task %s: failed to store failure: %v", kind.label, task.ID, failErr)
		}
		logMediaFailure(kind, req, err.Error(), apiKeyID, apiKeyName, appName, appURL, start)
		return
	}

	finalBody := rehostUnlessStored(result, requestID, kind.callType)
	if err := model.CompleteGenerationTask(task.ID, string(finalBody)); err != nil {
		log.Printf("relay: %s task %s: failed to store result: %v", kind.label, task.ID, err)
	}
	logMediaCall(kind, req, p, atomic, route, result, apiKeyID, apiKeyName, appName, appURL, requestID, start)
}

// rehostUnlessStored runs the usual rehosting pass, except on results the
// adapter already landed in the gateway's own storage — re-downloading our
// own file only to upload it again under a second key.
func rehostUnlessStored(result *MediaResult, requestID, mediaType string) []byte {
	if result.Stored {
		return result.Raw
	}
	return maybeRehostMedia(result.Raw, requestID, mediaType)
}

// mediaEnvelope renders a task as an async media object, shaped like the one
// the videos endpoint returns: status and progress while it runs, then the
// generated files under "data" so callers get a usable URL without a second
// round trip to /content.
func mediaEnvelope(kind *mediaKind, task *model.GenerationTask) gin.H {
	envelope := gin.H{
		"id":         task.ID,
		"object":     kind.object,
		"model":      task.Model,
		"status":     task.Status,
		"progress":   0,
		"created_at": task.CreatedAt.Unix(),
	}

	var req MediaRequest
	if task.RequestJSON != "" {
		_ = json.Unmarshal([]byte(task.RequestJSON), &req)
	}
	if req.Seconds > 0 {
		envelope["seconds"] = req.Seconds.String()
	}
	if req.ResponseFormat != "" {
		envelope["response_format"] = req.ResponseFormat
	}
	if req.Voice != "" {
		envelope["voice"] = req.Voice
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

// mediaURLsToResult wraps hosted file URLs in the gateway's media response
// shape. secondsPerFile is the generated length when the adapter knows it —
// the duration the upstream was asked for, or the one it reported back — and
// 0 when it does not.
func mediaURLsToResult(urls []string, secondsPerFile float64) (*MediaResult, error) {
	total := secondsPerFile * float64(len(urls))
	raw, err := mediaPayload(urls, total)
	if err != nil {
		return nil, err
	}
	return &MediaResult{Raw: raw, Count: len(urls), Seconds: total}, nil
}

// mediaPayload renders the gateway's media response body for a set of hosted
// URLs and the total duration they represent.
func mediaPayload(urls []string, totalSeconds float64) ([]byte, error) {
	data := make([]map[string]any, 0, len(urls))
	for _, u := range urls {
		data = append(data, map[string]any{"url": u})
	}
	payload := map[string]any{"created": time.Now().Unix(), "data": data}
	if totalSeconds > 0 {
		payload["seconds"] = totalSeconds
	}
	return json.Marshal(payload)
}

// storeInlineMedia uploads a result's inline bytes to the configured object
// storage and rewrites it into the usual hosted-URL shape.
//
// Every other media upstream hands back a URL the gateway can rehost at its
// leisure; an upstream that answers with the audio itself leaves the bytes
// with nowhere to live, since the task envelope, the /content proxy and
// data[].url are all URL-shaped, and a multi-megabyte base64 blob has no
// business in a task row. Object storage is therefore a hard requirement for
// these providers rather than the optional convenience it is elsewhere — and
// saying so plainly beats failing somewhere less obvious later.
func storeInlineMedia(result *MediaResult, requestID, mediaType string) error {
	cfg, err := model.GetStorageConfig()
	if err != nil {
		return fmt.Errorf("failed to load storage config: %w", err)
	}
	return storeInlineMediaTo(cfg, result, requestID, mediaType)
}

// storeInlineMediaTo is storeInlineMedia against an explicit config, mirroring
// the maybeRehostMedia/rehostOne split.
func storeInlineMediaTo(cfg *model.StorageConfig, result *MediaResult, requestID, mediaType string) error {
	if !cfg.Enabled() {
		return fmt.Errorf("this provider returns the generated audio inline, so the gateway needs object storage to serve it from — configure it under Settings → Storage")
	}

	urls := make([]string, 0, len(result.Inline))
	for i, file := range result.Inline {
		contentType := file.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		key := storageObjectKey(cfg.PathPrefix, requestID, i, mediaExtension(contentType, "", mediaType))
		if err := StorageUpload(cfg, key, file.Data, contentType); err != nil {
			return err
		}
		urls = append(urls, cfg.PublicBaseURL+"/"+key)
	}

	raw, err := mediaPayload(urls, result.Seconds)
	if err != nil {
		return err
	}
	result.Raw, result.Count, result.Inline, result.Stored = raw, len(urls), nil, true
	return nil
}

// mediaDuration is the total generated length used for billing: what the
// upstream reported, otherwise the requested length times the file count.
func mediaDuration(req MediaRequest, result *MediaResult) float64 {
	if result.Seconds > 0 {
		return result.Seconds
	}
	if seconds := req.BillingSeconds(); seconds > 0 {
		count := result.Count
		if count == 0 {
			count = 1
		}
		return seconds * float64(count)
	}
	return 0
}

// mediaSellingPrices is the audio/music counterpart of chatSellingPrices: a
// route with every relevant selling price at zero is treated as unconfigured
// and bills at the served atomic model's prices instead.
func mediaSellingPrices(kind *mediaKind, route *model.ModelRoute, atomic *model.ProviderModel) (perFile, perSecond, in, out int64) {
	perFile, perSecond = kind.routePrices(route)
	in, out = route.InputPriceMicroUSDPerM, route.OutputPriceMicroUSDPerM
	if mediaRouteUsesModelPrices(kind, route) && atomic != nil {
		modelPerFile, modelPerSecond := kind.modelPrices(atomic)
		return modelPerFile, modelPerSecond, atomic.InputPriceMicroUSDPerM, atomic.OutputPriceMicroUSDPerM
	}
	return
}

func mediaRouteUsesModelPrices(kind *mediaKind, route *model.ModelRoute) bool {
	if route == nil {
		return false
	}
	perFile, perSecond := kind.routePrices(route)
	return route.InheritPrices ||
		(perFile == 0 && perSecond == 0 && route.InputPriceMicroUSDPerM == 0 && route.OutputPriceMicroUSDPerM == 0)
}

func mediaBillingMode(kind *mediaKind, p *model.Provider, atomic *model.ProviderModel) string {
	if atomic.BillingMode != "" && model.IsValidBillingMode(atomic.BillingMode) {
		return atomic.BillingMode
	}
	// Compatibility for in-memory configs and rows created before the billing
	// mode column existed. Persisted direct ElevenLabs rows are migrated.
	if kind.callType == model.ModelTypeAudio && p.Type == model.ProviderTypeElevenLabs {
		return model.BillingModeProviderCredits
	}
	return model.BillingModeMedia
}

func mediaCostPrices(kind *mediaKind, p *model.Provider, atomic *model.ProviderModel) (billingMode string, perFile, perSecond, perKUnits int64) {
	billingMode = mediaBillingMode(kind, p, atomic)
	perFile, perSecond = kind.modelPrices(atomic)
	perKUnits = atomic.CreditPriceMicroUSDPerK
	if billingMode == model.BillingModeInputCharacters || billingMode == model.BillingModeProviderCredits {
		perFile, perSecond = 0, 0
		if billingMode == model.BillingModeProviderCredits &&
			kind.callType == model.ModelTypeAudio &&
			p.Type == model.ProviderTypeElevenLabs &&
			perKUnits == 0 {
			perKUnits = elevenLabsDefaultCreditPriceMicroUSDPerK
		}
	} else {
		perKUnits = 0
	}
	return
}

// mediaInputCharacters counts text that becomes generated content. Speech and
// generic audio bill their input/prompt; music also bills separately supplied
// lyrics. Control instructions are not spoken content. Unicode code points,
// rather than bytes, keep Chinese and other multibyte text accurate.
func mediaInputCharacters(kind *mediaKind, req MediaRequest) int {
	characters := utf8.RuneCountInString(req.Prompt)
	if kind.callType == model.ModelTypeMusic {
		characters += utf8.RuneCountInString(req.Lyrics)
	}
	return characters
}

func mediaBillingUsage(kind *mediaKind, billingMode string, req MediaRequest, result *MediaResult) (units int, estimated bool) {
	switch billingMode {
	case model.BillingModeInputCharacters:
		return mediaInputCharacters(kind, req), false
	case model.BillingModeProviderCredits:
		return result.Credits, result.CreditsEstimated
	default:
		return 0, false
	}
}

// logMediaCall persists a CallLog for a successful generation. Cost uses the
// atomic model's prices; charged uses the route's selling prices.
func logMediaCall(kind *mediaKind, req MediaRequest, p *model.Provider, atomic *model.ProviderModel, route *model.ModelRoute, result *MediaResult, apiKeyID, apiKeyName any, appName, appURL, requestID string, start time.Time) {
	seconds := mediaDuration(req, result)
	billingMode, costPerFile, costPerSecond, unitPrice := mediaCostPrices(kind, p, atomic)
	if result.Pricing != nil {
		billingMode = model.BillingModeMedia
		costPerFile = priceValue(result.Pricing.Rates.PerOutputMicroUSD)
		costPerSecond = priceValue(result.Pricing.Rates.PerSecondMicroUSD)
		unitPrice = 0
	}

	entry := &model.CallLog{
		Model:           req.Model,
		UpstreamModel:   result.UpstreamModel,
		RouteName:       realRouteName(route),
		CallType:        kind.callType,
		RequestID:       requestID,
		ProviderID:      p.ID,
		ProviderModelID: atomic.ID,
		ProviderName:    p.Name,
		ApiKeyID:        toInt(apiKeyID),
		ApiKeyName:      toString(apiKeyName),
		AppName:         appName,
		AppURL:          appURL,
		Async:           req.IsAsync(),
		DurationMs:      time.Since(start).Milliseconds(),
		Status:          "success",
		MarkupBPS:       int(routeMarkupBPS(route)),
		BillingMode:     billingMode,
		LossRouted:      result.LossRouted,
	}
	if entry.UpstreamModel == "" {
		entry.UpstreamModel = atomic.UpstreamModel
	}
	kind.setLogUsage(entry, result.Count, seconds, costPerFile, costPerSecond)
	entry.Credits, entry.CreditsEstimated = mediaBillingUsage(kind, billingMode, req, result)
	entry.CreditPriceMicroUSDPerK = unitPrice

	usage := model.PricingUsage{
		Requests: 1, Outputs: result.Count, Seconds: seconds,
		InputCharacters: mediaInputCharacters(kind, req), ProviderCredits: result.Credits,
	}
	if result.Pricing == nil {
		entry.CostMicroUSD = mediaAmountMicroUSD(result.Count, seconds, costPerFile, costPerSecond)
		entry.CostMicroUSD += creditsAmountMicroUSD(entry.Credits, unitPrice)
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
		result.Pricing.apply(entry, usage, kind.callType)
		entry.CreditsEstimated = result.CreditsEstimated
	}

	if result.SellingPricing != nil {
		result.SellingPricing.applySelling(entry, usage)
	} else if mediaRouteUsesModelPrices(kind, route) {
		entry.ChargedMicroUSD = markupAmountMicroUSD(entry.CostMicroUSD, route)
	} else {
		sellPerFile, sellPerSecond, inPrice, outPrice := mediaSellingPrices(kind, route, atomic)
		entry.ChargedMicroUSD = mediaAmountMicroUSD(result.Count, seconds, sellPerFile, sellPerSecond)
		if result.Usage != nil {
			entry.ChargedMicroUSD += tokenAmountMicroUSD(entry.PromptTokens, 0, entry.CompletionTokens, inPrice, 0, outPrice)
		}
	}

	go model.CreateCallLog(entry)
}

func logMediaFailure(kind *mediaKind, req MediaRequest, errMsg string, apiKeyID, apiKeyName any, appName, appURL string, start time.Time) {
	go model.CreateCallLog(&model.CallLog{
		Model:        req.Model,
		CallType:     kind.callType,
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

// mediaAmountMicroUSD prices a generation against a per-file and a per-second
// rate. Models normally configure one or the other.
func mediaAmountMicroUSD(count int, seconds float64, perFile, perSecond int64) int64 {
	return int64(count)*perFile + int64(seconds*float64(perSecond))
}

// creditsAmountMicroUSD converts characters or provider credits at a
// configured USD-per-1000 rate. The historical name is retained because both
// are integer usage units and use the same arithmetic.
func creditsAmountMicroUSD(credits int, pricePerK int64) int64 {
	if credits <= 0 || pricePerK <= 0 {
		return 0
	}
	return (int64(credits)*pricePerK + 500) / 1000
}

// Audio and music model schemas are the least standardized of all the media
// families — the prompt alone lives under "prompt", "text", "gpt_description_prompt"
// depending on the model — so the input and output field names are all
// overridable through the atomic model's extra params.

// mediaParamField returns the input field name to use, preferring the
// operator's override for the given adapter param over the adapter's default.
func mediaParamField(adapterParams map[string]any, key, fallback string) string {
	if override, ok := adapterParams[key].(string); ok && override != "" {
		return override
	}
	return fallback
}

// mediaOutputKeys are the response fields providers put generated audio
// under, most specific first.
var mediaOutputKeys = []string{
	"audio", "audios", "audio_url", "audio_urls", "audio_file", "audio_files",
	"source_audio_url", "stream_audio_url", "output", "url", "urls",
}

// mediaOutputURLs finds the generated files in an upstream audio or music
// response. The file can sit at the top level ({"audio":{"url":…}}), inside a
// list ({"data":[{"audio_url":…}]}), or an object deeper still, so this walks
// the response breadth-first and takes the shallowest field named like an
// audio output — each read with the same tolerant reader the video adapters
// use. The "output_field" extra param pins the name outright when a model's
// schema defeats the guesswork.
func mediaOutputURLs(raw json.RawMessage, adapterParams map[string]any) []string {
	keys := mediaOutputKeys
	if override := mediaParamField(adapterParams, "output_field", ""); override != "" {
		keys = []string{override}
	}

	const maxDepth = 4
	level := expandJSONObjects(raw)
	for depth := 0; depth < maxDepth && len(level) > 0; depth++ {
		for _, object := range level {
			for _, key := range keys {
				if urls := collectMediaURLs(object[key]); len(urls) > 0 {
					return urls
				}
			}
		}
		var next []map[string]json.RawMessage
		for _, object := range level {
			fields := make([]string, 0, len(object))
			for key := range object {
				fields = append(fields, key)
			}
			// Sorted so a response with several nested objects is searched in
			// a stable order rather than Go's randomized map order.
			sort.Strings(fields)
			for _, key := range fields {
				next = append(next, expandJSONObjects(object[key])...)
			}
		}
		level = next
	}
	return nil
}

// expandJSONObjects returns the JSON objects reachable from a node without
// passing through another object: the node itself when it is one, or the
// objects inside it when it is a (possibly nested) array.
func expandJSONObjects(node json.RawMessage) []map[string]json.RawMessage {
	if len(node) == 0 {
		return nil
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(node, &object) == nil {
		if object == nil {
			return nil
		}
		return []map[string]json.RawMessage{object}
	}
	var list []json.RawMessage
	if json.Unmarshal(node, &list) == nil {
		var out []map[string]json.RawMessage
		for _, item := range list {
			out = append(out, expandJSONObjects(item)...)
		}
		return out
	}
	return nil
}
