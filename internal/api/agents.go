package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// The agent surfaces: the call API's agent half and chat — the same loop
// with a live client attached. Chat streams ndjson
// (one AgentEvent per line, the changes feed's conventions); the thread it
// writes is ordinary data any client re-reads through the record API.

// postAgentCall is the callable invocation API's agent half: arbitrary
// input becomes the first user message, and the response carries the final
// reply plus the thread id — the durable trace.
func (h *handler) postAgentCall(w http.ResponseWriter, r *http.Request) {
	ds := DatasetFrom(r.Context())
	var req callRequest
	if !readJSON(w, r, &req, jsonBody) {
		return
	}
	res, err := ds.CallAgent(idempotentContext(r), pathParam(r, "name"), req.Input)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// postAgentChat opens or continues a thread against an agent with one user
// message and streams the run: `Content-Type: application/x-ndjson`, one
// AgentEvent object per line: thread first, deltas and tool lifecycle as
// they happen, one done event carrying the settled AgentResult. Mode chat:
// no trigger, no cursor; mid-run state is the same loop machinery, and the
// transcript persists as thread/message records either way. The body is a
// substrate.ChatInput: `timezone` and `context` shape the turn context the
// engine renders after the message (decision 0196). The turn runs
// detached from this request (decision 0169): a client that leaves loses
// the stream, not the turn, and attaches again by thread id.
func (h *handler) postAgentChat(w http.ResponseWriter, r *http.Request) {
	ds := DatasetFrom(r.Context())
	var req substrate.ChatInput
	if !readJSON(w, r, &req, jsonBody) {
		return
	}
	actor, name := ActorFrom(r.Context()), pathParam(r, "name")
	ok, err := h.streamAgentEvents(w, r, func(ctx context.Context, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error) {
		return ds.ChatAgent(ctx, actor, name, req, emit)
	})
	if !ok {
		writeSubstrateError(w, r, err)
	}
}

// getThreadEvents attaches to the detached chat turn running on a thread:
// the events it emitted so far, then live ones, ending with done. With no
// turn running the answer is one idle line carrying the thread row's status,
// and the stream ends; a status of `running` there is a turn this process
// does not stream (a triggered run), which the client reads as records.
func (h *handler) getThreadEvents(w http.ResponseWriter, r *http.Request) {
	ds := DatasetFrom(r.Context())
	id := pathParam(r, "id")
	ok, err := h.streamAgentEvents(w, r, func(ctx context.Context, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error) {
		return ds.AttachAgentTurn(ctx, id, emit)
	})
	if ok {
		return
	}
	if !errors.Is(err, substrate.ErrNoRunningTurn) {
		writeSubstrateError(w, r, err)
		return
	}
	rec, err := ds.Get(r.Context(), llmPackage+"/thread", id)
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	status, _ := rec.Properties["status"].(string)
	setStreamHeaders(w)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(substrate.AgentEvent{Kind: substrate.AgentEventIdle, Thread: rec.ID, Status: status})
}

// postThreadContinue runs a continuation of a thread with no user message
// (decision 0312) and streams it as postAgentChat streams a turn: what
// Continue does on a turn that stopped, ran out of budget or failed. It takes
// no body. A thread a turn runs on answers 409 `conflict` with the reason
// `thread_busy`, and one whose last turn finished 409 with
// `nothing_to_continue`.
func (h *handler) postThreadContinue(w http.ResponseWriter, r *http.Request) {
	ds := DatasetFrom(r.Context())
	actor, id := ActorFrom(r.Context()), pathParam(r, "id")
	ok, err := h.streamAgentEvents(w, r, func(ctx context.Context, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error) {
		return ds.ContinueAgentTurn(ctx, actor, id, emit)
	})
	if !ok {
		writeSubstrateError(w, r, err)
	}
}

// postThreadStop stops the detached chat turn running on a thread and
// answers its settled AgentResult once the settle committed.
func (h *handler) postThreadStop(w http.ResponseWriter, r *http.Request) {
	ds := DatasetFrom(r.Context())
	res, err := ds.StopAgentTurn(r.Context(), ActorFrom(r.Context()), pathParam(r, "id"))
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// The body accepts only the version the owner saw. The task and the
// conversation determine the worker, its private scope and its revision.
func (h *handler) postWorkspaceClose(w http.ResponseWriter, r *http.Request) {
	if bad := unsupportedParam(r); bad != "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, bad)
		return
	}
	var req struct {
		IfVersion int64 `json:"ifVersion"`
	}
	if !readJSON(w, r, &req, jsonBody) {
		return
	}
	if req.IfVersion < 1 {
		writeError(w, http.StatusBadRequest, codeBadRequest, "ifVersion must be a positive task version")
		return
	}
	ctx := r.Context()
	if err := DatasetFrom(ctx).CloseAgentWorkspace(ctx, ActorFrom(ctx), pathParam(r, "id"), req.IfVersion); err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, substrate.WorkspaceCloseResult{Discarded: true})
}

// errStreamPanicked ends a stream whose producer panicked. It maps to no
// sentinel, so it answers 500 `internal` before the first event and an
// `internal error` event after it.
var errStreamPanicked = errors.New("internal error")

// streamAgentEvents runs start and writes each event it emits as one ndjson
// line. The status line waits for the first event: a refusal before it (a
// spend cap, a hidden agent, a running turn, nothing to attach to) comes
// back as (false, err) for the caller to answer with its own status, which a
// 200 sent up front would turn into an error event a client cannot
// classify. Once started, one writer interleaves the events with the idle
// heartbeat, a failure travels as an error event, and a server drain ends
// the stream (the turn itself runs on).
func (h *handler) streamAgentEvents(w http.ResponseWriter, r *http.Request,
	start func(ctx context.Context, emit func(substrate.AgentEvent)) (*substrate.AgentResult, error),
) (bool, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return false, errors.New("streaming unsupported")
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	events := make(chan substrate.AgentEvent)
	ended := make(chan error, 1)
	go func() {
		// This goroutine carries no request as far as chi's recoverer is
		// concerned: a panic here would kill the server, so it ends the
		// stream as an internal error instead.
		defer func() {
			if p := recover(); p != nil {
				slog.Error("agent stream panicked and was contained",
					append(requestLogAttrs(r), "panic", fmt.Sprint(p), "stack", string(debug.Stack()))...)
				ended <- errStreamPanicked
			}
		}()
		_, err := start(ctx, func(ev substrate.AgentEvent) {
			select {
			case events <- ev:
			case <-ctx.Done():
			}
		})
		ended <- err
	}()
	rc := http.NewResponseController(w)
	frame := func() { _ = rc.SetWriteDeadline(time.Now().Add(streamWriteDeadline)) }
	enc := json.NewEncoder(w)
	started := false
	// A drain before the first event waits for it: the refusal or the
	// stream it opens is still this request's answer.
	draining := h.draining
	ticker := time.NewTicker(agentHeartbeatInterval)
	defer ticker.Stop()
	// A revoke and a sign out everywhere move the changelog, so the stream
	// reads its token again whenever it moves, and ends with its token.
	var signals <-chan int64
	if ds := DatasetFrom(ctx); ds != nil {
		signals = ds.WatchSignal(ctx)
	}
	for {
		select {
		case _, open := <-signals:
			if !open {
				signals = nil
				continue
			}
			// Before the first event nothing is written yet, so a token that
			// no longer stands is an ordinary refusal, never a pending
			// request.
			if !started {
				if err := leaseFrom(ctx).alive(ctx, 0); err != nil {
					return false, err
				}
				continue
			}
			if leaseEnded(ctx, enc, flusher, frame, 0) {
				return true, nil
			}
		case ev := <-events:
			if !started {
				// The token is read before the first event goes out, as
				// before every later one: the first event of a token that
				// died while its turn was starting is never delivered.
				if err := leaseFrom(ctx).alive(ctx, 0); err != nil {
					return false, err
				}
				started, draining = true, h.draining
				setStreamHeaders(w)
				w.WriteHeader(http.StatusOK)
			} else if leaseEnded(ctx, enc, flusher, frame, leaseAgentEvery) {
				// The turn runs on; the token that watched it no longer stands.
				return true, nil
			}
			frame()
			if err := enc.Encode(ev); err != nil {
				return true, nil
			}
			flusher.Flush()
		case err := <-ended:
			// emit hands each event over before start returns, so every
			// event is written by now.
			if !started {
				if err == nil {
					return false, errors.New("the stream ended before its first event")
				}
				return false, err
			}
			if err != nil && r.Context().Err() == nil {
				// The 200 status line is already gone, so the failure
				// travels as its own error event: never a done with only
				// text, which a client cannot tell from a successful (if
				// empty) settle.
				frame()
				if enc.Encode(errorEvent(err)) == nil {
					flusher.Flush()
				}
			}
			return true, nil
		case <-ticker.C:
			if !started {
				if err := leaseFrom(ctx).alive(ctx, leaseAgentEvery); err != nil {
					return false, err
				}
				continue
			}
			if leaseEnded(ctx, enc, flusher, frame, leaseAgentEvery) {
				return true, nil
			}
			frame()
			if _, err := w.Write([]byte("{}\n")); err != nil {
				return true, nil
			}
			flusher.Flush()
		case <-draining:
			if started {
				flusher.Flush()
				return true, nil
			}
			draining = nil
		case <-r.Context().Done():
			return true, nil
		}
	}
}

// errorEvent is the event a stream that already sent its 200 ends with. Four
// different things end a stream this way, and the event tells them apart (a
// reader that fell behind the turn is not one of them: its stream ends with
// a lagged event, which the hub emits):
//
//   - The turn failed: `cause` is the cause its thread settled with, from
//     the closed set, with `retryAfter` where the provider named a wait and
//     `continues` where the turn's work goes on by itself. No other error
//     event carries a cause.
//   - The stream's token no longer stands: `code` is `auth` (leaseEnded).
//   - The person's roles changed: `code` is `unavailable`, and the client
//     attaches again.
//   - The server faulted while producing the stream: `code` is `internal`
//     and the words are masked.
//
// `error` keeps the server's words for the first: the reason the thread
// stores, which a client shows under details and nowhere else.
func errorEvent(err error) substrate.AgentEvent {
	_, p := problemFor(err)
	ev := substrate.AgentEvent{Kind: substrate.AgentEventError, Code: p.Code, Error: err.Error()}
	if p.Reason == substrate.ReasonQuota {
		ev.AllowanceLimit, ev.Error = p.AllowanceLimit, p.Message
	}
	var failure *substrate.AgentFailure
	if errors.As(err, &failure) {
		ev.Cause, ev.RetryAfter, ev.Continues = failure.Cause, failure.RetryAfter, failure.Continues
	}
	return ev
}

// leaseEnded ends an agent stream once its token no longer stands
// (tokenlease.go), with an error event whose code, `auth`, a client reads as
// the sign-in ending, or once its person's roles changed, `unavailable`,
// which a client opens again. The record is read at most every `every`.
func leaseEnded(ctx context.Context, enc *json.Encoder, flusher http.Flusher, frame func(), every time.Duration) bool {
	err := leaseFrom(ctx).alive(ctx, every)
	if err == nil {
		return false
	}
	frame()
	_, p := problemFor(err)
	if enc.Encode(substrate.AgentEvent{Kind: substrate.AgentEventError, Code: p.Code, Error: err.Error()}) == nil {
		flusher.Flush()
	}
	return true
}
