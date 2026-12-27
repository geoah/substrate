/** The agent chat transport: one ndjson AgentEvent per line (thread, delta,
 * tool lifecycle, done), the transcript read-back that pulls the newest
 * assistant reply off a settled thread's messages, and how a provider row
 * reads on the agents page. */

import { afterEach, describe, expect, it, vi } from "vitest"

import {
  attachThread,
  continueThread,
  lastAssistantReply,
  newMessageId,
  parseAgentEvent,
  policiesForAgent,
  providerEndpoint,
  providerHasKey,
  readAgentStream,
  stopThread,
  streamChat,
  TransportError,
  TurnFailedError,
} from "./agents"
import type { AgentEvent } from "./agents"
import { ApiError, type SubstrateRecord } from "./types"

/** An ndjson stream response the fake fetch hands back. */
function ndjson(lines: string[]): Response {
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      const enc = new TextEncoder()
      for (const l of lines) controller.enqueue(enc.encode(l + "\n"))
      controller.close()
    },
  })
  return new Response(body, {
    status: 200,
    headers: { "Content-Type": "application/x-ndjson" },
  })
}

/** Drives streamChat to completion, collecting what each callback saw. */
function runStream(lines: string[]) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => ndjson(lines))
  )
  const events: AgentEvent[] = []
  let error: string | undefined
  let done = false
  return new Promise<{ events: AgentEvent[]; error?: string; done: boolean }>(
    (resolve) => {
      streamChat({
        agent: "a",
        message: "hi",
        messageId: "m-1",
        onEvent: (e) => events.push(e),
        onError: (e) => {
          error = e.message
          resolve({ events, error, done })
        },
        onDone: () => {
          done = true
          resolve({ events, error, done })
        },
      })
    }
  )
}

describe("parseAgentEvent", () => {
  it("reads a thread event", () => {
    expect(parseAgentEvent('{"kind":"thread","thread":"t-1"}')).toEqual({
      kind: "thread",
      thread: "t-1",
    })
  })
  it("reads a delta event", () => {
    expect(parseAgentEvent('{"kind":"delta","text":"hi"}')).toEqual({
      kind: "delta",
      text: "hi",
    })
  })
  it("reads a tool lifecycle event with ok", () => {
    expect(
      parseAgentEvent('{"kind":"toolFinished","tool":"query","ok":true}')
    ).toEqual({
      kind: "toolFinished",
      tool: "query",
      ok: true,
    })
  })
  it("reads a done event carrying the result", () => {
    const ev = parseAgentEvent(
      '{"kind":"done","result":{"reply":"ok","thread":"t-1","status":"ok","effects":0,"turns":1,"toolCalls":0,"promptTokens":1,"completionTokens":1,"totalTokens":2,"costUSD":0}}'
    )
    expect(ev?.kind).toBe("done")
    expect(ev?.result?.status).toBe("ok")
  })
  it("reads allowance fields on a settled result and ignores non-string fields", () => {
    const result = {
      status: "error",
      cause: "allowance_spent",
      limitKind: "shared_tokens",
      retryAt: "2026-12-19T00:00:00Z",
    }
    expect(
      parseAgentEvent(JSON.stringify({ kind: "done", result }))?.result
    ).toEqual(result)
    expect(
      parseAgentEvent('{"kind":"error","limitKind":5,"retryAt":null}')
    ).toEqual({ kind: "error" })
    expect(
      parseAgentEvent('{"kind":"done","result":{"limitKind":{},"retryAt":5}}')
        ?.result
    ).toEqual({})
  })
  it("reads a compacted event with its counts", () => {
    expect(
      parseAgentEvent('{"kind":"compacted","tokensBefore":180000,"covered":42}')
    ).toEqual({ kind: "compacted", tokensBefore: 180000, covered: 42 })
  })
  it("drops a count that is not a number rather than passing it on", () => {
    expect(
      parseAgentEvent('{"kind":"compacted","tokensBefore":"lots","covered":3}')
    ).toEqual({ kind: "compacted", covered: 3 })
  })
  it("reads truncated and idle events", () => {
    expect(parseAgentEvent('{"kind":"truncated"}')).toEqual({
      kind: "truncated",
    })
    expect(
      parseAgentEvent('{"kind":"idle","thread":"t-1","status":"running"}')
    ).toEqual({ kind: "idle", thread: "t-1", status: "running" })
  })
  it("reads a numeric turn and drops one that is not a number", () => {
    expect(parseAgentEvent('{"kind":"delta","text":"a","turn":3}')).toEqual({
      kind: "delta",
      text: "a",
      turn: 3,
    })
    expect(parseAgentEvent('{"kind":"delta","text":"a","turn":"3"}')).toEqual({
      kind: "delta",
      text: "a",
    })
  })
  it("returns null on blank lines, heartbeats and garbage", () => {
    expect(parseAgentEvent("")).toBeNull()
    expect(parseAgentEvent("   ")).toBeNull()
    expect(parseAgentEvent("{}")).toBeNull() // no kind
    expect(parseAgentEvent("not json")).toBeNull()
  })
})

describe("streamChat post-200 failures", () => {
  afterEach(() => vi.unstubAllGlobals())

  it("keeps the limit kind and reset through the stream's error callback", async () => {
    const limit = {
      limitKind: "repository_spend",
      retryAt: "2026-12-19T00:00:00Z",
    }
    const error = {
      kind: "error",
      cause: "allowance_spent",
      error: "refused",
      ...limit,
    }
    const onError = vi.fn()
    const onDone = vi.fn()
    await readAgentStream(ndjson([JSON.stringify(error)]).body!, {
      onEvent: vi.fn(),
      onError,
      onDone,
    })
    expect(onError.mock.calls[0][0]).toBeInstanceOf(TurnFailedError)
    expect(onError.mock.calls[0][0]).toMatchObject({
      turnCause: error.cause,
      ...limit,
    })
    expect(onDone).not.toHaveBeenCalled()
  })

  it("says with the error whether the turn's work goes on by itself", async () => {
    for (const continues of [true, undefined]) {
      const onError = vi.fn()
      const error = { kind: "error", cause: "provider_overloaded", continues }
      await readAgentStream(ndjson([JSON.stringify(error)]).body!, {
        onEvent: vi.fn(),
        onError,
      })
      expect(onError.mock.calls[0][0]).toMatchObject({
        turnCause: error.cause,
        continues: continues === true,
      })
    }
  })

  it("routes an error event to onError and never settles onDone", async () => {
    const r = await runStream([
      '{"kind":"thread","thread":"t-1"}',
      '{"kind":"error","error":"loop blew up"}',
    ])
    expect(r.error).toBe("loop blew up")
    expect(r.done).toBe(false)
    // The error event is NOT forwarded as a normal event.
    expect(r.events.map((e) => e.kind)).toEqual(["thread"])
  })

  it("treats a done with text and no result as an error (older server)", async () => {
    const r = await runStream([
      '{"kind":"thread","thread":"t-1"}',
      '{"kind":"done","text":"the loop failed"}',
    ])
    expect(r.error).toBe("the loop failed")
    expect(r.done).toBe(false)
  })

  it("says a refusal during the run without the server's word for its kind", async () => {
    const r = await runStream([
      '{"kind":"thread","thread":"t-1"}',
      '{"kind":"error","error":"substrate: validation failed: the model is not set"}',
    ])
    expect(r.error).toBe("the model is not set")
  })

  it("forwards a compacted event mid-run as an ordinary event", async () => {
    const r = await runStream([
      '{"kind":"thread","thread":"t-1"}',
      '{"kind":"compacted","tokensBefore":900,"covered":6}',
      '{"kind":"delta","text":"hi"}',
      '{"kind":"done","result":{"reply":"hi","thread":"t-1","status":"ok","effects":0,"turns":2,"toolCalls":0,"promptTokens":1,"completionTokens":1,"totalTokens":2,"costUSD":0}}',
    ])
    expect(r.error).toBeUndefined()
    expect(r.done).toBe(true)
    expect(r.events.map((e) => e.kind)).toEqual([
      "thread",
      "compacted",
      "delta",
      "done",
    ])
    expect(r.events[1]).toMatchObject({ tokensBefore: 900, covered: 6 })
  })

  it("says a refusal before the run started in the server's words", async () => {
    const sentence =
      "spend cap reached: agent a spent 512 of its 500 cents in the last 24 hours (budgets.spendCentsPerDay)"
    const message = "substrate: operation not allowed here: " + sentence
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ error: { code: "guard", message } }), {
            status: 403,
            headers: { "Content-Type": "application/json" },
          })
      )
    )
    const error = await new Promise<string>((resolve) => {
      streamChat({
        agent: "a",
        message: "hi",
        messageId: "m-1",
        onEvent: () => {},
        onError: (e) => resolve(e.message),
        onDone: () => resolve("settled"),
      })
    })
    expect(error).toBe(sentence)
  })

  it("sends only the image digests and keeps them on the queued event", async () => {
    const images = ["blob-sha256-" + "23".repeat(32)]
    let posted: unknown
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_path: string, init: RequestInit) => {
        posted = JSON.parse(String(init.body))
        return ndjson([
          JSON.stringify({ kind: "messageQueued", id: "q", images }),
          '{"kind":"done","result":{"status":"ok"}}',
        ])
      })
    )
    const events: AgentEvent[] = []
    await new Promise<void>((resolve, reject) => {
      streamChat({
        agent: "a",
        message: "",
        messageId: "q",
        images,
        onEvent: (ev) => events.push(ev),
        onError: reject,
        onDone: resolve,
      })
    })
    expect(posted).toMatchObject({ message: "", messageId: "q", images })
    expect(events[0]).toEqual({ kind: "messageQueued", id: "q", images })
  })

  it("says delivery is unknown when the connection fails before an answer", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        throw new TypeError("Load failed")
      })
    )
    const error = await new Promise<string>((resolve) => {
      streamChat({
        agent: "a",
        message: "hi",
        messageId: "m-1",
        onEvent: () => {},
        onError: (e) => resolve(e.message),
        onDone: () => resolve("settled"),
      })
    })
    expect(error).toBe(
      "the connection failed before the server answered (Load failed)"
    )
  })

  it("reads a gateway's answer without the server's envelope as unknown delivery", async () => {
    for (const status of [502, 503, 504, 413]) {
      vi.stubGlobal(
        "fetch",
        vi.fn(
          async () =>
            new Response("<html>Gateway Timeout</html>", {
              status,
              headers: { "Content-Type": "text/html" },
            })
        )
      )
      const error = await new Promise<Error>((resolve) => {
        streamChat({
          agent: "a",
          message: "hi",
          messageId: "m-1",
          onEvent: () => {},
          onError: resolve,
          onDone: () => resolve(new Error("settled")),
        })
      })
      expect(error).toBeInstanceOf(TransportError)
      expect(error.message).toBe(
        `the request ended with HTTP ${status} and no answer from the server`
      )
    }
  })

  it("settles onDone on a clean run carrying a result", async () => {
    const r = await runStream([
      '{"kind":"thread","thread":"t-1"}',
      '{"kind":"delta","text":"hi"}',
      '{"kind":"done","result":{"reply":"hi","thread":"t-1","status":"ok","effects":0,"turns":1,"toolCalls":0,"promptTokens":1,"completionTokens":1,"totalTokens":2,"costUSD":0}}',
    ])
    expect(r.error).toBeUndefined()
    expect(r.done).toBe(true)
    expect(r.events.map((e) => e.kind)).toEqual(["thread", "delta", "done"])
  })
})

describe("attaching to and stopping a thread's turn", () => {
  afterEach(() => vi.unstubAllGlobals())

  it("attaches with a GET on the thread's events and reads the stream", async () => {
    const fetchMock = vi.fn(async () =>
      ndjson(['{"kind":"idle","thread":"t 1","status":"ok"}'])
    )
    vi.stubGlobal("fetch", fetchMock)
    const events: AgentEvent[] = []
    await new Promise<void>((resolve) => {
      attachThread({
        thread: "t 1",
        onEvent: (e) => events.push(e),
        onDone: resolve,
      })
    })
    expect(events).toEqual([{ kind: "idle", thread: "t 1", status: "ok" }])
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ]
    expect(url).toBe("/api/v1/substrate.reamde.dev/llm/thread/t%201/events")
    expect(init.method).toBe("GET")
    expect(init.body).toBeUndefined()
  })

  it("continues with a bodiless POST on the thread and reads the stream", async () => {
    const fetchMock = vi.fn(async () =>
      ndjson([
        '{"kind":"thread","thread":"t-1"}',
        '{"kind":"delta","text":"and the rest","turn":4}',
        '{"kind":"done","result":{"reply":"and the rest","thread":"t-1","status":"ok"}}',
      ])
    )
    vi.stubGlobal("fetch", fetchMock)
    const events: AgentEvent[] = []
    await new Promise<void>((resolve) => {
      continueThread({
        thread: "t-1",
        onEvent: (e) => events.push(e),
        onDone: resolve,
      })
    })
    expect(events.map((e) => e.kind)).toEqual(["thread", "delta", "done"])
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ]
    expect(url).toBe("/api/v1/substrate.reamde.dev/llm/thread/t-1/continue")
    expect(init.method).toBe("POST")
    // No message is sent, so none can be written.
    expect(init.body).toBeUndefined()
  })

  it("hands a refused continue its reason", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            JSON.stringify({
              error: {
                code: "conflict",
                reason: "nothing_to_continue",
                message: "the thread's last turn finished",
              },
            }),
            { status: 409, headers: { "Content-Type": "application/json" } }
          )
      )
    )
    const err = await new Promise<Error>((resolve) => {
      continueThread({ thread: "t-1", onEvent: () => {}, onError: resolve })
    })
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).reason).toBe("nothing_to_continue")
  })

  it("mints a message id that is a legal record id", () => {
    const a = newMessageId()
    expect(a).toMatch(/^[0-9a-f][0-9a-f-]{31,35}$/)
    expect(newMessageId()).not.toBe(a)
  })

  it("stops with a POST and resolves the settled result", async () => {
    const fetchMock = vi.fn(
      async () =>
        new Response(
          JSON.stringify({
            reply: "par",
            thread: "t-1",
            status: "stopped",
            reason: "stopped by console",
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        )
    )
    vi.stubGlobal("fetch", fetchMock)
    const res = await stopThread("t-1")
    expect(res.status).toBe("stopped")
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ]
    expect(url).toBe("/api/v1/substrate.reamde.dev/llm/thread/t-1/stop")
    expect(init.method).toBe("POST")
  })
})

describe("lastAssistantReply", () => {
  const msg = (role: string, content: string): SubstrateRecord => ({
    id: `${role}-${content}`,
    kind: "substrate.reamde.dev/core/message",
    properties: { role, content },
    labels: {},
    version: 1,
    createdAt: "2026-08-08T00:00:00Z",
    updatedAt: "2026-08-08T00:00:00Z",
  })

  it("returns the newest assistant content, ignoring tool + user rows", () => {
    const messages = [
      msg("user", "hello"),
      msg("assistant", "first"),
      msg("tool", "result"),
      msg("assistant", "final"),
    ]
    expect(lastAssistantReply(messages)).toBe("final")
  })
  it("returns undefined when no assistant turn has prose", () => {
    expect(lastAssistantReply([msg("user", "hello")])).toBeUndefined()
  })
})

describe("provider rows", () => {
  const provider = (properties: Record<string, unknown>): SubstrateRecord => ({
    id: "default",
    kind: "substrate.reamde.dev/llm/provider",
    properties,
    labels: {},
    version: 1,
    createdAt: "2026-08-08T00:00:00Z",
    updatedAt: "2026-08-08T00:00:00Z",
  })

  it("reads an empty openai baseURL as missing: there is no host gateway", () => {
    expect(
      providerEndpoint(provider({ name: "default", wire: "openai" }))
    ).toBe("missing baseURL")
  })
  it("reads an empty non-openai baseURL as that wire's own endpoint", () => {
    expect(providerEndpoint(provider({ wire: "anthropic", baseURL: "" }))).toBe(
      "default endpoint"
    )
  })
  it("reads an empty azure baseURL as missing, never as a default", () => {
    // An azure deployment has no host default — the loop refuses such a row.
    expect(providerEndpoint(provider({ wire: "azure", baseURL: "" }))).toBe(
      "missing baseURL"
    )
    expect(providerEndpoint(provider({ wire: "azure" }))).toBe(
      "missing baseURL"
    )
  })
  it("shows a declared baseURL verbatim", () => {
    const row = provider({ wire: "openai", baseURL: "https://example.com/v1" })
    expect(providerEndpoint(row)).toBe("https://example.com/v1")
  })

  it("reads a redacted apiKey as set, and an absent or empty one as not", () => {
    // The read surface redacts a secret, so only its presence is legible.
    expect(providerHasKey(provider({ apiKey: "<redacted>" }))).toBe(true)
    expect(providerHasKey(provider({ apiKey: "" }))).toBe(false)
    expect(providerHasKey(provider({}))).toBe(false)
  })
})

describe("policiesForAgent", () => {
  const policy = (id: string, properties: Record<string, unknown>) =>
    ({
      id,
      kind: "substrate.reamde.dev/core/recordpatchpolicy",
      properties,
      labels: {},
      version: 1,
      createdAt: "",
      updatedAt: "",
    }) as SubstrateRecord

  it("keeps the enabled policies that name the agent or no agent", () => {
    const got = policiesForAgent("ada.localhost/llm/substrate", [
      policy("mine", { selector: { agents: ["ada.localhost/llm/substrate"] } }),
      policy("everyone", { selector: { kinds: ["*"] } }),
      policy("other", { selector: { agents: ["ada.localhost/llm/other"] } }),
      policy("off", { disabled: true, selector: {} }),
    ])
    expect(got.map((p) => p.id)).toEqual(["mine", "everyone"])
  })
})
