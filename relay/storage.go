package relay

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/grouter/grouter/model"
)

// storageHTTPClient is shared by image downloads and uploads. Generated
// images can be large, so the timeout is generous.
var storageHTTPClient = &http.Client{Timeout: 90 * time.Second}

// Per-object download caps. Clips are much larger than stills, and the whole
// object is held in memory to sign the upload, so the video cap stays modest.
// Audio and music sit in between: a long track is far bigger than a still but
// nowhere near a rendered clip.
const (
	maxRehostImageBytes = 64 << 20  // 64 MiB per image
	maxRehostVideoBytes = 256 << 20 // 256 MiB per clip
	maxRehostAudioBytes = 128 << 20 // 128 MiB per audio or music file
)

// maybeRehostImages rehosts an OpenAI-format image response.
func maybeRehostImages(raw []byte, requestID string) []byte {
	return maybeRehostMedia(raw, requestID, model.ModelTypeImage)
}

// maybeRehostVideos rehosts a generated-video response.
func maybeRehostVideos(raw []byte, requestID string) []byte {
	return maybeRehostMedia(raw, requestID, model.ModelTypeVideo)
}

// rehostLimit is the per-object download cap for a media type.
func rehostLimit(mediaType string) int {
	switch mediaType {
	case model.ModelTypeVideo:
		return maxRehostVideoBytes
	case model.ModelTypeAudio, model.ModelTypeMusic:
		return maxRehostAudioBytes
	default:
		return maxRehostImageBytes
	}
}

// maybeRehostMedia downloads the files referenced by data[].url in a
// generation response and re-uploads them to the configured object storage,
// rewriting each url to the public storage address. Any failure — no storage
// configured, download or upload error — leaves the affected url (or the
// whole body) unchanged so the caller still gets a usable response.
func maybeRehostMedia(raw []byte, requestID, mediaType string) []byte {
	cfg, err := model.GetStorageConfig()
	if err != nil {
		log.Printf("storage: failed to load config: %v", err)
		return raw
	}
	if !cfg.Enabled() {
		return raw
	}

	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return raw
	}
	data, ok := body["data"].([]any)
	if !ok || len(data) == 0 {
		return raw
	}

	var wg sync.WaitGroup
	rehosted := false
	var mu sync.Mutex
	for i, item := range data {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		srcURL, ok := entry["url"].(string)
		if !ok || srcURL == "" {
			continue
		}
		wg.Add(1)
		go func(i int, entry map[string]any, srcURL string) {
			defer wg.Done()
			publicURL, err := rehostOne(cfg, srcURL, requestID, i, mediaType)
			if err != nil {
				log.Printf("storage: rehost %s %d failed, keeping upstream url: %v", mediaType, i, err)
				return
			}
			mu.Lock()
			entry["url"] = publicURL
			rehosted = true
			mu.Unlock()
		}(i, entry, srcURL)
	}
	wg.Wait()

	if !rehosted {
		return raw
	}
	out, err := json.Marshal(body)
	if err != nil {
		return raw
	}
	return out
}

// rehostOne downloads one upstream file and uploads it to storage, returning
// the public URL it is now served from.
func rehostOne(cfg *model.StorageConfig, srcURL, requestID string, index int, mediaType string) (string, error) {
	limit := rehostLimit(mediaType)

	resp, err := storageHTTPClient.Get(srcURL)
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}
	if len(body) > limit {
		return "", fmt.Errorf("download: %s exceeds %d bytes", mediaType, limit)
	}

	contentType := resp.Header.Get("Content-Type")
	key := storageObjectKey(cfg.PathPrefix, requestID, index, mediaExtension(contentType, srcURL, mediaType))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if err := StorageUpload(cfg, key, body, contentType); err != nil {
		return "", err
	}
	return cfg.PublicBaseURL + "/" + key, nil
}

// storageObjectKey builds a date-partitioned object key, e.g.
// "grouter/2026/07/24/req_abc123-0.png".
func storageObjectKey(prefix, requestID string, index int, ext string) string {
	name := fmt.Sprintf("%s-%d%s", requestID, index, ext)
	key := time.Now().UTC().Format("2006/01/02") + "/" + name
	if prefix != "" {
		key = prefix + "/" + key
	}
	return key
}

// mediaExtension picks a file extension from the response content type,
// falling back to the source URL's path and finally to the media type's
// default (".png" for images, ".mp4" for video, ".mp3" for audio and music).
func mediaExtension(contentType, srcURL, mediaType string) string {
	if mt, _, err := mime.ParseMediaType(contentType); err == nil {
		switch mt {
		case "image/png":
			return ".png"
		case "image/jpeg":
			return ".jpg"
		case "image/webp":
			return ".webp"
		case "image/gif":
			return ".gif"
		case "image/avif":
			return ".avif"
		case "video/mp4":
			return ".mp4"
		case "video/webm":
			return ".webm"
		case "video/quicktime":
			return ".mov"
		case "audio/mpeg", "audio/mp3":
			return ".mp3"
		case "audio/wav", "audio/x-wav", "audio/wave":
			return ".wav"
		case "audio/ogg", "audio/vorbis":
			return ".ogg"
		case "audio/opus":
			return ".opus"
		case "audio/flac", "audio/x-flac":
			return ".flac"
		case "audio/mp4", "audio/x-m4a", "audio/m4a":
			return ".m4a"
		case "audio/aac":
			return ".aac"
		}
	}
	if u, err := url.Parse(srcURL); err == nil {
		if ext := strings.ToLower(path.Ext(u.Path)); ext != "" && len(ext) <= 5 {
			return ext
		}
	}
	switch mediaType {
	case model.ModelTypeVideo:
		return ".mp4"
	case model.ModelTypeAudio, model.ModelTypeMusic:
		return ".mp3"
	}
	return ".png"
}

// StorageUpload PUTs an object to the configured S3-compatible storage using
// path-style addressing and Signature V4. It covers AWS S3, Cloudflare R2,
// MinIO and other S3-compatible services without pulling in an SDK.
func StorageUpload(cfg *model.StorageConfig, key string, body []byte, contentType string) error {
	region := cfg.Region
	if region == "" {
		region = "auto"
	}
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return fmt.Errorf("invalid endpoint: %w", err)
	}

	canonicalPath := strings.TrimRight(endpoint.Path, "/") + "/" + cfg.Bucket + "/" + s3EncodePath(key)
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(body)

	req, err := http.NewRequest("PUT", endpoint.Scheme+"://"+endpoint.Host+canonicalPath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("X-Amz-Date", amzDate)

	canonicalHeaders := "content-type:" + contentType + "\n" +
		"host:" + endpoint.Host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "content-type;host;x-amz-content-sha256;x-amz-date"

	canonicalRequest := strings.Join([]string{
		"PUT", canonicalPath, "", canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")
	scope := dateStamp + "/" + region + "/s3/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256", amzDate, scope, sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	signingKey := hmacSHA256(hmacSHA256(hmacSHA256(hmacSHA256(
		[]byte("AWS4"+cfg.SecretAccessKey), dateStamp), region), "s3"), "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		cfg.AccessKeyID, scope, signedHeaders, signature))

	resp, err := storageHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("upload: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// s3EncodePath URI-encodes an object key per SigV4 rules: each path segment
// is percent-encoded (RFC 3986, unreserved characters only) with "/" kept.
func s3EncodePath(key string) string {
	segments := strings.Split(key, "/")
	for i, seg := range segments {
		segments[i] = s3EncodeSegment(seg)
	}
	return strings.Join(segments, "/")
}

func s3EncodeSegment(seg string) string {
	var b strings.Builder
	for _, c := range []byte(seg) {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}
