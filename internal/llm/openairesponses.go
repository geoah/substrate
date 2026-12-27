package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/sashabaranov/go-openai"
)

// The Responses API half of the openai adapter, spoken to OpenAI's own
// endpoint alone: its newer models take function tools beside reasoning only
// there. Every other endpoint of the wire keeps Chat Completions (decision
// record 0357).

// responsesEndpoint reports whether a base URL is OpenAI's own, regional
// hosts included.
func responsesEndpoint(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "api.openai.com" || strings.HasSuffix(host, ".api.openai.com")
}

type responsesRequest struct {
	Model        string `json:"model"`
	Instructions string `json:"instructions,omitempty"`
	// Input holds the plain items below and the echoed ones as raw JSON.
	Input           []any               `json:"input"`
	Tools           []responsesTool     `json:"tools,omitempty"`
	ToolChoice      string              `json:"tool_choice,omitempty"`
	MaxOutputTokens int                 `json:"max_output_tokens,omitempty"`
	Temperature     *float32            `json:"temperature,omitempty"`
	Reasoning       *responsesReasoning `json:"reasoning,omitempty"`
	PromptCacheKey  string              `json:"prompt_cache_key,omitempty"`
	// Store is always sent, as false: Responses keeps every request for 30
	// days unless told not to, which Chat Completions did not do.
	Store  bool `json:"store"`
	Stream bool `json:"stream,omitempty"`
}

type responsesReasoning struct {
	Effort string `json:"effort"`
}

type responsesTool struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters"`
	// Strict is always sent, as false: left out, Responses tries strict mode,
	// and no tool schema here is written for it.
	Strict bool `json:"strict"`
}

type responsesMessage struct {
	Role string `json:"role"`
	// Content is a string on an assistant turn and parts on a user turn.
	Content any `json:"content"`
}

type responsesText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type responsesCall struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type responsesCallOutput struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output any    `json:"output"`
}

// responsesBody is the request for req. Two things of req send nothing.
// Params.ReasoningSummary: OpenAI refuses a summary to an organization it has
// not verified, which would fail every call. Cache.TTL and Cache.Ends: OpenAI
// caches a prefix by itself.
func (c *openaiClient) responsesBody(req Request, stream bool) responsesRequest {
	out := responsesRequest{
		Model: req.Model, Instructions: req.System, Input: responsesInput(req.Messages),
		Temperature: req.Params.Temperature, Stream: stream,
	}
	if req.Params.MaxTokens > 0 {
		out.MaxOutputTokens = req.Params.MaxTokens
	}
	if req.Params.ReasoningEffort != "" {
		out.Reasoning = &responsesReasoning{Effort: req.Params.ReasoningEffort}
	}
	for _, t := range req.Tools {
		out.Tools = append(out.Tools, responsesTool{
			Type: "function", Name: t.Name, Description: t.Description, Parameters: t.Parameters,
		})
	}
	if req.DisableTools && len(out.Tools) > 0 {
		out.ToolChoice = "none"
	}
	if req.Cache != nil && c.cacheKey {
		out.PromptCacheKey = req.Cache.Key
	}
	return out
}

func responsesInput(messages []Message) []any {
	out := make([]any, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case RoleAssistant:
			out = append(out, responsesTurn(m)...)
		case RoleTool:
			var output any = m.Content
			if len(m.ScreenshotPNG) > 0 && !m.Failed {
				output = []any{responsesText{Type: "input_text", Text: m.Content}, map[string]string{"type": "input_image", "image_url": m.screenshotURL()}}
			}
			out = append(out, responsesCallOutput{Type: "function_call_output", CallID: m.ToolCallID, Output: output})
		default:
			var parts []responsesText
			if m.Content != "" || m.Context == "" {
				parts = append(parts, responsesText{Type: "input_text", Text: m.Content})
			}
			if m.Context != "" {
				parts = append(parts, responsesText{Type: "input_text", Text: m.Context})
			}
			out = append(out, responsesMessage{Role: RoleUser, Content: parts})
		}
	}
	return out
}

// responsesTurn is one assistant turn. A turn of this run carries the output
// items of its reply, which OpenAI wants back in order and unchanged: its
// reasoning items hold the encrypted reasoning, its messages a `phase`. What
// the loop decided about the turn still wins: a call it dropped is left out,
// and a call or a text no item holds is added in the plain form. A turn whose
// reasoning lacks its encrypted half, as a reply cut short may, goes out in
// the plain form alone: nothing is stored that the half item could name.
func responsesTurn(m Message) []any {
	var items []json.RawMessage
	if len(m.ReasoningBlocks) > 0 {
		// Blocks that do not parse leave the plain form below.
		_ = json.Unmarshal(m.ReasoningBlocks, &items)
	}
	called := make(map[string]bool, len(m.ToolCalls))
	for _, tc := range m.ToolCalls {
		called[tc.ID] = true
	}
	var out []any
	held := map[string]bool{}
	said := false
	for _, raw := range items {
		var item responsesItem
		if json.Unmarshal(raw, &item) != nil {
			continue
		}
		// The blocks may be another wire's: an Anthropic `thinking` block
		// must not go out.
		switch item.Type {
		case "reasoning":
			if item.Encrypted == "" {
				m.ReasoningBlocks = nil
				return responsesTurn(m)
			}
		case "message":
			said = true
		case "function_call":
			if !called[item.CallID] {
				continue
			}
			held[item.CallID] = true
		default:
			continue
		}
		out = append(out, raw)
	}
	if !said && m.Content != "" {
		out = append(out, responsesMessage{Role: RoleAssistant, Content: m.Content})
	}
	for _, tc := range m.ToolCalls {
		if !held[tc.ID] {
			out = append(out, responsesCall{Type: "function_call", CallID: tc.ID, Name: tc.Name, Arguments: tc.Arguments})
		}
	}
	return out
}

// responsesTurnBytes is Message.SentBytes of a turn that carries output items.
func responsesTurnBytes(m Message) int {
	n := 0
	for _, item := range responsesTurn(m) {
		switch it := item.(type) {
		case json.RawMessage:
			n += len(it)
		case responsesMessage:
			n += len(m.Content)
		case responsesCall:
			n += len(it.CallID) + len(it.Name) + len(it.Arguments)
		}
	}
	return n
}

// responsesItem is what the adapter reads of one output item.
type responsesItem struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	// Phase is a message's place in the reply: a remark or the final answer.
	Phase string `json:"phase"`
	// Encrypted is a reasoning item's reasoning, sealed for its next request.
	Encrypted string `json:"encrypted_content"`
	Content   []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
	Summary []struct {
		Text string `json:"text"`
	} `json:"summary"`
}

type responsesError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type responsesReply struct {
	Status            string `json:"status"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Error  *responsesError   `json:"error"`
	Output []json.RawMessage `json:"output"`
	Usage  *responsesCounts  `json:"usage"`
}

// responsesCounts is a reply's usage, each count nil where it is absent.
type responsesCounts struct {
	InputTokens  *anthropicCount `json:"input_tokens"`
	OutputTokens *anthropicCount `json:"output_tokens"`
	Details      *struct {
		CachedTokens     anthropicCount `json:"cached_tokens"`
		CacheWriteTokens anthropicCount `json:"cache_write_tokens"`
	} `json:"input_tokens_details"`
}

// usage is the neutral tally, by openaiUsage's rules: nil with neither count,
// Partial with one. input_tokens holds the cached and the written tokens; where
// their sum exceeds it, it cannot, and they are added to it.
func (c *responsesCounts) usage() *Usage {
	if c == nil || (c.InputTokens == nil && c.OutputTokens == nil) {
		return nil
	}
	u := &Usage{Partial: c.InputTokens == nil || c.OutputTokens == nil}
	if c.InputTokens != nil {
		u.PromptTokens = int(*c.InputTokens)
	}
	if c.OutputTokens != nil {
		u.CompletionTokens = int(*c.OutputTokens)
	}
	if d := c.Details; d != nil {
		u.CacheReadTokens = max(0, int(d.CachedTokens))
		u.CacheWriteTokens = max(0, int(d.CacheWriteTokens))
		if parts := u.CacheReadTokens + u.CacheWriteTokens; parts > u.PromptTokens {
			u.PromptTokens = max(0, u.PromptTokens) + parts
		}
	}
	return u
}

// messageBreak stands between two messages of one reply, such as a remark
// before the answer. Nothing in their text does.
const messageBreak = "\n\n"

// responsesResult reads a finished reply, one-shot or a stream's end.
func (c *openaiClient) responsesResult(ctx context.Context, reply *responsesReply) (*Result, error) {
	usage := reply.Usage.usage()
	// A failed call still carries the usage it reported: the endpoint may have
	// billed it.
	fail := func(err error) (*Result, error) {
		if usage != nil {
			return &Result{Usage: usage}, err
		}
		return nil, err
	}
	if reply.Status == "failed" || reply.Error != nil {
		return fail(c.responsesFailure(ctx, reply.Error))
	}
	if reply.Status == "" {
		return fail(classified(FailureUnavailable, 0, errors.New("empty response: no status")))
	}
	var content, reasoning strings.Builder
	var calls []ToolCall
	// exact: the reply holds what OpenAI wants back as it came.
	refused, exact := false, false
	for _, raw := range reply.Output {
		var item responsesItem
		if err := json.Unmarshal(raw, &item); err != nil {
			return fail(c.scrubbed(ctx, err))
		}
		switch item.Type {
		case "message":
			exact = exact || item.Phase != ""
			var said strings.Builder
			for _, p := range item.Content {
				switch p.Type {
				case "output_text":
					said.WriteString(p.Text)
				case "refusal":
					refused = true
					said.WriteString(p.Refusal)
				}
			}
			if said.Len() > 0 {
				if content.Len() > 0 {
					content.WriteString(messageBreak)
				}
				content.WriteString(said.String())
			}
		case "function_call":
			if len(calls) == maxToolCalls {
				return fail(fmt.Errorf("openai: a reply opens more than %d tool calls", maxToolCalls))
			}
			calls = append(calls, ToolCall{ID: item.CallID, Name: item.Name, Arguments: item.Arguments})
		case "reasoning":
			exact = true
			for _, p := range item.Summary {
				reasoning.WriteString(p.Text)
			}
		}
	}
	stop := StopEnd
	switch reply.Status {
	case "completed":
		if len(calls) > 0 {
			stop = StopToolCall
		}
	case "incomplete":
		stop = StopOther
		if d := reply.IncompleteDetails; d != nil {
			switch d.Reason {
			case "max_output_tokens":
				stop = StopLength
			case "content_filter":
				stop = StopFilter
			}
		}
	default:
		stop = StopOther
	}
	if refused {
		stop = StopFilter
	}
	res := &Result{
		Content: content.String(), ToolCalls: calls, Usage: usage,
		Stop: stop, Reasoning: reasoning.String(),
	}
	if exact {
		res.ReasoningBlocks = rawArray(reply.Output)
	}
	return res, nil
}

// responsesFailure is the error of a reply that answered 200 and then failed,
// in the form go-openai gives an error event inside a stream.
func (c *openaiClient) responsesFailure(ctx context.Context, e *responsesError) error {
	apiErr := &openai.APIError{Message: "the response failed"}
	if e != nil {
		apiErr.Type, apiErr.Code = e.Type, e.Code
		if e.Message != "" {
			apiErr.Message = e.Message
		}
	}
	return c.scrubbed(ctx, fmt.Errorf("error, %w", apiErr))
}

// responsesRefusal is the error of a failure status, in the forms go-openai
// gives one.
func responsesRefusal(res *http.Response, body []byte) error {
	var parsed openai.ErrorResponse
	err := json.Unmarshal(body, &parsed)
	if err != nil || parsed.Error == nil {
		reqErr := &openai.RequestError{HTTPStatus: res.Status, HTTPStatusCode: res.StatusCode, Err: err, Body: body}
		if parsed.Error != nil {
			reqErr.Err = parsed.Error
		}
		return reqErr
	}
	parsed.Error.HTTPStatus, parsed.Error.HTTPStatusCode = res.Status, res.StatusCode
	return parsed.Error
}

// completeResponses is complete over POST {baseURL}/responses, sent through
// the client the SDK sends over, so the egress gate, the refused redirect, the
// row's headers and the line bound hold here too.
func (c *openaiClient) completeResponses(ctx context.Context, req Request, onDelta func(Delta)) (*Result, error) {
	ctx = context.WithValue(ctx, bodyPatchKey{}, &bodyPatch{})
	raw, err := json.Marshal(c.responsesBody(req, onDelta != nil))
	if err != nil {
		return nil, c.scrubbed(ctx, err)
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(c.baseURL, "/")+"/responses", bytes.NewReader(raw))
	if err != nil {
		return nil, c.scrubbed(ctx, err)
	}
	// Set before the row's headers, which therefore cannot replace them.
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "application/json")
	if onDelta != nil {
		hreq.Header.Set("Accept", "text/event-stream")
	}
	if c.apiKey != "" {
		hreq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	res, err := c.doer.Do(hreq)
	if err != nil {
		return nil, c.scrubbed(ctx, err)
	}
	defer func() { _ = res.Body.Close() }()
	failed := res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusBadRequest
	if !failed && onDelta != nil {
		return c.streamResponses(ctx, res.Body, onDelta)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if failed {
		// The status says what happened, so a body cut short or past the
		// bound is still this refusal.
		return nil, c.scrubbed(ctx, responsesRefusal(res, body[:min(len(body), maxResponseBytes)]))
	}
	if err != nil {
		return nil, c.scrubbed(ctx, err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("openai: response body exceeds %d bytes", maxResponseBytes)
	}
	var reply responsesReply
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, c.scrubbed(ctx, err)
	}
	return c.responsesResult(ctx, &reply)
}

// responsesEvent is one `data:` line of a streamed reply. An error event
// carries its fields flat, or under `error`.
type responsesEvent struct {
	Type        string          `json:"type"`
	Delta       string          `json:"delta"`
	OutputIndex int             `json:"output_index"`
	Item        json.RawMessage `json:"item"`
	Response    *responsesReply `json:"response"`
	Code        string          `json:"code"`
	Message     string          `json:"message"`
	Error       *responsesError `json:"error"`
}

// responsesEventOf decodes the events the adapter handles. Of every other it
// reads the type alone, so a field shaped differently there fails nothing.
func responsesEventOf(data []byte) (responsesEvent, error) {
	var head struct {
		Type  string          `json:"type"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return responsesEvent{}, err
	}
	switch head.Type {
	case "response.output_text.delta", "response.refusal.delta", "response.reasoning_summary_text.delta",
		"response.output_item.done", "response.completed", "response.incomplete", "response.failed", "error":
	case "":
		if len(head.Error) == 0 {
			return responsesEvent{}, nil
		}
	default:
		return responsesEvent{Type: head.Type}, nil
	}
	var ev responsesEvent
	err := json.Unmarshal(data, &ev)
	return ev, err
}

func (c *openaiClient) streamResponses(ctx context.Context, body io.ReadCloser, onDelta func(Delta)) (*Result, error) {
	lines := bufio.NewReader(&lineLimitReader{ReadCloser: body, limit: maxStreamLine})
	// The deltas go to the caller and the items stay here: each is bounded.
	deltas, kept := 0, 0
	tooLong := func() (*Result, error) {
		return nil, fmt.Errorf("openai: a streamed response exceeds %d bytes", maxResponseBytes)
	}
	items := map[int]json.RawMessage{}
	speaking := -1 // the item the last text delta belongs to
	for {
		line, readErr := lines.ReadBytes('\n')
		// A line without its newline is a whole one only where the stream
		// ended; any other error left a piece of one.
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return nil, c.scrubbed(ctx, readErr)
		}
		data, isData := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:"))
		data = bytes.TrimSpace(data)
		if isData && len(data) > 0 && string(data) != "[DONE]" {
			ev, err := responsesEventOf(data)
			if err != nil {
				return nil, c.scrubbed(ctx, err)
			}
			switch ev.Type {
			case "response.output_text.delta", "response.refusal.delta", "response.reasoning_summary_text.delta":
				if deltas += len(ev.Delta); deltas > maxResponseBytes {
					return tooLong()
				}
				switch {
				case ev.Delta == "":
				case ev.Type == "response.reasoning_summary_text.delta":
					onDelta(Delta{Reasoning: ev.Delta})
				default:
					if speaking >= 0 && speaking != ev.OutputIndex {
						onDelta(Delta{Text: messageBreak})
					}
					speaking = ev.OutputIndex
					onDelta(Delta{Text: ev.Delta})
				}
			case "response.output_item.done":
				if len(ev.Item) == 0 {
					break
				}
				if kept += len(ev.Item) - len(items[ev.OutputIndex]); kept > maxResponseBytes {
					return tooLong()
				}
				items[ev.OutputIndex] = ev.Item
			case "response.completed", "response.incomplete", "response.failed":
				reply := ev.Response
				if reply == nil {
					reply = &responsesReply{}
				}
				reply.Status = strings.TrimPrefix(ev.Type, "response.")
				if len(reply.Output) == 0 {
					for _, i := range slices.Sorted(maps.Keys(items)) {
						reply.Output = append(reply.Output, items[i])
					}
				}
				return c.responsesResult(ctx, reply)
			case "error":
				e := ev.Error
				if e == nil {
					e = &responsesError{Code: ev.Code, Message: ev.Message}
				}
				return nil, c.responsesFailure(ctx, e)
			case "":
				if ev.Error != nil {
					return nil, c.responsesFailure(ctx, ev.Error)
				}
			}
		}
		if readErr != nil {
			return nil, classified(FailureUnavailable, 0, errors.New("openai: the stream ended before the response did"))
		}
	}
}
