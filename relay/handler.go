package relay

import (
	"log"
	"math/rand"
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

func ChatCompletions(c *gin.Context) {
	var req ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": map[string]string{
				"message": "invalid request: " + err.Error(),
				"type":    "invalid_request_error",
			},
		})
		return
	}

	if req.Model == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": map[string]string{
				"message": "model is required",
				"type":    "invalid_request_error",
			},
		})
		return
	}

	// Find enabled channels for this model
	channels, err := model.GetEnabledChannelsForModel(req.Model)
	if err != nil || len(channels) == 0 {
		c.JSON(http.StatusNotFound, gin.H{
			"error": map[string]string{
				"message": "no available channel for model: " + req.Model,
				"type":    "invalid_request_error",
			},
		})
		return
	}

	// Group channels by priority (descending)
	groups := groupByPriority(channels)

	var lastErr error

	// Try each priority group, fallback to next on failure
	for _, group := range groups {
		// Shuffle within same priority by weight
		ordered := weightedShuffle(group)

		for _, ch := range ordered {
			provider := GetProvider(&ch)

			// Resolve the upstream model ID (handle name:id mapping)
			upstreamModel := ch.FindUpstreamModelID(req.Model)
			relayReq := req
			relayReq.Model = upstreamModel

			log.Printf("relay: model=%s -> %s channel=%d(%s) api_type=%s priority=%d",
				req.Model, upstreamModel, ch.ID, ch.Name, ch.APIType, ch.Priority)

			if relayReq.Stream {
				buf := &streamBuffer{}
				err := provider.Stream(&ch, &relayReq, buf, func() {})

				if err != nil {
					lastErr = err
					log.Printf("relay: channel=%d(%s) failed: %v, trying next", ch.ID, ch.Name, err)
					continue
				}

				c.Header("Content-Type", "text/event-stream")
				c.Header("Cache-Control", "no-cache")
				c.Header("Connection", "keep-alive")
				c.Writer.Write(buf.data)
				c.Writer.Flush()
				return
			}

			resp, err := provider.Send(&ch, &relayReq)
			if err != nil {
				lastErr = err
				log.Printf("relay: channel=%d(%s) failed: %v, trying next", ch.ID, ch.Name, err)
				continue
			}

			c.JSON(http.StatusOK, resp)
			return
		}
	}

	// All channels failed
	errMsg := "all channels failed"
	if lastErr != nil {
		errMsg = "all channels failed, last error: " + lastErr.Error()
	}
	c.JSON(http.StatusBadGateway, gin.H{
		"error": map[string]string{
			"message": errMsg,
			"type":    "upstream_error",
		},
	})
}

// priorityGroup holds channels at the same priority level
type priorityGroup struct {
	priority int
	channels []model.Channel
}

// groupByPriority groups channels by priority descending
func groupByPriority(channels []model.Channel) [][]model.Channel {
	m := make(map[int][]model.Channel)
	for _, ch := range channels {
		m[ch.Priority] = append(m[ch.Priority], ch)
	}

	priorities := make([]int, 0, len(m))
	for p := range m {
		priorities = append(priorities, p)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(priorities)))

	groups := make([][]model.Channel, len(priorities))
	for i, p := range priorities {
		groups[i] = m[p]
	}
	return groups
}

// weightedShuffle returns channels ordered by weighted random selection
// Higher weight = more likely to be tried first
func weightedShuffle(channels []model.Channel) []model.Channel {
	if len(channels) <= 1 {
		return channels
	}

	remaining := make([]model.Channel, len(channels))
	copy(remaining, channels)

	result := make([]model.Channel, 0, len(channels))
	for len(remaining) > 0 {
		totalWeight := 0
		for _, ch := range remaining {
			w := ch.Weight
			if w <= 0 {
				w = 1
			}
			totalWeight += w
		}

		r := rand.Intn(totalWeight)
		for i := range remaining {
			w := remaining[i].Weight
			if w <= 0 {
				w = 1
			}
			r -= w
			if r < 0 {
				result = append(result, remaining[i])
				remaining = append(remaining[:i], remaining[i+1:]...)
				break
			}
		}
	}
	return result
}

// streamBuffer captures all stream output so we can detect errors
// before committing to SSE headers
type streamBuffer struct {
	data []byte
}

func (b *streamBuffer) Write(p []byte) (n int, err error) {
	b.data = append(b.data, p...)
	return len(p), nil
}

// ListModels returns available models in OpenAI format
func ListModels(c *gin.Context) {
	channels, err := model.GetAllChannels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	modelSet := make(map[string]bool)
	var models []gin.H
	for _, ch := range channels {
		if ch.Status != 1 {
			continue
		}
		for _, m := range ch.Models {
			id := model.ExtractModelID(m)
			name := model.ExtractModelName(m)
			if !modelSet[id] {
				modelSet[id] = true
				entry := gin.H{
					"id":       id,
					"object":   "model",
					"owned_by": "grouter",
				}
				if name != id {
					entry["name"] = name
				}
				models = append(models, entry)
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"object": "list",
		"data":   models,
	})
}
