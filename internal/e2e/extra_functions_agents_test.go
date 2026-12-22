package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync/atomic"

	"github.com/geoah/substrate/internal/egress"
)

// The 500 block: functions, triggers and agents, over the repository the
// stories left behind. Everything this file declares lives under its OWN
// authority, so a case here can never move a story fixture; the one thing it
// borrows is the `storyllm` provider row, which already points at the run's
// scripted stub.
const (
	xfAuthority = "extras.e2e.example"
	xfPackage   = "extras"
	xfPkg       = xfAuthority + "/" + xfPackage

	xfFunctionPath = "/api/v1/substrate.reamde.dev/core/function/"
	xfAgentPath    = "/api/v1/substrate.reamde.dev/core/agent/"

	xfThreadCollection  = "/api/v1/substrate.reamde.dev/llm/thread"
	xfMessageCollection = "/api/v1/substrate.reamde.dev/llm/message"

	// The host functions answer their FULL identity and never a bare name:
	// ResolveFunction keeps a built-in out of the bare-name candidates, so
	// these travel percent-encoded through the one {name} path segment.
	xfHostQuery   = "substrate.reamde.dev/core/query"
	xfHostPropose = "substrate.reamde.dev/core/propose"
	xfHostWrite   = "substrate.reamde.dev/core/write"

	// The greeting AGN-02 reassembles out of the stream's deltas.
	xfGreeting = "Hello. This reply arrived in pieces."
)

func init() {
	registerCase(500, "FN-01", "A python function answers a direct call",
		"A function declared through vocabulary/apply runs on `…/function/{name}/call`: the bare name "+
			"resolves because it is unique, the full authority/name answers the same call percent-encoded, "+
			"and the body's return lands as the declared output with no effects.",
		xfCaseFunctionCall)
	registerCase(510, "FN-02", "A raising function is a failure the caller sees",
		"A body that raises answers 500 `function_failed` carrying the exception, never a 2xx and never "+
			"the 422 an input-schema violation would be; a direct call of a function with no network grant writes no run record.",
		xfCaseFunctionFault)
	registerCase(520, "FN-03", "The host functions on the direct call API",
		"`query` reads a record through the call API under the token's own reach, while `propose` and "+
			"`write` are refused 403 because a direct call has no calling agent to bound their writes; "+
			"a bare host name is a 404 naming the full identity.",
		xfCaseHostFunctions)
	registerCase(530, "FN-04", "A function body's egress is held to the sandbox allowlist",
		"A body with no `permissions.network` cannot open a socket; a body with the grant reaches the run's "+
			"loopback stub, a private address it reaches only because SUBSTRATE_SANDBOX_EGRESS_ALLOW lists "+
			"loopback, and is refused a private address the list does not name; each networked call writes "+
			"a run record.",
		xfCaseFunctionEgress)
	registerCase(540, "AGN-03", "A tool round trip completes on the second turn",
		"The scripted model asks for the agent's function tool on its first turn; the loop runs the function, "+
			"hands the model its answer, and the second turn's reply carries it; the thread persists the call "+
			"and the tool row that answered it.",
		xfCaseAgentToolRoundTrip)
	registerCase(550, "AGN-02", "Agent chat streams ndjson",
		"`…/agent/{name}/chat` streams one AgentEvent per line: the thread id first, the assistant's turn "+
			"as deltas that reassemble to the whole reply, and one done carrying the settled result last. "+
			"The transcript persists as llm/thread and llm/message records the client can re-read.",
		xfCaseAgentChat)
	registerCase(560, "AGN-04", "Without a provider row the agent refuses at dispatch",
		"An agent naming an llm/provider row nobody wrote is admitted at declaration and refused at the "+
			"call, 422, naming the row it wanted.",
		xfCaseAgentNoProvider)
	registerCase(570, "AGN-05", "Cost lands from the model's usage block",
		"A provider row carrying a price for the model turns the stub's usage tally into the run's cost: "+
			"the result and the thread record both carry 15 tokens and the exact USD that prices them.",
		xfCaseAgentCost)
}

// --- the declarations ---------------------------------------------------

// xfWordCountSource is the smallest useful body: declared arguments arrive
// under `args`, the return's `output` is checked against `returns`.
const xfWordCountSource = `
def main(input, host):
    args = input.get("args") or {}
    return {"output": {"words": len((args.get("text") or "").split())}}
`

const xfAlwaysFailsSource = `
def main(input, host):
    raise RuntimeError("deliberate")
`

// xfDoc is one vocabulary document: the envelope's kind/metadata/data.
func xfDoc(kind, id string, data map[string]any) map[string]any {
	return map[string]any{"kind": kind, "metadata": map[string]any{"id": id}, "data": data}
}

// xfFunctionDoc declares one python function under the extras package.
func xfFunctionDoc(name string, data map[string]any) map[string]any {
	data["authority"] = xfAuthority
	data["package"] = xfPackage
	data["runtime"] = "python"
	data["timeout"] = "PT10S"
	return xfDoc("substrate.reamde.dev/core/function", xfPkg+"/"+name, data)
}

// xfAgentDoc declares one toolless agent: it answers in a single turn, so the
// budgets name the smallest loop the validator accepts (maxToolCalls has a
// declared minimum of 1 even for an agent that dispatches none).
func xfAgentDoc(name, provider, model, description, prompt string) map[string]any {
	return xfDoc("substrate.reamde.dev/core/agent", xfPkg+"/"+name, map[string]any{
		"authority":   xfAuthority,
		"package":     xfPackage,
		"description": description,
		"prompt":      prompt,
		"provider":    provider,
		"model":       model,
		"budgets":     map[string]any{"maxTurns": 2, "maxToolCalls": 1, "deadlineSeconds": 60},
	})
}

// xfApply admits the extras package and whatever documents one case needs.
// An apply is additive (it never prunes a declaration the batch omits), so
// each case declares only its own and the cases stay independent.
func xfApply(c *C, docs ...map[string]any) {
	c.t.Helper()
	batch := append([]map[string]any{
		xfDoc("substrate.reamde.dev/core/package", xfPkg, map[string]any{
			"authority": xfAuthority, "package": xfPackage, "version": 1,
		}),
	}, docs...)
	status, raw := c.do(http.MethodPost, "/api/v1/vocabulary/apply", map[string]any{"documents": batch}, nil)
	c.requiref(status == http.StatusOK, "vocabulary/apply of %s answered %d: %s", xfPkg, status, raw)
}

// --- the shared readers -------------------------------------------------

// xfError is a refusal's published code and message.
type xfError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func xfDecodeError(c *C, raw []byte) xfError {
	c.t.Helper()
	var out xfError
	c.requiref(json.Unmarshal(raw, &out) == nil, "undecodable error body: %s", raw)
	return out
}

// xfCallOut is what the call API answers: the callable's output and how many
// effects it applied.
type xfCallOut struct {
	Output  map[string]any `json:"output"`
	Effects int            `json:"effects"`
}

// xfCall posts one direct call. The name travels percent-encoded, which is
// what carries a full `{authority}/{name}` identity through the one path
// segment the route declares.
func xfCall(c *C, name string, input, out any) (int, []byte) {
	c.t.Helper()
	// A bare word is one of this package's own functions; a host built-in
	// arrives spelled in full.
	if !strings.Contains(name, "/") {
		name = xfPkg + "/" + name
	}
	return c.do(http.MethodPost, xfFunctionPath+url.PathEscape(name)+"/call",
		map[string]any{"input": input}, out)
}

// xfRunsFor counts the run rows one callable left behind, whatever their
// status: a trigger delivery writes one, a direct call writes none.
func xfRunsFor(c *C, callable string) int {
	c.t.Helper()
	recs, err := c.quietList(triggerRunCollection)
	c.requiref(err == nil, "listing the run records: %v", err)
	n := 0
	for _, rec := range recs {
		if refPath(rec.Properties["callable"]) == callable {
			n++
		}
	}
	return n
}

// xfAgentResult mirrors substrate.AgentResult, narrowed to what these cases
// assert on.
type xfAgentResult struct {
	Reply            string  `json:"reply"`
	Thread           string  `json:"thread"`
	Status           string  `json:"status"`
	Turns            int     `json:"turns"`
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	TotalTokens      int     `json:"totalTokens"`
	CostUSD          float64 `json:"costUSD"`
}

// xfChatEvent mirrors substrate.AgentEvent, narrowed the same way.
type xfChatEvent struct {
	Kind   string         `json:"kind"`
	Thread string         `json:"thread"`
	Text   string         `json:"text"`
	Error  string         `json:"error"`
	Result *xfAgentResult `json:"result"`
}

// xfThreadMessages reads one thread's persisted transcript. The `thread`
// property is a reference: a flat `<kind>/<id>` path string, so it filters by
// equality like any other string.
func xfThreadMessages(c *C, thread string) []record {
	c.t.Helper()
	filter := map[string]any{
		"kinds":      []string{kindOf(xfMessageCollection)},
		"properties": map[string]any{"thread": map[string]any{"eq": "substrate.reamde.dev/llm/thread/" + thread}},
	}
	var page recordsPage
	status, raw := c.do(http.MethodGet, listWhere(filter, "first=50"), nil, &page)
	c.requiref(status == http.StatusOK, "listing thread %s's messages answered %d: %s", thread, status, raw)
	return page.Records
}

// --- FN-01 --------------------------------------------------------------

func xfCaseFunctionCall(c *C) {
	xfApply(c, xfFunctionDoc("wordcount", map[string]any{
		"description": "Count the words in a string.",
		"arguments": []map[string]any{
			{"name": "text", "type": "string", "required": true, "description": "the text to count"},
		},
		"returns": []map[string]any{
			{"name": "words", "type": "float", "required": true, "description": "how many words the text holds"},
		},
		"source": xfWordCountSource,
	}))
	c.stepf("declared the python function `%s/wordcount` through `vocabulary/apply`", xfPkg)

	var out xfCallOut
	status, raw := xfCall(c, "wordcount", map[string]any{"text": "one two three"}, &out)
	c.requiref(status == http.StatusOK, "the call answered %d: %s", status, raw)
	words, ok := out.Output["words"].(float64)
	c.requiref(ok && words == 3, "the call answered words=%v, want 3: %s", out.Output["words"], raw)
	c.requiref(out.Effects == 0, "a function that writes nothing reported %d effects", out.Effects)
	c.stepf("`wordcount` counted `one two three` as 3 words and applied 0 effects; the bare name resolved because it is the only one")

	// The same function under its full identity: one path segment, the slash
	// percent-encoded, which is how an ambiguous name is disambiguated.
	out = xfCallOut{}
	status, raw = xfCall(c, xfPkg+"/wordcount", map[string]any{"text": "four five"}, &out)
	c.requiref(status == http.StatusOK, "the call by full identity answered %d: %s", status, raw)
	words, _ = out.Output["words"].(float64)
	c.requiref(words == 2, "the call by full identity answered words=%v, want 2: %s", out.Output["words"], raw)
	c.stepf("`%s/wordcount`, percent-encoded into the one name segment, answers the same call", xfPkg)
}

// --- FN-02 --------------------------------------------------------------

func xfCaseFunctionFault(c *C) {
	xfApply(c, xfFunctionDoc("alwaysfails", map[string]any{
		"description": "A body that raises unconditionally.",
		"source":      xfAlwaysFailsSource,
	}))
	runsBefore := xfRunsFor(c, xfPkg+"/alwaysfails")

	status, raw := xfCall(c, "alwaysfails", map[string]any{}, nil)
	c.requiref(status == http.StatusInternalServerError,
		"a raising body answered %d, want 500: %s", status, raw)
	fail := xfDecodeError(c, raw)
	// Pinned exactly: the in-process conformance suite
	// (internal/testenv/conformance_db_test.go) holds this same code, and this
	// is the same contract over the live door.
	c.requiref(fail.Error.Code == "function_failed",
		"the refusal's code is %q, want function_failed: %s", fail.Error.Code, raw)
	c.requiref(strings.Contains(fail.Error.Message, "deliberate"),
		"the refusal does not carry the body's own exception: %s", fail.Error.Message)
	c.stepf("a body raising `RuntimeError(\"deliberate\")` answered 500 `function_failed` carrying the exception, not the 422 a bad input would be")

	// The observability side: a direct call is not a delivery, and
	// `CallFunction` writes a run row only for a function with a network
	// grant (decision record 0119). This body has none, so there is nothing to
	// read, and this asserts that rather than skipping it.
	c.requiref(xfRunsFor(c, xfPkg+"/alwaysfails") == runsBefore,
		"the direct call of a function with no network grant wrote a run record")
	c.stepf("the failed call left NO run record behind: a direct call of a function with no network grant writes nothing to the run ledger")
}

// --- FN-03 --------------------------------------------------------------

func xfCaseHostFunctions(c *C) {
	// `query` is a read, and the caller is a token that owns the whole
	// repository: there is nothing narrower to hold it to, so it runs. The
	// record is the task STORY-04's accept landed.
	welcome := eid("task-welcome-flow")
	var out xfCallOut
	status, raw := xfCall(c, xfHostQuery,
		map[string]any{"kind": taskKind, "id": welcome}, &out)
	c.requiref(status == http.StatusOK, "calling %s answered %d: %s", xfHostQuery, status, raw)
	rec, _ := out.Output["record"].(map[string]any)
	c.requiref(rec != nil && rec["id"] == welcome && rec["kind"] == taskKind,
		"%s answered the wrong record: %s", xfHostQuery, raw)
	c.stepf("`%s` read the welcome-flow task `%s` back through the call API, under the token's own reach", xfHostQuery, welcome)

	// The bare name is refused as malformed (decision record 0101), and the
	// refusal names every function declared under the word, the built-in
	// included, so the caller copies the identity it meant.
	status, raw = c.do(http.MethodPost, xfFunctionPath+"query/call",
		map[string]any{"input": map[string]any{"kind": taskKind, "id": welcome}}, nil)
	c.requiref(status == http.StatusUnprocessableEntity, "the bare name `query` answered %d, want 422: %s", status, raw)
	refusal := xfDecodeError(c, raw)
	c.requiref(strings.Contains(refusal.Error.Message, "is a bare name") && strings.Contains(refusal.Error.Message, xfHostQuery),
		"the 422 does not name the full identity to use instead: %s", refusal.Error.Message)
	c.stepf("the bare name `query` is a 422 naming `%s`: a callable is named in full", xfHostQuery)

	// `propose` and `write` write, and their ceiling is the CALLING AGENT's
	// effective emit. A direct call has no calling agent, so there is no
	// ceiling to apply and inventing one would turn a reviewed write into an
	// unreviewed one. The inputs are WELL-FORMED on purpose: argument
	// validation answers first (422), and the gate under test is the one
	// behind it.
	inputs := map[string]map[string]any{
		xfHostPropose: {
			"op": "patch", "kind": taskKind, "target": welcome,
			"diff": map[string]any{"properties": map[string]any{"priority": "low"}}, "rationale": "a direct call must not file this",
		},
		xfHostWrite: {"op": "patch", "kind": taskKind, "id": welcome, "input": map[string]any{}},
	}
	for _, name := range []string{xfHostPropose, xfHostWrite} {
		status, raw = xfCall(c, name, inputs[name], nil)
		c.requiref(status == http.StatusForbidden, "calling %s answered %d, want 403: %s", name, status, raw)
		refusal = xfDecodeError(c, raw)
		c.requiref(refusal.Error.Code == "forbidden", "%s was refused with code %q, want forbidden", name, refusal.Error.Code)
		c.requiref(strings.Contains(refusal.Error.Message, "CALLING AGENT") &&
			strings.Contains(refusal.Error.Message, "call the agent"),
			"the refusal of %s does not say whose grants bound it, or where it does work: %s", name, refusal.Error.Message)
	}
	c.stepf("`%s` and `%s` are both refused 403: a direct call carries no calling agent, so their writes have no ceiling and the refusal says to call an agent instead", xfHostPropose, xfHostWrite)
}

// --- FN-04 --------------------------------------------------------------

// xfFetchSource fetches one URL and says whether it got there. It catches
// every failure and returns it, so what the case reads is the sandbox's
// refusal and not an unhandled exception.
const xfFetchSource = `
import urllib.request


def main(input, host):
    url = (input.get("args") or {}).get("url") or ""
    try:
        with urllib.request.urlopen(url, timeout=5) as resp:
            return {"output": {"reached": True, "body": resp.read().decode()}}
    except Exception as e:
        return {"output": {"reached": False, "error": type(e).__name__ + ": " + str(e)}}
`

// xfFetchDoc declares the fetching body, with a network grant or without.
func xfFetchDoc(name string, network []string) map[string]any {
	data := map[string]any{
		"description": "Fetch one URL and report whether the body reached it.",
		"arguments": []map[string]any{
			{"name": "url", "type": "string", "required": true, "description": "the URL to fetch"},
		},
		"returns": []map[string]any{
			{"name": "reached", "type": "bool", "required": true, "description": "whether the fetch got an answer"},
			{"name": "body", "type": "string", "description": "the answer's body, when it got one"},
			{"name": "error", "type": "string", "description": "why it got none, when it got none"},
		},
		"source": xfFetchSource,
	}
	if network != nil {
		data["permissions"] = map[string]any{"network": network}
	}
	return xfFunctionDoc(name, data)
}

// xfCountingServer answers every request with one word and counts them, so
// a case tells a fetch that arrived from one that never did.
type xfCountingServer struct {
	srv  *httptest.Server
	hits atomic.Int64
}

func newXfCountingServer(ln net.Listener) *xfCountingServer {
	s := &xfCountingServer{}
	s.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		_, _ = io.WriteString(w, "pong")
	}))
	if ln != nil {
		_ = s.srv.Listener.Close()
		s.srv.Listener = ln
	}
	s.srv.Start()
	return s
}

// xfPrivateAddress is an IPv4 address of this host that is neither loopback
// nor public: a destination the egress classifier marks as the deployment's
// own and the allowlist does not name. "" when the host has none.
func xfPrivateAddress() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		addr, ok := netip.AddrFromSlice(ipn.IP)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if addr.Is4() && !addr.IsLoopback() && egress.Blocked(addr) {
			return addr.String()
		}
	}
	return ""
}

// xfFetched is the fetching body's output.
type xfFetched struct {
	Reached bool   `json:"reached"`
	Body    string `json:"body"`
	Error   string `json:"error"`
}

func xfFetch(c *C, name, target string) xfFetched {
	c.t.Helper()
	var out struct {
		Output xfFetched `json:"output"`
	}
	status, raw := xfCall(c, name, map[string]any{"url": target}, &out)
	c.requiref(status == http.StatusOK, "calling %s answered %d: %s", name, status, raw)
	return out.Output
}

func xfCaseFunctionEgress(c *C) {
	// Only Linux confines a body. Anywhere else an ungranted body does open a
	// socket, and the case would report the platform as a broken sandbox.
	if platform := os.Getenv("SUBSTRATE_E2E_SERVER_OS"); platform != "" && platform != "linux" {
		c.skipf("the server runs on %s, which cannot confine a function body: this case needs Linux", platform)
	}
	loop := newXfCountingServer(nil)
	defer loop.srv.Close()
	// The grant names the address the counting server really listens on:
	// httptest falls back to ::1 where 127.0.0.1 is unavailable.
	loopHost, _, err := net.SplitHostPort(loop.srv.Listener.Addr().String())
	c.requiref(err == nil, "reading the counting server's address: %v", err)
	xfApply(c, xfFetchDoc("fetchgranted", []string{loopHost}), xfFetchDoc("fetchdenied", nil))
	runsBefore := xfRunsFor(c, xfPkg+"/fetchgranted")
	c.stepf("declared `fetchgranted` with `permissions.network: [%s]` and `fetchdenied` with no grant; a counting server listens on %s", loopHost, loop.srv.URL)

	got := xfFetch(c, "fetchdenied", loop.srv.URL)
	c.requiref(!got.Reached && loop.hits.Load() == 0,
		"a body with no network grant reached the loopback server (reached=%t, %d hits)", got.Reached, loop.hits.Load())
	// seccomp answers an ungranted body's AF_INET socket with EAFNOSUPPORT.
	c.requiref(strings.Contains(got.Error, "Address family not supported"),
		"the ungranted body failed for another reason than a refused socket: %s", got.Error)
	c.stepf("`fetchdenied` could not open a socket (%s) and the server counted no request", got.Error)

	got = xfFetch(c, "fetchgranted", loop.srv.URL)
	c.requiref(got.Reached && got.Body == "pong" && loop.hits.Load() == 1,
		"the granted body did not reach the loopback server: reached=%t body %q error %q, %d hits (the server needs SUBSTRATE_SANDBOX_EGRESS_ALLOW to list loopback)",
		got.Reached, got.Body, got.Error, loop.hits.Load())
	c.stepf("`fetchgranted` reached the loopback server and read `pong`: loopback is private, and the allowlist names it")
	calls := 1

	// The refusal half needs a private address the allowlist does not name,
	// on this host, to listen on. Without one the case asserts what it can
	// and ends SKIP, because a PASS would claim a refusal nobody saw.
	priv := xfPrivateAddress()
	var ln net.Listener
	if priv != "" {
		if ln, err = net.Listen("tcp", net.JoinHostPort(priv, "0")); err != nil {
			priv = ""
		}
	}
	if priv != "" {
		other := newXfCountingServer(ln)
		defer other.srv.Close()
		got = xfFetch(c, "fetchgranted", other.srv.URL)
		calls++
		c.requiref(!got.Reached && other.hits.Load() == 0,
			"the granted body reached %s, a private address the allowlist does not name (reached=%t, %d hits)", other.srv.URL, got.Reached, other.hits.Load())
		// The connect gate refuses with EACCES, which tells its refusal apart
		// from a destination that merely did not answer.
		c.requiref(strings.Contains(got.Error, "Permission denied"),
			"the granted body failed to reach %s for another reason than the connect gate: %s", other.srv.URL, got.Error)
		c.stepf("`fetchgranted` was refused %s, a private address the allowlist does not name (%s), and that server counted no request", other.srv.URL, got.Error)
	}

	c.waitFor("a run record per networked call", func() bool {
		return xfRunsFor(c, xfPkg+"/fetchgranted") == runsBefore+calls
	})
	c.stepf("the %d direct calls of the networked function wrote %d run records", calls, calls)
	if priv == "" {
		c.skipf("this host has no non-loopback private IPv4 address to listen on, so the refusal of a private address the allowlist does not name went unasserted")
	}
}

// --- AGN-03 -------------------------------------------------------------

// xfCounterResponder asks for the word count on its first turn and reports
// the tool's answer on its second. The number comes out of the TOOL's
// result, so a loop that never ran the tool, or never handed its answer
// back, shows up as the wrong reply.
func xfCounterResponder(req llmReq) llmTurn {
	if req.assistantTurns() == 0 {
		text := ""
		for _, m := range req.Messages {
			if m.Role == "user" {
				text = m.Content.text()
			}
		}
		return llmTurn{calls: []llmCall{{"wordcount", map[string]any{"text": text}}}}
	}
	out, _ := req.lastToolResult("wordcount")["output"].(map[string]any)
	words, ok := out["words"].(float64)
	if !ok {
		return llmTurn{content: "The tool answered nothing I could read."}
	}
	return llmTurn{content: fmt.Sprintf("That text has %d words.", int(words))}
}

func xfCaseAgentToolRoundTrip(c *C) {
	c.r.stub.respond("toolcounter", xfCounterResponder)
	agent := xfAgentDoc("toolcounter", "storyllm", "toolcounter",
		"Counts the words it is given with its one tool.",
		"You count the words of the message with the wordcount tool and report the number.")
	data := agent["data"].(map[string]any)
	data["tools"] = []map[string]any{{"function": xfPkg + "/wordcount"}}
	data["budgets"] = map[string]any{"maxTurns": 3, "maxToolCalls": 2, "deadlineSeconds": 60}
	xfApply(c, xfFunctionDoc("wordcount", map[string]any{
		"description": "Count the words in a string.",
		"arguments": []map[string]any{
			{"name": "text", "type": "string", "required": true, "description": "the text to count"},
		},
		"returns": []map[string]any{
			{"name": "words", "type": "float", "required": true, "description": "how many words the text holds"},
		},
		"source": xfWordCountSource,
	}), agent)
	before := c.r.stub.count("toolcounter")

	var res xfAgentResult
	status, raw := c.do(http.MethodPost, xfAgentPath+url.PathEscape(xfPkg+"/toolcounter")+"/call",
		map[string]any{"input": "one two three four five"}, &res)
	c.requiref(status == http.StatusOK, "the agent call answered %d: %s", status, raw)
	c.requiref(res.Status == "ok" && res.Turns == 2, "the run settled %q after %d turns, want ok after 2", res.Status, res.Turns)
	c.requiref(res.Reply == "That text has 5 words.", "the second turn replied %q, want the tool's count carried through", res.Reply)
	c.requiref(c.r.stub.count("toolcounter") == before+2, "the model was asked %d times, want 2", c.r.stub.count("toolcounter")-before)
	c.stepf("turn 1 asked for `wordcount`, the loop ran it, and turn 2 replied %q: two completions, one tool call", res.Reply)

	// The engine stamps the callable as the function record's path (decision
	// 0270), the join every call of one function shares whatever its alias.
	callable := "substrate.reamde.dev/core/function/" + xfPkg + "/wordcount"
	var asked, answered bool
	for _, m := range xfThreadMessages(c, res.Thread) {
		switch m.prop("role") {
		case "assistant":
			calls, _ := m.Properties["toolCalls"].([]any)
			for _, raw := range calls {
				call, _ := raw.(map[string]any)
				if call["name"] == "wordcount" && call["callable"] == callable {
					asked = true
				}
			}
		case "tool":
			ok, _ := m.Properties["ok"].(bool)
			if m.prop("name") == "wordcount" && m.prop("callable") == callable && ok && strings.Contains(m.prop("content"), "words") {
				answered = true
			}
		}
	}
	c.requiref(asked && answered, "thread %s persists the call %t and its answer %t, want both", res.Thread, asked, answered)
	c.stepf("thread `%s` persists the assistant's `wordcount` call and the tool row that answered it, both stamped `%s`", res.Thread, callable)
}

// --- AGN-02 -------------------------------------------------------------

// xfGreeterResponder answers one content-only turn. AGN-02 asserts the deltas
// reassemble to exactly this, so the stub's chunking is under test too.
func xfGreeterResponder(llmReq) llmTurn { return llmTurn{content: xfGreeting} }

func xfCaseAgentChat(c *C) {
	c.r.stub.respond("chatgreeter", xfGreeterResponder)
	// `storyllm` already points at this run's stub; the agent is new.
	xfApply(c, xfAgentDoc("chatgreeter", "storyllm", "chatgreeter",
		"Greets whoever opens a thread, in one streamed turn.",
		"You greet the person who opened this thread in one short sentence."))

	status, raw := c.do(http.MethodPost, xfAgentPath+url.PathEscape(xfPkg+"/chatgreeter")+"/chat",
		map[string]any{"thread": "", "message": "hello"}, nil)
	c.requiref(status == http.StatusOK, "the chat answered %d: %s", status, raw)

	var events []xfChatEvent
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var ev xfChatEvent
		c.requiref(json.Unmarshal([]byte(line), &ev) == nil, "undecodable ndjson event: %s", line)
		// The error event is the loop failing after the 200 was already gone.
		// It is a failure, never a line to skip past.
		c.requiref(ev.Kind != "error", "the stream carried an error event: %s", ev.Error)
		events = append(events, ev)
	}
	c.requiref(len(events) >= 3, "the stream carried %d events, want a thread, at least one delta and a done: %s", len(events), raw)
	c.requiref(events[0].Kind == "thread" && events[0].Thread != "",
		"the first event is %q with thread %q, want the thread id first", events[0].Kind, events[0].Thread)
	last := events[len(events)-1]
	c.requiref(last.Kind == "done" && last.Result != nil,
		"the last event is %q, want a done carrying the result", last.Kind)

	deltas, streamed := 0, ""
	for _, ev := range events[1 : len(events)-1] {
		if ev.Kind == "delta" {
			deltas++
			streamed += ev.Text
		}
	}
	c.requiref(deltas >= 1, "no delta arrived between the thread event and the done")
	c.requiref(streamed == xfGreeting, "the deltas reassemble to %q, want %q", streamed, xfGreeting)
	c.requiref(last.Result.Reply == xfGreeting && last.Result.Thread == events[0].Thread && last.Result.Status == "ok",
		"the done's result: reply %q, thread %q, status %q", last.Result.Reply, last.Result.Thread, last.Result.Status)
	c.stepf("the stream delivered `thread` (`%s`), %d `delta` events reassembling to the whole reply, then one `done` whose result settles `ok` on the same thread",
		events[0].Thread, deltas)

	// The transcript is ordinary data: the same run re-read through the record
	// API, not a live-only artifact of the stream.
	thread := c.getRec(xfThreadCollection, events[0].Thread)
	c.requiref(thread.prop("status") == "ok" && thread.prop("mode") == "chat" && thread.prop("model") == "chatgreeter",
		"the llm/thread record: status %q, mode %q, model %q", thread.prop("status"), thread.prop("mode"), thread.prop("model"))
	msgs := xfThreadMessages(c, events[0].Thread)
	roles := map[string]string{}
	for _, m := range msgs {
		roles[m.prop("role")] = m.prop("content")
	}
	c.requiref(roles["user"] == "hello" && roles["assistant"] == xfGreeting,
		"the persisted transcript holds %d messages: %v", len(msgs), roles)
	c.stepf("the thread persists as records: `llm/thread` `%s` settled `ok` in mode `chat`, with the user's `hello` and the assistant's reply as `llm/message` rows", events[0].Thread)
}

// --- AGN-04 -------------------------------------------------------------

func xfCaseAgentNoProvider(c *C) {
	xfApply(c, xfAgentDoc("orphanagent", "missingprovider", "orphanmodel",
		"An agent whose provider row nobody ever wrote.",
		"You answer in one short sentence."))
	c.stepf("the declaration was ADMITTED: an agent names its provider by id, and nothing resolves that id until a call does")

	status, raw := c.do(http.MethodPost, xfAgentPath+url.PathEscape(xfPkg+"/orphanagent")+"/call", map[string]any{"input": "hi"}, nil)
	c.requiref(status == http.StatusUnprocessableEntity, "the call answered %d, want 422: %s", status, raw)
	refusal := xfDecodeError(c, raw)
	c.requiref(refusal.Error.Code == "validation", "the refusal's code is %q, want validation: %s", refusal.Error.Code, raw)
	c.requiref(strings.Contains(refusal.Error.Message, `llm/provider row "missingprovider" does not resolve`),
		"the refusal does not name the missing row: %s", refusal.Error.Message)
	c.requiref(strings.Contains(refusal.Error.Message, "create it"),
		"the refusal names the missing row but not what to do about it: %s", refusal.Error.Message)
	c.stepf("the call was refused 422 naming the row it wanted: `llm/provider row \"missingprovider\" does not resolve`, and telling the owner to create it")
}

// --- AGN-05 -------------------------------------------------------------

// xfPricedResponder answers one content-only turn; what AGN-05 reads is the
// usage block the stub attaches to every turn, not this text.
func xfPricedResponder(llmReq) llmTurn {
	return llmTurn{content: "Ten tokens in, five out."}
}

func xfCaseAgentCost(c *C) {
	c.r.stub.respond("pricedagent", xfPricedResponder)
	// A provider row of its own: `storyllm` carries no pricing and the
	// stories read its threads, so the prices land on a new row instead.
	// $1 per prompt token and $2 per completion token, which the stub's fixed
	// 10/5 tally turns into an exact 10*1 + 5*2 = 20.
	c.putRec(providerCollection, "pricedllm", map[string]any{
		"label": "the e2e scripted stub, with prices", "wire": "openai",
		"baseURL": c.r.stub.url(), "apiKey": "priced-key",
		"pricing": []map[string]any{
			{"model": "pricedagent", "inputPer1M": "1000000", "outputPer1M": "2000000"},
		},
	})
	xfApply(c, xfAgentDoc("pricedagent", "pricedllm", "pricedagent",
		"Answers once, so the run's tally is exactly one turn's usage.",
		"You answer in one short sentence."))

	var res xfAgentResult
	status, raw := c.do(http.MethodPost, xfAgentPath+url.PathEscape(xfPkg+"/pricedagent")+"/call",
		map[string]any{"input": "what did that cost"}, &res)
	c.requiref(status == http.StatusOK, "the agent call answered %d: %s", status, raw)
	c.requiref(res.Status == "ok" && res.Turns == 1, "the run settled %q after %d turns", res.Status, res.Turns)
	c.requiref(res.PromptTokens == 10 && res.CompletionTokens == 5 && res.TotalTokens == 15,
		"the tally is %d prompt + %d completion = %d, want the stub's 10 + 5 = 15",
		res.PromptTokens, res.CompletionTokens, res.TotalTokens)
	// Exact, not approximate: the prices are whole per-token dollars, so the
	// float arithmetic (engine: (prompt*in + completion*out) / 1e6) is exact
	// and a drifting result means the pricing table stopped applying.
	c.requiref(res.CostUSD == 20,
		"costUSD is %v, want 20 (10 prompt tokens at $1 and 5 completion tokens at $2)", res.CostUSD)
	c.stepf("the run's tally is 10 + 5 = 15 tokens, priced from the row's own table into costUSD 20")

	thread := c.getRec(xfThreadCollection, res.Thread)
	tokens, _ := thread.Properties["totalTokens"].(float64)
	cost, _ := thread.Properties["costUSD"].(float64)
	c.requiref(tokens == 15 && cost == 20,
		"the llm/thread record stamped totalTokens %v and costUSD %v, want 15 and 20", thread.Properties["totalTokens"], thread.Properties["costUSD"])
	c.stepf("the `llm/thread` record `%s` carries the same stamp: 15 tokens, costUSD 20, readable long after the call returned", res.Thread)
}
