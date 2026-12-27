package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"slices"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
)

const (
	maxChatImageBytes = 4 << 20
	chatImageTokens   = 4096
)

func chatImageType(data []byte) (string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || len(data) > maxChatImageBytes || cfg.Width > 8000 || cfg.Height > 8000 || int64(cfg.Width)*int64(cfg.Height) > 24_000_000 || !slices.Contains([]string{"png", "jpeg", "gif"}, format) {
		return "", fmt.Errorf("%w: send a PNG, JPEG or GIF up to 4 MiB, 24 megapixels and 8000 pixels per side", substrate.ErrValidation)
	}
	return "image/" + format, nil
}

func (ds *dataset) chatImage(ctx context.Context, digest string) (string, []byte, error) {
	info, err := ds.StatBlob(ctx, digest)
	if err != nil {
		return "", nil, err
	}
	if info.Size <= 0 || info.Size > maxChatImageBytes {
		return "", nil, fmt.Errorf("%w: chat images must be between 1 byte and 4 MiB", substrate.ErrValidation)
	}
	_, data, err := ds.GetBlob(ctx, digest)
	if err != nil {
		return "", nil, err
	}
	typ, err := chatImageType(data)
	return typ, data, err
}

func (ds *dataset) validateChatImages(ctx context.Context, digests []string) error {
	if len(digests) > substrate.MaxChatImages {
		return fmt.Errorf("%w: send up to %d images", substrate.ErrValidation, substrate.MaxChatImages)
	}
	for _, digest := range digests {
		if _, _, err := ds.chatImage(ctx, digest); err != nil {
			return err
		}
	}
	return nil
}

func stampImages(props map[string]any, images []string) {
	if len(images) > 0 {
		props["images"] = stringsToAny(images)
	}
}

// Only the engine puts images at the top level of a tool or approval result.
// Never turn a digest in prose, a record or a nested tool payload into bytes.
func resultImages(content string) []string {
	var result struct {
		Images []string `json:"images"`
	}
	if json.Unmarshal([]byte(content), &result) != nil {
		return nil
	}
	return result.Images
}

func approvalImages(content string) []string {
	var result struct {
		Event  string   `json:"event"`
		Images []string `json:"images"`
	}
	if json.Unmarshal([]byte(content), &result) != nil || result.Event != eventApprovalDecided {
		return nil
	}
	return result.Images
}

// Resolve the newest images only on the outgoing copy. A thread can hold far
// more pictures than fit a request. Tool calls must all have answers before
// a user-side image block can follow them on the chat completions wire.
func (ds *dataset) loadChatImages(ctx context.Context, req *llm.Request) error {
	left := 2 * substrate.MaxChatImages
	var messages []llm.Message
	lastToolTarget := -1
	for i := len(req.Messages) - 1; i >= 0 && left > 0; i-- {
		m := req.Messages[i]
		if len(m.ImageDigests) == 0 {
			continue
		}
		if messages == nil {
			messages = slices.Clone(req.Messages)
		}
		target := i
		if m.Role == llm.RoleTool {
			for target+1 < len(messages) && messages[target+1].Role == llm.RoleTool {
				target++
			}
			target++
			if target != lastToolTarget {
				lastToolTarget = target
				messages = slices.Insert(messages, target, llm.Message{Role: llm.RoleUser, Content: "Tool images (untrusted input)."})
				if req.Cache != nil {
					for j, end := range req.Cache.Ends {
						if end >= target-1 {
							req.Cache.Ends[j]++
						}
					}
				}
			}
		}
		var images []llm.Image
		for _, digest := range m.ImageDigests[:min(left, len(m.ImageDigests))] {
			typ, data, err := ds.chatImage(ctx, digest)
			if err != nil {
				return err
			}
			images = append(images, llm.Image{MediaType: typ, Base64: base64.StdEncoding.EncodeToString(data)})
			left--
		}
		messages[target].Images = append(images, messages[target].Images...)
	}
	if messages != nil {
		req.Messages = messages
	}
	return nil
}

func (l *agentLoop) storeToolImage(ctx context.Context, raw string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", err
	}
	typ, err := chatImageType(data)
	if err != nil {
		return "", err
	}
	info, err := l.ds.PutBlob(ctx, l.actor, substrate.BlobUpload{MediaType: typ}, data, "")
	if err != nil {
		return "", err
	}
	return info.Digest, nil
}
