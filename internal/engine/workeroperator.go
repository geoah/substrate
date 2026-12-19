package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	workerFirecrawl       = "providers.substrate.reamde.dev/firecrawl"
	workerFirecrawlHost   = "api.firecrawl.dev"
	workerOperatorTimeout = 25 * time.Second
	workerOperatorBytes   = 8 << 20
)

// Only these shipped operations have a server-side request builder. The
// ordinary operator allowance and published-package checks still apply.
func workerOperatorSupported(fn *vocabulary.Function) bool {
	if fn == nil || !slices.Contains(fn.Caps.Network, workerFirecrawlHost) {
		return false
	}
	switch fn.Identity() {
	case workerFirecrawl + "/websearch", workerFirecrawl + "/webscrape":
		return true
	}
	return false
}

// The caller retains the original invocation arguments. A worker can ask
// for its one result, but supplies no request fields, URL or headers.
func (b *callBackend) workerOperator(ctx context.Context, args any, key string) (any, error) {
	client := workerOperatorClient()
	defer client.CloseIdleConnections()
	return workerOperatorPost(ctx, client, b.fn, args, key)
}

func workerOperatorClient() *http.Client {
	client := egress.ConfinedClient()
	// The document fetcher's five-second response-header deadline is too
	// short for a scrape. Keep its public-only dialer and redirect refusal.
	client.Timeout = workerOperatorTimeout
	if tr, ok := client.Transport.(*http.Transport); ok {
		tr.ResponseHeaderTimeout = workerOperatorTimeout
	}
	return client
}

// Mirror the request shapes in the shipped websearch and webscrape bodies.
// In particular a zero limit selects the default before the clamp.
func workerOperatorPayload(fn *vocabulary.Function, args any) (string, map[string]any, error) {
	if !workerOperatorSupported(fn) {
		return "", nil, errors.New("operator request is outside the function's grant")
	}
	in, _ := args.(map[string]any)
	if fn.Name == "websearch" {
		query, _ := in["query"].(string)
		if query = strings.TrimSpace(query); query == "" {
			return "", nil, errors.New("query is required")
		}
		limit := 5
		if value := in["limit"]; value != nil {
			n, err := asFloat(value)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				return "", nil, errors.New("limit must be a finite number")
			}
			if n != 0 {
				limit = int(max(1, min(n, 20)))
			}
		}
		return "/v2/search", map[string]any{"query": query, "limit": limit, "sources": []string{"web"}}, nil
	}
	page, _ := in["url"].(string)
	page = strings.TrimSpace(page)
	u, err := url.Parse(page)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", nil, errors.New("url must be an absolute https URL without credentials")
	}
	return "/v2/scrape", map[string]any{"url": page, "formats": []string{"markdown"}}, nil
}

func workerOperatorPost(ctx context.Context, client *http.Client, fn *vocabulary.Function, args any, key string) (any, error) {
	if key == "" {
		return nil, errors.New("missing operator credential")
	}
	path, payload, err := workerOperatorPayload(fn, args)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil || len(body) > workerOperatorBytes {
		return nil, errors.New("invalid or oversized Firecrawl request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+workerFirecrawlHost+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A malformed redirect or a transport error may quote the request.
		return nil, errors.New("could not reach Firecrawl")
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("request refused by Firecrawl (HTTP %d)", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, workerOperatorBytes+1))
	if err != nil || len(data) > workerOperatorBytes {
		return nil, errors.New("could not read a bounded Firecrawl response")
	}
	var reply map[string]any
	if err := json.Unmarshal(data, &reply); err != nil || reply == nil {
		return nil, errors.New("invalid Firecrawl response")
	}
	// Check the exact representation handed to the worker, including object
	// keys and strings that arrived as JSON Unicode escapes.
	encoded, err := json.Marshal(reply)
	if err != nil || len(encoded) > workerOperatorBytes || bytes.Contains(encoded, []byte(jsonEscape(key))) {
		return nil, errors.New("refused Firecrawl response")
	}
	return reply, nil
}
