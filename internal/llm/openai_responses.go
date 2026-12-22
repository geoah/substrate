package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/providersecret"
)

const openaiDefaultBaseURL = "https://api.openai.com/v1"

// DiscoveredModel is one model returned by a provider's /models endpoint.
type DiscoveredModel struct {
	ID            string
	DisplayName   string
	ContextWindow int
	Visibility    string
}

type openaiResponsesClient struct {
	doer               *headerDoer
	endpoint           string
	endpointErr        error
	apiKey             string
	cacheKey           bool
	subscriptionDirect bool
	allowedHosts       []string
}

func newOpenAIResponses(cfg Config) *openaiResponsesClient {
	endpoint, err := openaiResponsesEndpoint(cfg.BaseURL)
	return &openaiResponsesClient{
		doer:               &headerDoer{inner: egress.CredentialClient(egress.Transport(), 0), headers: cfg.Headers},
		endpoint:           endpoint,
		endpointErr:        err,
		apiKey:             cfg.APIKey,
		cacheKey:           cfg.CacheKey,
		subscriptionDirect: cfg.SubscriptionDirect,
		allowedHosts:       cfg.AllowedHosts,
	}
}

func openaiResponsesEndpoint(base string) (string, error) {
	if strings.TrimSpace(base) == "" {
		base = openaiDefaultBaseURL
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("openairesponses: base URL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("openairesponses: invalid base URL %q", base)
	}
	p := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(p, "/responses") {
		p += "/responses"
	}
	u.Path = p
	return u.String(), nil
}

func openaiModelsEndpoint(base string) (string, error) {
	if strings.TrimSpace(base) == "" {
		base = openaiDefaultBaseURL
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("openai: base URL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("openai: invalid base URL %q", base)
	}
	p := strings.TrimRight(u.Path, "/")
	p = strings.TrimSuffix(p, "/responses")
	if !strings.HasSuffix(p, "/models") {
		p += "/models"
	}
	u.Path = p
	return u.String(), nil
}

func checkAllowedHost(rawURL string, allowed []string) error {
	if len(allowed) == 0 {
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return egress.Unprocessed(fmt.Errorf("llm: invalid endpoint URL"))
	}
	host := strings.ToLower(u.Hostname())
	for _, a := range allowed {
		if strings.EqualFold(strings.TrimSpace(a), host) {
			return nil
		}
	}
	return egress.Unprocessed(fmt.Errorf("llm: host %q is not permitted for this credential", host))
}

func (c *openaiResponsesClient) scrubbed(err error) error {
	if err == nil {
		return nil
	}
	class, retryAfter := FailureOf(err)
	refused := providersecret.KeyRefusal(err)
	unprocessed := errors.Is(err, egress.ErrUnprocessed) || egress.IsRedirect(err)
	if class == "" {
		class = transportFailure(err)
	}
	out := providerError(providersecret.Scrub(c.apiKey, err.Error()))
	if refused != 0 {
		out = providersecret.MarkKeyRefused(refused, out)
	} else {
		out = classified(class, retryAfter, out)
	}
	if unprocessed {
		out = egress.Unprocessed(out)
	}
	return out
}

func (c *openaiResponsesClient) Complete(ctx context.Context, req Request, onDelta func(Delta)) (*Result, error) {
	if c.endpointErr != nil {
		return nil, egress.Unprocessed(c.endpointErr)
	}
	if err := checkAllowedHost(c.endpoint, c.allowedHosts); err != nil {
		return nil, err
	}
	body, err := json.Marshal(c.buildBody(req))
	if err != nil {
		return nil, egress.Unprocessed(err)
	}
	ctx, watch := egress.WatchSends(ctx)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, egress.Unprocessed(c.scrubbed(err))
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	res, err := c.doer.Do(httpReq)
	if err != nil {
		out := c.scrubbed(err)
		if !watch.Sent() {
			out = egress.Unprocessed(out)
		}
		return nil, out
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= http.StatusBadRequest {
		limit := int64(anthropicMaxErrorBody) + int64(max(1, len(c.apiKey)))
		payload, _ := io.ReadAll(io.LimitReader(res.Body, limit))
		out := c.scrubbed(responsesStatusError(c.endpoint, c.apiKey, res, payload))
		if egress.RefusedStatus(res.StatusCode) {
			out = egress.Unprocessed(out)
		}
		return nil, out
	}
	return c.readStream(res.Body, onDelta)
}

func (c *openaiResponsesClient) buildBody(req Request) map[string]any {
	body := map[string]any{
		"model":  req.Model,
		"input":  responsesInput(req.Messages),
		"store":  false,
		"stream": true,
	}
	if req.System != "" {
		body["instructions"] = req.System
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"type":        "function",
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			})
		}
		body["tools"] = tools
		if req.DisableTools {
			body["tool_choice"] = "none"
		}
	}
	if req.Params.ReasoningEffort != "" || req.Params.ReasoningSummary {
		reasoning := map[string]any{}
		if req.Params.ReasoningEffort != "" {
			reasoning["effort"] = req.Params.ReasoningEffort
		}
		if req.Params.ReasoningSummary {
			reasoning["summary"] = "auto"
		}
		body["reasoning"] = reasoning
	}
	if c.cacheKey && req.Cache != nil && req.Cache.Key != "" {
		body["prompt_cache_key"] = req.Cache.Key
	}
	if !c.subscriptionDirect {
		if req.Params.Temperature != nil {
			body["temperature"] = float64(*req.Params.Temperature)
		}
		if req.Params.MaxTokens > 0 {
			body["max_output_tokens"] = req.Params.MaxTokens
		}
	}
	return body
}

func responsesInput(messages []Message) []map[string]any {
	items := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case RoleAssistant:
			if m.Content != "" {
				items = append(items, map[string]any{
					"type": "message",
					"role": "assistant",
					"content": []map[string]any{
						{"type": "output_text", "text": m.Content},
					},
				})
			}
			for _, tc := range m.ToolCalls {
				args := tc.Arguments
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				items = append(items, map[string]any{
					"type":      "function_call",
					"call_id":   tc.ID,
					"name":      tc.Name,
					"arguments": args,
				})
			}
		case RoleTool:
			items = append(items, map[string]any{
				"type":    "function_call_output",
				"call_id": m.ToolCallID,
				"output":  m.Content,
			})
		default:
			var parts []map[string]any
			if m.Content != "" {
				parts = append(parts, map[string]any{"type": "input_text", "text": m.Content})
			}
			if m.Context != "" {
				parts = append(parts, map[string]any{"type": "input_text", "text": m.Context})
			}
			if len(parts) == 0 {
				parts = append(parts, map[string]any{"type": "input_text", "text": ""})
			}
			items = append(items, map[string]any{
				"type":    "message",
				"role":    "user",
				"content": parts,
			})
		}
	}
	return items
}

type responsesToolState struct {
	callID string
	name   string
	args   strings.Builder
	done   bool
}

func (c *openaiResponsesClient) readStream(body io.Reader, onDelta func(Delta)) (*Result, error) {
	rc := &lineLimitReader{ReadCloser: io.NopCloser(body), limit: maxStreamLine}
	scanner := bufio.NewScanner(rc)
	scanner.Buffer(make([]byte, 0, 64<<10), maxStreamLine)

	var content, reasoning strings.Builder
	var toolOrder []string
	toolByKey := map[string]*responsesToolState{}
	keyByIndex := map[int]string{}
	size := 0
	grow := func(n int) error {
		size += n
		if size > maxResponseBytes {
			return fmt.Errorf("openairesponses: a streamed response exceeds %d bytes", maxResponseBytes)
		}
		return nil
	}
	var usage *Usage
	var stop string
	var refusalSeen bool
	completed := false

	fail := func(err error) (*Result, error) {
		if usage != nil {
			return &Result{Usage: usage}, err
		}
		return nil, err
	}

	admitTool := func(index int, itemID, callID, name string) (*responsesToolState, error) {
		key := itemID
		if key == "" {
			key = callID
		}
		if key == "" {
			key = fmt.Sprintf("idx:%d", index)
		}
		st, ok := toolByKey[key]
		if !ok {
			if len(toolByKey) >= maxToolCalls {
				return nil, fmt.Errorf("openairesponses: a streamed reply opens more than %d tool calls", maxToolCalls)
			}
			st = &responsesToolState{}
			toolByKey[key] = st
			toolOrder = append(toolOrder, key)
		}
		keyByIndex[index] = key
		if callID != "" {
			st.callID = callID
		} else if st.callID == "" && itemID != "" {
			st.callID = itemID
		}
		if name != "" {
			st.name = name
		}
		return st, nil
	}

	handleEvent := func(eventName string, data []byte) error {
		var env struct {
			Type        string `json:"type"`
			Delta       string `json:"delta"`
			Text        string `json:"text"`
			Refusal     string `json:"refusal"`
			Arguments   string `json:"arguments"`
			ItemID      string `json:"item_id"`
			OutputIndex int    `json:"output_index"`
			Item        struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"item"`
			Response *struct {
				Status            string `json:"status"`
				IncompleteDetails *struct {
					Reason string `json:"reason"`
				} `json:"incomplete_details"`
				Error *struct {
					Type    string `json:"type"`
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
				Usage *struct {
					InputTokens        *json.RawMessage `json:"input_tokens"`
					OutputTokens       *json.RawMessage `json:"output_tokens"`
					InputTokensDetails *struct {
						CachedTokens *anthropicCount `json:"cached_tokens"`
					} `json:"input_tokens_details"`
					OutputTokensDetails *struct {
						ReasoningTokens *anthropicCount `json:"reasoning_tokens"`
					} `json:"output_tokens_details"`
				} `json:"usage"`
			} `json:"response"`
			Error *struct {
				Type    string `json:"type"`
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(data, &env); err != nil {
			return c.scrubbed(fmt.Errorf("openairesponses: decode stream event: %w", err))
		}
		evType := env.Type
		if evType == "" {
			evType = eventName
		}
		switch evType {
		case "response.output_text.delta":
			if env.Delta != "" {
				if err := grow(len(env.Delta)); err != nil {
					return err
				}
				content.WriteString(env.Delta)
				if onDelta != nil {
					onDelta(Delta{Text: env.Delta})
				}
			}
		case "response.output_text.done":
			if content.Len() == 0 && env.Text != "" {
				if err := grow(len(env.Text)); err != nil {
					return err
				}
				content.WriteString(env.Text)
				if onDelta != nil {
					onDelta(Delta{Text: env.Text})
				}
			}
		case "response.reasoning_summary_text.delta":
			if env.Delta != "" {
				if err := grow(len(env.Delta)); err != nil {
					return err
				}
				reasoning.WriteString(env.Delta)
				if onDelta != nil {
					onDelta(Delta{Reasoning: env.Delta})
				}
			}
		case "response.reasoning_summary_text.done":
			if reasoning.Len() == 0 && env.Text != "" {
				if err := grow(len(env.Text)); err != nil {
					return err
				}
				reasoning.WriteString(env.Text)
				if onDelta != nil {
					onDelta(Delta{Reasoning: env.Text})
				}
			}
		case "response.refusal.delta":
			refusalSeen = true
			if env.Delta != "" {
				if err := grow(len(env.Delta)); err != nil {
					return err
				}
				content.WriteString(env.Delta)
				if onDelta != nil {
					onDelta(Delta{Text: env.Delta})
				}
			}
		case "response.refusal.done":
			refusalSeen = true
			if content.Len() == 0 && env.Refusal != "" {
				if err := grow(len(env.Refusal)); err != nil {
					return err
				}
				content.WriteString(env.Refusal)
				if onDelta != nil {
					onDelta(Delta{Text: env.Refusal})
				}
			}
		case "response.output_item.added":
			if env.Item.Type == "function_call" {
				st, err := admitTool(env.OutputIndex, env.Item.ID, env.Item.CallID, env.Item.Name)
				if err != nil {
					return err
				}
				if env.Item.Arguments != "" && st.args.Len() == 0 {
					if err := grow(len(env.Item.Arguments)); err != nil {
						return err
					}
					st.args.WriteString(env.Item.Arguments)
				}
			}
		case "response.function_call_arguments.delta":
			key := env.ItemID
			if key == "" {
				key = keyByIndex[env.OutputIndex]
			}
			st, err := admitTool(env.OutputIndex, key, "", "")
			if err != nil {
				return err
			}
			if env.Delta != "" {
				if err := grow(len(env.Delta)); err != nil {
					return err
				}
				st.args.WriteString(env.Delta)
			}
		case "response.function_call_arguments.done":
			key := env.ItemID
			if key == "" {
				key = keyByIndex[env.OutputIndex]
			}
			st, err := admitTool(env.OutputIndex, key, "", "")
			if err != nil {
				return err
			}
			if env.Arguments != "" && st.args.Len() == 0 {
				if err := grow(len(env.Arguments)); err != nil {
					return err
				}
				st.args.WriteString(env.Arguments)
			}
			st.done = true
		case "response.output_item.done":
			if env.Item.Type == "function_call" {
				st, err := admitTool(env.OutputIndex, env.Item.ID, env.Item.CallID, env.Item.Name)
				if err != nil {
					return err
				}
				if env.Item.Arguments != "" && st.args.Len() == 0 {
					if err := grow(len(env.Item.Arguments)); err != nil {
						return err
					}
					st.args.WriteString(env.Item.Arguments)
				}
				st.done = true
			}
		case "response.completed", "response.incomplete":
			completed = true
			if env.Response != nil && env.Response.Usage != nil {
				usage = parseResponsesUsage(env.Response.Usage.InputTokens, env.Response.Usage.OutputTokens, func() int {
					if env.Response.Usage.InputTokensDetails != nil && env.Response.Usage.InputTokensDetails.CachedTokens != nil {
						return max(0, int(*env.Response.Usage.InputTokensDetails.CachedTokens))
					}
					return 0
				}())
			}
			if evType == "response.incomplete" {
				if env.Response != nil && env.Response.IncompleteDetails != nil && env.Response.IncompleteDetails.Reason == "content_filter" {
					stop = StopFilter
				} else {
					stop = StopLength
				}
			}
		case "response.failed":
			if env.Response != nil && env.Response.Usage != nil {
				usage = parseResponsesUsage(env.Response.Usage.InputTokens, env.Response.Usage.OutputTokens, func() int {
					if env.Response.Usage.InputTokensDetails != nil && env.Response.Usage.InputTokensDetails.CachedTokens != nil {
						return max(0, int(*env.Response.Usage.InputTokensDetails.CachedTokens))
					}
					return 0
				}())
			}
			errType, errCode, errMsg := "", "", "response failed"
			if env.Response != nil && env.Response.Error != nil {
				errType, errCode, errMsg = env.Response.Error.Type, env.Response.Error.Code, env.Response.Error.Message
			}
			return c.scrubbed(responsesEventError(errType, errCode, errMsg))
		case "error":
			errType, errCode, errMsg := "", env.Code, env.Message
			if env.Error != nil {
				errType, errCode, errMsg = env.Error.Type, env.Error.Code, env.Error.Message
			}
			if errMsg == "" {
				errMsg = "stream error"
			}
			return c.scrubbed(responsesEventError(errType, errCode, errMsg))
		}
		return nil
	}

	var eventName string
	var dataLines []string
	flush := func() error {
		if len(dataLines) == 0 {
			eventName = ""
			return nil
		}
		payload := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		ev := eventName
		eventName = ""
		if payload == "[DONE]" {
			return nil
		}
		return handleEvent(ev, []byte(payload))
	}

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := flush(); err != nil {
				return fail(err)
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := scanner.Err(); err != nil {
		return fail(c.scrubbed(err))
	}
	if err := flush(); err != nil {
		return fail(err)
	}
	if !completed {
		return fail(c.scrubbed(classified(FailureUnavailable, 0, errors.New("openairesponses: stream ended before response.completed"))))
	}

	calls := make([]ToolCall, 0, len(toolOrder))
	for _, key := range toolOrder {
		st := toolByKey[key]
		calls = append(calls, ToolCall{
			ID:        st.callID,
			Name:      st.name,
			Arguments: st.args.String(),
		})
	}
	if stop == "" {
		switch {
		case len(calls) > 0:
			stop = StopToolCall
		case refusalSeen:
			stop = StopFilter
		default:
			stop = StopEnd
		}
	}
	return &Result{
		Content:   content.String(),
		ToolCalls: calls,
		Usage:     usage,
		Stop:      stop,
		Reasoning: reasoning.String(),
	}, nil
}

func parseResponsesUsage(inRaw, outRaw *json.RawMessage, cached int) *Usage {
	if inRaw == nil && outRaw == nil {
		return nil
	}
	parseCount := func(raw *json.RawMessage) int {
		if raw == nil {
			return 0
		}
		var n anthropicCount
		if json.Unmarshal(*raw, &n) != nil || n < 0 {
			return 0
		}
		return int(n)
	}
	in := parseCount(inRaw)
	out := parseCount(outRaw)
	if cached > in {
		in += cached
	}
	return &Usage{
		PromptTokens:     in,
		CompletionTokens: out,
		CacheReadTokens:  cached,
		Partial:          inRaw == nil || outRaw == nil,
	}
}

// responsesFailure sorts an error of the Responses wire: the codes a
// ChatGPT plan answers with, then the ones every OpenAI endpoint shares.
// None of them is a reason to charge anything else.
func responsesFailure(status int, errType, errCode string) FailureClass {
	switch errCode {
	case "subscription_sharing_usage_limit_exceeded", "subscription_sharing_user_not_eligible", "usage_limit_reached":
		return FailureBilling
	case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
		return FailureUnavailable
	case "subscription_sharing_unsupported_capability", "subscription_sharing_route_not_supported",
		"chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
		return FailureRejected
	case "subscription_sharing_invalid_user", "invalid_token", "token_revoked", "token_expired":
		if status == http.StatusOK || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return FailureKeyRefused
		}
	}
	return openaiFailure(status, errType, errCode)
}

// responsesDetailFailure sorts an answer shaped `{"detail": "..."}`, which
// carries no type and no code.
func responsesDetailFailure(status int, detail string) FailureClass {
	lower := strings.ToLower(detail)
	switch {
	case status == http.StatusTooManyRequests && (strings.Contains(lower, "usage") || strings.Contains(lower, "quota")),
		status == http.StatusForbidden && strings.Contains(lower, "eligible"):
		return FailureBilling
	case status == http.StatusForbidden && strings.Contains(lower, "revoked"):
		return FailureKeyRefused
	case status == http.StatusForbidden:
		return FailureRejected
	}
	return openaiFailure(status, "", "")
}

func responsesEventError(errType, errCode, msg string) error {
	class := responsesFailure(http.StatusOK, errType, errCode)
	text := fmt.Sprintf("openairesponses: %s", msg)
	if errCode != "" {
		text = fmt.Sprintf("openairesponses: %s (%s)", msg, errCode)
	}
	if class == FailureKeyRefused {
		return providersecret.MarkKeyRefused(http.StatusUnauthorized, errors.New(text))
	}
	return classified(class, 0, errors.New(text))
}

func responsesStatusError(endpoint, apiKey string, res *http.Response, body []byte) error {
	errType, errCode := providersecret.ErrorFields(body)
	var detailDoc struct {
		Detail string `json:"detail"`
	}
	hasDetail := json.Unmarshal(body, &detailDoc) == nil && strings.TrimSpace(detailDoc.Detail) != ""
	var class FailureClass
	if errType != "" || errCode != "" {
		class = responsesFailure(res.StatusCode, errType, errCode)
	} else if hasDetail {
		class = responsesDetailFailure(res.StatusCode, detailDoc.Detail)
	} else {
		class = openaiFailure(res.StatusCode, "", "")
	}
	retryAfter, _ := retryAfterOf(res.Header)
	refused := 0
	if class == FailureKeyRefused {
		refused = res.StatusCode
	}
	truncated := bytes.TrimSpace(providersecret.Truncate(apiKey, body, anthropicMaxErrorBody))
	var msg strings.Builder
	fmt.Fprintf(&msg, "%s %q: %d %s", http.MethodPost, endpoint, res.StatusCode, http.StatusText(res.StatusCode))
	if id := res.Header.Get("X-Request-Id"); id != "" {
		fmt.Fprintf(&msg, " (Request-ID: %s)", id)
	}
	if len(truncated) > 0 {
		msg.WriteByte(' ')
		msg.Write(truncated)
	}
	out := errors.New(msg.String())
	if refused != 0 {
		return providersecret.MarkKeyRefused(refused, out)
	}
	return classified(class, retryAfter, out)
}

// DiscoverOpenAIModels queries GET {baseURL}/models through the egress-gated,
// redirect-refusing client with AllowedHosts enforcement.
func DiscoverOpenAIModels(ctx context.Context, cfg Config) ([]DiscoveredModel, error) {
	endpoint, err := openaiModelsEndpoint(cfg.BaseURL)
	if err != nil {
		return nil, egress.Unprocessed(err)
	}
	if err := checkAllowedHost(endpoint, cfg.AllowedHosts); err != nil {
		return nil, err
	}
	c := newOpenAIResponses(cfg)
	c.endpoint = endpoint
	ctx, watch := egress.WatchSends(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, egress.Unprocessed(c.scrubbed(err))
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Accept", "application/json")
	res, err := c.doer.Do(req)
	if err != nil {
		out := c.scrubbed(err)
		if !watch.Sent() {
			out = egress.Unprocessed(out)
		}
		return nil, out
	}
	defer func() { _ = res.Body.Close() }()
	limit := int64(maxResponseBytes) + 1
	if res.StatusCode >= http.StatusBadRequest {
		limit = anthropicMaxErrorBody + int64(max(1, len(c.apiKey)))
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit))
	if err != nil {
		return nil, c.scrubbed(fmt.Errorf("openai: read models response: %w", err))
	}
	if res.StatusCode >= http.StatusBadRequest {
		out := c.scrubbed(responsesStatusError(endpoint, c.apiKey, res, body))
		if egress.RefusedStatus(res.StatusCode) {
			out = egress.Unprocessed(out)
		}
		return nil, out
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("openai: models response exceeds %d bytes", maxResponseBytes)
	}
	var doc struct {
		Data []struct {
			ID            string `json:"id"`
			DisplayName   string `json:"display_name"`
			Visibility    string `json:"visibility"`
			ContextWindow int    `json:"context_window"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, c.scrubbed(fmt.Errorf("openai: decode models response: %w", err))
	}
	hasVisibility := false
	for _, m := range doc.Data {
		if m.Visibility != "" {
			hasVisibility = true
			break
		}
	}
	out := make([]DiscoveredModel, 0, len(doc.Data))
	for _, m := range doc.Data {
		if m.ID == "" {
			continue
		}
		if hasVisibility {
			if m.Visibility != "list" {
				continue
			}
		} else if isNonChatOpenAIModel(m.ID) {
			continue
		}
		out = append(out, DiscoveredModel{
			ID:            m.ID,
			DisplayName:   m.DisplayName,
			ContextWindow: m.ContextWindow,
			Visibility:    m.Visibility,
		})
	}
	return out, nil
}

func isNonChatOpenAIModel(id string) bool {
	lower := strings.ToLower(id)
	for _, prefix := range []string{
		"text-embedding-", "embedding-", "whisper-", "tts-",
		"dall-e-", "gpt-image-", "omni-moderation-", "text-moderation-",
		"moderation-", "babbage-", "davinci-",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
