// Package llm is the neutral completion contract the agent loop speaks: one
// Request in, one Result out, and one adapter per WIRE PROTOCOL.
//
// A wire is a protocol, never a company. OpenRouter, LiteLLM, Together,
// Groq and a local Ollama all speak OpenAI's wire, so all of them are
// WireOpenAI with a different base URL — configuration, not code. New code
// belongs here only when a new wire appears.
//
// The package is a leaf: it knows nothing of records, repositories or the
// engine, so the loop's transport can be tested without a database.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Wire is the protocol an adapter speaks — never a company.
type Wire string

const (
	WireOpenAI    Wire = "openai"
	WireAnthropic Wire = "anthropic"
	WireAzure     Wire = "azure"
)

// WirePolicy states what a wire requires and supports.
// The facts live here, beside the adapters that make them true,
// so adding a wire declares its own rules instead of widening a caller's
// switch. The caller owns the error wording.
//
// There is no host-gateway fallback on any wire: a row carries its own
// endpoint and its own key, so no host-wide bearer can travel to a
// repository-chosen endpoint.
type WirePolicy struct {
	// RequiresBaseURL: the wire has no endpoint of its own, so the row must
	// name one — an azure deployment IS its URL, and an openai-wire gateway is
	// whichever one the row points at.
	RequiresBaseURL bool
	// RequiresAPIKey: the row must hold a key of its own.
	RequiresAPIKey bool
	// CanOmitMaxTokens: a zero MaxTokens leaves the output limit to the
	// endpoint. Anthropic requires max_tokens even on a streamed request.
	CanOmitMaxTokens bool
	// Embeddings: the wire has an embeddings endpoint, so a row on it may name
	// an embedModel. Only openai's wire does; anthropic sells no embeddings at
	// all, and the azure one is a per-deployment path this adapter does not
	// build.
	Embeddings bool
}

// wirePolicies is the valid wire set and what each one needs, in the order an
// error names them. One table: New's switch maps a wire to code, this maps it
// to its facts, and nothing else enumerates wires.
var wirePolicies = []struct {
	wire   Wire
	policy WirePolicy
}{
	{WireOpenAI, WirePolicy{RequiresBaseURL: true, RequiresAPIKey: true, CanOmitMaxTokens: true, Embeddings: true}},
	{WireAnthropic, WirePolicy{RequiresAPIKey: true}},
	{WireAzure, WirePolicy{RequiresBaseURL: true, RequiresAPIKey: true, CanOmitMaxTokens: true}},
}

// Policy reports what a wire needs from a provider row. The second result is
// false for exactly the wires New refuses.
func (w Wire) Policy() (WirePolicy, bool) {
	for _, e := range wirePolicies {
		if e.wire == w {
			return e.policy, true
		}
	}
	return WirePolicy{}, false
}

// WireNames renders the valid set for an error message.
func WireNames() string {
	out := make([]string, 0, len(wirePolicies))
	for _, e := range wirePolicies {
		out = append(out, string(e.wire))
	}
	return strings.Join(out, ", ")
}

// Image holds a validated raster only for the duration of a provider request.
type Image struct {
	MediaType string
	Base64    string
}

func (i Image) dataURL() string { return "data:" + i.MediaType + ";base64," + i.Base64 }

// The message roles the contract carries. There is no system role: a system
// prompt rides Request.System, because that is where half the wires want it
// and the other half can prepend it themselves.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Config is where completions are bought: the endpoint, the bearer, and any
// extra headers the endpoint wants (a gateway's attribution headers, say). An
// empty BaseURL means the adapter's own default endpoint.
type Config struct {
	BaseURL string
	APIKey  string
	Headers map[string]string
	// CacheKey sends a request's Cache.Key as prompt_cache_key on the openai
	// and azure wires. It is the row's to opt into, never sent by default: a
	// gateway on this wire may refuse a key it does not know.
	CacheKey bool
	// CacheBreakpoints marks the prefix with Anthropic's cache_control on the
	// openai and azure wires, for a gateway (LiteLLM) that hands the marks to
	// an Anthropic model. The row says so; nothing infers it from a model id.
	CacheBreakpoints bool
	// RetryOnlyUnbilled stops the anthropic wire's retries once an attempt
	// may have been billed: one answered with a 5xx or a success, or one that
	// failed after its headers went out. A refusal (a redirect or a 4xx such
	// as a 429) and a dial that never wrote its headers still retry. A caller
	// that reserves one attempt's cost per call sets it, so a retry never
	// spends past what the call reserved. The openai and azure wires do not
	// retry.
	RetryOnlyUnbilled bool
}

// Message is one turn. An assistant turn may carry ToolCalls; a tool turn
// answers exactly one of them, naming it by ToolCallID.
type Message struct {
	ImageDigests []string
	Images       []Image
	Role         string
	Content      string
	// Context is a user turn's turn context (decision 0196): the engine's
	// block after the text, sent as a content block of its own on a wire
	// that has them, and verbatim, because a cached prefix holds only while
	// replay sends the bytes the first request sent.
	Context    string
	ToolCalls  []ToolCall
	ToolCallID string
	ToolName   string
	// Loads names the Deferred tools of the request that this tool result
	// makes callable. A name the request does not carry so is ignored.
	Loads []string
	// Failed marks a tool result the call failed with; a wire that has a
	// flag for it sends it, so the model reads the failure as one.
	Failed bool
	// Reasoning is an assistant turn's unsigned reasoning text
	// (`reasoning_content`), as the Result that produced the turn carried it.
	// OpenAI-compatible reasoning models without signed thinking blocks (such
	// as DeepSeek and Reflection Beam) require earlier assistant turns in a
	// tool round trip to echo `reasoning_content`, while never storing or
	// replaying it across runs.
	Reasoning string
	// ReasoningBlocks are an assistant turn's Result.ReasoningBlocks.
	// Older Claude models refuse a tool result whose assistant turn lost
	// them, and OpenAI's reasoning is lost without them, so a loop passes
	// them back on the next request of the same run. A model may refuse them
	// once what came before them changed (ErrThinkingRefused). They are never
	// stored and never replayed across runs.
	ReasoningBlocks json.RawMessage
}

// SentBytes is about how much of a request the message takes. Beside blocks
// no wire sends the reasoning's text, and what they repeat of the turn's text
// and calls goes out once.
func (m Message) SentBytes() int {
	n := len(m.Content) + len(m.Context)
	for _, tc := range m.ToolCalls {
		n += len(tc.ID) + len(tc.Name) + len(tc.Arguments)
	}
	if len(m.ReasoningBlocks) == 0 {
		return n + len(m.Reasoning)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	// Blocks that do not parse are weighed whole.
	_ = json.Unmarshal(m.ReasoningBlocks, &blocks)
	for _, b := range blocks {
		switch b.Type {
		case "reasoning", "message", "function_call":
			return responsesTurnBytes(m)
		case "text":
			n -= len(b.Text)
		}
	}
	return n + len(m.ReasoningBlocks)
}

// maxResponseBytes bounds what one completion accumulates in memory: text,
// reasoning, tool arguments and reasoning blocks together. The base URL is
// repository-chosen, so the endpoint is not trusted to stop sending.
const maxResponseBytes = 16 << 20

// Tool is one model-facing tool card. Parameters is a JSON schema.
type Tool struct {
	Name        string
	Description string
	Parameters  any
	// Deferred marks a card a tool result of the request loads
	// (Message.Loads). Where the anthropic wire can, it shows the model the
	// card at that result and leaves the cards before it, and so the cached
	// prefix, as they were. Every other wire sends it like the rest, so a
	// caller puts it after them.
	Deferred bool
}

// ToolCall is one call the model asked for; Arguments is the raw JSON text,
// never parsed here — the caller owns the schema.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// Usage is the turn's token tally.
type Usage struct {
	// PromptTokens is the whole input the model saw, cache reads and writes
	// included: what the context window holds, and so what compaction
	// measures against it. The openai wire's prompt_tokens already counts
	// both (LiteLLM and OpenAI alike); the anthropic wire reports them
	// beside input_tokens, so the adapter adds them in.
	PromptTokens     int
	CompletionTokens int
	// CacheReadTokens and CacheWriteTokens are the parts of PromptTokens the
	// provider served from, and wrote to, its prompt cache. Each is priced at
	// its own rate; the rest of PromptTokens is priced at the input rate.
	CacheReadTokens  int
	CacheWriteTokens int
	// Partial is set when the reply reported some of its counts and left
	// others out: an input count with no output count, say. The counts it
	// did report are kept and the missing ones read as 0, so the owner's
	// tally counts what is known while a caller that must not undercount (the
	// allowance ledger) treats the usage as unreported.
	Partial bool
	// Attempts is how many attempts of one call the counts add up, when more
	// than one reported usage; 0 and 1 both mean one attempt. The anthropic
	// wire retries, and an attempt billed before its answer broke still
	// counts. Above 1, PromptTokens is a sum and no longer measures the
	// context window.
	Attempts int
}

// UncachedPromptTokens is the part of PromptTokens priced at the input rate.
// It never goes below 0, so a gateway that reports cache counts beside an
// exclusive prompt_tokens undercharges rather than charging a negative.
func (u *Usage) UncachedPromptTokens() int {
	if u == nil {
		return 0
	}
	return max(0, u.PromptTokens-u.CacheReadTokens-u.CacheWriteTokens)
}

// The neutral stop reasons a Result carries. Each wire maps its own words
// onto these, and anything it adds later reads as StopOther rather than as a
// clean end.
const (
	// StopEnd is a natural end: the model finished, or hit a stop sequence.
	StopEnd = "end"
	// StopLength is a reply cut off by the output ceiling. Its content is a
	// prefix of what the model meant to write.
	StopLength = "length"
	// StopToolCall is a turn that ended to call tools.
	StopToolCall = "toolCall"
	// StopFilter is a reply the provider withheld, or cut off, because of
	// what it said or was asked: a content filter, or the model's own
	// refusal to go on. Its content, when there is any, is a prefix.
	StopFilter = "filter"
	// StopOther is every other reason.
	StopOther = "other"
)

// ErrContextTooLong marks a provider error that says the request did not fit
// the model's context window. The adapters rebuild every provider error as a
// scrubbed string, so this sentinel is the one fact about the failure a
// caller can still test for with errors.Is: it is what lets the agent loop
// compact and retry instead of failing the thread.
var ErrContextTooLong = errors.New("llm: context too long")

// contextTooLongMarkers are the phrasings the wires and the gateways that
// copy them use for a request past the window, matched in lower case.
var contextTooLongMarkers = []string{
	"prompt is too long",
	"prompt too long",
	"context_length_exceeded",
	"context length exceeded",
	"exceeds the context window",
	"maximum context length",
	"too many tokens",
	"input is too long",
	"request too large",
}

// ErrThinkingRefused marks a provider error that says an earlier turn's signed
// thinking no longer fits the request: the system prompt, the tools or an
// earlier message changed after the model wrote it. The same request passes
// without the thinking.
var ErrThinkingRefused = errors.New("llm: signed thinking refused")

// thinkingRefusedMarker is the sentence Anthropic documents for that refusal,
// matched in lower case. It has no error code of its own.
const thinkingRefusedMarker = "the block is bound to a different conversation"

func refusesThinking(text string) bool {
	return strings.Contains(strings.ToLower(text), thinkingRefusedMarker)
}

// rateLimitMarkers veto the classification: "too many tokens" and "request
// too large" also appear in rate-limit refusals, and compacting a thread
// because a minute's quota ran out would throw its history away for nothing.
var rateLimitMarkers = []string{"rate limit", "rate_limit", "too many requests", "throttl"}

// rateLimitStatus is the 429 status as a whole number: an overflow message
// quotes token counts, and a count such as 214290 must not veto it.
var rateLimitStatus = regexp.MustCompile(`\b429\b`)

// providerError is the error an adapter returns for a provider failure whose
// text is already scrubbed of the row's key. It wraps ErrContextTooLong when
// the text says the context overflowed, ErrThinkingRefused when it says signed
// thinking was refused, and is a plain error otherwise. The text is passed in
// scrubbed, so nothing here can reach the key.
func providerError(scrubbed string) error {
	lower := strings.ToLower(scrubbed)
	if refusesThinking(lower) {
		// Before the rate limit's status: it names the message, which may be
		// the 429th.
		return fmt.Errorf("%w: %s", ErrThinkingRefused, scrubbed)
	}
	if rateLimitStatus.MatchString(lower) {
		return errors.New(scrubbed)
	}
	for _, m := range rateLimitMarkers {
		if strings.Contains(lower, m) {
			return errors.New(scrubbed)
		}
	}
	for _, m := range contextTooLongMarkers {
		if strings.Contains(lower, m) {
			return fmt.Errorf("%w: %s", ErrContextTooLong, scrubbed)
		}
	}
	return errors.New(scrubbed)
}

// Params are the request knobs the contract carries, parsed once from the
// merged provider/agent maps. Temperature is a pointer because current models
// differ on whether a sampling param is even accepted: nil means "do not send
// one".
type Params struct {
	Temperature *float32
	MaxTokens   int
	// ReasoningEffort is how hard a reasoning model thinks, as the word the
	// declaration carries: `reasoning_effort` on the openai and azure wires,
	// `output_config.effort` on the anthropic one. Empty sends nothing, which
	// is NOT the same as "none": a model may apply an effort of its own. On a
	// gateway that speaks Chat Completions the newer OpenAI models refuse
	// function tools for that, so an agent with tools there says "none" out
	// loud. Models accept different sets (no "none" or "minimal" on anthropic),
	// so the value travels verbatim and a wire that does not know it refuses
	// the call, the way it refuses a temperature it does not accept.
	ReasoningEffort string
	// ReasoningSummary asks for a readable summary of the model's thinking,
	// as Anthropic's `thinking: {type: adaptive, display: summarized}`
	// (OpenAI's own endpoint is sent nothing, see openairesponses.go): on the
	// anthropic wire as that request key, and on the openai and azure wires as
	// the same key beside the standard ones, which LiteLLM forwards to an
	// Anthropic model. False sends nothing. An endpoint that does not know the
	// key decides what to do with it, so the knob is for a row whose endpoint
	// takes it (decision 0171).
	ReasoningSummary bool
}

// thinkingSummarized is the request's `thinking` value when ReasoningSummary
// is set, the same object on every wire.
func thinkingSummarized() map[string]any {
	return map[string]any{"type": "adaptive", "display": "summarized"}
}

// The cache lifetimes a request may ask for, as Anthropic spells them.
const (
	CacheTTL5m = "5m"
	CacheTTL1h = "1h"
)

// Cache asks the endpoint to keep the request's prefix for the next call that
// repeats it. A prefix is matched byte for byte, so a caller that sets it
// keeps the tools and the system prompt identical across the calls of a run.
type Cache struct {
	// Key groups the requests that share a prefix (a thread id): the openai
	// wire's prompt_cache_key, sent only where the row opts in.
	Key string
	// TTL is one of the CacheTTL constants; empty is the wire's default, five
	// minutes. Only Anthropic-style breakpoints carry it.
	TTL string
	// Ends are the messages, by index and in order, that a later request may
	// repeat the conversation up to; none is the last message alone. Only
	// Anthropic-style breakpoints need them told: one goes on each, and the
	// wire's four leave room for two beside the tools' and the system prompt's.
	Ends []int
}

// maxCacheEnds is how many of the wire's breakpoints the messages get.
const maxCacheEnds = 2

// ends are the messages that carry a breakpoint, of a request with n of them.
func (c *Cache) ends(n int) []int {
	if c == nil {
		return nil
	}
	var ends []int
	for _, i := range c.Ends {
		if i >= 0 && i < n {
			ends = append(ends, i)
		}
	}
	if len(ends) == 0 {
		return []int{n - 1}
	}
	return ends[max(0, len(ends)-maxCacheEnds):]
}

// Request is one completion.
type Request struct {
	Model    string
	System   string
	Messages []Message
	Tools    []Tool
	// DisableTools retains the declarations needed to replay tool history
	// but requires a reply without further calls.
	DisableTools bool
	Params       Params
	// Cache nil asks for no caching: a one-off call (a title, a summary)
	// would pay a cache write for a prefix nothing reads back.
	Cache *Cache
}

// Result is one settled completion. Usage is nil when the wire did not report
// it whole (an openai-wire reply without prompt_tokens and completion_tokens,
// an anthropic-wire one without input_tokens and a final output_tokens), so a
// caller paying per call never prices a billed call at nothing. On a wire that
// retries, Usage adds up every attempt that reported any (Usage.Attempts).
type Result struct {
	Content   string
	ToolCalls []ToolCall
	Usage     *Usage
	// Stop is why the turn ended, one of the Stop constants; empty when the
	// wire said nothing.
	Stop string
	// Reasoning is the turn's whole thinking text as the wire returned it,
	// streamed or not; empty when the model exposed none. A model may think
	// and still return none: Anthropic's current models omit the text unless
	// the request asks for a summary.
	Reasoning string
	// ReasoningBlocks are what a reply wants back verbatim, as a JSON array:
	// Anthropic content blocks (`thinking` with its `thinking` and
	// `signature`, `redacted_thinking` with its `data`) and, to keep their
	// places, each text and the id of each call before the last of them, or
	// from OpenAI's Responses API the reply's whole `output` where it holds a
	// reasoning item or a message with a `phase`. Empty when the wire returned
	// no thinking. A caller echoes them on the turn's Message.
	ReasoningBlocks json.RawMessage
}

// Delta is one streamed piece of a turn: exactly one of Text and Reasoning is
// set. Reasoning is the model's thinking as the wire exposes it, which arrives
// before the turn's text and is never part of Result.Content.
type Delta struct {
	Text      string
	Reasoning string
}

// Client is one configured place to buy completions from.
type Client interface {
	// Complete runs one turn. onDelta nil is a one-shot request; non-nil
	// streams deltas as they arrive and still returns the whole result.
	//
	// A failure may still return a Result carrying the Usage the endpoint
	// reported before the call failed, and nothing else. A failure the
	// endpoint cannot have acted on is marked egress.ErrUnprocessed: no
	// request wrote its headers, or every attempt was refused with a
	// redirect or a 4xx.
	Complete(ctx context.Context, req Request, onDelta func(Delta)) (*Result, error)
}

// New builds the adapter for a wire. An unknown wire is the only way this
// fails: every adapter's constructor is total, so the error lives here alone.
func New(w Wire, cfg Config) (Client, error) {
	switch w {
	case WireOpenAI:
		return newOpenAI(cfg, false), nil
	case WireAzure:
		return newOpenAI(cfg, true), nil
	case WireAnthropic:
		return newAnthropic(cfg), nil
	default:
		return nil, fmt.Errorf("llm: unknown wire %q — one of %s", w, WireNames())
	}
}
