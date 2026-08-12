package relay

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// Image edit (image-to-image) support. The gateway accepts source images on
// POST /v1/images/generations via the "image" extension field; adapters
// translate that into the provider's native edit surface (OpenAI's multipart
// /images/edits, fal's image_urls parameter).

const maxSourceImageBytes = 32 << 20 // per-image download cap

var imageDownloadClient = &http.Client{Timeout: 60 * time.Second}

// normalizeImageInputs turns the "image" request field (string or array of
// strings) into a flat list. Entries must be http(s) URLs or data URIs.
func normalizeImageInputs(raw any) ([]string, error) {
	return normalizeURLInputs(raw, "image")
}

// normalizeURLInputs is the shared reader behind every source-media field
// (images on the images/videos endpoints, reference tracks on the audio and
// music ones): it accepts a string or an array of strings and validates that
// each entry is an http(s) URL or a base64 data URI. field names the request
// parameter so the error tells the caller which one to fix.
func normalizeURLInputs(raw any, field string) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	var items []string
	switch v := raw.(type) {
	case string:
		items = []string{v}
	case []string:
		items = append(items, v...)
	case []any:
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, errors.New(field + " must be a string or an array of strings")
			}
			items = append(items, s)
		}
	default:
		return nil, errors.New(field + " must be a string or an array of strings")
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !strings.HasPrefix(item, "http://") && !strings.HasPrefix(item, "https://") && !strings.HasPrefix(item, "data:") {
			return nil, errors.New("each " + field + " must be an http(s) URL or a base64 data URI")
		}
		out = append(out, item)
	}
	return out, nil
}

// fetchImageBytes resolves one normalized image input to raw bytes plus a
// mime type: data URIs are decoded, URLs are downloaded.
func fetchImageBytes(source string) ([]byte, string, error) {
	if strings.HasPrefix(source, "data:") {
		meta, payload, ok := strings.Cut(source[len("data:"):], ",")
		if !ok {
			return nil, "", errors.New("invalid data URI")
		}
		mime := strings.TrimSuffix(strings.Split(meta, ";")[0], ",")
		if mime == "" {
			mime = "image/png"
		}
		var data []byte
		var err error
		if strings.Contains(meta, "base64") {
			data, err = base64.StdEncoding.DecodeString(payload)
			if err != nil {
				// tolerate unpadded payloads
				data, err = base64.RawStdEncoding.DecodeString(payload)
			}
		} else {
			data = []byte(payload)
		}
		if err != nil {
			return nil, "", fmt.Errorf("invalid base64 image data: %w", err)
		}
		return data, mime, nil
	}

	resp, err := imageDownloadClient.Get(source)
	if err != nil {
		return nil, "", fmt.Errorf("failed to download source image: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("failed to download source image (status %d)", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("failed to read source image: %w", err)
	}
	if len(data) > maxSourceImageBytes {
		return nil, "", errors.New("source image exceeds the 32MB limit")
	}
	mime := resp.Header.Get("Content-Type")
	if mime == "" || !strings.HasPrefix(mime, "image/") {
		mime = "image/png"
	}
	return data, mime, nil
}

// formFileDataURI reads an uploaded file into the base64 data URI every
// adapter already understands. Video callers may upload the public
// first_image_url (or the former input_reference) as a multipart file;
// upstream video APIs take a URL or data URI instead, so the bytes are
// normalized on the way in.
func formFileDataURI(header *multipart.FileHeader) (string, error) {
	if header.Size > maxSourceImageBytes {
		return "", errors.New("source image exceeds the 32MB limit")
	}
	file, err := header.Open()
	if err != nil {
		return "", fmt.Errorf("failed to read uploaded image: %w", err)
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxSourceImageBytes+1))
	if err != nil {
		return "", fmt.Errorf("failed to read uploaded image: %w", err)
	}
	if len(data) > maxSourceImageBytes {
		return "", errors.New("source image exceeds the 32MB limit")
	}

	mimeType := header.Header.Get("Content-Type")
	if !strings.HasPrefix(mimeType, "image/") {
		mimeType = "image/png"
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func extensionForMime(mime string) string {
	switch mime {
	case "image/jpeg", "image/jpg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	default:
		return "png"
	}
}

// doImageEditRequest posts an OpenAI-format multipart edit request (model,
// prompt, image files and the optional generation params) and parses the
// response like doImageRequest.
func doImageEditRequest(req *ImageRequest, url string, setAuth func(*http.Request)) (*ImageResult, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	fields := map[string]string{
		"model":  editModelOrDefault(req),
		"prompt": req.Prompt,
	}
	if req.N != nil {
		fields["n"] = strconv.Itoa(*req.N)
	}
	for key, value := range map[string]string{
		"size": req.Size, "quality": req.Quality, "response_format": req.ResponseFormat,
		"output_format": req.OutputFormat, "background": req.Background, "user": req.User,
	} {
		if value != "" {
			fields[key] = value
		}
	}
	if req.OutputCompression != nil {
		fields["output_compression"] = strconv.Itoa(*req.OutputCompression)
	}
	for key, value := range req.ExtraParams {
		if _, exists := fields[key]; exists {
			continue
		}
		if s, ok := value.(string); ok {
			fields[key] = s
			continue
		}
		encoded, err := json.Marshal(value)
		if err == nil {
			fields[key] = string(encoded)
		}
	}
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			return nil, err
		}
	}

	// OpenAI accepts one "image" part or repeated "image[]" parts
	fieldName := "image"
	if len(req.ImageList) > 1 {
		fieldName = "image[]"
	}
	for i, source := range req.ImageList {
		data, mime, err := fetchImageBytes(source)
		if err != nil {
			return nil, err
		}
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, fieldName, fmt.Sprintf("image_%d.%s", i, extensionForMime(mime))))
		header.Set("Content-Type", mime)
		part, err := writer.CreatePart(header)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(data); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequest("POST", url, &buf)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	setAuth(httpReq)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUpstreamError(resp.StatusCode, raw)
	}

	var meta struct {
		Data  []json.RawMessage `json:"data"`
		Usage *ImageUsage       `json:"usage"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("invalid upstream response: %w", err)
	}
	return &ImageResult{Raw: raw, ImageCount: len(meta.Data), Usage: meta.Usage}, nil
}
