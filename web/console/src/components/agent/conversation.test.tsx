// @vitest-environment jsdom
/** A new chat whose run fails before the server names its thread has nothing
 * to hand over to: there are no rows to read back. The composer is released,
 * the error is shown, and what was typed comes back so a retry is one press.
 * A question another page handed over to be asked is sent once, on open.
 * A running turn shows Stop, and a thread that is still running when it is
 * opened is attached to, without the events its stored rows already hold.
 * A send is never dropped: one made before the previous turn hands over is
 * held, shown and sent once it can, a re-read that never lands releases the
 * composer after RELOAD_WAIT_MS, and a refusal puts the message back. A send
 * goes under an id of its own and an unanswered one is sent again under it;
 * Continue and Try again continue the thread and send no message. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"
import { useState, type ReactNode } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  INITIAL_VOICE_SNAPSHOT,
  type VoiceClientOptions,
} from "@substrate/client"

vi.mock("@tanstack/react-router", () => ({
  Link: ({ to, children }: { to?: string; children: ReactNode }) => (
    <a data-to={to}>{children}</a>
  ),
}))

const voiceStarts: VoiceClientOptions[] = []
/** Connects the next calls instead of refusing them; each waits for it. */
let voiceConnects: Promise<void> | undefined
vi.mock("@substrate/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@substrate/client")>()
  return {
    ...actual,
    VoiceClient: class {
      private options: VoiceClientOptions
      constructor(options: VoiceClientOptions) {
        this.options = options
        voiceStarts.push(options)
      }
      async start() {
        if (voiceConnects) {
          const snapshot = {
            ...actual.INITIAL_VOICE_SNAPSHOT,
            muted: this.options.muted ?? false,
          }
          this.options.onStateChange({ ...snapshot, phase: "connecting" })
          await voiceConnects
          const ready = {
            ...snapshot,
            phase: "listening" as const,
            sessionId: "voice-1",
            threadId: this.options.threadId ?? "t-minted",
          }
          this.options.onStateChange(ready)
          this.options.onStateChange({ ...ready, phase: "speaking" })
          return
        }
        this.options.onStateChange({
          ...actual.INITIAL_VOICE_SNAPSHOT,
          phase: "error",
          error: "raw voice error",
          errorReason: "quota",
          limitKind: "paused",
          provider: "gemini",
        })
      }
      async stop() {}
      getSnapshot() {
        return actual.INITIAL_VOICE_SNAPSHOT
      }
    },
  }
})

type ChatOpts = {
  agent: string
  thread?: string
  message: string
  messageId?: string
  effort?: ChatRequest["effort"]
  autonomy?: ChatRequest["autonomy"]
  model?: string
  reasoningEffort?: string
  environment?: string
  accounts?: string[]
  handoffFrom?: string
  onEvent: (event: AgentEvent) => void
  onError?: (error: Error) => void
  onDone?: () => void
}
const calls: ChatOpts[] = []
type ThreadOpts = Omit<ChatOpts, "agent" | "message" | "messageId"> & {
  thread: string
}
const attaches: ThreadOpts[] = []
const continues: ThreadOpts[] = []
const stops: string[] = []
let stopAnswer: () => Promise<unknown> = () => new Promise(() => {})

/** A streamed piece is drawn in the next frame: here that is at once.
 * conversation-renders.test.tsx holds what waits for one. */
function framed<T extends { onEvent: (event: AgentEvent) => void }>(
  opts: T
): T {
  return {
    ...opts,
    onEvent: (event) => {
      const frames = vi
        .spyOn(window, "requestAnimationFrame")
        .mockImplementation((run) => {
          run(0)
          return 0
        })
      try {
        opts.onEvent(event)
      } finally {
        frames.mockRestore()
      }
    },
  }
}

vi.mock("@/lib/api/agents", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api/agents")>()
  return {
    ...actual,
    streamChat: (opts: ChatOpts) => {
      calls.push(framed(opts))
      return { stop() {} }
    },
    attachThread: (opts: ThreadOpts) => {
      attaches.push(framed(opts))
      return { stop() {} }
    },
    continueThread: (opts: ThreadOpts) => {
      continues.push(framed(opts))
      return { stop() {} }
    },
    stopThread: (thread: string) => {
      stops.push(thread)
      return stopAnswer()
    },
  }
})

// The revision of the `agents` feature the server under test says it has.
let agentsRevision = 5
vi.mock("@/lib/api/discovery", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api/discovery")>()
  const doc = () => ({
    features: [
      { name: "agents", revision: agentsRevision },
      { name: "voice", revision: 1 },
    ],
  })
  return {
    ...actual,
    discoveryQueryOptions: {
      queryKey: ["discovery", "server"],
      queryFn: () => Promise.resolve(doc()),
      initialData: doc,
    },
  }
})

import {
  agentRunsQueryOptions,
  conversationsQueryOptions,
  lastChatQueryOptions,
  threadMessagesQueryOptions,
  type AgentEvent,
  type ChatRequest,
} from "@/lib/api/agents"
import { createDraft } from "@/lib/draft"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import { envelopeError } from "@/lib/api/http"
import { TransportError, TurnFailedError } from "@/lib/api/agents"
import {
  ID_TAKEN_REFUSAL,
  RESEND_DELAYS_MS,
  resetUnsent,
} from "@/lib/unsent-messages"
import { Conversation as Chat, RELOAD_WAIT_MS } from "./conversation"

/** The address can name a change to review, so a chat stands in one. */
function Conversation(props: Parameters<typeof Chat>[0]) {
  return (
    <NuqsTestingAdapter hasMemory>
      <Chat {...props} />
    </NuqsTestingAdapter>
  )
}

// The waits before an unanswered send goes again, shortened for the tests.
const RESEND_WAITS = [...RESEND_DELAYS_MS]
beforeEach(() => {
  RESEND_DELAYS_MS.splice(0, RESEND_DELAYS_MS.length, 20, 20, 20)
})

afterEach(() => {
  RESEND_DELAYS_MS.splice(0, RESEND_DELAYS_MS.length, ...RESEND_WAITS)
  cleanup()
  calls.length = 0
  attaches.length = 0
  continues.length = 0
  agentsRevision = 5
  stops.length = 0
  voiceStarts.length = 0
  voiceConnects = undefined
  stopAnswer = () => new Promise(() => {})
  vi.unstubAllGlobals()
  vi.useRealTimers()
  resetUnsent()
})

function Harness({
  initialThread = "",
  initialDraft = "",
  autoSend = false,
  onAutoSent,
  threadRecord,
  agent,
  keylessProvider,
  context,
  startEnvironment,
}: {
  initialThread?: string
  initialDraft?: string
  autoSend?: boolean
  onAutoSent?: () => void
  threadRecord?: SubstrateRecord
  agent?: SubstrateRecord
  keylessProvider?: string
  context?: string[]
  startEnvironment?: string
}) {
  const [draft] = useState(() => createDraft(initialDraft))
  const [thread, setThread] = useState(initialThread)
  return (
    <Conversation
      agentId="helper"
      agent={agent}
      thread={thread}
      title="New chat"
      onThread={setThread}
      draft={draft}
      autoSend={autoSend}
      onAutoSent={onAutoSent}
      threadRecord={threadRecord}
      keylessProvider={keylessProvider}
      context={context}
      startEnvironment={startEnvironment}
    />
  )
}

function mount(
  initialThread?: string,
  extra: Omit<Parameters<typeof Harness>[0], "initialThread"> = {}
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <Harness initialThread={initialThread} {...extra} />
    </QueryClientProvider>
  )
}

describe("Conversation", () => {
  it("keeps desktop stop by the composer, scoped to this chat and the version read", async () => {
    agentsRevision = 10
    const desktop = {
      id: "start-id",
      kind: "substrate.reamde.dev/llm/approval",
      version: 6,
      properties: {
        state: "done",
        requestedIn: { ref: "substrate.reamde.dev/llm/thread/child" },
        desktopExpiresAt: new Date(Date.now() + 120_000).toISOString(),
        arguments: { app: "calculator" },
        mcp: {
          server: { ref: "substrate.reamde.dev/llm/mcpserver/worker" },
          sandbox: true,
          tool: "desktop_start",
        },
      },
    }
    let desktopStop: string | undefined
    const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
      const url = decodeURIComponent(String(input))
      if (url.includes("/changes")) return new Promise(() => {})
      if (init?.method === "PATCH") {
        desktopStop = "requested"
        return Response.json({
          ...desktop,
          version: 7,
          properties: { ...desktop.properties, desktopStop },
        })
      }
      if (!url.includes("desktopExpiresAt"))
        return Response.json({ records: [] })
      if (!url.includes("after=next"))
        return Response.json({
          records: [
            {
              ...desktop,
              id: "stopped",
              properties: { ...desktop.properties, desktopStop: "stopped" },
            },
          ],
          cursor: "next",
        })
      return Response.json({
        records: [
          { ...desktop, properties: { ...desktop.properties, desktopStop } },
          {
            ...desktop,
            id: "expired",
            properties: {
              ...desktop.properties,
              desktopExpiresAt: "1999-01-01T00:00:00Z",
            },
          },
          {
            ...desktop,
            id: "wrong-tool",
            properties: {
              ...desktop.properties,
              mcp: { ...desktop.properties.mcp, tool: "desktop_action" },
            },
          },
        ],
      })
    })
    vi.stubGlobal("fetch", fetchMock)
    mount("t-1")
    const button = await screen.findByRole("button", { name: "Stop desktop" })
    expect(button.closest("footer")).toBeTruthy()
    expect(screen.getByText("calculator desktop")).toBeTruthy()
    const [url] = fetchMock.mock.calls.find(([input]) =>
      decodeURIComponent(String(input)).includes("desktopExpiresAt")
    )!
    const filter = new URL(String(url), "http://localhost").searchParams.get(
      "filter"
    )
    expect(JSON.parse(filter!)).toMatchObject({
      referencing: {
        ref: "substrate.reamde.dev/llm/thread/t-1",
        property: "thread",
      },
      properties: { desktopExpiresAt: { gt: expect.any(String) } },
    })
    fireEvent.click(button)
    await waitFor(() => {
      const patch = fetchMock.mock.calls.find(
        ([, init]) => init?.method === "PATCH"
      )!
      expect(String(patch[0])).toContain("/llm/approval/start-id")
      expect(JSON.parse(String(patch[1]?.body))).toEqual({
        properties: { desktopStop: "requested" },
        ifVersion: 6,
      })
    })
    expect(
      (
        await screen.findByRole("button", { name: "Stopping desktop…" })
      ).hasAttribute("disabled")
    ).toBe(true)
  })

  it("allows retry after a failed stop and hides it when the session expires", async () => {
    agentsRevision = 10
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const expiresAt = Date.now() + 20_000
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input) => {
        const url = decodeURIComponent(String(input))
        if (url.includes("/changes")) return new Promise(() => {})
        if (!url.includes("desktopExpiresAt"))
          return Response.json({ records: [] })
        return Response.json({
          records: [
            {
              id: "retry",
              version: 4,
              properties: {
                state: "done",
                mcp: {
                  server: { ref: "substrate.reamde.dev/llm/mcpserver/worker" },
                  sandbox: true,
                  tool: "desktop_start",
                },
                desktopExpiresAt: new Date(expiresAt).toISOString(),
                desktopStop: "failed",
                arguments: { app: "editor" },
              },
            },
          ],
        })
      })
    )
    mount("t-1")
    const button = await screen.findByRole("button", { name: "Stop desktop" })
    expect(button.hasAttribute("disabled")).toBe(false)
    expect(screen.getByRole("alert").textContent).toContain("Try again")
    act(() => {
      vi.advanceTimersByTime(21_000)
    })
    expect(screen.queryByRole("button", { name: "Stop desktop" })).toBeNull()
  })

  it.each([
    ["plan", "Plan only"],
    ["unrecognized", "Default"],
  ])("shows the saved tool review for %s", (autonomy, label) => {
    agentsRevision = 16
    stubRows([])
    mount("t-1", {
      threadRecord: {
        ...runningThread("t-1"),
        properties: { status: "ok", autonomy },
      },
    })
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    expect(
      screen.getByRole("button", {
        name: `Tool review for this chat, ${label}`,
      })
    ).toBeTruthy()
  })

  it("asks the engine to plan without executing", async () => {
    agentsRevision = 16
    stubRows([])
    mount()
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(
      screen.getByRole("button", { name: /Tool review for this chat, Default/ })
    )
    fireEvent.click(
      await screen.findByRole("menuitemradio", { name: /^Plan only/ })
    )
    type("Plan a migration")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls[0].autonomy).toBe("plan")
  })

  it("sends review independently of effort and never changes a running turn", async () => {
    agentsRevision = 11
    stubRows([])
    mount()
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(
      screen.getByRole("button", { name: /Tool review for this chat, Default/ })
    )
    fireEvent.click(
      await screen.findByRole("menuitemradio", { name: /^Ask before writes/ })
    )
    type("Scale this recipe")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls[0].autonomy).toBe("read")
    expect(calls[0].effort).toBeUndefined()
    act(() => calls[0].onEvent({ kind: "thread", thread: "t-1" }))
    expect(
      screen.queryByRole("button", { name: /Tool review for this chat/ })
    ).toBeNull()
    type("For six")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls[1].autonomy).toBeUndefined()
  })

  it("leaves effort out on servers that predate it", () => {
    agentsRevision = 8
    mount()
    expect(
      screen.queryByRole("button", { name: /effort for this message/ })
    ).toBeNull()
    type("Hello")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls[0].effort).toBeUndefined()
  })

  it("keeps effort on a refused draft and omits it on messages joining a run", async () => {
    agentsRevision = 9
    stubRows([])
    mount()
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(screen.getByRole("button", { name: /Default effort/ }))
    fireEvent.click(await screen.findByRole("menuitemradio", { name: /^Low/ }))
    type("Find my notes")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => calls[0].onError?.(new ApiError("conflict", "busy", 409)))
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    expect(screen.getByRole("button", { name: /Low effort/ })).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls[1].effort).toBe("low")
    act(() => calls[1].onEvent({ kind: "thread", thread: "t-1" }))
    expect(
      screen.queryByRole("button", { name: /effort for this message/ })
    ).toBeNull()
    type("From last week")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls[2].effort).toBeUndefined()
  })

  it("puts a new chat in the chat lists as soon as its run names the thread", () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const empty = { records: [], head: 0, generation: "g" }
    const lists = [
      conversationsQueryOptions().queryKey,
      lastChatQueryOptions().queryKey,
      agentRunsQueryOptions("helper").queryKey,
    ]
    const transcript = threadMessagesQueryOptions("t-0").queryKey
    for (const key of [...lists, transcript]) client.setQueryData(key, empty)
    render(
      <QueryClientProvider client={client}>
        <Harness />
      </QueryClientProvider>
    )
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "can you make a new kind?" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    for (const key of lists)
      expect(client.getQueryState(key)?.isInvalidated).toBe(false)

    act(() => calls[0].onEvent({ kind: "thread", thread: "t-1" }))

    // Mid-run, before any settle: the lists re-read and find the thread
    // running, and no transcript is touched while the stream shows it.
    for (const key of lists)
      expect(client.getQueryState(key)?.isInvalidated).toBe(true)
    expect(client.getQueryState(transcript)?.isInvalidated).toBe(false)
  })

  it("releases the composer and keeps the message when a new chat fails before its thread", () => {
    mount()
    const box = screen.getByRole("textbox")
    fireEvent.change(box, { target: { value: "hello there" } })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls).toHaveLength(1)

    act(() =>
      calls[0].onError?.(new ApiError("guard", "dispatch refused", 403))
    )

    expect(screen.getByText(/dispatch refused/)).toBeTruthy()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "hello there"
    )
    const send = screen.getByRole("button", { name: "Send" })
    expect((send as HTMLButtonElement).disabled).toBe(false)
    // The optimistic bubble is not left behind as if it had been sent: the
    // only copy outside the composer is the notice's.
    expect(
      screen
        .queryAllByText("hello there", { ignore: "textarea" })
        .filter((el) => !el.closest("[role=alert]"))
    ).toHaveLength(0)

    fireEvent.click(send)
    expect(calls).toHaveLength(2)
    expect(calls[1].message).toBe("hello there")
  })

  it("explains a quota refusal before the thread starts and preserves the draft for retry", () => {
    mount("", { initialDraft: "keep this question" })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() =>
      calls[0].onError?.(
        envelopeError(403, {
          error: {
            code: "guard",
            reason: "quota",
            message: "raw refusal",
            limitKind: "shared_spend",
            retryAt: "2099-12-19T00:00:00Z",
          },
        })
      )
    )
    const note = screen.getByRole("alert")
    expect(note.textContent).toMatch(/shared daily spending limit.*resets on/)
    expect(note.textContent).not.toContain("raw refusal")
    expect(screen.getByText("Add your own key")).toBeTruthy()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "keep this question"
    )
    expect(
      screen.getByRole("button", { name: "Copy your message" })
    ).toBeTruthy()
    expect(calls).toHaveLength(1)
  })

  const until = "2099-12-19T00:00:00Z"
  it.each([
    [
      "agent_cap",
      until,
      /Helper has reached its daily spend cap\.It can run again from .* on Dec 19, or/,
      "/agents/$id",
    ],
    [
      "repository_cap",
      until,
      /Your agents have reached the daily spend cap\.They can run again from .* on Dec 19, or/,
      "/settings",
    ],
    [
      "cap_unreadable",
      undefined,
      /The daily spend cap can’t be read\.Your agents can run again once you correct it/,
      "/settings",
    ],
  ])(
    "says when a message refused at %s can be sent, and where the cap is",
    (limitKind, retryAt, words, page) => {
      mount("", { initialDraft: "keep this question" })
      fireEvent.click(screen.getByRole("button", { name: "Send" }))
      act(() =>
        calls[0].onError?.(
          envelopeError(403, {
            error: {
              code: "guard",
              reason: "spend_cap",
              message: "raw refusal",
              limitKind,
              retryAt,
            },
          })
        )
      )
      const note = screen.getByRole("alert")
      expect(note.textContent).toMatch(words)
      expect(note.textContent).not.toMatch(/raw refusal|your own key/)
      expect(screen.getByText("Change the cap").dataset.to).toBe(page)
      expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
        "keep this question"
      )
    }
  )

  /** An agent with voice, on a server that offers it two providers. */
  function stubVoice(records: ReturnType<typeof message>[] = []) {
    const openai = {
      id: "openai",
      label: "OpenAI",
      wire: "openailive",
      models: ["gpt-live-1.2"],
      source: "owner",
      ready: true,
    }
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        Response.json({
          agents: [
            {
              agent: "helper",
              provider: "gemini",
              model: "gemini-4-live",
              ready: true,
            },
          ],
          providers: [openai],
          records,
        })
      )
    )
    return { ...runningThread("helper"), properties: { voice: {} } }
  }
  const voiceStart = async () => {
    const start = await screen.findByRole("button", {
      name: "Start talking",
    })
    await waitFor(() =>
      expect((start as HTMLButtonElement).disabled).toBe(false)
    )
    return start
  }

  it("changes to voice without starting, then starts a new chat on the chosen model", async () => {
    mount("", { agent: stubVoice() })
    fireEvent.click(screen.getByRole("button", { name: "Voice" }))
    const start = await voiceStart()
    expect(voiceStarts).toHaveLength(0)
    fireEvent.click(
      screen.getByRole("button", { name: /Voice model .*gemini-4-live/ })
    )
    fireEvent.click(await screen.findByText("gpt-live-1.2"))
    await screen.findByRole("button", { name: /Voice model .*gpt-live-1.2/ })
    expect(voiceStarts).toHaveLength(0)
    fireEvent.click(start)
    await waitFor(() => expect(voiceStarts).toHaveLength(1))
    expect(voiceStarts[0]).toMatchObject({
      newThread: true,
      threadId: undefined,
      provider: "openai",
      model: "gpt-live-1.2",
    })
  })

  it("sends a message about a record in Chat, which a call cannot take", async () => {
    const agent = stubVoice()
    mount("", {
      agent,
      initialDraft: "Summarize this",
      context: ["samples.substrate.reamde.dev/tasks/task/t1"],
    })
    await screen.findByTitle(/Voice cannot take what goes with this/)
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Voice" }).disabled
    ).toBe(true)
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls).toHaveLength(1)
    expect(voiceStarts).toHaveLength(0)
  })

  it("says what runs during a call by the server's line", async () => {
    voiceConnects = Promise.resolve()
    mount("", { agent: stubVoice() })
    fireEvent.click(screen.getByRole("button", { name: "Voice" }))
    fireEvent.click(await voiceStart())
    await screen.findByText("Helper is speaking")
    act(() =>
      voiceStarts[0].onStateChange({
        ...INITIAL_VOICE_SNAPSHOT,
        phase: "speaking",
        threadId: "t-minted",
        work: [
          {
            callId: "v1",
            toolCallId: "c1",
            tool: "fetch",
            line: {
              icon: "web",
              action: "Read example.org",
              doing: "Reading example.org",
              done: "Read example.org",
            },
          },
          { callId: "v2", toolCallId: "c2", tool: "query" },
        ],
      })
    )
    expect(screen.getByText("Reading example.org")).toBeTruthy()
    expect(screen.getByText("Searching your records")).toBeTruthy()
  })

  it("shows a call's words in the order they were said, and ends it with Chat", async () => {
    voiceConnects = Promise.resolve()
    mount("", { agent: stubVoice(), initialDraft: "still here" })
    fireEvent.click(screen.getByRole("button", { name: "Voice" }))
    fireEvent.click(await voiceStart())
    await screen.findByText("Helper is speaking")
    expect(screen.queryByRole("textbox")).toBeNull()
    const line = (id: string, role: "user" | "assistant", text: string) => ({
      id,
      role,
      text,
      final: id === "u1",
    })
    const words = ["Lunch?", "At one.", "Make it"]
    act(() =>
      voiceStarts[0].onStateChange({
        ...INITIAL_VOICE_SNAPSHOT,
        phase: "speaking",
        threadId: "t-minted",
        transcript: [
          line("u1", "user", words[0]),
          line("a1", "assistant", words[1]),
          line("u2", "user", words[2]),
        ],
      })
    )
    const places = words.map((text) => screen.getByText(text))
    for (const [i, el] of places.slice(1).entries())
      expect(
        places[i].compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING
      ).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Chat" }))
    const box = await screen.findByRole<HTMLTextAreaElement>("textbox")
    expect(box.value).toBe("still here")
    expect(screen.queryByText("Voice call")).toBeNull()
  })

  it("keeps a question on the page when its answer repeats an earlier one", async () => {
    voiceConnects = Promise.resolve()
    const agent = stubVoice([
      message("m1", 0, "user", "Is the light on?"),
      message("m2", 1, "assistant", "Yes."),
    ])
    const thread = runningThread("t-voice")
    thread.properties = { status: "ok" }
    mount(thread.id, { agent, threadRecord: thread })
    await screen.findByText("Yes.")
    fireEvent.click(screen.getByRole("button", { name: "Voice" }))
    fireEvent.click(await voiceStart())
    await screen.findByText("Helper is speaking")
    const line = (role: "user" | "assistant", text: string, id?: string) => ({
      id: `${role}-${text}-${id}`,
      role,
      text,
      final: id !== undefined,
      messageId: id,
    })
    act(() =>
      voiceStarts[0].onStateChange({
        ...INITIAL_VOICE_SNAPSHOT,
        phase: "speaking",
        threadId: thread.id,
        transcript: [
          line("user", "Is the light on?", "m1"),
          line("assistant", "Yes.", "m2"),
          line("user", "And the heating?", "m3"),
          line("assistant", "Yes."),
        ],
      })
    )
    screen.getByText("And the heating?")
    expect(screen.getAllByText("Is the light on?")).toHaveLength(1)
    expect(screen.getAllByText("Yes.")).toHaveLength(2)
  })

  it("goes on in the open chat, with the model it last spoke with", async () => {
    stubRows([])
    const agent = stubVoice()
    const thread = {
      ...runningThread("t-voice"),
      properties: { liveProvider: "openai", liveModel: "gpt-live-1.2" },
    }
    mount(thread.id, { agent, threadRecord: thread })
    fireEvent.click(screen.getByRole("button", { name: "Voice" }))
    fireEvent.click(await voiceStart())
    await waitFor(() => expect(voiceStarts).toHaveLength(1))
    expect(voiceStarts[0]).toMatchObject({
      newThread: false,
      threadId: "t-voice",
      provider: "openai",
      model: "gpt-live-1.2",
    })
  })

  it("uses the voice provider for a paused live session and leaves typed text alone", async () => {
    mount("", { agent: stubVoice(), initialDraft: "still typing" })
    fireEvent.click(screen.getByRole("button", { name: "Voice" }))
    fireEvent.click(await voiceStart())
    const note = await screen.findByRole("alert")
    expect(note.textContent).toContain("paused use of the shared keys")
    expect(note.textContent).toContain("Add your Gemini key")
    expect(note.textContent).not.toMatch(/midnight|raw voice error|reset/)
    fireEvent.click(screen.getByRole("button", { name: "Chat" }))
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "still typing"
    )
  })

  it("offers the same retry for a busy shared service on the live stream and a reopened thread", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const running = runningThread("t-busy")
    const { unmount } = mount(running.id, { threadRecord: running })
    await waitFor(() => expect(attaches).toHaveLength(1))
    const limit = { limitKind: "concurrent" }
    act(() =>
      attaches[0].onError?.(
        new TurnFailedError("raw message", "allowance_spent", undefined, limit)
      )
    )
    await waitFor(() => expect(attaches).toHaveLength(2))
    act(() => {
      attaches[1].onEvent({ kind: "idle", thread: running.id, status: "error" })
      attaches[1].onDone?.()
    })
    expect(await screen.findByText("Try again shortly.")).toBeTruthy()
    expect(screen.queryByText(/raw message|midnight/)).toBeNull()
    unmount()
    mount(running.id, {
      threadRecord: {
        ...running,
        properties: {
          status: "error",
          cause: "allowance_spent",
          provider: "anthropic",
          ...limit,
        },
      },
    })
    expect(await screen.findByText("Try again shortly.")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    expect(continues.map((c) => c.thread)).toEqual([running.id])
    expect(calls).toHaveLength(0)
  })

  it("says the finished run's messages did not reload, releases the composer, and retries", async () => {
    let fail = false
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        fail
          ? new Response(JSON.stringify({ error: { message: "db down" } }), {
              status: 500,
            })
          : new Response(JSON.stringify({ records: [] }), { status: 200 })
      )
    )
    mount("t-1")
    await act(() => new Promise((r) => setTimeout(r, 0)))

    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "hello" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    fail = true
    act(() => {
      calls[0].onEvent({ kind: "thread", thread: "t-1" })
      calls[0].onEvent({
        kind: "done",
        result: {
          reply: "hi",
          thread: "t-1",
          status: "ok",
          effects: 0,
          turns: 1,
          toolCalls: 0,
          promptTokens: 1,
          completionTokens: 1,
          totalTokens: 2,
          costUSD: 0,
        },
      })
      calls[0].onDone?.()
    })

    const note = await screen.findByRole("alert")
    expect(note.textContent).toContain("db down")
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "again" },
    })
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
    ).toBe(false)

    fail = false
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
  })

  it("reads a live tool call by the callable its event carries", () => {
    mount()
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "any cups?" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    // `lookup` is the agent's alias; only the callable says it is the query
    // host function.
    act(() =>
      calls[0].onEvent({
        kind: "toolStarted",
        id: "c1",
        tool: "lookup",
        callable:
          "substrate.reamde.dev/core/function/substrate.reamde.dev/core/query",
        args: '{"q":"cups"}',
      })
    )
    expect(screen.getByText("Searching your records for “cups”")).toBeTruthy()
    // One that carries the server's line reads as the server wrote it.
    const line = {
      icon: "web",
      action: "Read example.org",
      doing: "Reading example.org",
      done: "Read example.org",
    }
    const page = { id: "c2", tool: "fetch", args: "{}", line }
    act(() => calls[0].onEvent({ kind: "toolStarted", ...page }))
    expect(screen.getByText("Reading example.org")).toBeTruthy()
    act(() =>
      calls[0].onEvent({
        kind: "toolFinished",
        ...page,
        ok: true,
        output: "{}",
      })
    )
    expect(screen.getByText("Read example.org")).toBeTruthy()
  })

  it("sends a handed-over question once, on open", () => {
    const sent = vi.fn()
    const view = mount(undefined, {
      initialDraft: "Keep my recipes",
      autoSend: true,
      onAutoSent: sent,
    })
    expect(calls).toHaveLength(1)
    expect(calls[0].message).toBe("Keep my recipes")
    expect(sent).toHaveBeenCalledTimes(1)
    view.rerender(
      <QueryClientProvider client={new QueryClient()}>
        <Harness initialDraft="Keep my recipes" autoSend onAutoSent={sent} />
      </QueryClientProvider>
    )
    expect(calls).toHaveLength(1)
  })

  it("shows Stop while a turn streams and stops it on the server", () => {
    mount()
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "go" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => calls[0].onEvent({ kind: "thread", thread: "t-9" }))
    const buttons = screen.getAllByRole("button", { name: /Stop/ })
    // The one Stop, which took the send button's place.
    expect(buttons).toHaveLength(1)
    expect(screen.queryByRole("button", { name: "Send" })).toBeNull()
    fireEvent.click(buttons[0])
    expect(stops).toEqual(["t-9"])
    expect(screen.getAllByRole("button", { name: /Stopping/ })).toHaveLength(1)
  })

  it("attaches to a thread that is still running and skips what its rows hold", async () => {
    const row = (id: string, turn: number, role: string, content: string) => ({
      id,
      kind: "substrate.reamde.dev/llm/message",
      properties: { turn, role, content },
      labels: {},
      version: 1,
      createdAt: "2026-10-17T10:00:00Z",
      updatedAt: "2026-10-17T10:00:00Z",
    })
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            JSON.stringify({
              records: [
                row("m1", 1, "assistant", "stored half"),
                row("m0", 0, "user", "question"),
              ],
            }),
            { status: 200 }
          )
      )
    )
    const running = {
      id: "t-1",
      kind: "substrate.reamde.dev/llm/thread",
      properties: { status: "running" },
      labels: {},
      version: 1,
      createdAt: "2026-10-17T10:00:00Z",
      updatedAt: "2026-10-17T10:00:00Z",
    } as unknown as SubstrateRecord
    mount("t-1", { threadRecord: running })
    await waitFor(() => expect(attaches).toHaveLength(1))
    expect(attaches[0].thread).toBe("t-1")
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-1" })
      attaches[0].onEvent({ kind: "delta", text: "replayed", turn: 1 })
      attaches[0].onEvent({ kind: "delta", text: "fresh words", turn: 2 })
    })
    expect(screen.getByText("stored half")).toBeTruthy()
    expect(screen.getByText("fresh words")).toBeTruthy()
    expect(screen.queryByText(/replayed/)).toBeNull()
    expect(
      screen.getAllByRole("button", { name: /Stop/ }).length
    ).toBeGreaterThan(0)
  })

  it("says a turn no client can stream is working in the background", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ records: [] }), { status: 200 })
      )
    )
    const running = {
      id: "t-2",
      kind: "substrate.reamde.dev/llm/thread",
      properties: { status: "running" },
      labels: {},
      version: 1,
      createdAt: "2026-10-17T10:00:00Z",
      updatedAt: "2026-10-17T10:00:00Z",
    } as unknown as SubstrateRecord
    mount("t-2", { threadRecord: running })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "idle", thread: "t-2", status: "running" })
      attaches[0].onDone?.()
    })
    expect(screen.getByRole("status").textContent).toContain(
      "working on this chat in the background"
    )
    expect(screen.queryByRole("button", { name: /Stop/ })).toBeNull()
  })

  it("keeps a streaming reply whose turn a resolution written meanwhile passed", async () => {
    stubRows([
      message("m2", 2, "system", "a decision"),
      message("m0", 0, "user", "question"),
    ])
    mount("t-3", { threadRecord: runningThread("t-3") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-3" })
      attaches[0].onEvent({ kind: "delta", text: "the live reply", turn: 1 })
    })
    expect(screen.getByText("the live reply")).toBeTruthy()
  })

  it("attaches again when a stream ends without done", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-4", { threadRecord: runningThread("t-4") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-4" })
      attaches[0].onDone?.()
    })
    await waitFor(() => expect(attaches).toHaveLength(2), { timeout: 3000 })
    expect(attaches[1].thread).toBe("t-4")
    // A dropped connection is not shown as the turn's failure.
    act(() => attaches[1].onError?.(new Error("network down")))
    expect(screen.queryByText(/network down/)).toBeNull()
  })

  it("says nothing when a stop loses the race to the turn's own end", async () => {
    stopAnswer = () =>
      Promise.reject(new ApiError("conflict", "no running chat turn", 409))
    mount()
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "go" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => calls[0].onEvent({ kind: "thread", thread: "t-5" }))
    fireEvent.click(screen.getAllByRole("button", { name: /Stop/ })[0])
    await act(() => new Promise((r) => setTimeout(r, 0)))
    expect(stops).toEqual(["t-5"])
    expect(screen.queryByText(/no running chat turn/)).toBeNull()
  })

  it("stops attaching when the thread is gone, and says so", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-6", { threadRecord: runningThread("t-6") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() =>
      attaches[0].onError?.(
        new ApiError("not_found", "substrate: not found: thread t-6", 404)
      )
    )
    expect(screen.getByText(/thread t-6/)).toBeTruthy()
    await act(() => new Promise((r) => setTimeout(r, 1200)))
    expect(attaches).toHaveLength(1)
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Send" })
    ).toBeTruthy()
  })

  it("says why the last turn didn't finish and continues it, leaving the draft alone", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ records: [] }), { status: 200 })
      )
    )
    const cut = runningThread("t-9")
    cut.properties = {
      status: "stopped",
      reason: "stopped: the server shut down during the turn",
    }
    mount("t-9", { threadRecord: cut, initialDraft: "half a thought" })
    await act(() => new Promise((r) => setTimeout(r, 0)))
    expect(
      screen.getByText("The server restarted while Helper was working.")
    ).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    // The thread is continued: no message is sent, so none is written.
    expect(calls).toHaveLength(0)
    expect(continues).toHaveLength(1)
    expect(continues[0].thread).toBe("t-9")
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "half a thought"
    )
    // The turn it started is running: the note is gone.
    expect(
      screen.queryByText("The server restarted while Helper was working.")
    ).toBeNull()
    // And it streams as a sent turn does, with no user message above it.
    act(() => {
      continues[0].onEvent({ kind: "thread", thread: "t-9" })
      continues[0].onEvent({ kind: "delta", text: "and the rest", turn: 4 })
    })
    expect(screen.getByText("and the rest")).toBeTruthy()
    expect(screen.getAllByRole("button", { name: "Stop" })).not.toHaveLength(0)
  })

  it("offers Stop while a helper's call still works after the turn", async () => {
    const rows = [
      {
        ...message("m1", 1, "tool", "{}"),
        properties: {
          turn: 1,
          role: "tool",
          content: "{}",
          toolCallId: "c1",
          name: "ask_helper",
          job: { state: "working" },
        },
      },
      {
        ...message("m0", 1, "assistant", ""),
        properties: {
          turn: 1,
          role: "assistant",
          content: "",
          toolCalls: [{ id: "c1", name: "ask_helper", arguments: "{}" }],
        },
      },
    ]
    stubRows(rows)
    const settled = runningThread("t-70")
    settled.properties = { status: "ok" }
    mount("t-70", { threadRecord: settled })
    expect(
      await screen.findAllByRole("button", { name: "Stop" })
    ).not.toHaveLength(0)
  })

  it("has no message box on a helper's own chat", async () => {
    stubRows([message("m0", 0, "user", "do the part")])
    const settled = runningThread("t-71")
    settled.properties = { status: "ok" }
    mount("t-71", {
      threadRecord: settled,
      agent: {
        id: "helper",
        kind: "substrate.reamde.dev/core/agent",
        properties: { hiddenFromChat: true },
        labels: {},
        version: 1,
        createdAt: "2026-10-17T10:00:00Z",
        updatedAt: "2026-10-17T10:00:00Z",
      },
    })
    expect(
      await screen.findByText(
        /works for another chat and takes no messages here/
      )
    ).toBeTruthy()
    expect(screen.queryByRole("textbox")).toBeNull()
  })

  it("offers Try again on a failed turn, which continues the thread", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const failed = runningThread("t-13")
    failed.properties = { status: "error", reason: "llm: overloaded" }
    mount("t-13", { threadRecord: failed })
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    expect(continues.map((c) => c.thread)).toEqual(["t-13"])
    expect(calls).toHaveLength(0)
    // The question is not written a second time.
    expect(screen.getAllByText("question")).toHaveLength(1)
  })

  it("attaches to the turn when a continue finds the thread busy", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const cut = runningThread("t-14")
    cut.properties = { status: "stopped", reason: "stopped by its owner" }
    mount("t-14", { threadRecord: cut })
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    act(() =>
      continues[0].onError?.(
        new ApiError(
          "conflict",
          "thread t-14 already has a running turn",
          409,
          [],
          [],
          undefined,
          "thread_busy"
        )
      )
    )
    await waitFor(() => expect(attaches).toHaveLength(1))
    expect(attaches[0].thread).toBe("t-14")
    expect(screen.queryByRole("alert")).toBeNull()
  })

  it("says the server's words when a continue is refused", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const cut = runningThread("t-15")
    cut.properties = { status: "stopped", reason: "stopped by its owner" }
    mount("t-15", { threadRecord: cut })
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    act(() =>
      continues[0].onError?.(
        new ApiError("guard", "spend cap reached: 512 of 500 cents", 403)
      )
    )
    expect(screen.getByRole("alert").textContent).toContain(
      "spend cap reached: 512 of 500 cents"
    )
    // The note and its button are back, to press again.
    expect(screen.getByRole("button", { name: "Continue" })).toBeTruthy()
    await act(() => new Promise((r) => setTimeout(r, 50)))
    expect(attaches).toHaveLength(0)
  })

  it("updates a refused continuation at the daily reset without resending or clearing the draft", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.setSystemTime(new Date("2026-12-18T23:59:00Z"))
    stubRows([message("m0", 0, "user", "question")])
    const thread = runningThread("t-resume")
    thread.properties = { status: "stopped", provider: "anthropic" }
    mount(thread.id, { threadRecord: thread, initialDraft: "new idea" })
    await screen.findByText("question")
    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    act(() =>
      continues[0].onError?.(
        envelopeError(403, {
          error: {
            code: "guard",
            reason: "quota",
            message: "refused",
            limitKind: "repository_spend",
            retryAt: "2026-12-19T00:00:00Z",
          },
        })
      )
    )
    expect(screen.getByText(/repository’s daily allowance/)).toBeTruthy()
    expect(screen.getByText("Add your own key")).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull()
    act(() => {
      vi.advanceTimersByTime(61_000)
    })
    expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "new idea"
    )
    expect(continues).toHaveLength(1)
    expect(calls).toHaveLength(0)
  })

  it("reads the thread again when a continue's answer is lost", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const cut = runningThread("t-16")
    cut.properties = { status: "stopped", reason: "stopped by its owner" }
    mount("t-16", { threadRecord: cut })
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    act(() =>
      continues[0].onError?.(
        new TransportError("the connection failed before the server answered")
      )
    )
    // Whether the turn started is the thread's to say: an attach asks it.
    await waitFor(() => expect(attaches).toHaveLength(1))
    expect(continues).toHaveLength(1)
  })

  it("says a failure once, in the notice, when the thread stored it", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const view = (threadRecord: SubstrateRecord) => (
      <QueryClientProvider client={client}>
        <Harness initialThread="t-11" threadRecord={threadRecord} />
      </QueryClientProvider>
    )
    const { rerender } = render(view(runningThread("t-11")))
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() =>
      attaches[0].onError?.(new ApiError("bad_request", "llm: overloaded", 400))
    )
    expect(screen.getByText(/couldn’t answer: llm: overloaded/)).toBeTruthy()
    // The thread's record catches up with how the turn ended.
    const failed = runningThread("t-11")
    failed.properties = { status: "error", reason: "llm: overloaded" }
    rerender(view(failed))
    await waitFor(() =>
      expect(
        screen.getByText("Helper ran into a problem and didn’t finish.")
      ).toBeTruthy()
    )
    expect(screen.queryByText(/couldn’t answer/)).toBeNull()
    // The server's words are there, folded under Details.
    const details = screen.getByText("Details").closest("details")
    expect(details?.open).toBe(false)
    expect(details?.textContent).toContain("The server said: llm: overloaded")
  })

  it("says a failed turn by its cause, with one button, as soon as its stream reports it", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const view = (threadRecord: SubstrateRecord) => (
      <QueryClientProvider client={client}>
        <Harness initialThread="t-17" threadRecord={threadRecord} />
      </QueryClientProvider>
    )
    const running = runningThread("t-17")
    running.properties = { status: "running", provider: "anthropic" }
    const { rerender } = render(view(running))
    await waitFor(() => expect(attaches).toHaveLength(1))
    // The stream ends with the turn's failure, its cause on the event.
    act(() =>
      attaches[0].onError?.(
        new TurnFailedError(
          "agent helper: llm: POST …: 429 Too Many Requests",
          "provider_rate_limited",
          20
        )
      )
    )
    // Whether the turn settled is the thread's to say: an attach asks it.
    await waitFor(() => expect(attaches).toHaveLength(2), { timeout: 3000 })
    act(() => {
      attaches[1].onEvent({ kind: "idle", thread: "t-17", status: "error" })
      attaches[1].onDone?.()
    })
    await waitFor(() =>
      expect(screen.getByText("Anthropic is limiting requests.")).toBeTruthy()
    )
    expect(screen.getByText("Try again in 20 seconds.")).toBeTruthy()
    expect(screen.queryByText(/couldn’t answer/)).toBeNull()
    expect(screen.queryByText(/429/)?.closest("details")).toBeTruthy()
    // The record catches up and says the same thing, once.
    const failed = runningThread("t-17")
    failed.properties = {
      status: "error",
      cause: "provider_rate_limited",
      retryAfter: 20,
      provider: "anthropic",
      reason: "POST …: 429 Too Many Requests",
    }
    rerender(view(failed))
    await waitFor(() =>
      expect(
        screen.getAllByText("Anthropic is limiting requests.")
      ).toHaveLength(1)
    )
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    expect(continues.map((c) => c.thread)).toEqual(["t-17"])
  })

  it("counts a provider's wait down while its note shows, and drops it once it is over", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const limited = runningThread("t-28")
    limited.properties = {
      status: "error",
      cause: "provider_rate_limited",
      retryAfter: 3,
      finishedAt: new Date(Date.now() - 1_000).toISOString(),
      provider: "anthropic",
    }
    mount("t-28", { threadRecord: limited })
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    expect(screen.getByText(/Try again in [12] seconds?\./)).toBeTruthy()
    await waitFor(() => expect(screen.queryByText(/Try again in/)).toBeNull(), {
      timeout: 4000,
    })
    // The sentence and its button stay.
    expect(screen.getByText("Anthropic is limiting requests.")).toBeTruthy()
    expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy()
  })

  it("offers the provider's card for a refused key, a new chat for one too long, and no retry for either", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const refused = runningThread("t-18")
    refused.properties = {
      status: "error",
      cause: "provider_key_refused",
      provider: "anthropic",
      reason: "Anthropic refused this key (401).",
    }
    const { unmount } = mount("t-18", { threadRecord: refused })
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    expect(screen.getByText("Anthropic refused the API key.")).toBeTruthy()
    expect(screen.getByText("Replace the key")).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull()
    unmount()

    const long = runningThread("t-19")
    long.properties = { status: "error", cause: "context_too_long" }
    mount("t-19", { threadRecord: long })
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    expect(
      screen.getByText("This chat is too long for the model.")
    ).toBeTruthy()
    expect(
      screen.getAllByText("New chat").some((el) => el.tagName === "A")
    ).toBe(true)
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull()
    expect(screen.queryByText("Details")).toBeNull()
  })

  it("holds Continue while the composer is blocked, and says why beside it", async () => {
    stubRows([])
    const cut = runningThread("t-12")
    cut.properties = {
      status: "stopped",
      reason: "stopped: the server shut down during the turn",
    }
    mount("t-12", { threadRecord: cut, keylessProvider: "anthropic" })
    await act(() => new Promise((r) => setTimeout(r, 0)))
    const go = screen.getByRole("button", { name: "Continue" })
    expect(go.getAttribute("aria-disabled")).toBe("true")
    expect(go.getAttribute("aria-describedby")).toBeTruthy()
    expect(
      document.getElementById(go.getAttribute("aria-describedby")!)?.textContent
    ).toBe("Add an API key first")
    fireEvent.click(go)
    expect(calls).toHaveLength(0)
    expect(continues).toHaveLength(0)
  })

  it("says nothing about a turn that finished", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ records: [] }), { status: 200 })
      )
    )
    const done = runningThread("t-10")
    done.properties = { status: "ok" }
    mount("t-10", { threadRecord: done })
    await act(() => new Promise((r) => setTimeout(r, 0)))
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull()
  })

  it("gives the message back when a turn is refused before it starts", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-7")
    await act(() => new Promise((r) => setTimeout(r, 0)))
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "one more thing" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    const refusal =
      "substrate: version conflict: 4 chat turns are already running in this repository: wait for one to finish, or stop one"
    act(() => calls[0].onError?.(new ApiError("conflict", refusal, 409)))
    expect(screen.getByRole("alert").textContent).toContain(
      "Your message wasn’t sent"
    )
    expect(screen.getByText(/4 chat turns are already running/)).toBeTruthy()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "one more thing"
    )
    await act(() => new Promise((r) => setTimeout(r, 50)))
    expect(attaches).toHaveLength(0)
  })

  it("ends a chat whose environment was changed, and offers a new one", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-7")
    await act(() => new Promise((r) => setTimeout(r, 0)))
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "one more thing" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() =>
      calls[0].onError?.(
        new ApiError(
          "forbidden",
          "substrate: forbidden: sandbox destination changed, start a new conversation",
          403
        )
      )
    )
    const alert = screen.getByRole("alert")
    expect(alert.textContent).toContain("The environment of this chat was")
    expect(alert.textContent).not.toContain("sandbox destination")
    expect(screen.getByText("Start a new chat")).toBeTruthy()
    const send = screen.getByRole("button", { name: "Send" })
    expect(send.querySelector(".animate-spin")).toBeNull()
    fireEvent.click(send)
    expect(calls).toHaveLength(1)
  })

  it("says a taken id by its reason, gives the message back and sends it under a new id", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-7")
    await act(() => new Promise((r) => setTimeout(r, 0)))
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "one more thing" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    const first = calls[0].messageId
    expect(first).toBeTruthy()
    act(() =>
      calls[0].onError?.(
        new ApiError(
          "conflict",
          `substrate: version conflict: the messageId is taken: messageId "${first}": send the message under a new id`,
          409,
          [],
          [],
          undefined,
          "message_id_taken"
        )
      )
    )
    const note = screen.getByRole("alert").textContent ?? ""
    expect(note).toContain("Your message wasn’t sent")
    expect(note).toContain(ID_TAKEN_REFUSAL)
    expect(note).not.toContain("the messageId is taken")
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "one more thing"
    )
    // Nothing goes again on its own, and the next send is a new request.
    await act(() => new Promise((r) => setTimeout(r, 50)))
    expect(calls).toHaveLength(1)
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls).toHaveLength(2)
    expect(calls[1].message).toBe("one more thing")
    expect(calls[1].messageId).toBeTruthy()
    expect(calls[1].messageId).not.toBe(first)
  })
})

describe("a send after a turn", () => {
  const settled = {
    reply: "hi",
    thread: "t-1",
    status: "ok",
    effects: 0,
    turns: 1,
    toolCalls: 0,
    promptTokens: 1,
    completionTokens: 1,
    totalTokens: 2,
    costUSD: 0,
  }

  /** Mounts thread t-1, sends one message and settles its turn. Every
   * records read after the settle answers with `reread`. */
  async function settleOneTurn(reread: () => Promise<Response>) {
    let settledYet = false
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        settledYet
          ? reread()
          : new Response(JSON.stringify({ records: [] }), { status: 200 })
      )
    )
    mount("t-1")
    await act(() => new Promise((r) => setTimeout(r, 0)))
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "first" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    settledYet = true
    act(() => {
      calls[0].onEvent({ kind: "thread", thread: "t-1" })
      calls[0].onEvent({ kind: "delta", text: "the reply" })
      calls[0].onEvent({ kind: "done", result: settled })
      calls[0].onDone?.()
    })
  }

  it("blocks a send before the re-read lands, says why, and sends nothing later", async () => {
    let land: (r: Response) => void = () => {}
    await settleOneTurn(() => new Promise<Response>((r) => (land = r)))
    type("second")
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
    ).toBe(true)
    fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" })
    expect(calls).toHaveLength(1)
    expect(
      screen.getByText("Waiting for the previous turn to finish")
    ).toBeTruthy()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "second"
    )

    await act(async () => {
      land(new Response(JSON.stringify({ records: [] }), { status: 200 }))
      await new Promise((r) => setTimeout(r, 20))
    })
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
      ).toBe(false)
    )
    // Released, not sent on its own.
    expect(calls).toHaveLength(1)
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "second"
    )
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls).toHaveLength(2)
    expect(calls[1].message).toBe("second")
  })

  it("releases the composer when the re-read never comes back", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    await settleOneTurn(() => new Promise<Response>(() => {}))
    await act(async () => {
      vi.advanceTimersByTime(RELOAD_WAIT_MS)
      await Promise.resolve()
    })
    const note = await screen.findByRole("alert")
    expect(note.textContent).toContain("has not come back")
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Try again" })
        .disabled
    ).toBe(false)
    type("second")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls).toHaveLength(2)
    expect(calls[1].message).toBe("second")
    // The turn whose rows never arrived is still on screen.
    expect(screen.getByText("the reply")).toBeTruthy()
  })

  it("releases the composer once the re-read fails, and sends nothing on its own", async () => {
    await settleOneTurn(
      async () =>
        new Response(JSON.stringify({ error: { message: "db down" } }), {
          status: 500,
        })
    )
    type("second")
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
      ).toBe(false)
    )
    expect(calls).toHaveLength(1)
  })

  it("shows a refused message with a copy action when something was typed since", async () => {
    const rows = [
      message("m1", 1, "assistant", "the stored reply"),
      message("m0", 0, "user", "first"),
    ]
    await settleOneTurn(
      async () =>
        new Response(JSON.stringify({ records: rows }), { status: 200 })
    )
    type("second")
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls).toHaveLength(2)
    type("third")
    act(() =>
      calls[1].onError?.(
        new ApiError("conflict", "a chat turn is already running", 409)
      )
    )
    const note = screen.getByRole("alert")
    expect(note.textContent).toContain("Your message wasn’t sent")
    expect(note.textContent).toContain("a chat turn is already running")
    expect(note.textContent).toContain("second")
    expect(
      screen.getByRole("button", { name: "Copy your message" })
    ).toBeTruthy()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe("third")
    // The settled turn is still on screen, not wiped by the refusal.
    expect(screen.getByText("the stored reply")).toBeTruthy()

    // Sending the next message keeps the refused one recoverable.
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls).toHaveLength(3)
    expect(calls[2].message).toBe("third")
    const kept = screen.getByRole("alert")
    expect(kept.textContent).toContain("second")
    expect(
      screen.getByRole("button", { name: "Copy your message" })
    ).toBeTruthy()
    // Until it is dismissed.
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }))
    expect(screen.queryByRole("alert")).toBeNull()
  })

  it("sends nothing after a reload during a busy turn", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const view = mount("t-1", { threadRecord: runningThread("t-1") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => attaches[0].onEvent({ kind: "thread", thread: "t-1" }))
    type("next")
    fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" })
    expect(
      screen.getByText("Waiting for the previous turn to finish")
    ).toBeTruthy()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe("next")
    view.unmount()
    mount("t-1", { threadRecord: runningThread("t-1") })
    await waitFor(() => expect(attaches).toHaveLength(2))
    await act(() => new Promise((r) => setTimeout(r, 50)))
    expect(calls).toHaveLength(0)
  })

  it("starts a fresh read when Try again meets a new chat's stuck first read", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const fetches = vi.fn(() => new Promise<Response>(() => {}))
    vi.stubGlobal("fetch", fetches)
    mount()
    type("hello")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => {
      calls[0].onEvent({ kind: "thread", thread: "t-new" })
      calls[0].onEvent({ kind: "done", result: settled })
      calls[0].onDone?.()
    })
    await act(async () => {
      vi.advanceTimersByTime(RELOAD_WAIT_MS)
      await Promise.resolve()
    })
    await screen.findByRole("alert")
    const before = fetches.mock.calls.length
    expect(before).toBeGreaterThan(0)
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    await waitFor(() =>
      expect(fetches.mock.calls.length).toBeGreaterThan(before)
    )
  })
})

describe("a late transcript read", () => {
  const first = [
    message("m1", 1, "assistant", "the reply"),
    message("m0", 0, "user", "first"),
  ]
  const both = [
    message("m3", 3, "assistant", "reply two"),
    message("m2", 2, "user", "second"),
    ...first,
  ]
  const result = {
    reply: "",
    thread: "t-1",
    status: "ok",
    effects: 0,
    turns: 1,
    toolCalls: 0,
    promptTokens: 1,
    completionTokens: 1,
    totalTokens: 2,
    costUSD: 0,
  }

  /** Every transcript read waits until the test answers it, by its index.
   * The conversation's read of its waiting approvals answers at once with
   * none, and the change feed's watch never answers: neither is counted. */
  function deferredReads() {
    const reads: ((rows: unknown[]) => void)[] = []
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = decodeURIComponent(String(input))
        if (url.includes("llm/approval")) {
          return Promise.resolve(new Response(JSON.stringify({ records: [] })))
        }
        if (url.includes("/changes")) return new Promise<Response>(() => {})
        return new Promise<Response>((resolve) => {
          reads.push((rows) =>
            resolve(new Response(JSON.stringify({ records: rows })))
          )
        })
      })
    )
    return reads
  }

  async function answer(read: (rows: unknown[]) => void, rows: unknown[]) {
    await act(async () => {
      read(rows)
      await new Promise((r) => setTimeout(r, 10))
    })
  }

  /** Turn one settles, its read hangs past the wait, turn two starts. */
  async function turnTwoAfterAStuckRead() {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const reads = deferredReads()
    mount("t-1")
    await waitFor(() => expect(reads).toHaveLength(1))
    await answer(reads[0], [])
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "first" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => {
      calls[0].onEvent({ kind: "thread", thread: "t-1" })
      calls[0].onEvent({ kind: "delta", text: "the reply" })
      calls[0].onEvent({ kind: "done", result })
      calls[0].onDone?.()
    })
    await waitFor(() => expect(reads).toHaveLength(2))
    await act(async () => {
      vi.advanceTimersByTime(RELOAD_WAIT_MS)
      await Promise.resolve()
    })
    await screen.findByRole("alert")
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "second" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls).toHaveLength(2)
    act(() => {
      calls[1].onEvent({ kind: "thread", thread: "t-1" })
      calls[1].onEvent({ kind: "delta", text: "reply two" })
    })
    return reads
  }

  function finishTurnTwo() {
    act(() => {
      calls[1].onEvent({ kind: "done", result })
      calls[1].onDone?.()
    })
  }

  it("does not double turn one when it lands during turn two", async () => {
    const reads = await turnTwoAfterAStuckRead()
    await answer(reads[1], first)
    expect(screen.getAllByText("the reply")).toHaveLength(1)
    finishTurnTwo()
    await waitFor(() => expect(reads).toHaveLength(3))
    await answer(reads[2], both)
    expect(screen.getAllByText("the reply")).toHaveLength(1)
    expect(screen.getAllByText("reply two")).toHaveLength(1)
  })

  it("does not hide turn two when it lands after turn two settles", async () => {
    const reads = await turnTwoAfterAStuckRead()
    finishTurnTwo()
    await waitFor(() => expect(reads).toHaveLength(3))
    await answer(reads[1], first)
    expect(screen.getAllByText("reply two")).toHaveLength(1)
    await answer(reads[2], both)
    expect(screen.getAllByText("reply two")).toHaveLength(1)
    expect(screen.getAllByText("the reply")).toHaveLength(1)
  })
})

describe("a send the server did not answer", () => {
  const lost = (
    at = calls.length - 1,
    reason = "the connection failed before the server answered"
  ) => calls[at].onError?.(new TransportError(reason))

  it("keeps the effort with a lost message through automatic and manual retries", async () => {
    agentsRevision = 9
    stubRows([])
    mount()
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(screen.getByRole("button", { name: /Default effort/ }))
    fireEvent.click(await screen.findByRole("menuitemradio", { name: /^High/ }))
    expect(screen.getByRole("button", { name: /High effort/ })).toBeTruthy()
    type("Trace the issue through each open pull request")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(calls[0].effort).toBe("high")
    act(() => lost())
    for (let n = 2; n <= 1 + RESEND_DELAYS_MS.length; n++) {
      await waitFor(() => expect(calls).toHaveLength(n))
      expect(calls[n - 1].effort).toBe("high")
      act(() => lost())
    }
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    expect(screen.getByRole("button", { name: /Default effort/ })).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(await screen.findByRole("button", { name: "Send again" }))
    expect(calls.at(-1)).toMatchObject({
      messageId: calls[0].messageId,
      effort: "high",
    })
  })

  async function sendThenLose(text: string, fail: () => void = () => lost()) {
    stubRows([
      message("m1", 1, "assistant", "an answer"),
      message("m0", 0, "user", "question"),
    ])
    mount("t-8")
    await waitFor(() => expect(screen.getByText("an answer")).toBeTruthy())
    type(text)
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(fail)
  }

  it("sends every message under an id of its own", async () => {
    stubRows([])
    mount("t-8")
    await act(() => new Promise((r) => setTimeout(r, 0)))
    type("first")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => {
      calls[0].onEvent({ kind: "thread", thread: "t-8" })
      calls[0].onEvent({
        kind: "done",
        result: { ...settled, thread: "t-8" },
      })
      calls[0].onDone?.()
    })
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>("button", { name: "Send" })
      ).toBeTruthy()
    )
    type("second")
    await waitFor(() => {
      fireEvent.click(screen.getByRole("button", { name: "Send" }))
      expect(calls).toHaveLength(2)
    })
    expect(calls[0].messageId).toMatch(/^[0-9a-f-]{32,36}$/)
    expect(calls[1].messageId).not.toBe(calls[0].messageId)
  })

  it("sends it again as it was, and keeps it on the page meanwhile", async () => {
    await sendThenLose("one more thing")
    // Nothing is taken back while it goes again, and nothing new is sent.
    expect(screen.getByText("one more thing")).toBeTruthy()
    expect(screen.getByText(/Sending your message again/)).toBeTruthy()
    expect(screen.queryByRole("alert")).toBeNull()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe("")
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1].messageId).toBe(calls[0].messageId)
    expect(calls[1].message).toBe("one more thing")
    expect(calls[1].thread).toBe("t-8")
    // The second copy is answered: the page streams it as any send.
    act(() => {
      calls[1].onEvent({ kind: "thread", thread: "t-8" })
      calls[1].onEvent({ kind: "delta", text: "here it is", turn: 3 })
    })
    expect(screen.getByText("here it is")).toBeTruthy()
    expect(screen.queryByText(/Sending your message again/)).toBeNull()
  })

  it("reads the rows when the server already held the message and its turn settled", async () => {
    await sendThenLose("one more thing")
    await waitFor(() => expect(calls).toHaveLength(2))
    stubRows([
      message("m3", 3, "assistant", "the reply it missed"),
      message("m2", 2, "user", "one more thing"),
      message("m1", 1, "assistant", "an answer"),
      message("m0", 0, "user", "question"),
    ])
    // A repeat's whole answer: the thread, then the one idle line.
    act(() => {
      calls[1].onEvent({ kind: "thread", thread: "t-8" })
      calls[1].onEvent({ kind: "idle", thread: "t-8", status: "ok" })
      calls[1].onDone?.()
    })
    await waitFor(() =>
      expect(screen.getByText("the reply it missed")).toBeTruthy()
    )
    expect(screen.getAllByText("one more thing")).toHaveLength(1)
    expect(screen.queryByRole("alert")).toBeNull()
    expect(calls).toHaveLength(2)
    expect(attaches).toHaveLength(0)
  })

  it("blocks a second send while the first goes again, and says why", async () => {
    await sendThenLose("one more thing")
    type("another")
    expect(screen.getByText("Sending your last message again")).toBeTruthy()
    fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" })
    expect(calls).toHaveLength(1)
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1].message).toBe("one more thing")
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "another"
    )
  })

  it("treats a 503 with the server's envelope as unanswered, not as refused", async () => {
    await sendThenLose("one more thing", () =>
      calls[0].onError?.(
        new ApiError(
          "unavailable",
          "the server is shutting down: send the message again once it is back",
          503
        )
      )
    )
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1].messageId).toBe(calls[0].messageId)
    expect(screen.queryByText(/wasn’t sent/)).toBeNull()
  })

  it("sends it again when the stream closes before any event", async () => {
    await sendThenLose("one more thing", () => calls[0].onDone?.())
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1].messageId).toBe(calls[0].messageId)
  })

  it("gives the message back when the copy sent again is refused", async () => {
    await sendThenLose("one more thing")
    await waitFor(() => expect(calls).toHaveLength(2))
    act(() =>
      calls[1].onError?.(
        new ApiError("guard", "spend cap reached: 512 of 500 cents", 403)
      )
    )
    expect(screen.getByRole("alert").textContent).toContain(
      "Your message wasn’t sent"
    )
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "one more thing"
    )
    await act(() => new Promise((r) => setTimeout(r, 80)))
    expect(calls).toHaveLength(2)
  })

  it("keeps the message with Send again once every copy went unanswered", async () => {
    await sendThenLose("one more thing")
    for (let n = 2; n <= 1 + RESEND_DELAYS_MS.length; n++) {
      await waitFor(() => expect(calls).toHaveLength(n))
      act(() => lost())
    }
    const note = await screen.findByRole("alert")
    expect(note.textContent).toContain("may not have arrived")
    expect(note.textContent).toContain("it cannot be sent twice")
    expect(note.textContent).toContain("one more thing")
    expect(
      screen.getByRole("button", { name: "Copy your message" })
    ).toBeTruthy()
    // It is not put back in the box: typed again, it would go under a new
    // id and could be sent twice.
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe("")
    await act(() => new Promise((r) => setTimeout(r, 80)))
    const before = calls.length
    expect(before).toBe(1 + RESEND_DELAYS_MS.length)

    fireEvent.click(screen.getByRole("button", { name: "Send again" }))
    expect(calls).toHaveLength(before + 1)
    expect(calls[before].messageId).toBe(calls[0].messageId)
    expect(calls[before].message).toBe("one more thing")
    expect(screen.queryByRole("alert")).toBeNull()
  })

  it("sends a new chat's first message again under the same id, naming no thread", () => {
    mount()
    type("hello")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => lost())
    return waitFor(() => {
      expect(calls).toHaveLength(2)
      expect(calls[1].thread).toBeUndefined()
      expect(calls[1].messageId).toBe(calls[0].messageId)
    })
  })

  it("sends an opening message again to no thread, though the page moved to another chat", async () => {
    stubRows([])
    mount()
    type("first chat")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => lost())
    for (let n = 2; n <= 1 + RESEND_DELAYS_MS.length; n++) {
      await waitFor(() => expect(calls).toHaveLength(n))
      act(() => lost())
    }
    await screen.findByRole("button", { name: "Send again" })
    const firstId = calls[0].messageId
    // Another message opens a chat of its own; the note comes along.
    type("second chat")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    const second = calls.length - 1
    act(() => {
      calls[second].onEvent({ kind: "thread", thread: "t-b" })
      calls[second].onEvent({
        kind: "done",
        result: { ...settled, thread: "t-b" },
      })
      calls[second].onDone?.()
    })
    await waitFor(() => {
      fireEvent.click(screen.getByRole("button", { name: "Send again" }))
      expect(calls).toHaveLength(second + 2)
    })
    // The request it went out as: no thread, the same agent, the same id.
    const replay = calls[second + 1]
    expect(replay.thread).toBeUndefined()
    expect(replay.agent).toBe("helper")
    expect(replay.messageId).toBe(firstId)
    expect(replay.message).toBe("first chat")
  })

  it("keeps the message and its id when the chat is left while it waits to go again", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const at = (thread: string) => (
      <QueryClientProvider client={client}>
        <Keyed thread={thread} />
      </QueryClientProvider>
    )
    const view = render(at("t-8"))
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    type("lost one")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => lost())
    // Left before the first wait is over: nothing went again.
    view.rerender(at("t-9"))
    await act(() => new Promise((r) => setTimeout(r, 120)))
    expect(calls).toHaveLength(1)
    view.rerender(at("t-8"))
    const note = await screen.findByRole("alert")
    expect(note.textContent).toContain("lost one")
    fireEvent.click(screen.getByRole("button", { name: "Send again" }))
    expect(calls).toHaveLength(2)
    expect(calls[1].messageId).toBe(calls[0].messageId)
    expect(calls[1].thread).toBe("t-8")
  })

  it("sends nothing again from a chat that was left", async () => {
    stubRows([message("m0", 0, "user", "question")])
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const view = render(
      <QueryClientProvider client={client}>
        <Keyed thread="t-8" />
      </QueryClientProvider>
    )
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    type("lost one")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => lost())
    view.rerender(
      <QueryClientProvider client={client}>
        <Keyed thread="t-9" />
      </QueryClientProvider>
    )
    type("for the other chat")
    await act(() => new Promise((r) => setTimeout(r, 120)))
    expect(calls).toHaveLength(1)
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "for the other chat"
    )
    expect(screen.queryByRole("alert")).toBeNull()
  })

  it("keeps an unanswered message across leaving a chat and coming back", async () => {
    stubRows([])
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const at = (thread: string) => (
      <QueryClientProvider client={client}>
        <Keyed thread={thread} />
      </QueryClientProvider>
    )
    const view = render(at(""))
    type("hello")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => lost())
    for (let n = 2; n <= 1 + RESEND_DELAYS_MS.length; n++) {
      await waitFor(() => expect(calls).toHaveLength(n))
      act(() => lost())
    }
    expect((await screen.findByRole("alert")).textContent).toContain("hello")
    view.rerender(at("t-9"))
    expect(screen.queryByRole("alert")).toBeNull()
    view.rerender(at(""))
    const note = screen.getByRole("alert")
    expect(note.textContent).toContain("may not have arrived")
    expect(note.textContent).toContain("hello")
    expect(screen.getByRole("button", { name: "Send again" })).toBeTruthy()
  })
})

const settled = {
  reply: "ok",
  thread: "",
  status: "ok",
  effects: 0,
  turns: 1,
  toolCalls: 0,
  promptTokens: 1,
  completionTokens: 1,
  totalTokens: 2,
  costUSD: 0,
}

describe("a stream joined twice", () => {
  it("keeps what it shows across an attach, and writes the replay over it", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-20", { threadRecord: runningThread("t-20") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-20" })
      attaches[0].onEvent({
        kind: "delta",
        text: "Tomatoes 🍅 ",
        turn: 1,
        at: 0,
      })
      attaches[0].onEvent({
        kind: "delta",
        text: "like a deep ",
        turn: 1,
        at: 11,
      })
    })
    const reply = screen.getByText("Tomatoes 🍅 like a deep")
    // The stream drops. The page attaches again, and what it shows stays
    // while the rows are read and the replay is on its way.
    act(() => attaches[0].onDone?.())
    await waitFor(() => expect(attaches).toHaveLength(2), { timeout: 3000 })
    expect(screen.getByText("Tomatoes 🍅 like a deep")).toBe(reply)
    // The replay comes back as one piece from 0, then the turn goes on.
    act(() => {
      attaches[1].onEvent({ kind: "thread", thread: "t-20" })
      attaches[1].onEvent({
        kind: "delta",
        text: "Tomatoes 🍅 like a deep watering ",
        turn: 1,
        at: 0,
      })
    })
    expect(screen.getByText("Tomatoes 🍅 like a deep watering")).toBe(reply)
    act(() =>
      attaches[1].onEvent({
        kind: "delta",
        text: "twice a week.",
        turn: 1,
        at: 32,
      })
    )
    // One reply, never two, and the same element throughout.
    expect(
      screen.getAllByText(/Tomatoes 🍅 like a deep watering twice a week\./)
    ).toEqual([reply])
  })

  it("leaves a turn the rows now hold to the rows, and keeps the one still streaming", async () => {
    let rows = [message("m0", 0, "user", "question")]
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ records: rows }), { status: 200 })
      )
    )
    mount("t-21", { threadRecord: runningThread("t-21") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-21" })
      attaches[0].onEvent({ kind: "delta", text: "Looking.", turn: 1, at: 0 })
      attaches[0].onEvent({
        kind: "toolStarted",
        id: "c1",
        tool: "query",
        args: "{}",
        turn: 2,
      })
      attaches[0].onEvent({
        kind: "toolFinished",
        id: "c1",
        tool: "query",
        output: "[]",
        ok: true,
        turn: 2,
      })
      attaches[0].onEvent({ kind: "delta", text: "Found ", turn: 3, at: 0 })
    })
    // The first turn and its call are stored by the time the page attaches
    // again; the reply is still only live.
    rows = [
      message("m2", 2, "tool", "[]"),
      message("m1", 1, "assistant", "Looking."),
      message("m0", 0, "user", "question"),
    ]
    act(() => attaches[0].onDone?.())
    await waitFor(() => expect(attaches).toHaveLength(2), { timeout: 3000 })
    act(() => {
      attaches[1].onEvent({ kind: "thread", thread: "t-21" })
      // The replay sends the stored turn again: it is dropped.
      attaches[1].onEvent({ kind: "delta", text: "Looking.", turn: 1, at: 0 })
      attaches[1].onEvent({
        kind: "delta",
        text: "Found none.",
        turn: 3,
        at: 0,
      })
    })
    expect(screen.getAllByText("Looking.")).toHaveLength(1)
    expect(screen.getAllByText("Found none.")).toHaveLength(1)
  })

  it("attaches again at once when it fell behind the turn", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-22", { threadRecord: runningThread("t-22") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-22" })
      attaches[0].onEvent({ kind: "delta", text: "so far", turn: 1, at: 0 })
      attaches[0].onEvent({ kind: "lagged", thread: "t-22" })
      attaches[0].onDone?.()
    })
    // No backoff: the turn is running and only this reader was slow.
    await waitFor(() => expect(attaches).toHaveLength(2), { timeout: 400 })
    expect(screen.getByText("so far")).toBeTruthy()
    expect(screen.queryByText(/couldn’t answer/)).toBeNull()
  })

  it("streams the run an answer resumed, once the thread says it is running", async () => {
    stubRows([
      message("m1", 1, "assistant", "asked."),
      message("m0", 0, "user", "pick a color"),
    ])
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const view = (threadRecord: SubstrateRecord) => (
      <QueryClientProvider client={client}>
        <Harness initialThread="t-23" threadRecord={threadRecord} />
      </QueryClientProvider>
    )
    const settled = runningThread("t-23")
    settled.properties = { status: "ok" }
    const { rerender } = render(view(settled))
    await waitFor(() => expect(screen.getByText("asked.")).toBeTruthy())
    expect(attaches).toHaveLength(0)
    // The answer resumes the thread: its record says running again.
    rerender(view(runningThread("t-23")))
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-23" })
      attaches[0].onEvent({ kind: "delta", text: "noted: red", turn: 3, at: 0 })
    })
    // It streams, with Stop, and is not said to be working in the background.
    expect(screen.getByText("noted: red")).toBeTruthy()
    expect(screen.getAllByRole("button", { name: "Stop" })).not.toHaveLength(0)
    expect(screen.queryByText(/in the background/)).toBeNull()
  })

  it("streams a resumed run after a turn this page sent itself", async () => {
    let rows = [message("m0", 0, "user", "question")]
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ records: rows }), { status: 200 })
      )
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const view = (threadRecord: SubstrateRecord) => (
      <QueryClientProvider client={client}>
        <Harness initialThread="t-27" threadRecord={threadRecord} />
      </QueryClientProvider>
    )
    const idle = runningThread("t-27")
    idle.properties = { status: "ok" }
    const { rerender } = render(view(idle))
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    // The page's own turn: it asks, and settles.
    type("pick a color")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    rows = [
      message("m2", 2, "assistant", "I asked."),
      message("m1", 1, "user", "pick a color"),
      ...rows,
    ]
    act(() => {
      calls[0].onEvent({ kind: "thread", thread: "t-27" })
      calls[0].onEvent({ kind: "delta", text: "I asked.", turn: 2, at: 0 })
      calls[0].onEvent({
        kind: "done",
        result: { ...settled, thread: "t-27" },
      })
      calls[0].onDone?.()
    })
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>("button", { name: "Send" })
      ).toBeTruthy()
    )
    // An answer resumes the thread, and the page attaches to the run.
    rerender(view(runningThread("t-27")))
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-27" })
      attaches[0].onEvent({
        kind: "delta",
        text: "Noted: red.",
        turn: 4,
        at: 0,
      })
    })
    // The resumed reply shows, under the turn the rows already hold, once.
    expect(screen.getByText("Noted: red.")).toBeTruthy()
    expect(screen.getAllByText("I asked.")).toHaveLength(1)
  })

  it("offers Continue on a reply the model's limit cut, and continues the thread", async () => {
    stubRows([
      message("m1", 1, "assistant", "It stops mid-sen", { cutBy: "length" }),
      message("m0", 0, "user", "question"),
    ])
    const done = runningThread("t-24")
    done.properties = { status: "ok", provider: "anthropic" }
    mount("t-24", { threadRecord: done })
    await waitFor(() =>
      expect(screen.getByText("It stops mid-sen")).toBeTruthy()
    )
    expect(
      screen.getByText("The reply stopped at the model’s limit.")
    ).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    expect(continues.map((c) => c.thread)).toEqual(["t-24"])
    expect(calls).toHaveLength(0)
  })

  it("says nothing under a reply the model finished", async () => {
    stubRows([
      message("m1", 1, "assistant", "All of it."),
      message("m0", 0, "user", "question"),
    ])
    const done = runningThread("t-25")
    done.properties = { status: "ok" }
    mount("t-25", { threadRecord: done })
    await waitFor(() => expect(screen.getByText("All of it.")).toBeTruthy())
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull()
  })

  it("starts its overlay over on a server that sends no positions", async () => {
    agentsRevision = 4
    stubRows([message("m0", 0, "user", "question")])
    mount("t-26", { threadRecord: runningThread("t-26") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-26" })
      attaches[0].onEvent({ kind: "delta", text: "half a ", turn: 1 })
      attaches[0].onDone?.()
    })
    await waitFor(() => expect(attaches).toHaveLength(2), { timeout: 3000 })
    act(() => {
      attaches[1].onEvent({ kind: "thread", thread: "t-26" })
      attaches[1].onEvent({ kind: "delta", text: "half a reply", turn: 1 })
    })
    // Appended to an overlay that was emptied first, it reads once.
    expect(screen.getAllByText("half a reply")).toHaveLength(1)
    expect(screen.queryByText("half a half a reply")).toBeNull()
  })
})

describe("work that goes on by itself", () => {
  const went = JSON.stringify({
    event: "workContinued",
    reason: "turn_limit",
    next: "Do the open steps of the plan.",
    openSteps: 2,
  })
  const rows = () => [
    message("w1", 2, "system", went),
    message("m1", 1, "assistant", "half of it"),
    message("m0", 0, "user", "question"),
  ]
  function settledThread(id: string, properties: Record<string, unknown>) {
    const thread = runningThread(id)
    thread.properties = { finishedAt: "2026-10-17T10:00:00Z", ...properties }
    return thread
  }

  it("follows a run to the one its work goes on in", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-60", { threadRecord: runningThread("t-60") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "delta", text: "half of it", turn: 1, at: 0 })
      attaches[0].onEvent({
        kind: "done",
        result: {
          ...settled,
          thread: "t-60",
          status: "overbudget",
          cause: "turn_limit",
          continues: true,
        },
      })
      attaches[0].onDone?.()
    })
    await waitFor(() => expect(attaches).toHaveLength(2))
    expect(attaches[1].thread).toBe("t-60")
    act(() => {
      attaches[1].onEvent({ kind: "thread", thread: "t-60" })
      attaches[1].onEvent({ kind: "delta", text: "the rest", turn: 3, at: 0 })
    })
    expect(screen.getByText("the rest")).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull()
  })

  it("offers no Continue while the next run is awaited, and stops it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.setSystemTime(new Date("2026-10-17T10:01:00Z"))
    stubRows(rows())
    mount("t-61", {
      threadRecord: settledThread("t-61", {
        status: "overbudget",
        cause: "turn_limit",
      }),
    })
    await waitFor(() =>
      expect(
        screen.getByText(
          "This run reached its limit. Helper goes on by itself with 2 steps left."
        )
      ).toBeTruthy()
    )
    expect(screen.getByText("Starting the next run…")).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull()
    expect(screen.queryByText(/ran out of room/)).toBeNull()
    // Nothing runs, so a message can be sent as well as the stop.
    expect(screen.getByRole("button", { name: "Send" })).toBeTruthy()

    let answered: (value: unknown) => void = () => {}
    stopAnswer = () => new Promise((resolve) => (answered = resolve))
    const reads = vi.mocked(fetch).mock.calls.length
    fireEvent.click(screen.getAllByRole("button", { name: "Stop" })[0])
    expect(stops).toEqual(["t-61"])
    await act(async () => answered({}))
    // Nothing streamed, so the stop's own answer has the rows read again.
    await waitFor(() =>
      expect(vi.mocked(fetch).mock.calls.length).toBeGreaterThan(reads)
    )
    expect(screen.queryByText("Stopping…")).toBeNull()
  })

  it("shows no failure for an outage the work goes on after", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.setSystemTime(new Date("2026-10-17T10:01:00Z"))
    stubRows(rows())
    mount("t-62", {
      threadRecord: settledThread("t-62", {
        status: "error",
        cause: "provider_overloaded",
      }),
    })
    await waitFor(() =>
      expect(
        screen.getByText("The next run starts within a few minutes.")
      ).toBeTruthy()
    )
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull()
    // The run may never start (a spend cap refuses it), and nothing tells the
    // page: past the time it takes, the chat offers to go on.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5 * 60_000)
    })
    expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy()
    expect(
      screen.queryByText("The next run starts within a few minutes.")
    ).toBeNull()
  })

  it("says that a chat waits at a spend cap, until when, and stops it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.setSystemTime(new Date("2026-10-17T10:01:00Z"))
    stubRows(rows())
    const thread = settledThread("t-65", {
      status: "overbudget",
      cause: "turn_limit",
      paused: {
        limitKind: "agent_cap",
        retryAt: "2026-10-17T11:00:00Z",
        reason: "raw words",
      },
    })
    mount("t-65", { threadRecord: thread })
    const note = (await screen.findByText("This chat is paused."))
      .parentElement!
    expect(note.textContent).toContain(
      "Helper has reached its daily spend cap. Helper goes on by itself around 14:00, or a few minutes after you raise the cap."
    )
    expect(screen.getByText("Change the cap").dataset.to).toBe("/agents/$id")
    // It neither starts now nor needs to be continued.
    expect(screen.queryByText("Starting the next run…")).toBeNull()
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull()
    expect(screen.queryByText(/ran out of room|raw words/)).toBeNull()
    expect(screen.getByRole("button", { name: "Send" })).toBeTruthy()
    // An open page says so once the time has come.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60 * 60_000)
    })
    expect(note.textContent).toContain(
      "Helper goes on by itself within a few minutes."
    )
    fireEvent.click(screen.getAllByRole("button", { name: "Stop" })[0])
    expect(stops).toEqual(["t-65"])
  })

  it("says that a chat is paused before what its last run left open", async () => {
    // A message sent while the last run worked, and the run it would start.
    stubRows([
      message("m2", 2, "user", "and this?"),
      message("m1", 1, "assistant", "an answer"),
      message("m0", 0, "user", "question"),
    ])
    mount("t-66", {
      threadRecord: settledThread("t-66", {
        status: "ok",
        paused: { limitKind: "repository_cap", reason: "raw words" },
      }),
    })
    expect(await screen.findByText("This chat is paused.")).toBeTruthy()
    expect(screen.queryByText(/hasn’t answered your last message/)).toBeNull()
    expect(screen.getByText("Change the cap").dataset.to).toBe("/settings")
  })

  it("shows no failure for a run that says its work goes on", async () => {
    for (const continues of [true, false]) {
      stubRows([message("m0", 0, "user", "question")])
      const id = `t-64-${continues}`
      attaches.length = 0
      const view = mount(id, { threadRecord: runningThread(id) })
      await waitFor(() => expect(attaches).toHaveLength(1))
      act(() =>
        attaches[0].onError?.(
          new TurnFailedError(
            "llm: overloaded",
            "provider_overloaded",
            undefined,
            {},
            continues
          )
        )
      )
      await waitFor(() => expect(attaches).toHaveLength(2))
      act(() => {
        attaches[1].onEvent({ kind: "idle", status: "error" })
        attaches[1].onDone?.()
      })
      await act(() => new Promise((r) => setTimeout(r, 120)))
      expect(
        screen.queryAllByRole("button", { name: "Try again" })
      ).toHaveLength(continues ? 0 : 1)
      view.unmount()
    }
  })

  it("offers Continue once the work was stopped between its runs", async () => {
    stubRows(rows())
    mount("t-63", {
      threadRecord: settledThread("t-63", {
        status: "stopped",
        cause: "requested",
        finishedAt: "2026-10-17T10:00:09Z",
      }),
    })
    fireEvent.click(await screen.findByRole("button", { name: "Continue" }))
    expect(continues.map((c) => c.thread)).toEqual(["t-63"])
  })
})

describe("a server from before a message could name its id", () => {
  beforeEach(() => {
    agentsRevision = 2
  })

  it("sends without an id, and never sends again on its own", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-8")
    await waitFor(() => expect(screen.getByText("question")).toBeTruthy())
    type("one more thing")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    // The server refuses a body field it does not know.
    expect(calls[0].messageId).toBeUndefined()
    act(() =>
      calls[0].onError?.(
        new TransportError("the connection failed before the server answered")
      )
    )
    const note = await screen.findByRole("alert")
    expect(note.textContent).toContain("may not have arrived")
    expect(note.textContent).toContain("Look for it in the chat")
    expect(screen.queryByRole("button", { name: "Send again" })).toBeNull()
    expect(
      screen.getByRole("button", { name: "Copy your message" })
    ).toBeTruthy()
    await act(() => new Promise((r) => setTimeout(r, 120)))
    expect(calls).toHaveLength(1)
  })

  it("goes on by sending the words, since the server has no continue", async () => {
    stubRows([])
    const cut = runningThread("t-9")
    cut.properties = { status: "stopped", reason: "stopped by its owner" }
    mount("t-9", { threadRecord: cut })
    await act(() => new Promise((r) => setTimeout(r, 0)))
    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    expect(continues).toHaveLength(0)
    expect(calls).toHaveLength(1)
    expect(calls[0].message).toBe("Continue where you left off.")
    expect(calls[0].messageId).toBeUndefined()
  })
})

describe("a message sent while a turn runs", () => {
  beforeEach(() => {
    agentsRevision = 6
  })

  /** The waiting messages' marks, and the bubbles drawn as waiting. */
  const marks = () => document.querySelectorAll("[data-slot=queued-mark]")
  const waiting = () => document.querySelectorAll("[data-queued]")
  /** The page's text, to read what is drawn above what. */
  const page = () => document.body.textContent ?? ""

  /** A chat with one stored exchange, and a turn this page sent running. */
  async function running(thread = "t-30") {
    stubRows([
      message("m1", 1, "assistant", "an answer"),
      message("m0", 0, "user", "question"),
    ])
    mount(thread)
    await waitFor(() => expect(screen.getByText("an answer")).toBeTruthy())
    type("list my tasks")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() => calls[0].onEvent({ kind: "thread", thread }))
  }

  /** Sends `text` into the running turn, and has the server take it. */
  function sendMeanwhile(text: string) {
    type(text)
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    const call = calls[calls.length - 1]
    act(() => call.onEvent({ kind: "thread", thread: call.thread ?? "" }))
    return call
  }

  it("keeps the composer usable beside Stop, and sends into the running thread", async () => {
    await running()
    // Send stays, beside the composer's Stop and the header's.
    expect(screen.getAllByRole("button", { name: "Stop" })).toHaveLength(1)
    const box = screen.getByRole<HTMLTextAreaElement>("textbox")
    expect(box.disabled).toBe(false)
    expect(box.placeholder).toBe("Add to what Helper is working on…")
    expect(screen.queryByText(/Waiting for the previous turn/)).toBeNull()

    const call = sendMeanwhile("only the open ones")
    // The same send as any other: the thread, the text, an id of its own.
    expect(calls).toHaveLength(2)
    expect(call.thread).toBe("t-30")
    expect(call.message).toBe("only the open ones")
    expect(call.messageId).toBeTruthy()
    expect(call.messageId).not.toBe(calls[0].messageId)
    expect(box.value).toBe("")
    // The turn it joined goes on: nothing was reset, and Stop is still there.
    expect(screen.getByText("list my tasks")).toBeTruthy()
    expect(screen.getAllByRole("button", { name: "Stop" })).toHaveLength(1)
  })

  it("shows the message as queued until the model is handed it, then as any message", async () => {
    await running()
    act(() =>
      calls[0].onEvent({ kind: "delta", text: "Looking", turn: 3, at: 0 })
    )
    const call = sendMeanwhile("only the open ones")
    expect(screen.getByText("only the open ones")).toBeTruthy()
    expect(marks()).toHaveLength(1)
    expect(marks()[0].textContent).toBe("Queued")
    expect(waiting()).toHaveLength(1)

    // What the turn does meanwhile happened before the model read it, and
    // is drawn above it: the rest of the reply, and a call it makes.
    act(() => {
      calls[0].onEvent({
        kind: "messageQueued",
        id: call.messageId,
        turn: 4,
        text: "only the open ones",
      })
      calls[0].onEvent({ kind: "delta", text: " them up.", turn: 3, at: 7 })
      calls[0].onEvent({
        kind: "toolStarted",
        id: "call_0",
        tool: "query",
        args: "{}",
        turn: 5,
      })
    })
    expect(screen.getAllByText("only the open ones")).toHaveLength(1)
    expect(marks()).toHaveLength(1)
    expect(page().indexOf("Looking them up.")).toBeLessThan(
      page().indexOf("only the open ones")
    )

    act(() => {
      calls[0].onEvent({ kind: "messageTaken", id: call.messageId, turn: 4 })
      calls[0].onEvent({ kind: "delta", text: "Two are open.", turn: 6, at: 0 })
    })
    // Taken: an ordinary message, with the reply that read it under it.
    expect(marks()).toHaveLength(0)
    expect(waiting()).toHaveLength(0)
    expect(page().indexOf("only the open ones")).toBeLessThan(
      page().indexOf("Two are open.")
    )
    expect(screen.queryByText(/reads your message at its next step/)).toBeNull()
  })

  it("says what a stop does to a queued message, before and after it", async () => {
    await running()
    sendMeanwhile("not that one")
    expect(
      screen.getByText(
        "Helper reads your message at its next step. If you stop it first, the message stays here and is read when you continue."
      )
    ).toBeTruthy()
    sendMeanwhile("the other one")
    expect(
      screen.getByText(
        "Helper reads your 2 messages at its next step. If you stop it first, they stay here and are read when you continue."
      )
    ).toBeTruthy()
    // A stop on its way takes no more messages.
    fireEvent.click(screen.getAllByRole("button", { name: "Stop" })[0])
    expect(stops).toEqual(["t-30"])
    expect(screen.queryByRole("button", { name: "Send" })).toBeNull()
  })

  it("says a stopped turn left the last message unread, and that Continue reads it", async () => {
    stubRows([
      message("q1", 2, "user", "not that one"),
      message("m1", 1, "assistant", "partial"),
      message("m0", 0, "user", "question"),
    ])
    const stopped = runningThread("t-31")
    stopped.properties = { status: "stopped", cause: "requested" }
    mount("t-31", { threadRecord: stopped })
    await waitFor(() => expect(screen.getByText("not that one")).toBeTruthy())
    expect(
      screen.getByText("Helper was stopped before it finished.")
    ).toBeTruthy()
    expect(
      screen.getByText(
        "It hasn’t read your last message. Continue, and it will."
      )
    ).toBeTruthy()
    // A stored message is a message like any other: nothing is queued.
    expect(marks()).toHaveLength(0)
    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    expect(continues.map((c) => c.thread)).toEqual(["t-31"])
    expect(calls).toHaveLength(0)
  })

  it("offers Continue on a finished turn whose last message got no reply", async () => {
    stubRows([
      message("q1", 2, "user", "and the notes?"),
      message("m1", 1, "assistant", "All of it."),
      message("m0", 0, "user", "question"),
    ])
    const done = runningThread("t-32")
    done.properties = { status: "ok" }
    mount("t-32", { threadRecord: done })
    await waitFor(() => expect(screen.getByText("and the notes?")).toBeTruthy())
    expect(
      screen.getByText("Helper hasn’t answered your last message.")
    ).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    expect(continues.map((c) => c.thread)).toEqual(["t-32"])
  })

  it("follows a message the turn never read to the turn it starts", async () => {
    await running()
    const call = sendMeanwhile("and the notes?")
    act(() => {
      calls[0].onEvent({
        kind: "messageQueued",
        id: call.messageId,
        turn: 4,
        text: "and the notes?",
      })
      calls[0].onEvent({ kind: "delta", text: "No tasks.", turn: 3, at: 0 })
      calls[0].onEvent({
        kind: "done",
        result: { ...settled, thread: "t-30" },
      })
      calls[0].onDone?.()
    })
    // The turn ended on its own with the message unread: the page attaches
    // to the turn the message starts, and the composer is not released as
    // if the chat were idle.
    await waitFor(() => expect(attaches).toHaveLength(1))
    expect(attaches[0].thread).toBe("t-30")
    expect(marks()).toHaveLength(1)
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-30" })
      attaches[0].onEvent({
        kind: "messageTaken",
        id: call.messageId,
        turn: 4,
      })
      attaches[0].onEvent({ kind: "delta", text: "No notes.", turn: 5, at: 0 })
    })
    expect(marks()).toHaveLength(0)
    expect(screen.getAllByText("and the notes?")).toHaveLength(1)
    expect(page().indexOf("and the notes?")).toBeLessThan(
      page().indexOf("No notes.")
    )
  })

  it("reads a reply past the message as the model having read it, when no event said so", async () => {
    await running()
    const call = sendMeanwhile("only the open ones")
    act(() => {
      calls[0].onEvent({
        kind: "messageQueued",
        id: call.messageId,
        turn: 4,
        text: "only the open ones",
      })
      // A tool event past it says nothing: the call was already under way.
      calls[0].onEvent({
        kind: "toolFinished",
        id: "call_0",
        tool: "query",
        ok: true,
        output: "{}",
        turn: 5,
      })
    })
    expect(marks()).toHaveLength(1)
    act(() =>
      calls[0].onEvent({ kind: "delta", text: "Two are open.", turn: 6, at: 0 })
    )
    expect(marks()).toHaveLength(0)
  })

  it("takes a refused message out and puts it back in the composer", async () => {
    await running()
    type("too late")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(marks()).toHaveLength(1)
    act(() =>
      calls[1].onError?.(
        new ApiError("conflict", "thread t-30 already has a running turn", 409)
      )
    )
    expect(marks()).toHaveLength(0)
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe(
      "too late"
    )
    expect(screen.getByRole("alert").textContent).toContain(
      "already has a running turn"
    )
    // The turn it was sent into is untouched.
    expect(screen.getAllByRole("button", { name: "Stop" })).toHaveLength(1)
  })

  it("sends an unanswered one again under the same id", async () => {
    await running()
    type("did it arrive?")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    act(() =>
      calls[1].onError?.(
        new TransportError("the connection failed before the server answered")
      )
    )
    await waitFor(() => expect(calls).toHaveLength(3))
    expect(calls[2].messageId).toBe(calls[1].messageId)
    expect(calls[2].thread).toBe("t-30")
    expect(marks()).toHaveLength(1)
  })

  it("shows a message another window sent into the turn", async () => {
    stubRows([message("m0", 0, "user", "question")])
    mount("t-33", { threadRecord: runningThread("t-33") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-33" })
      attaches[0].onEvent({ kind: "delta", text: "Working", turn: 1, at: 0 })
      attaches[0].onEvent({
        kind: "messageQueued",
        id: "from-the-phone",
        turn: 2,
        text: "also the notes",
      })
    })
    expect(screen.getByText("also the notes")).toBeTruthy()
    expect(marks()).toHaveLength(1)
  })

  it("leaves a message the rows already answer to the rows", async () => {
    stubRows([
      message("m3", 3, "assistant", "Two are open."),
      message("q1", 2, "user", "only the open ones"),
      message("m1", 1, "assistant", "Looking."),
      message("m0", 0, "user", "question"),
    ])
    mount("t-34", { threadRecord: runningThread("t-34") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() => {
      attaches[0].onEvent({ kind: "thread", thread: "t-34" })
      attaches[0].onEvent({
        kind: "messageQueued",
        id: "q1",
        turn: 2,
        text: "only the open ones",
      })
      attaches[0].onEvent({ kind: "messageTaken", id: "q1", turn: 2 })
    })
    // Once, where the rows have it, above the reply that read it.
    expect(screen.getAllByText("only the open ones")).toHaveLength(1)
    expect(marks()).toHaveLength(0)
    expect(page().indexOf("only the open ones")).toBeLessThan(
      page().indexOf("Two are open.")
    )
  })

  it("holds the composer shut while a turn runs on a server that takes no message meanwhile", async () => {
    agentsRevision = 5
    await running()
    expect(screen.queryByRole("button", { name: "Send" })).toBeNull()
    type("something")
    fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" })
    expect(calls).toHaveLength(1)
  })

  it("loads earlier messages when a transcript page returns a continuation cursor", async () => {
    const fetchMock = vi.fn(async (input: string) => {
      const url = String(input)
      if (url.includes("llm%2Fmessage") && !url.includes("after=")) {
        return new Response(
          JSON.stringify({
            records: [
              message("m3", 3, "assistant", "Newest answer"),
              message("m2", 2, "user", "Newest question"),
            ],
            cursor: "cur-older",
          }),
          { status: 200 }
        )
      }
      if (url.includes("llm%2Fmessage") && url.includes("after=cur-older")) {
        return new Response(
          JSON.stringify({
            records: [
              message("m1", 1, "assistant", "Earlier answer"),
              message("m0", 0, "user", "Earlier question"),
            ],
          }),
          { status: 200 }
        )
      }
      return new Response(JSON.stringify({ records: [] }), { status: 200 })
    })
    vi.stubGlobal("fetch", fetchMock)
    mount("t-paged")
    await screen.findByText("Newest answer")
    const loadMore = screen.getByRole("button", {
      name: "Load earlier messages",
    })
    fireEvent.click(loadMore)
    await screen.findByText("Earlier question")
    expect(screen.getByText("Earlier answer")).toBeTruthy()
    expect(
      screen.queryByRole("button", { name: "Load earlier messages" })
    ).toBeNull()
    expect(page().indexOf("Earlier question")).toBeLessThan(
      page().indexOf("Newest answer")
    )
  })
})

/** A conversation the page remounts by thread, as the agents page does. */
function Keyed({ thread }: { thread: string }) {
  const [draft] = useState(() => createDraft())
  return (
    <Conversation
      key={thread}
      agentId="helper"
      thread={thread}
      title="Chat"
      onThread={() => {}}
      draft={draft}
    />
  )
}

function type(text: string) {
  fireEvent.change(screen.getByRole("textbox"), { target: { value: text } })
}

function message(
  id: string,
  turn: number,
  role: string,
  content: string,
  more: { cutBy?: string } = {}
) {
  return {
    id,
    kind: "substrate.reamde.dev/llm/message",
    properties: { turn, role, content, ...more },
    labels: {},
    version: 1,
    createdAt: "2026-10-17T10:00:00Z",
    updatedAt: "2026-10-17T10:00:00Z",
  }
}

/** Every records read answers these rows, newest first. */
function stubRows(records: ReturnType<typeof message>[]) {
  vi.stubGlobal(
    "fetch",
    vi.fn(
      async () => new Response(JSON.stringify({ records }), { status: 200 })
    )
  )
}

function runningThread(id: string): SubstrateRecord {
  return {
    id,
    kind: "substrate.reamde.dev/llm/thread",
    properties: { status: "running" },
    labels: {},
    version: 1,
    createdAt: "2026-10-17T10:00:00Z",
    updatedAt: "2026-10-17T10:00:00Z",
  }
}

describe("calls that wait for the owner", () => {
  const APPROVAL = "substrate.reamde.dev/llm/approval"
  const thread = (id: string) => ({
    ref: `substrate.reamde.dev/llm/thread/${id}`,
  })

  function approval(id: string, state: string, more: object = {}) {
    return {
      id,
      kind: APPROVAL,
      properties: {
        state,
        tool: "send_mail",
        agent: {
          ref: "substrate.reamde.dev/core/agent/example.com/desk/helper",
        },
        thread: thread("t-60"),
        arguments: { subject: id },
        ...more,
      },
      labels: {},
      version: 2,
      createdAt: "2026-10-17T10:00:00Z",
      updatedAt: "2026-10-17T10:00:00Z",
    }
  }

  /** A turn that asked for a call and went on: its row, then the reply. */
  const rows = [
    message("m3", 3, "assistant", "It waits for you."),
    {
      ...message("m2", 2, "tool", "waits for the owner"),
      properties: {
        turn: 2,
        role: "tool",
        content: "waits for the owner",
        toolCallId: "c1",
        name: "send_mail",
        changes: [{ seq: 4, op: "put", kind: APPROVAL, id: "own" }],
      },
    },
    {
      ...message("m1", 1, "assistant", ""),
      properties: {
        turn: 1,
        role: "assistant",
        content: "",
        toolCalls: [{ id: "c1", name: "send_mail", arguments: "{}" }],
      },
    },
    message("m0", 0, "user", "send it"),
  ]

  /** The chat's rows, and its approvals as they stand now. `listed` is what
   * the read of the open ones knows of. The answer says that one moved. */
  function serve(
    approvals: () => ReturnType<typeof approval>[],
    { listed = approvals, messages = () => rows, watch = {} } = {}
  ) {
    const feeds: ReadableStreamDefaultController<Uint8Array>[] = []
    const line = (value: unknown) =>
      new TextEncoder().encode(JSON.stringify(value) + "\n")
    const sent: { seq: number }[] = []
    let seq = 1
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(String(input), "https://example.test")
        if (url.pathname.endsWith("/changes"))
          return new Response(
            new ReadableStream<Uint8Array>({
              start(feed) {
                // A stream opened again is told what it missed.
                const from = Number(url.searchParams.get("from") ?? seq)
                feeds.push(feed)
                feed.enqueue(line({ bookmark: from, generation: "g" }))
                for (const row of sent)
                  if (row.seq > from) feed.enqueue(line(row))
              },
            }),
            { headers: { "content-type": "application/x-ndjson" } }
          )
        if (url.pathname.endsWith("/llm/watch/w1"))
          return Response.json({ id: "w1", version: 1, properties: watch })
        const [, id] = url.pathname.split("/llm/approval/")
        if (id) {
          const one = approvals().find((a) => a.id === id)
          return one
            ? Response.json(one)
            : Response.json({ error: { code: "not_found" } }, { status: 404 })
        }
        const filter = JSON.parse(url.searchParams.get("filter") ?? "{}")
        const kind = filter.kinds?.[0]
        const open: string[] = filter.properties?.state?.in ?? []
        return Response.json({
          records:
            kind === APPROVAL
              ? listed().filter((a) => open.includes(a.properties.state))
              : kind?.endsWith("/message") || url.pathname.includes("/message")
                ? messages()
                : [],
          head: 1,
          included: {},
        })
      })
    )
    return (id: string) => {
      seq += 1
      const row = {
        seq,
        ts: "2026-10-17T10:00:05Z",
        actor: "act-person",
        op: "put",
        kind: APPROVAL,
        recordId: id,
      }
      sent.push(row)
      feeds.forEach((feed) => feed.enqueue(line(row)))
    }
  }

  /** Where the first of two words stands against the second. */
  const comesAfter = (later: Element, earlier: Element) =>
    Boolean(
      earlier.compareDocumentPosition(later) & Node.DOCUMENT_POSITION_FOLLOWING
    )

  it("shows an open one after the last reply, where the chat opens, and an ended one at its row", async () => {
    let state = "pending"
    serve(() => [approval("own", state)])
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <Harness initialThread="t-60" />
      </QueryClientProvider>
    )
    const approve = await screen.findByRole("button", { name: "Approve" })
    const reply = screen.getByText("It waits for you.")
    expect(comesAfter(approve, reply)).toBe(true)
    expect(screen.getAllByText("Waiting for your approval")).toHaveLength(1)

    state = "done"
    await act(async () => {
      await client.invalidateQueries()
    })
    const ended = await screen.findByText("Approved and done")
    expect(comesAfter(screen.getByText("It waits for you."), ended)).toBe(true)
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
  })

  it("shows one after the last reply before the read of the open ones holds it", async () => {
    serve(() => [approval("own", "pending")], { listed: () => [] })
    mount("t-60")
    const approve = await screen.findByRole("button", { name: "Approve" })
    expect(comesAfter(approve, screen.getByText("It waits for you."))).toBe(
      true
    )
  })

  it("opens the change that a call proposes over the chat", async () => {
    serve(() => [
      approval("own", "pending", {
        tool: "coder_workspace_publish",
        mcp: {
          server: { ref: "substrate.reamde.dev/llm/mcpserver/worker" },
          sandbox: true,
          tool: "workspace_publish",
        },
        arguments: {
          task: "task123",
          title: "Count to two",
          review: [
            "Repository acme/widgets",
            "Base main at 0123456789abcdef0123456789abcdef01234567",
            "Branch substrate/task123",
            "Revision 3",
            "Verified true",
            "Check output SHA-256 " + "c".repeat(64),
            "",
            'File "src/app.ts" (100644 to 100644)',
            "@@ -1,1 +1,2 @@",
            '  "const x = 1"',
            '+ "const y = 2"',
          ].join("\n"),
        },
      }),
    ])
    mount("t-60")
    fireEvent.click(
      await screen.findByRole("button", { name: "Review the change" })
    )
    const page = await screen.findByRole("dialog", {
      name: "Review the change",
    })
    expect(page.textContent).toContain("src/app.ts")
    expect(page.textContent).toContain("Decline")
  })

  it("takes the decision away once it was made somewhere else", async () => {
    let state = "pending"
    const moved = serve(() => [approval("own", state)])
    mount("t-60")
    await screen.findByRole("button", { name: "Approve" })
    state = "denied"
    act(() => moved("own"))
    // On the call's line and on its card.
    expect(await screen.findAllByText("Declined")).toHaveLength(2)
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
  })

  it("hears that a command in the background has left the line, and its end", async () => {
    agentsRevision = 17
    const watch = {
      state: "active",
      attempts: 1,
      lastSummary: "Waiting in line (poll 1)",
    }
    const moved = serve(
      () => [
        approval("own", "done", {
          tool: "workspace_exec",
          mcp: {
            server: { ref: "substrate.reamde.dev/llm/mcpserver/worker" },
            sandbox: true,
            tool: "workspace_exec",
          },
          output:
            '<mcp-tool-result server="Worker" tool="workspace_exec">\n{"running":true,"watch":"w1"}\n</mcp-tool-result>',
        }),
      ],
      { watch }
    )
    mount("t-60")
    await screen.findByText("Approved, waiting in line")
    watch.lastSummary = "Running in background (poll 2)"
    act(() => moved("w1"))
    await screen.findByText("Approved, running in the background")
    watch.state = "completed"
    act(() => moved("w1"))
    await screen.findByText("Approved and done")
  })

  it("keeps a call that has ended below until the run that asked it has a row for it", async () => {
    let approvals: ReturnType<typeof approval>[] = []
    let messages = rows.slice(-1)
    const moved = serve(() => approvals, { messages: () => messages })
    mount("t-60", { threadRecord: runningThread("t-60") })
    await waitFor(() => expect(attaches).toHaveLength(1))
    act(() =>
      attaches[0].onEvent({ kind: "delta", text: "On it.", turn: 1, at: 0 })
    )
    const below = () => screen.queryByRole("region", { name: "Approvals" })
    expect(below()).toBeNull()

    approvals = [approval("own", "pending")]
    act(() => moved("own"))
    await screen.findByRole("button", { name: "Approve" })
    approvals = [approval("own", "failed", { error: "no such address" })]
    act(() => moved("own"))
    await screen.findByText("Approved, but it didn’t work")
    expect(below()?.textContent).toContain("no such address")

    // The run ends and its rows are read: the card is at the call's row.
    messages = rows
    act(() => {
      attaches[0].onEvent({
        kind: "done",
        result: { ...settled, thread: "t-60" },
      })
      attaches[0].onDone?.()
    })
    await screen.findByText("It waits for you.")
    await waitFor(() => expect(below()?.textContent ?? "").toBe(""))
    const ended = screen.getByText("Approved, but it didn’t work")
    expect(comesAfter(screen.getByText("It waits for you."), ended)).toBe(true)
  })

  it("shows a sub-agent's as well, whose row is in another thread", async () => {
    serve(() => [
      approval("own", "pending"),
      approval("child", "pending", { requestedIn: thread("t-61") }),
    ])
    mount("t-60")
    await waitFor(() =>
      expect(screen.getAllByRole("button", { name: "Approve" })).toHaveLength(2)
    )
    const below = screen.getByRole("region", { name: "Approvals" })
    expect(below.textContent).toContain("own")
    expect(below.textContent).toContain("child")
  })

  it("says that one waits on the button down to it, also when it came while the reader was further up", async () => {
    let grow = () => {}
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(onResize: () => void) {
          grow = onResize
        }
        observe() {}
        disconnect() {}
      }
    )
    let approvals: ReturnType<typeof approval>[] = []
    serve(() => approvals)
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <Harness initialThread="t-60" />
      </QueryClientProvider>
    )
    const reply = await screen.findByText("It waits for you.")
    const scroller = reply.closest<HTMLElement>(".overflow-y-auto")!
    const height = { scrollHeight: 1000, clientHeight: 400 }
    for (const key of ["scrollHeight", "clientHeight"] as const)
      Object.defineProperty(scroller, key, { get: () => height[key] })

    // From the end to a little above it: nothing worth a button yet.
    scroller.scrollTop = 600
    fireEvent.scroll(scroller)
    scroller.scrollTop = 500
    fireEvent.scroll(scroller)
    expect(screen.queryByRole("button", { name: "Jump to latest" })).toBeNull()

    approvals = [approval("own", "pending")]
    await act(async () => {
      await client.invalidateQueries()
    })
    height.scrollHeight = 1300
    act(() => grow())
    const down = await screen.findByRole("button", {
      name: "Waiting for your approval",
    })
    const scrolled = vi.fn()
    scroller.scrollTo = scrolled
    fireEvent.click(down)
    expect(scrolled).toHaveBeenCalledWith({ top: 1300, behavior: "smooth" })
    expect(
      screen.queryByRole("button", { name: "Waiting for your approval" })
    ).toBeNull()

    // A call that was approved and still runs asks for nothing.
    approvals = [approval("own", "running")]
    await act(async () => {
      await client.invalidateQueries()
    })
    scroller.scrollTop = 0
    fireEvent.scroll(scroller)
    expect(screen.getByRole("button", { name: "Jump to latest" })).toBeTruthy()
  })

  it("follows a reply that grows before its own scroll reports, until the reader moves up", async () => {
    let grow = () => {}
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(onResize: () => void) {
          grow = onResize
        }
        observe() {}
        disconnect() {}
      }
    )
    serve(() => [])
    mount("t-60")
    const reply = await screen.findByText("It waits for you.")
    const scroller = reply.closest<HTMLElement>(".overflow-y-auto")!
    let height = 1000
    let top = 0
    Object.defineProperties(scroller, {
      scrollHeight: { get: () => height },
      clientHeight: { get: () => 400 },
      scrollTop: {
        get: () => top,
        set: (to: number) => {
          top = Math.max(0, Math.min(to, height - 400))
        },
      },
    })
    const latest = () =>
      screen.queryByRole("button", { name: "Jump to latest" })

    act(() => grow())
    expect(top).toBe(600)
    // The rest of the reply is there before the browser reports that scroll.
    height = 1500
    fireEvent.scroll(scroller)
    expect(latest()).toBeNull()
    act(() => grow())
    expect(top).toBe(1100)

    scroller.scrollTop = 700
    fireEvent.scroll(scroller)
    expect(latest()).toBeTruthy()
    height = 1900
    act(() => grow())
    expect(top).toBe(700)

    // Back at the end, it follows again.
    scroller.scrollTop = 1500
    fireEvent.scroll(scroller)
    expect(latest()).toBeNull()
    height = 2300
    act(() => grow())
    expect(top).toBe(1900)
  })
})

describe("session configuration (revision 12)", () => {
  function stubSessionApis() {
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const url = new URL(String(input), "https://example.test")
      if (url.pathname.endsWith("/api/v1/operator/defaults")) {
        return new Response(null, { status: 404 })
      }
      if (!url.pathname.endsWith("/api/v1/records")) {
        return Response.json({ records: [], head: 1 })
      }
      const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
        kinds?: string[]
        implements?: string
      }
      if (filter.implements) {
        return Response.json({
          records: [
            {
              id: "gh-1",
              kind: "providers.substrate.reamde.dev/github/account",
              properties: { login: "work-gh", tokenStatus: "connected" },
              labels: {},
              version: 1,
              createdAt: "2026-12-01T00:00:00Z",
              updatedAt: "2026-12-01T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      const kind = filter.kinds?.[0] ?? ""
      if (kind.endsWith("/core/kind")) {
        return Response.json({
          records: [
            {
              id: "providers.substrate.reamde.dev/github/account",
              kind,
              properties: {
                authority: "providers.substrate.reamde.dev",
                package: "github",
                names: { singular: "account" },
              },
              labels: {},
              version: 1,
              createdAt: "2026-12-01T00:00:00Z",
              updatedAt: "2026-12-01T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      if (kind.endsWith("/llm/provider")) {
        return Response.json({
          records: [
            {
              id: "anthropic",
              kind,
              properties: {
                name: "Anthropic",
                wire: "anthropic",
                apiKey: "set",
              },
              labels: {},
              version: 1,
              createdAt: "2026-12-01T00:00:00Z",
              updatedAt: "2026-12-01T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      if (kind.endsWith("/llm/model")) {
        return Response.json({
          records: [
            {
              id: "m-sonnet",
              kind,
              properties: {
                provider: {
                  ref: "substrate.reamde.dev/llm/provider/anthropic",
                },
                model: "claude-sonnet",
                label: "Claude Sonnet",
              },
              labels: {},
              version: 1,
              createdAt: "2026-12-01T00:00:00Z",
              updatedAt: "2026-12-01T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      if (kind.endsWith("/llm/environment")) {
        return Response.json({
          records: [
            {
              id: "env-a",
              kind,
              properties: {
                label: "Worker A",
                provider: { ref: "substrate.reamde.dev/llm/mcpserver/env-a" },
                enabled: true,
                lifecycle: "ondemand",
                repository: "team/app",
                base: "main",
              },
              labels: {},
              version: 1,
              createdAt: "2026-12-01T00:00:00Z",
              updatedAt: "2026-12-01T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      if (kind.endsWith("/llm/mcpserver")) {
        return Response.json({
          records: [
            {
              id: "env-a",
              kind,
              properties: {
                preset: "sandbox",
                enabled: true,
                status: "connected",
                grantBinding: "b1",
                policy: { mode: "readwrite" },
                discoveredTools: [
                  { name: "workspace_open" },
                  { name: "workspace_read" },
                ],
              },
              labels: {},
              version: 1,
              createdAt: "2026-12-01T00:00:00Z",
              updatedAt: "2026-12-01T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      if (kind.endsWith("/llm/grant")) {
        return Response.json({
          records: [
            {
              id: "g1",
              kind,
              properties: {
                agent: { ref: "substrate.reamde.dev/core/agent/helper" },
                provider: { ref: "substrate.reamde.dev/llm/mcpserver/env-a" },
                binding: "b1",
                tools: ["workspace_open", "workspace_read"],
              },
              labels: {},
              version: 1,
              createdAt: "2026-12-01T00:00:00Z",
              updatedAt: "2026-12-01T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      return Response.json({ records: [], head: 1 })
    })
  }

  it("names no review for a new chat whose agent's own cannot be read", async () => {
    agentsRevision = 18
    stubSessionApis()
    const inner = globalThis.fetch
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) =>
      decodeURIComponent(String(input)).includes("/llm/agentoverride")
        ? Response.json(
            { error: { code: "internal", message: "Try later" } },
            { status: 500 }
          )
        : inner(input)
    )
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <Harness initialDraft="Fix the parser" />
      </QueryClientProvider>
    )
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Tool review for this chat, Agent’s setting",
      })
    )
    const choices = await screen.findAllByRole("menuitemradio")
    expect(
      choices.filter((el) => el.getAttribute("aria-checked") === "true")
    ).toEqual([])
    fireEvent.click(screen.getByRole("menuitemradio", { name: /^Default/ }))
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].autonomy).toBe("default")
  })

  it("shows the review the agent's new chats start with, and sends none for it", async () => {
    agentsRevision = 18
    stubSessionApis()
    const inner = globalThis.fetch
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const filter = new URL(
        String(input),
        "https://example.test"
      ).searchParams.get("filter")
      if (!filter?.includes("/llm/agentoverride")) return inner(input)
      const override = (id: string, agent: string, autonomy: string) => ({
        id,
        kind: "substrate.reamde.dev/llm/agentoverride",
        properties: {
          agent: { ref: `substrate.reamde.dev/core/agent/${agent}` },
          autonomy,
        },
        labels: {},
        version: 1,
        createdAt: "2026-12-01T00:00:00Z",
        updatedAt: "2026-12-01T00:00:00Z",
      })
      return Response.json({
        records: [
          override("a", "someone-else", "ask"),
          override("b", "helper", "auto"),
        ],
        head: 1,
      })
    })
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <Harness initialDraft="Fix the parser" />
      </QueryClientProvider>
    )
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    await screen.findByRole("button", {
      name: "Tool review for this chat, Auto",
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].autonomy).toBeUndefined()
  })

  it("begins with the environment that another page chose, and shows which", async () => {
    agentsRevision = 17
    stubSessionApis()
    mount(undefined, { initialDraft: "Fix it", startEnvironment: "env-a" })
    // Nothing is called unavailable before the environments were read.
    expect(screen.queryByText(/Environment unavailable/)).toBeNull()
    await screen.findByText("Worker A")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].environment).toBe("env-a")
  })

  it("keeps a withdrawn environment explicit until the owner chooses another", async () => {
    agentsRevision = 17
    stubSessionApis()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <Harness initialDraft="Keep this draft" />
      </QueryClientProvider>
    )
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(
      await screen.findByRole("button", {
        name: /Environment for this session/i,
      })
    )
    fireEvent.click(
      await screen.findByRole("menuitemradio", { name: /Worker A/i })
    )
    act(() => {
      client.setQueriesData(
        { queryKey: ["records", ["substrate.reamde.dev/llm/grant"]] },
        () => ({ records: [], head: 2 })
      )
    })
    const unavailable = await screen.findByRole("button", {
      name: /Environment for this session, Unavailable/,
    })
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
    ).toBe(true)
    fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" })
    expect(calls).toHaveLength(0)
    await waitFor(() =>
      expect(
        screen.queryByRole("menuitemradio", { name: /No sandbox/i })
      ).toBeNull()
    )
    fireEvent.click(unavailable)
    fireEvent.click(
      await screen.findByRole("menuitemradio", { name: /No sandbox/i })
    )
    await screen.findByRole("button", {
      name: /Environment for this session, No sandbox/i,
    })
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() =>
      expect(calls[0]).toMatchObject({
        environment: "@none",
        message: "Keep this draft",
      })
    )
  })

  it("forwards session model, reasoning, environment and handoff without an account filter, unblocking keyless agents and keeping retries identical", async () => {
    agentsRevision = 12
    stubSessionApis()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const onHandoffDone = vi.fn()
    function NewChat() {
      const [draft] = useState(() => createDraft())
      return (
        <Conversation
          agentId="helper"
          thread=""
          title="New chat"
          onThread={() => {}}
          draft={draft}
          keylessProvider="openai"
          handoffFrom="t-prev"
          onHandoffDone={onHandoffDone}
        />
      )
    }

    render(
      <QueryClientProvider client={client}>
        <NewChat />
      </QueryClientProvider>
    )

    // Initially blocked on keyless default provider until a runnable session model is chosen.
    type("Implement fix")
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
    ).toBe(true)

    await screen.findByRole("button", { name: /Model for this session/i })
    fireEvent.click(
      screen.getByRole("button", { name: /Model for this session/i })
    )
    fireEvent.click(
      await screen.findByRole("menuitemradio", { name: /Claude Sonnet/i })
    )
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Send" }).disabled
    ).toBe(false)

    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(
      screen.getByRole("button", { name: /Reasoning effort for this session/i })
    )
    fireEvent.click(screen.getByRole("menuitemradio", { name: "High" }))

    await screen.findByRole("button", {
      name: /Environment for this session/i,
    })
    fireEvent.click(
      screen.getByRole("button", { name: /Environment for this session/i })
    )
    fireEvent.click(
      await screen.findByRole("menuitemradio", { name: /Worker A/i })
    )

    expect(
      screen.queryByRole("button", { name: /Accounts for this session/i })
    ).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0]).toMatchObject({
      agent: "helper",
      message: "Implement fix",
      model: "m-sonnet",
      reasoningEffort: "high",
      environment: "env-a",
      handoffFrom: "t-prev",
    })

    expect(calls[0].accounts).toBeUndefined()
    // Stream fails before thread arrives. Retry keeps the selected settings.
    act(() => {
      calls[0].onError?.(new TransportError("connection dropped"))
    })
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1]).toMatchObject({
      messageId: calls[0].messageId,
      model: "m-sonnet",
      reasoningEffort: "high",
      environment: "env-a",
      handoffFrom: "t-prev",
    })

    act(() => {
      calls[1].onEvent({ kind: "thread", thread: "t-new" })
    })
    expect(onHandoffDone).toHaveBeenCalledOnce()
  })

  /** An open chat on `m-old`, of a provider with no key where `keyless`,
   * beside Claude Sonnet, which can run. */
  function openChat(keyless = false) {
    stubSessionApis()
    const inner = globalThis.fetch
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const res = await inner(input)
      if (!decodeURIComponent(String(input)).includes("/llm/model")) return res
      const body = (await res.json()) as { records: SubstrateRecord[] }
      const [sonnet] = body.records
      body.records.push({
        ...sonnet,
        id: "m-old",
        properties: {
          provider: {
            ref: `substrate.reamde.dev/llm/provider/${keyless ? "openai" : "anthropic"}`,
          },
          model: "old",
          label: "Old Model",
        },
      })
      return Response.json(body)
    })
    const threadRecord: SubstrateRecord = {
      id: "t-open",
      kind: "substrate.reamde.dev/llm/thread",
      version: 1,
      createdAt: "2026-12-01T00:00:00Z",
      updatedAt: "2026-12-01T00:00:00Z",
      labels: {},
      properties: { status: "ok", modelRecord: "m-old" },
    }
    function OpenChat() {
      const [draft] = useState(() => createDraft())
      return (
        <Conversation
          agentId="helper"
          thread="t-open"
          threadRecord={threadRecord}
          title="Open chat"
          onThread={() => {}}
          draft={draft}
          keylessProvider={keyless ? "openai" : undefined}
        />
      )
    }
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <OpenChat />
      </QueryClientProvider>
    )
  }

  async function chooseModel(name: RegExp) {
    await screen.findByText(/Old Model|Claude Sonnet/)
    fireEvent.click(
      screen.getByRole("button", { name: /Model for this session/i })
    )
    fireEvent.click(await screen.findByRole("menuitemradio", { name }))
  }

  const sendButton = () =>
    screen.getByRole<HTMLButtonElement>("button", { name: "Send" })

  it("sends another model chosen in an open chat with the next message only", async () => {
    agentsRevision = 22
    openChat()
    await screen.findByText("Old Model")
    fireEvent.click(
      screen.getByRole("button", { name: /Model for this session/i })
    )
    const current = await screen.findByRole("menuitemradio", {
      name: /Old Model/,
    })
    expect(current.getAttribute("aria-checked")).toBe("true")
    expect(
      screen.queryByRole("menuitemradio", { name: /Agent default/ })
    ).toBeNull()
    fireEvent.click(
      screen.getByRole("menuitemradio", { name: /Claude Sonnet/ })
    )

    type("Go on")
    fireEvent.click(sendButton())
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0]).toMatchObject({ thread: "t-open", model: "m-sonnet" })
    act(() => {
      calls[0].onEvent({ kind: "thread", thread: "t-open" })
      calls[0].onEvent({ kind: "done" })
      calls[0].onDone?.()
    })
    // The message is taken: the thread's own value shows again.
    await screen.findByText("Old Model")
    type("And again")
    await waitFor(() => expect(sendButton().disabled).toBe(false))
    fireEvent.click(sendButton())
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1].model).toBeUndefined()
  })

  it("names no model when the chat's own is chosen again", async () => {
    agentsRevision = 22
    openChat()
    await chooseModel(/Claude Sonnet/)
    await chooseModel(/Old Model/)
    type("Go on")
    fireEvent.click(sendButton())
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].model).toBeUndefined()
  })

  it("opens a chat whose model cannot run to another one, and gives back a refused message", async () => {
    agentsRevision = 22
    openChat(true)
    type("Go on")
    await screen.findByText("Old Model")
    expect(sendButton().disabled).toBe(true)
    await chooseModel(/Claude Sonnet/)
    expect(sendButton().disabled).toBe(false)

    fireEvent.click(sendButton())
    await waitFor(() => expect(calls).toHaveLength(1))
    act(() => {
      calls[0].onError?.(
        new ApiError("validation", "that model is not permitted", 400)
      )
    })
    expect(await screen.findByText(/that model is not permitted/)).toBeTruthy()
    expect(screen.getByRole<HTMLTextAreaElement>("textbox").value).toBe("Go on")
    // The choice stays for the next try.
    fireEvent.click(sendButton())
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1].model).toBe("m-sonnet")
  })

  it("keeps an open chat's model as plain text on a server that takes no other", async () => {
    agentsRevision = 21
    openChat()
    await screen.findByText("Old Model")
    expect(
      screen.queryByRole("button", { name: /Model for this session/i })
    ).toBeNull()
  })

  it("says once what an open chat keeps, and goes on with another agent from its name", async () => {
    agentsRevision = 12
    stubSessionApis()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const onHandoffToAgent = vi.fn()
    const threadRecord: SubstrateRecord = {
      id: "t-open",
      kind: "substrate.reamde.dev/llm/thread",
      version: 1,
      createdAt: "2026-12-01T00:00:00Z",
      updatedAt: "2026-12-01T00:00:00Z",
      labels: {},
      properties: {
        status: "ok",
        modelRecord: "m-sonnet",
        reasoningEffort: "medium",
        environment: { ref: "substrate.reamde.dev/llm/environment/env-a" },
        accounts: ["providers.substrate.reamde.dev/github/account/gh-1"],
        handedOffFrom: { ref: "substrate.reamde.dev/llm/thread/t-origin" },
      },
    }
    const agents: SubstrateRecord[] = [
      {
        id: "substrate.reamde.dev/assistant/moss",
        kind: "substrate.reamde.dev/core/agent",
        version: 1,
        createdAt: "2026-12-01T00:00:00Z",
        updatedAt: "2026-12-01T00:00:00Z",
        labels: {},
        properties: { purpose: "primary" },
      },
      {
        id: "substrate.reamde.dev/assistant/coder",
        kind: "substrate.reamde.dev/core/agent",
        version: 1,
        createdAt: "2026-12-01T00:00:00Z",
        updatedAt: "2026-12-01T00:00:00Z",
        labels: {},
        properties: { purpose: "primary" },
      },
    ]

    render(
      <QueryClientProvider client={client}>
        <Conversation
          agentId="substrate.reamde.dev/assistant/moss"
          allAgents={agents}
          thread="t-open"
          threadRecord={threadRecord}
          title="Debug session"
          onThread={() => {}}
          draft={createDraft()}
          onHandoffToAgent={onHandoffToAgent}
        />
      </QueryClientProvider>
    )

    expect(await screen.findAllByText("Claude Sonnet")).toHaveLength(1)
    expect(screen.getAllByText("Moss")).toHaveLength(1)
    expect(screen.getByText("From previous chat")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
    expect(await screen.findByText("Worker A")).toBeTruthy()
    expect(screen.getByText("Accounts it may use")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))

    expect(
      screen.queryByRole("button", { name: /Model for this session/i })
    ).toBeNull()
    expect(
      screen.queryByRole("button", { name: /Environment for this session/i })
    ).toBeNull()
    expect(
      screen.queryByRole("button", { name: /Accounts for this session/i })
    ).toBeNull()

    fireEvent.click(
      screen.getByRole("button", { name: /continue with another agent/ })
    )
    fireEvent.click(
      await screen.findByRole("button", { name: /Continue with Coder/i })
    )
    expect(onHandoffToAgent).toHaveBeenCalledWith(
      "substrate.reamde.dev/assistant/coder",
      "t-open"
    )
  })

  it("keeps the transcript scroller flex-sized and contained inside the clipped conversation column", async () => {
    const observed: Element[] = []
    vi.stubGlobal(
      "ResizeObserver",
      class {
        observe(el: Element) {
          observed.push(el)
        }
        disconnect() {}
      }
    )
    stubRows([
      message("m2", 1, "assistant", "Hello there"),
      message("m1", 0, "user", "Hi"),
    ])
    const { container } = mount("t-scroll")
    await screen.findByText("Hello there")

    const convRoot = container.firstElementChild as HTMLElement
    expect(Array.from(convRoot.classList)).toEqual(
      expect.arrayContaining([
        "flex",
        "h-full",
        "min-h-0",
        "min-w-0",
        "flex-1",
        "flex-col",
        "overflow-hidden",
      ])
    )

    const header = convRoot.querySelector(":scope > header") as HTMLElement
    const footer = convRoot.querySelector(":scope > footer") as HTMLElement
    expect(Array.from(header.classList)).toEqual(
      expect.arrayContaining(["shrink-0", "min-w-0", "overflow-hidden"])
    )
    expect(footer.classList.contains("shrink-0")).toBe(true)

    const scroller = container.querySelector(".overflow-y-auto") as HTMLElement
    expect(scroller).toBeTruthy()
    expect(Array.from(scroller.classList)).toEqual(
      expect.arrayContaining([
        "min-h-0",
        "flex-1",
        "overflow-y-auto",
        "overscroll-contain",
      ])
    )
    expect(scroller.classList.contains("h-full")).toBe(false)

    const scrollWrap = scroller.parentElement as HTMLElement
    expect(Array.from(scrollWrap.classList)).toEqual(
      expect.arrayContaining([
        "relative",
        "flex",
        "min-h-0",
        "flex-1",
        "flex-col",
        "overflow-hidden",
      ])
    )

    const content = scroller.firstElementChild as HTMLElement
    expect(observed).toContain(content)
    expect(observed).toContain(scroller)
  })

  it("centers landing content inside the flex-sized conversation scroller", () => {
    const { container } = mount("")
    const convRoot = container.firstElementChild as HTMLElement
    const header = convRoot.querySelector(":scope > header") as HTMLElement
    expect(Array.from(header.classList)).toEqual(
      expect.arrayContaining(["shrink-0", "min-w-0", "overflow-hidden"])
    )
    const scroller = container.querySelector(".overflow-y-auto") as HTMLElement
    const landingContent = scroller.firstElementChild as HTMLElement
    expect(Array.from(landingContent.classList)).toEqual(
      expect.arrayContaining([
        "flex",
        "min-h-full",
        "flex-col",
        "justify-center",
      ])
    )
  })
})
