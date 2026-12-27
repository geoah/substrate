package llm

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/providersecret"
)

// The Anthropic-wire adapter. Three shapes differ from the OpenAI wire and
// they are the whole of the mapping: the system prompt is a top-level param and
// never a message; the API alternates roles, so consecutive same-side turns —
// tool answers, which are user-side content blocks here, and repeated user
// turns alike — fold into ONE turn carrying several blocks; and max_tokens is
// required on every request.
//
// The client is net/http against POST {base}/v1/messages, with the request
// body, the event-stream reader and the retry policy written out below.

// anthropicDefaultMaxTokens is what a request carries when the agent names no
// maxTokens: the wire REQUIRES the field, so there is no "unset" to send. 8192
// is inside every current model's output cap; an older model with a lower one
// needs params.maxTokens on the agent, since the wire rejects a ceiling above
// what the model allows.
const anthropicDefaultMaxTokens = 8192

// anthropicDefaultBaseURL is the endpoint of a row that names none, and
// anthropicVersion the API version every request pins.
const (
	anthropicDefaultBaseURL = "https://api.anthropic.com/"
	anthropicVersion        = "2023-06-01"
)

// The retry policy is the one anthropic-sdk-go v1.78.0 applied (its
// internal/requestconfig), kept so callers see the same retries without the
// SDK: an attempt that got no response, or got a 408, 409, 429 or 5xx, is
// retried up to twice, and an x-should-retry header overrides the status
// either way. The wait is retry-after-ms, else retry-after (seconds or an HTTP
// date), else 0.5 s doubling per retry up to 8 s, less up to a quarter of
// jitter. A retry-after is honored uncapped, as the SDK did; the caller's
// context bounds the wait.
//
// A retried attempt may have been billed. Where it reported usage (a one-shot
// answer that broke after its usage object arrived whole and unambiguous,
// anthropicDroppedUsage), the call's Usage adds that usage to the answering
// attempt's, so the caller counts every attempt the key paid for. An attempt
// that reported nothing adds nothing, and so does a 2xx that x-should-retry:
// true retries before its body is read.
const (
	anthropicMaxRetries  = 2
	anthropicBaseBackoff = 500 * time.Millisecond
	anthropicMaxBackoff  = 8 * time.Second
)

// A one-shot attempt gets ten minutes, and a one-shot request whose
// max_tokens could need longer is refused before it is sent. Both are the
// SDK's non-streaming rule (CalculateNonStreamingTimeout), which budgets
// 128,000 output tokens an hour and holds the models in
// anthropicOneShotModelMaxTokens lower still.
const (
	anthropicOneShotTimeout   = 10 * time.Minute
	anthropicOneShotMaxTokens = 128_000 * 10 / 60
)

// anthropicOneShotModelMaxTokens is the SDK's constant.ModelNonStreamingTokens:
// the model ids whose one-shot max_tokens it refused above 8192.
var anthropicOneShotModelMaxTokens = map[string]int{
	"claude-opus-4-20250514":                  8192,
	"claude-4-opus-20250514":                  8192,
	"claude-opus-4-0":                         8192,
	"anthropic.claude-opus-4-20250514-v1:0":   8192,
	"claude-opus-4@20250514":                  8192,
	"anthropic.claude-opus-4-1-20250805-v1:0": 8192,
	"claude-opus-4-1@20250805":                8192,
}

// What one call holds in memory. The base URL is repository-chosen, so the
// endpoint on the other end is not trusted to stop sending.
const (
	// anthropicMaxEvent bounds one event-stream line and one event's data.
	anthropicMaxEvent = 4 << 20
	// anthropicMaxMessage bounds a one-shot response body, and the text,
	// tool input and block starts a stream accumulates.
	anthropicMaxMessage = maxResponseBytes
	// anthropicMaxErrorBody is how much of a refusal's body, or of a stream's
	// error event, the call's error quotes.
	anthropicMaxErrorBody = 64 << 10
)

type anthropicClient struct {
	// doer sends every attempt: the egress-gated client under the row's extra
	// headers. headerDoer is the openai adapter's rule, so on both wires a row
	// header is set only where the adapter set none, and a row header named
	// X-Api-Key cannot replace the row's key.
	doer *headerDoer
	// endpoint is the Messages URL. endpointErr is why the row's base URL did
	// not parse; Complete returns it, because New is total.
	endpoint    string
	endpointErr error
	// apiKey is held only to keep it OUT of an error, the same reason the
	// openai adapter holds one: on a 401 the endpoint quotes the bearer it
	// refused, and scrubbed rebuilds any provider error without it.
	apiKey string
	// retryOnlyUnbilled is Config.RetryOnlyUnbilled.
	retryOnlyUnbilled bool
	// references says whether a loaded card goes out in the wire's own form:
	// deferred, and shown where a tool result refers to it. Anthropic's own
	// endpoint takes that form, except for older models, and a call that is
	// answered only without it clears this. Any other endpoint gets a loaded
	// card like the rest, because nothing says whether it knows the form.
	references atomic.Bool
}

func newAnthropic(cfg Config) *anthropicClient {
	endpoint, err := anthropicEndpoint(cfg.BaseURL)
	c := &anthropicClient{
		// Everything the client sends comes from the provider row, never from
		// the host's environment: a host token or header would ride along to
		// a repository-chosen base URL. That base URL is also why the dial is
		// confined to public destinations (issue #241), and the key rides in
		// x-api-key, which Go keeps on a redirect to another host, so no
		// redirect is followed.
		doer:              &headerDoer{inner: egress.CredentialClient(egress.Transport(), 0), headers: cfg.Headers},
		endpoint:          endpoint,
		endpointErr:       err,
		apiKey:            cfg.APIKey,
		retryOnlyUnbilled: cfg.RetryOnlyUnbilled,
	}
	c.references.Store(strings.HasPrefix(endpoint, anthropicDefaultBaseURL))
	return c
}

// anthropicEndpoint resolves the Messages path against a base URL the way the
// SDK's option.WithBaseURL did: a base with a path gains a trailing slash
// first, so https://openrouter.ai/api and https://openrouter.ai/api/ both post
// to https://openrouter.ai/api/v1/messages.
func anthropicEndpoint(base string) (string, error) {
	if base == "" {
		base = anthropicDefaultBaseURL
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("anthropic: base URL: %w", err)
	}
	if u.Path != "" && !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	endpoint, err := u.Parse("v1/messages")
	if err != nil {
		return "", fmt.Errorf("anthropic: base URL: %w", err)
	}
	return endpoint.String(), nil
}

// scrubbed rebuilds a provider error with the row's bearer taken back out,
// rebuilt rather than %w-wrapped so no unwrap can recover the key. A context
// overflow is classified on the scrubbed text (providerError), and an
// egress.ErrUnprocessed mark and a providersecret.KeyRefusedError mark
// (statusError) survive the rebuild, and so does the failure's class.
func (c *anthropicClient) scrubbed(err error) error {
	// The class is read off the error as it came (statusError's mark, else
	// the transport's own failure) before the text is rebuilt.
	class, retryAfter := FailureOf(err)
	if class == "" {
		class = transportFailure(err)
	}
	// A refusal of the key inside a stream that answered 200 (an error event
	// of type authentication_error) carries the class and no status: it is
	// marked as the 401 it would have been, so the engine's table of refused
	// keys hears it as it hears any other.
	refused := providersecret.KeyRefusal(err)
	if refused == 0 && class == FailureKeyRefused {
		refused = http.StatusUnauthorized
	}
	out := providersecret.MarkKeyRefused(refused, providerError(providersecret.Scrub(c.apiKey, err.Error())))
	if class != FailureKeyRefused {
		out = classified(class, retryAfter, out)
	}
	if errors.Is(err, egress.ErrUnprocessed) {
		return egress.Unprocessed(out)
	}
	return out
}

// Complete runs one completion. A failure before any request wrote its
// headers is marked egress.ErrUnprocessed, as post marks a refusal, and a
// failure after the endpoint reported any of its usage still carries that
// usage, Partial where it is: the endpoint may have billed it. Either way the
// usage adds up every attempt that reported any.
func (c *anthropicClient) Complete(ctx context.Context, req Request, onDelta func(Delta)) (*Result, error) {
	ctx, watch := egress.WatchSends(ctx)
	loads := slices.ContainsFunc(req.Tools, func(t Tool) bool { return t.Deferred })
	if loads && !c.references.Load() {
		req.Tools, loads = undeferred(req.Tools), false
	}
	msg, dropped, err := c.complete(ctx, anthropicParams(req), onDelta)
	if loads && refusedUnread(err) && !refusesThinking(err.Error()) {
		// An older model does not take the form, and nothing promises the words
		// it says so in. So the call is made once more without the form, and
		// where that is answered the form was at fault.
		req.Tools = undeferred(req.Tools)
		if msg, dropped, err = c.complete(ctx, anthropicParams(req), onDelta); err == nil {
			c.references.Store(false)
		}
	}
	if err != nil {
		if !watch.Sent() {
			err = egress.Unprocessed(err)
		}
		var res *Result
		if usage := sumUsage(dropped, anthropicUsageOf(msg)); usage != nil {
			res = &Result{Usage: usage}
		}
		return res, c.scrubbed(err)
	}
	res := anthropicResult(msg)
	if dropped != nil {
		answered := res.Usage
		if answered == nil {
			// The answering attempt was billed whether or not it said so, so
			// the dropped attempts' counts are only part of the call's.
			answered = &Usage{Partial: true}
		}
		res.Usage = sumUsage(dropped, answered)
	}
	return res, nil
}

// refusedUnread reports whether err refuses a request for what it says, before
// the model ran: nothing streamed, and no attempt can have been billed.
func refusedUnread(err error) bool {
	class, _ := FailureOf(err)
	return class == FailureRejected && errors.Is(err, egress.ErrUnprocessed)
}

// complete returns the message the call ended on and, separately, the summed
// usage of the attempts post dropped after they reported it.
func (c *anthropicClient) complete(ctx context.Context, params anthropicRequest, onDelta func(Delta)) (*anthropicMessage, *Usage, error) {
	params.Stream = onDelta != nil
	if !params.Stream {
		ceiling := anthropicOneShotMaxTokens
		if limit, ok := anthropicOneShotModelMaxTokens[params.Model]; ok {
			ceiling = min(ceiling, limit)
		}
		if params.MaxTokens > ceiling {
			return nil, nil, errors.New("anthropic: streaming is required for operations that may take longer than 10 minutes")
		}
	}
	body, err := json.Marshal(params)
	if err != nil {
		return nil, nil, err
	}
	res, payload, dropped, err := c.post(ctx, body, params.Stream)
	if err != nil {
		return nil, dropped, err
	}
	if !params.Stream {
		msg, err := anthropicDecode(res, payload)
		return msg, dropped, err
	}
	defer func() { _ = res.Body.Close() }()
	msg, err := c.readStream(res, onDelta)
	return msg, dropped, err
}

// anthropicRequest is the Messages request body, each key spelled as the wire
// spells it.
type anthropicRequest struct {
	Model        string                 `json:"model,omitempty"`
	MaxTokens    int                    `json:"max_tokens"`
	System       []anthropicText        `json:"system,omitempty"`
	Messages     []anthropicTurn        `json:"messages,omitempty"`
	Tools        []anthropicTool        `json:"tools,omitempty"`
	ToolChoice   map[string]string      `json:"tool_choice,omitempty"`
	Temperature  *float64               `json:"temperature,omitempty"`
	OutputConfig *anthropicOutputConfig `json:"output_config,omitempty"`
	Thinking     map[string]any         `json:"thinking,omitempty"`
	Stream       bool                   `json:"stream,omitempty"`
}

type anthropicOutputConfig struct {
	Effort string `json:"effort"`
}

type anthropicTool struct {
	Name string `json:"name"`
	// Description is sent even when empty.
	Description  string                 `json:"description"`
	InputSchema  map[string]any         `json:"input_schema"`
	DeferLoading bool                   `json:"defer_loading,omitempty"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

// anthropicCacheControl is one cache breakpoint. TTL is empty for the wire's
// five-minute default, so a request asking for that sends no ttl at all.
type anthropicCacheControl struct {
	Type string `json:"type"`
	TTL  string `json:"ttl,omitempty"`
}

// newCacheControl is the breakpoint a Cache asks for, nil when it asks for
// none. Every breakpoint of one request carries the same TTL: the wire refuses
// a longer-lived entry after a shorter one.
func newCacheControl(c *Cache) *anthropicCacheControl {
	if c == nil {
		return nil
	}
	cc := &anthropicCacheControl{Type: "ephemeral"}
	if c.TTL != CacheTTL5m {
		cc.TTL = c.TTL
	}
	return cc
}

// anthropicTurn is one wire message. Content holds anthropicText,
// anthropicToolUse and anthropicToolResult blocks.
type anthropicTurn struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

type anthropicText struct {
	Type         string                 `json:"type"`
	Text         string                 `json:"text"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

type anthropicToolUse struct {
	Type         string                 `json:"type"`
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Input        json.RawMessage        `json:"input"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

// anthropicToolResult answers one call. Content holds either text or
// anthropicToolReference blocks, never both.
type anthropicToolResult struct {
	Type         string                 `json:"type"`
	ToolUseID    string                 `json:"tool_use_id"`
	Content      []any                  `json:"content"`
	IsError      bool                   `json:"is_error"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

// anthropicToolReference stands for a deferred card of the same request: the
// model reads the card there.
type anthropicToolReference struct {
	Type     string `json:"type"`
	ToolName string `json:"tool_name"`
}

func newAnthropicText(text string) anthropicText {
	return anthropicText{Type: "text", Text: text}
}

// markEnd puts a breakpoint on the last block of content that can carry one,
// so a later request that repeats the conversation up to it reads it back from
// the cache. Signed thinking cannot carry a breakpoint, so a turn ending in one
// is marked on the block before it.
func markEnd(content []any, cc *anthropicCacheControl) {
	for i := len(content) - 1; i >= 0; i-- {
		switch b := content[i].(type) {
		case anthropicText:
			b.CacheControl = cc
			content[i] = b
		case anthropicToolResult:
			b.CacheControl = cc
			content[i] = b
		case anthropicToolUse:
			b.CacheControl = cc
			content[i] = b
		default:
			continue
		}
		return
	}
}

// undeferred is tools with every card sent like the others.
func undeferred(tools []Tool) []Tool {
	out := slices.Clone(tools)
	for i := range out {
		out[i].Deferred = false
	}
	return out
}

func anthropicParams(req Request) anthropicRequest {
	deferred := map[string]bool{}
	for _, t := range req.Tools {
		if t.Deferred {
			deferred[t.Name] = true
		}
	}
	if len(deferred) == len(req.Tools) {
		// The wire refuses a request whose every card is deferred.
		req.Tools, deferred = undeferred(req.Tools), nil
	}
	params := anthropicRequest{
		Model:     req.Model,
		MaxTokens: anthropicDefaultMaxTokens,
	}
	if req.Params.MaxTokens > 0 {
		params.MaxTokens = req.Params.MaxTokens
	}
	// The wire takes four breakpoints, in the order it renders the prompt: the
	// last tool that is not deferred (the tool cards; a deferred one is no part
	// of them, and may not carry a breakpoint), the system prompt (cards and
	// prompt together), and two in the conversation (Cache.Ends). The first two
	// are the prefix every call of a run repeats.
	cc := newCacheControl(req.Cache)
	params.Messages = anthropicMessages(req.Messages, deferred, req.Cache.ends(len(req.Messages)), cc)
	if req.System != "" {
		system := newAnthropicText(req.System)
		system.CacheControl = cc
		params.System = []anthropicText{system}
	}
	// Only when the caller asked for one: current models refuse a sampling
	// param they do not accept, and that refusal must reach the loop as an
	// error rather than be papered over with a default.
	if req.Params.Temperature != nil {
		t := float64(*req.Params.Temperature)
		params.Temperature = &t
	}
	// The neutral word lands on output_config here, not on a top-level key, and
	// this wire's set is its own: "none" and "minimal" are openai's spellings
	// and this endpoint refuses them, which is the refusal the loop should see.
	if req.Params.ReasoningEffort != "" {
		params.OutputConfig = &anthropicOutputConfig{Effort: req.Params.ReasoningEffort}
	}
	// Adaptive is the only thinking mode current models accept, and an older
	// model that takes only a budget refuses it: that refusal reaches the loop
	// the way a refused effort does.
	if req.Params.ReasoningSummary {
		params.Thinking = thinkingSummarized()
	}
	last := -1
	for i, t := range req.Tools {
		params.Tools = append(params.Tools, anthropicTool{
			Name:         t.Name,
			Description:  t.Description,
			InputSchema:  anthropicSchema(t.Parameters),
			DeferLoading: t.Deferred,
		})
		if !t.Deferred {
			last = i
		}
	}
	if last >= 0 {
		params.Tools[last].CacheControl = cc
		if req.DisableTools {
			params.ToolChoice = map[string]string{"type": "none"}
		}
	}
	return params
}

// anthropicSchema hands the tool's JSON schema through as input_schema, whose
// type is always object on this wire. The key is sent even when the schema
// declares nothing but its type: the wire requires it, and a tool that takes
// no arguments is exactly {"type": "object"}.
func anthropicSchema(params any) map[string]any {
	out := map[string]any{"type": "object"}
	raw, ok := params.(map[string]any)
	if !ok {
		return out
	}
	for k, v := range raw {
		switch k {
		case "type":
			// The wire's input schema is always an object.
		case "properties":
			if v != nil {
				out[k] = v
			}
		case "required":
			// A built-in tool declares its list as []string, a decoded
			// document as []any: both must reach the wire.
			var names []string
			switch req := v.(type) {
			case []string:
				names = append(names, req...)
			case []any:
				for _, rv := range req {
					if s, ok := rv.(string); ok {
						names = append(names, s)
					}
				}
			}
			if len(names) > 0 {
				out[k] = names
			}
		default:
			out[k] = v
		}
	}
	return out
}

// anthropicMessages maps the neutral turns onto the wire's ALTERNATING roles:
// consecutive same-side turns fold into one message carrying several content
// blocks. A run of tool answers is the obvious case, but not the only one — a
// continued thread's replayed history legally holds two user turns in a row
// (loadHistory drops assistant turns that carried tool calls, and a thread
// that settled on an error stored no assistant reply at all), and openThread
// then appends the new user message after it. Without the fold such a
// continuation 400s on every attempt, forever.
//
// A result that loads cards of deferred is sent as references to them, and
// what it says follows the results it stands among: the wire takes no text
// beside a reference, and wants a turn's results before its text. The text is
// needed even where it says nothing new: a model whose prompt ends in tool
// cards may end its turn there.
//
// Each message of ends carries cc on its last block. Where it is the last
// message that is the prompt's last block, whatever wrote it.
func anthropicMessages(messages []Message, deferred map[string]bool, ends []int, cc *anthropicCacheControl) []anthropicTurn {
	var out []anthropicTurn
	var side string // the side the pending blocks belong to; "" while none
	var pending, said []any
	flush := func() {
		if len(pending) == 0 {
			return
		}
		role := RoleUser
		if side == RoleAssistant {
			role = RoleAssistant
		}
		out = append(out, anthropicTurn{Role: role, Content: pending})
		pending = nil
	}
	for i, m := range messages {
		if m.Role != RoleTool {
			pending, said = append(pending, said...), nil
		}
		mside, blocks := anthropicBlocks(m)
		// A turn that renders no blocks is skipped entirely rather than
		// flushed: an empty message would otherwise split a run and put two
		// same-side messages back on the wire.
		if len(blocks) == 0 {
			continue
		}
		if mside != side {
			flush()
			side = mside
		}
		if refs := loadedReferences(m, deferred); len(refs) > 0 {
			blocks = []any{anthropicToolResult{Type: "tool_result", ToolUseID: m.ToolCallID, Content: refs}}
			said = append(said, newAnthropicText(cmp.Or(m.Content, "Loaded.")))
		}
		if i < len(messages)-1 && slices.Contains(ends, i) {
			markEnd(blocks, cc)
		}
		pending = append(pending, blocks...)
	}
	pending = append(pending, said...)
	flush()
	if len(out) > 0 && slices.Contains(ends, len(messages)-1) {
		markEnd(out[len(out)-1].Content, cc)
	}
	return out
}

// loadedReferences are the references a tool result is sent as, none for a
// result that loads nothing of deferred.
func loadedReferences(m Message, deferred map[string]bool) []any {
	if m.Role != RoleTool || m.Failed {
		return nil
	}
	var refs []any
	for _, name := range m.Loads {
		if deferred[name] {
			refs = append(refs, anthropicToolReference{Type: "tool_reference", ToolName: name})
		}
	}
	return refs
}

// anthropicBlocks renders one neutral turn as wire content blocks, and the
// SIDE they belong to: a tool answer is a user-side block on this wire, never
// a turn of its own.
func anthropicBlocks(m Message) (string, []any) {
	switch m.Role {
	case RoleTool:
		content := []any{newAnthropicText(m.Content)}
		if len(m.ScreenshotPNG) > 0 && !m.Failed {
			content = append(content, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": m.ScreenshotPNG}})
		}
		return RoleUser, []any{anthropicToolResult{
			Type:      "tool_result",
			ToolUseID: m.ToolCallID,
			Content:   content,
			IsError:   m.Failed,
		}}
	case RoleAssistant:
		return RoleAssistant, assistantBlocks(m)
	default:
		var blocks []any
		if m.Content != "" {
			blocks = append(blocks, newAnthropicText(m.Content))
		}
		if m.Context != "" {
			blocks = append(blocks, newAnthropicText(m.Context))
		}
		return RoleUser, blocks
	}
}

// assistantBlocks are one assistant turn in the order the model wrote it. The API
// refuses signed thinking that was edited or moved, and a model may refuse it
// where the text or the calls before it in its own turn did. What the turn
// itself no longer says is left out, and what no block names goes last.
func assistantBlocks(m Message) []any {
	var held []json.RawMessage
	if len(m.ReasoningBlocks) > 0 {
		// Blocks that do not parse leave the turn without its thinking.
		_ = json.Unmarshal(m.ReasoningBlocks, &held)
	}
	var blocks []any
	text, calls := m.Content, slices.Clone(m.ToolCalls)
	use := func(tc ToolCall) {
		blocks = append(blocks, anthropicToolUse{
			Type: "tool_use", ID: tc.ID, Name: tc.Name, Input: toolInput(tc.Arguments),
		})
	}
	for _, raw := range held {
		var b anthropicContent
		if json.Unmarshal(raw, &b) != nil {
			continue
		}
		switch b.Type {
		case "text":
			if rest, ok := strings.CutPrefix(text, b.Text); ok {
				blocks, text = append(blocks, newAnthropicText(b.Text)), rest
			}
		case "tool_use":
			if i := slices.IndexFunc(calls, func(tc ToolCall) bool { return tc.ID == b.ID }); i >= 0 {
				use(calls[i])
				calls = slices.Delete(calls, i, i+1)
			}
		default:
			blocks = append(blocks, raw)
		}
	}
	if text != "" {
		blocks = append(blocks, newAnthropicText(text))
	}
	for _, tc := range calls {
		use(tc)
	}
	return blocks
}

// toolInput carries the call's arguments through as the JSON the model wrote.
// The Messages API requires tool_use.input to be an OBJECT, and validity is
// not enough: `null`, `[]` and `5` all parse, and all 400 the request that
// echoes the call back on the next turn. Anything that is not an object — an
// empty or unparseable string included — travels as one.
func toolInput(arguments string) json.RawMessage {
	var obj map[string]any
	if err := json.Unmarshal([]byte(arguments), &obj); err != nil || obj == nil {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(arguments)
}

// post sends one Messages request under the retry policy and returns the
// response that ended the call. A refusal comes back as an error quoting its
// status. A one-shot response's body is read inside its attempt, so a
// connection dropped mid-body is retried like a failed dial, and comes back
// as payload; a stream's body is the caller's to read and close.
//
// A failed call is marked egress.ErrUnprocessed when no attempt can have
// been acted on (anthropicProcessed): one 5xx or one dropped answer among
// the retries is enough to leave the mark off. Under retryOnlyUnbilled such
// an attempt is the call's last, so a call answers for one billable attempt
// at most: the one whose answer or error it returns.
//
// dropped is the usage reported by the attempts whose answer broke after
// their usage object arrived, summed (anthropicDroppedUsage). The response
// post returns is never one of them, so the caller adds dropped to that
// response's usage without counting an attempt twice.
func (c *anthropicClient) post(ctx context.Context, body []byte, stream bool) (*http.Response, []byte, *Usage, error) {
	if c.endpointErr != nil {
		return nil, nil, nil, c.endpointErr
	}
	var dropped *Usage
	processed := false
	failed := func(err error) error {
		if processed {
			return err
		}
		return egress.Unprocessed(err)
	}
	for retry := 0; ; retry++ {
		last := retry == anthropicMaxRetries
		res, payload, again, billable, err := c.attempt(ctx, body, stream, last)
		processed = processed || billable
		if err != nil {
			dropped = sumUsage(dropped, anthropicDroppedUsage(payload))
		}
		// Once the caller's context is done there is nothing left to retry,
		// and its error is the call's.
		if ctxErr := ctx.Err(); ctxErr != nil {
			if res != nil {
				_ = res.Body.Close()
			}
			return nil, nil, dropped, failed(ctxErr)
		}
		if last || !again {
			switch {
			case err != nil:
				return nil, nil, dropped, failed(err)
			case res.StatusCode >= http.StatusBadRequest:
				return nil, nil, dropped, failed(c.statusError(res, payload))
			}
			return res, payload, dropped, nil
		}
		var header http.Header
		if res != nil {
			header = res.Header
			_ = res.Body.Close()
		}
		wait := time.NewTimer(anthropicRetryDelay(header, retry))
		select {
		case <-ctx.Done():
			wait.Stop()
			return nil, nil, dropped, failed(ctx.Err())
		case <-wait.C:
		}
	}
}

// anthropicProcessed reports whether one attempt may have been acted on: it
// was answered with a status egress.RefusedStatus does not name, or it failed
// with no answer after its headers went out. A refused redirect is an answer.
func anthropicProcessed(res *http.Response, err error, watch *egress.SendWatch) bool {
	switch {
	case res != nil:
		return !egress.RefusedStatus(res.StatusCode)
	case egress.IsRedirect(err):
		return false
	}
	return watch.Sent()
}

// attempt sends the request once and reports whether the policy retries what
// came back, and whether the endpoint may have billed it (anthropicProcessed).
// It reads the body only of a response that ends the call, and only where
// post must: every refusal, and a one-shot answer. A one-shot answer that
// broke midway fails with what arrived of its body as the payload, so post
// can count the usage it reported.
func (c *anthropicClient) attempt(ctx context.Context, body []byte, stream, last bool) (*http.Response, []byte, bool, bool, error) {
	ctx, watch := egress.WatchSends(ctx)
	actx := ctx
	if !stream {
		if deadline, ok := ctx.Deadline(); !ok || time.Now().Add(anthropicOneShotTimeout).Before(deadline) {
			var cancel context.CancelFunc
			actx, cancel = context.WithTimeout(ctx, anthropicOneShotTimeout)
			defer cancel()
		}
	}
	req, err := http.NewRequestWithContext(actx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, false, false, err
	}
	// The SDK also sent its User-Agent and X-Stainless-* platform and
	// retry-count headers. This client does not, so Go's default User-Agent
	// goes out unless a row header names one.
	req.Header.Set("X-Api-Key", c.apiKey)
	req.Header.Set("Anthropic-Version", anthropicVersion)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.doer.Do(req)
	if err != nil {
		billable := anthropicProcessed(nil, err, watch)
		return nil, nil, c.retries(true, billable), billable, err
	}
	billable := anthropicProcessed(res, nil, watch)
	again := c.retries(anthropicShouldRetry(res), billable)
	refused := res.StatusCode >= http.StatusBadRequest
	if (!last && again) || (stream && !refused) {
		return res, nil, again, billable, nil
	}
	// A refusal is read the key's length past what its error quotes, so a key
	// that straddles the cut reaches statusError whole.
	limit := int64(anthropicMaxMessage) + 1
	if refused {
		limit = anthropicMaxErrorBody + int64(max(1, len(c.apiKey)))
	}
	payload, err := io.ReadAll(io.LimitReader(res.Body, limit))
	_ = res.Body.Close()
	if err != nil && (refused || !anthropicServedJSON(res)) {
		// A refusal reports no usage, whatever its body says, and nor does a
		// body not served as application/json.
		payload = nil
	}
	switch {
	case err != nil && actx.Err() != nil && ctx.Err() == nil:
		// Only this attempt's ten minutes ran out: a failed attempt like a
		// failed dial, retried.
		return nil, payload, c.retries(true, billable), billable, actx.Err()
	case err != nil:
		// A dropped body is a connection error whatever the status said, but
		// an x-should-retry: false still stands.
		again := c.retries(res.Header.Get("X-Should-Retry") != "false", billable)
		return res, payload, again, billable, fmt.Errorf("error reading response body: %w", err)
	case !refused && len(payload) > anthropicMaxMessage:
		return res, nil, false, billable, fmt.Errorf("anthropic: response body exceeds %d bytes", anthropicMaxMessage)
	}
	return res, payload, again, billable, nil
}

// retries is the policy's verdict again on an attempt that may have been
// billed: under retryOnlyUnbilled such an attempt is not retried.
func (c *anthropicClient) retries(again, billable bool) bool {
	return again && !(billable && c.retryOnlyUnbilled)
}

// anthropicShouldRetry is the policy's verdict on a response.
func anthropicShouldRetry(res *http.Response) bool {
	switch res.Header.Get("X-Should-Retry") {
	case "true":
		return true
	case "false":
		return false
	}
	switch res.StatusCode {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooManyRequests:
		return true
	}
	return res.StatusCode >= http.StatusInternalServerError
}

// anthropicRetryDelay is how long to wait before retry number retry (0 for
// the first), given the headers of the response retried; none after a failed
// dial.
func anthropicRetryDelay(header http.Header, retry int) time.Duration {
	if d, ok := retryAfterOf(header); ok {
		return max(0, d)
	}
	delay := anthropicBaseBackoff
	for range retry {
		delay = min(2*delay, anthropicMaxBackoff)
	}
	return delay - time.Duration(rand.Int64N(int64(delay/4))) //nolint:gosec // G404: retry jitter, not a secret
}

// statusError is the error for a refused request or a stream's error event:
// method, URL, status, request ids, then the body the endpoint sent, cut to
// anthropicMaxErrorBody bytes without splitting a key scrubbed must remove.
// The status code must stay in the text, because providerError tells a rate
// limit from a context overflow by its 429. An answer that refuses the key
// (providersecret.RefusesKey, read from the whole body before the cut) is
// marked providersecret.KeyRefusedError; the text is not scrubbed yet, and
// scrubbed keeps only the mark.
func (c *anthropicClient) statusError(res *http.Response, body []byte) error {
	refused := 0
	errType, errCode := providersecret.ErrorFields(body)
	if providersecret.RefusesKey(res.StatusCode, errType, errCode) {
		refused = res.StatusCode
	}
	// The class is read from the whole body too, before the cut.
	detail, message := anthropicErrorDetail(body)
	class := anthropicFailure(res.StatusCode, errType, detail, message)
	retryAfter, _ := retryAfterOf(res.Header)
	body = providersecret.Truncate(c.apiKey, body, anthropicMaxErrorBody)
	var msg strings.Builder
	fmt.Fprintf(&msg, "%s %q: %d %s", http.MethodPost, c.endpoint, res.StatusCode, http.StatusText(res.StatusCode))
	if id := res.Header.Get("Request-Id"); id != "" {
		fmt.Fprintf(&msg, " (Request-ID: %s)", id)
	}
	if id := res.Header.Get("Anthropic-Workspace-Id"); id != "" {
		fmt.Fprintf(&msg, " (Workspace-ID: %s)", id)
	}
	if body = bytes.TrimSpace(body); len(body) > 0 {
		msg.WriteByte(' ')
		msg.Write(body)
	}
	if refused != 0 {
		return providersecret.MarkKeyRefused(refused, errors.New(msg.String()))
	}
	return classified(class, retryAfter, errors.New(msg.String()))
}

// anthropicErrorDetail is the `error.details.error_code` and the
// `error.message` of an error body, "" where it has none.
func anthropicErrorDetail(body []byte) (detail, message string) {
	var answer struct {
		Error struct {
			Message string `json:"message"`
			Details struct {
				ErrorCode string `json:"error_code"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	return answer.Error.Details.ErrorCode, answer.Error.Message
}

// anthropicMessage is the Messages response, one-shot or folded from a
// stream: only the keys the result reads.
type anthropicMessage struct {
	Content    []anthropicContent `json:"content"`
	StopReason string             `json:"stop_reason"`
	Usage      anthropicUsage     `json:"usage"`
}

// anthropicContent is one response block. A thinking block carries Thinking
// (empty when the model's display is omitted, the default on current models)
// and the Signature that would let it be echoed back; a redacted_thinking
// block carries only the opaque Data. No request here echoes either back, so
// both are kept for the result alone.
type anthropicContent struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Signature string          `json:"signature"`
	Data      string          `json:"data"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
}

// anthropicUsage is a message's usage. The two counts every reply carries are
// pointers, nil where the reply left them out, so a reply that reported no
// usage is told from one that reported zero.
type anthropicUsage struct {
	InputTokens              *anthropicCount `json:"input_tokens"`
	OutputTokens             *anthropicCount `json:"output_tokens"`
	CacheReadInputTokens     anthropicCount  `json:"cache_read_input_tokens"`
	CacheCreationInputTokens anthropicCount  `json:"cache_creation_input_tokens"`
}

// anthropicCount is a token count read as leniently as the SDK read one: a
// number is truncated to an integer, a numeric string is read as its number,
// and anything else is 0. A gateway's odd usage must not discard an answer
// already paid for. A dropped body's counts are read strictly instead
// (anthropicExactCount).
type anthropicCount int64

func (n *anthropicCount) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*n = 0
	switch v := v.(type) {
	case float64:
		*n = anthropicTruncated(v)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			*n = anthropicTruncated(f)
		}
	}
	return nil
}

// anthropicTruncated is f truncated to an integer, or 0 where an int64 cannot
// hold it: Go leaves that conversion's result to the platform.
func anthropicTruncated(f float64) anthropicCount {
	if math.IsNaN(f) || f < math.MinInt64 || f >= math.MaxInt64 {
		return 0
	}
	return anthropicCount(f)
}

// anthropicExactCount reads one count of a dropped body's usage: a JSON
// integer of zero or more that an int holds, or null, which reports no count
// as it does in a whole body. Anything else is false, and the dropped body
// then reports nothing (anthropicDroppedUsage).
func anthropicExactCount(value json.RawMessage) (*anthropicCount, bool) {
	if string(value) == "null" {
		return nil, true
	}
	v, err := strconv.ParseInt(string(value), 10, strconv.IntSize)
	if err != nil || v < 0 {
		return nil, false
	}
	n := anthropicCount(v)
	return &n, true
}

// anthropicJSON refuses a response whose content type is not JSON, the one
// kind of one-shot body anthropicDecode reads. It is the SDK's test, so a
// whole answer it decoded still decodes; anthropicServedJSON is the strict
// one a dropped body must pass.
func anthropicJSON(res *http.Response) error {
	contentType := res.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if !strings.Contains(mediaType, "application/json") && !strings.HasSuffix(mediaType, "+json") {
		return fmt.Errorf("anthropic: response content-type %q is not JSON", contentType)
	}
	return nil
}

// anthropicServedJSON reports whether res has one Content-Type and it parses
// as application/json with well-formed parameters, the type a Messages answer
// is served as. A dropped body is counted only then: anthropicJSON's test
// also passes application/jsonp, a +json type and a malformed parameter.
func anthropicServedJSON(res *http.Response) bool {
	values := res.Header.Values("Content-Type")
	if len(values) != 1 {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(values[0])
	return err == nil && mediaType == "application/json"
}

func anthropicDecode(res *http.Response, payload []byte) (*anthropicMessage, error) {
	if err := anthropicJSON(res); err != nil {
		return nil, err
	}
	var msg anthropicMessage
	if err := json.NewDecoder(bytes.NewReader(payload)).Decode(&msg); err != nil {
		return nil, fmt.Errorf("error parsing response json: %w", err)
	}
	return &msg, nil
}

// anthropicEvent is one stream event's data. Which keys it carries depends on
// its type; Delta serves content_block_delta and message_delta alike.
type anthropicEvent struct {
	Type         string           `json:"type"`
	Index        int              `json:"index"`
	Message      anthropicMessage `json:"message"`
	ContentBlock anthropicContent `json:"content_block"`
	Delta        struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	// Usage on message_delta is cumulative: its output_tokens is the
	// message's final count, and every count overwrites only when sent and
	// not null.
	Usage struct {
		OutputTokens             *anthropicCount `json:"output_tokens"`
		InputTokens              *anthropicCount `json:"input_tokens"`
		CacheReadInputTokens     *anthropicCount `json:"cache_read_input_tokens"`
		CacheCreationInputTokens *anthropicCount `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

// anthropicStream folds a stream's events into the message they describe.
// Each block's text grows in text, beside msg.Content, so a long reply is
// not copied once per delta; a thinking block's thinking grows there too.
type anthropicStream struct {
	msg  anthropicMessage
	text [][]byte
	// size is what the fold holds: every block start's event, every text
	// and tool-input fragment. It is bounded by anthropicMaxMessage.
	size int
}

// readStream reads the event stream of res. Events are dispatched on their
// SSE event name; ping and any name the adapter has no use for are skipped,
// and an error event ends the call with that event's data as its error. A
// failure returns what the stream folded so far beside its error, so a usage
// the stream already reported in full is not lost.
func (c *anthropicClient) readStream(res *http.Response, onDelta func(Delta)) (*anthropicMessage, error) {
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 0, 64<<10), anthropicMaxEvent)
	var s anthropicStream
	var name string
	var data []byte
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			switch name {
			case "error":
				return &s.msg, c.statusError(res, data)
			case "message_start", "message_delta", "message_stop",
				"content_block_start", "content_block_delta", "content_block_stop":
				if err := s.fold(data, onDelta); err != nil {
					return &s.msg, err
				}
			}
			name, data = "", data[:0]
			continue
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(field) {
		case "event":
			name = string(value)
		case "data":
			if len(data)+len(value) >= anthropicMaxEvent {
				return &s.msg, fmt.Errorf("anthropic: a stream event exceeds %d bytes", anthropicMaxEvent)
			}
			data = append(append(data, value...), '\n')
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return &s.msg, fmt.Errorf("anthropic: a stream line exceeds %d bytes", anthropicMaxEvent)
		}
		return &s.msg, err
	}
	for i := range s.msg.Content {
		if s.msg.Content[i].Type == "thinking" {
			s.msg.Content[i].Thinking = string(s.text[i])
			continue
		}
		s.msg.Content[i].Text = string(s.text[i])
	}
	return &s.msg, nil
}

// fold applies one event to the message. Blocks start in index order with
// no gaps, and a delta or a stop names a block already started; anything
// else is a broken stream and an error.
func (s *anthropicStream) fold(data []byte, onDelta func(Delta)) error {
	var ev anthropicEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		return err
	}
	switch ev.Type {
	case "message_start":
		s.msg, s.text, s.size = ev.Message, nil, 0
		// The output count message_start carries is what was written so
		// far, not the message's: only a message_delta reports that.
		s.msg.Usage.OutputTokens = nil
		for _, block := range s.msg.Content {
			s.text = append(s.text, []byte(block.Text+block.Thinking))
		}
	case "message_delta":
		s.msg.StopReason = ev.Delta.StopReason
		u := &s.msg.Usage
		if ev.Usage.OutputTokens != nil {
			u.OutputTokens = ev.Usage.OutputTokens
		}
		if ev.Usage.InputTokens != nil {
			u.InputTokens = ev.Usage.InputTokens
		}
		if ev.Usage.CacheReadInputTokens != nil {
			u.CacheReadInputTokens = *ev.Usage.CacheReadInputTokens
		}
		if ev.Usage.CacheCreationInputTokens != nil {
			u.CacheCreationInputTokens = *ev.Usage.CacheCreationInputTokens
		}
	case "content_block_start":
		if ev.Index != len(s.msg.Content) {
			return fmt.Errorf("received event of type %s for content block at index %d, expected index %d",
				ev.Type, ev.Index, len(s.msg.Content))
		}
		if err := s.grow(len(data)); err != nil {
			return err
		}
		s.msg.Content = append(s.msg.Content, ev.ContentBlock)
		s.text = append(s.text, []byte(ev.ContentBlock.Text+ev.ContentBlock.Thinking))
	case "content_block_delta":
		if err := s.started(ev); err != nil {
			return err
		}
		block := &s.msg.Content[ev.Index]
		switch ev.Delta.Type {
		case "text_delta":
			if err := s.grow(len(ev.Delta.Text)); err != nil {
				return err
			}
			s.text[ev.Index] = append(s.text[ev.Index], ev.Delta.Text...)
			if ev.Delta.Text != "" {
				onDelta(Delta{Text: ev.Delta.Text})
			}
		case "thinking_delta":
			if err := s.grow(len(ev.Delta.Thinking)); err != nil {
				return err
			}
			s.text[ev.Index] = append(s.text[ev.Index], ev.Delta.Thinking...)
			if ev.Delta.Thinking != "" {
				onDelta(Delta{Reasoning: ev.Delta.Thinking})
			}
		case "signature_delta":
			if err := s.grow(len(ev.Delta.Signature)); err != nil {
				return err
			}
			block.Signature += ev.Delta.Signature
		case "input_json_delta":
			if ev.Delta.PartialJSON == "" {
				break
			}
			if err := s.grow(len(ev.Delta.PartialJSON)); err != nil {
				return err
			}
			// A tool_use block starts with input {}, or null or none from a
			// gateway, which the first fragment replaces rather than extends.
			switch string(block.Input) {
			case "{}", "null":
				block.Input = json.RawMessage(ev.Delta.PartialJSON)
			default:
				block.Input = append(block.Input, ev.Delta.PartialJSON...)
			}
		}
	case "content_block_stop":
		if err := s.started(ev); err != nil {
			return err
		}
		settleInput(&s.msg.Content[ev.Index])
	case "message_stop":
		for i := range s.msg.Content {
			settleInput(&s.msg.Content[i])
		}
	}
	return nil
}

func (s *anthropicStream) started(ev anthropicEvent) error {
	if ev.Index < 0 || ev.Index >= len(s.msg.Content) {
		return fmt.Errorf("received event of type %s for content block at index %d but there are only %d content blocks",
			ev.Type, ev.Index, len(s.msg.Content))
	}
	return nil
}

func (s *anthropicStream) grow(n int) error {
	s.size += n
	if s.size > anthropicMaxMessage {
		return fmt.Errorf("anthropic: a streamed message exceeds %d bytes", anthropicMaxMessage)
	}
	return nil
}

// settleInput empties a tool input a cut-off call left as unparseable JSON,
// once its block or the message has stopped.
func settleInput(block *anthropicContent) {
	if len(block.Input) > 0 && !json.Valid(block.Input) {
		block.Input = json.RawMessage(`{}`)
	}
}

// anthropicUsageOf is a message's neutral tally, or nil when the message
// reported neither an input_tokens nor a final output_tokens. A message that
// reported one of the two returns a Partial tally of what it did report.
func anthropicUsageOf(msg *anthropicMessage) *Usage {
	if msg == nil {
		return nil
	}
	usage, _ := msg.Usage.tally()
	return usage
}

// tally is u's neutral tally, as anthropicUsageOf describes it, and whether
// its prompt count fit an int. One that did not is held at math.MaxInt and
// Partial, so it never wraps below 0 and the allowance ledger keeps its
// ceiling.
func (u anthropicUsage) tally() (*Usage, bool) {
	if u.InputTokens == nil && u.OutputTokens == nil {
		return nil, true
	}
	// This wire reports cache reads and writes beside input_tokens, never
	// inside it, and the window holds all three. A negative count reads as
	// none, as on the openai wire: the thread's tallies refuse a value below 0.
	count := func(n *anthropicCount) int {
		if n == nil {
			return 0
		}
		return max(0, int(*n))
	}
	read := max(0, int(u.CacheReadInputTokens))
	write := max(0, int(u.CacheCreationInputTokens))
	prompt, fits := addTokens(count(u.InputTokens), read)
	prompt, fitsAll := addTokens(prompt, write)
	fits = fits && fitsAll
	return &Usage{
		PromptTokens:     prompt,
		CompletionTokens: count(u.OutputTokens),
		CacheReadTokens:  read,
		CacheWriteTokens: write,
		Partial:          u.InputTokens == nil || u.OutputTokens == nil || !fits,
	}, fits
}

// addTokens adds two counts of zero or more. A sum past math.MaxInt is held
// there, with ok false.
func addTokens(a, b int) (sum int, ok bool) {
	if a > math.MaxInt-b {
		return math.MaxInt, false
	}
	return a + b, true
}

// anthropicDroppedUsage is the usage a one-shot body that broke midway
// reported before the break, or nil where what arrived does not settle it.
// Nil counts nothing on the person's own key and leaves the operator's
// settlement at its ceiling, so an ambiguous body is counted short, never
// over.
//
// Every byte that arrived is read, and they must be valid JSON as far as they
// go: a top-level object whose type is "message" and whose usage object
// arrived whole. The top-level type and usage, and each count inside usage,
// must appear once, matched as encoding/json matches a field: the whole
// body's decoder keeps the last of a repeated key, which may not have
// arrived. A Messages body names its type before its usage, so a body whose
// usage arrived without its type is not read either. Each count must be a
// JSON integer of zero or more that an int holds (anthropicExactCount), and
// the prompt count they add up to must fit an int too: the lenient reading a
// whole body gets would turn an object, a fraction or a negative into a
// count and declare the report whole.
func anthropicDroppedUsage(payload []byte) *Usage {
	top := jsonOnce("type", "usage")
	var typ string
	var usage json.RawMessage
	read := jsonMembers(payload, func(key string, value json.RawMessage) bool {
		switch {
		case !top(key):
			return false
		case strings.EqualFold(key, "type"):
			return json.Unmarshal(value, &typ) == nil
		case strings.EqualFold(key, "usage"):
			usage = value
		}
		return true
	})
	if !read || typ != "message" || usage == nil {
		return nil
	}
	var u anthropicUsage
	slots := reflect.ValueOf(&u).Elem()
	counts := jsonOnce(anthropicCountKeys...)
	if !jsonMembers(usage, func(key string, value json.RawMessage) bool {
		if !counts(key) {
			return false
		}
		for i, name := range anthropicCountKeys {
			if !strings.EqualFold(key, name) {
				continue
			}
			n, ok := anthropicExactCount(value)
			if !ok {
				return false
			}
			switch slot := slots.Field(i).Addr().Interface().(type) {
			case **anthropicCount:
				*slot = n
			case *anthropicCount:
				if n != nil {
					*slot = *n
				}
			}
		}
		return true
	}) {
		return nil
	}
	tally, fits := u.tally()
	if !fits {
		return nil
	}
	return tally
}

// anthropicCountKeys are the keys anthropicUsage reads.
var anthropicCountKeys = func() []string {
	t := reflect.TypeFor[anthropicUsage]()
	keys := make([]string, t.NumField())
	for i := range keys {
		keys[i], _, _ = strings.Cut(t.Field(i).Tag.Get("json"), ",")
	}
	return keys
}()

// jsonMembers walks the members of the JSON object that data holds or
// begins, in order, calling member with each key and value. A value the end
// of data cuts off is passed as nil and ends the walk, except a number, which
// reads as whole because nothing tells it was cut. It reports false where
// data is not a valid prefix of one object, anything but whitespace follows
// the object's close, or member returned false.
func jsonMembers(data []byte, member func(key string, value json.RawMessage) bool) bool {
	cut := func(err error) bool {
		return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	for {
		tok, err := dec.Token()
		switch {
		case cut(err):
			return true
		case err != nil:
			return false
		case tok == json.Delim('}'):
			_, err := dec.Token()
			return errors.Is(err, io.EOF)
		}
		key, _ := tok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return cut(err) && member(key, nil)
		}
		if !member(key, value) {
			return false
		}
	}
}

// jsonOnce reports, key by key, whether none of names has appeared twice yet,
// matching a key to a name as encoding/json matches one to a field: exactly
// or case-folded.
func jsonOnce(names ...string) func(key string) bool {
	seen := make([]bool, len(names))
	return func(key string) bool {
		for i, name := range names {
			if !strings.EqualFold(key, name) {
				continue
			}
			if seen[i] {
				return false
			}
			seen[i] = true
		}
		return true
	}
}

// sumUsage is the usage of two attempts of one call: the counts added, and
// Partial when either was. A nil side reported nothing and adds nothing. A
// count whose sum would pass math.MaxInt is held there and the sum is
// Partial, so it never wraps below 0 and the allowance ledger keeps its
// ceiling.
func sumUsage(a, b *Usage) *Usage {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	prompt, okPrompt := addTokens(a.PromptTokens, b.PromptTokens)
	completion, okCompletion := addTokens(a.CompletionTokens, b.CompletionTokens)
	read, okRead := addTokens(a.CacheReadTokens, b.CacheReadTokens)
	write, okWrite := addTokens(a.CacheWriteTokens, b.CacheWriteTokens)
	return &Usage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		CacheReadTokens:  read,
		CacheWriteTokens: write,
		Partial:          a.Partial || b.Partial || !(okPrompt && okCompletion && okRead && okWrite),
		Attempts:         max(1, a.Attempts) + max(1, b.Attempts),
	}
}

func anthropicResult(msg *anthropicMessage) *Result {
	res := &Result{Usage: anthropicUsageOf(msg), Stop: anthropicStop(msg.StopReason)}
	var content, reasoning strings.Builder
	var blocks []any
	// The blocks end at the last thinking: what follows it has no place to
	// keep.
	thinking := 0
	for _, block := range msg.Content {
		switch block.Type {
		case "redacted_thinking":
			blocks = append(blocks, map[string]any{"type": block.Type, "data": block.Data})
			thinking = len(blocks)
		case "thinking":
			reasoning.WriteString(block.Thinking)
			blocks = append(blocks, map[string]any{"type": block.Type, "thinking": block.Thinking, "signature": block.Signature})
			thinking = len(blocks)
		case "text":
			content.WriteString(block.Text)
			if block.Text != "" {
				blocks = append(blocks, map[string]any{"type": block.Type, "text": block.Text})
			}
		case "tool_use":
			res.ToolCalls = append(res.ToolCalls, ToolCall{
				ID: block.ID, Name: block.Name, Arguments: string(block.Input),
			})
			blocks = append(blocks, map[string]any{"type": block.Type, "id": block.ID})
		}
	}
	res.Content = content.String()
	res.Reasoning = reasoning.String()
	if thinking > 0 {
		res.ReasoningBlocks, _ = json.Marshal(blocks[:thinking])
	}
	return res
}

// anthropicStop maps the wire's stop_reason onto the neutral set. An empty
// reason stays empty: a stream cut before its message_delta said nothing.
func anthropicStop(reason string) string {
	switch reason {
	case "":
		return ""
	case "end_turn", "stop_sequence":
		return StopEnd
	case "max_tokens", "model_context_window_exceeded":
		// Both end the reply because no room was left for more of it: the
		// request's output ceiling, or the model's window.
		return StopLength
	case "refusal":
		return StopFilter
	case "tool_use":
		return StopToolCall
	default:
		// `pause_turn` among them: a server tool's loop the API paused,
		// which is neither a finished reply nor a cut one.
		return StopOther
	}
}
