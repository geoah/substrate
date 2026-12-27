// @vitest-environment jsdom
/** What a keystroke and a streamed piece of a reply draw again in an open
 * chat: the composer, and the text that grew. Every other message keeps
 * what it drew. Counted here: the Markdown that is parsed, the replies that
 * are drawn, the folds of the stored rows, and the conversation itself. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"
import { useState, type ReactNode } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}))

/** Every text the Markdown reader was handed, in order. */
const parsed: string[] = []
vi.mock("@substrate/chat", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@substrate/chat")>()
  return {
    ...actual,
    ChatMessage: (props: Parameters<typeof actual.ChatMessage>[0]) => {
      parsed.push(props.text)
      return <actual.ChatMessage {...props} />
    },
  }
})

const drawn = vi.hoisted(() => ({ replies: 0, folds: 0, conversation: 0 }))
vi.mock("@/hooks/use-console-preferences", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/hooks/use-console-preferences")>()),
  // Each reply asks for it once as it is drawn, and so does each tool call.
  useTechnicalDetails: () => {
    drawn.replies++
    return [false, () => {}]
  },
}))
vi.mock("@/lib/api/transcript", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api/transcript")>()
  return {
    ...actual,
    transcriptOf: (...args: Parameters<typeof actual.transcriptOf>) => {
      drawn.folds++
      return actual.transcriptOf(...args)
    },
  }
})
vi.mock("@/components/agent/thread-heading", () => ({
  ThreadHeading: () => {
    drawn.conversation++
    return null
  },
}))

type ChatOpts = Parameters<typeof import("@/lib/api/agents").streamChat>[0]
const calls: ChatOpts[] = []
vi.mock("@/lib/api/agents", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/api/agents")>()),
  streamChat: (opts: ChatOpts) => {
    calls.push(opts)
    return { stop() {} }
  },
}))

vi.mock("@/lib/api/discovery", async (importOriginal) => {
  const doc = () => ({ features: [{ name: "agents", revision: 5 }] })
  return {
    ...(await importOriginal<typeof import("@/lib/api/discovery")>()),
    discoveryQueryOptions: {
      queryKey: ["discovery", "server"],
      queryFn: () => Promise.resolve(doc()),
      initialData: doc,
    },
  }
})

import { threadMessagesQueryOptions } from "@/lib/api/agents"
import { createDraft, type Draft } from "@/lib/draft"
import { Conversation } from "./conversation"

/** Six stored replies, each after a question, and one with a tool call. */
const stored = () =>
  Array.from({ length: 6 }, (_, i) => [
    {
      id: `q${i}`,
      kind: "substrate.reamde.dev/llm/message",
      createdAt: `2026-12-01T10:0${i}:00Z`,
      properties: { role: "user", content: `question ${i}`, turn: i * 2 },
    },
    {
      id: `a${i}`,
      kind: "substrate.reamde.dev/llm/message",
      createdAt: `2026-12-01T10:0${i}:30Z`,
      properties: { role: "assistant", content: `reply ${i}`, turn: i * 2 + 1 },
    },
  ])
    .flat()
    .reverse()

let frames: FrameRequestCallback[] = []
function frame() {
  const due = frames
  frames = []
  act(() => due.forEach((run) => run(0)))
}

function reset() {
  parsed.length = 0
  Object.assign(drawn, { replies: 0, folds: 0, conversation: 0 })
}

let draft: Draft
let client: QueryClient

function Page() {
  const [text] = useState(() => draft)
  return (
    <NuqsTestingAdapter>
      <Conversation
        agentId="helper"
        thread="t1"
        title="Chat"
        onThread={() => {}}
        draft={text}
      />
    </NuqsTestingAdapter>
  )
}

async function open() {
  render(
    <QueryClientProvider client={client}>
      <Page />
    </QueryClientProvider>
  )
  await screen.findByText("reply 5")
  // The reads around the transcript land after it.
  await act(() => new Promise((done) => setTimeout(done, 20)))
  reset()
}

/** Sends a message and names its thread, so its reply can stream. */
async function send() {
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "go on" } })
  fireEvent.click(screen.getByRole("button", { name: /send/i }))
  const { onEvent } = calls[0]
  await act(async () => onEvent({ kind: "thread", thread: "t1" }))
  frame()
  reset()
  return onEvent
}

beforeEach(() => {
  frames = []
  calls.length = 0
  reset()
  draft = createDraft()
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  vi.stubGlobal("requestAnimationFrame", (run: FrameRequestCallback) =>
    frames.push(run)
  )
  vi.stubGlobal("cancelAnimationFrame", (id: number) => {
    frames.splice(id - 1, 1, () => {})
  })
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = decodeURIComponent(String(input))
      if (url.includes("/changes")) return new Promise(() => {})
      return Response.json({
        records: url.includes("llm/message") ? stored() : [],
      })
    })
  )
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe("what an open chat draws again", () => {
  it("draws no message for a keystroke", async () => {
    await open()
    const box = screen.getByRole<HTMLTextAreaElement>("textbox")
    fireEvent.change(box, { target: { value: "h" } })
    fireEvent.change(box, { target: { value: "hi" } })
    expect(box.value).toBe("hi")
    expect(draft.get()).toBe("hi")
    expect(parsed).toEqual([])
    expect(drawn).toEqual({ replies: 0, folds: 0, conversation: 0 })
  })

  it("draws only the text that grew, a settled tool call before it or not", async () => {
    await open()
    const onEvent = await send()
    const call = { id: "c1", tool: "search", args: "{}", turn: 13 }
    act(() => {
      onEvent({ kind: "delta", text: "Looking.", turn: 12, at: 0 })
      onEvent({ kind: "toolStarted", ...call })
      onEvent({ kind: "toolFinished", ...call, ok: true, output: "{}" })
    })
    act(() => onEvent({ kind: "delta", text: "Here", turn: 14, at: 0 }))
    frame()
    reset()
    act(() => onEvent({ kind: "delta", text: " it is", turn: 14, at: 4 }))
    frame()
    expect(parsed).toEqual(["Here it is"])
    // The reply that grew, and none of the six above it.
    expect(drawn).toMatchObject({ replies: 1, folds: 0 })
  })

  it("draws the pieces that arrive before a frame once, and in order", async () => {
    await open()
    const onEvent = await send()
    for (const [i, text] of ["one ", "two ", "three"].entries())
      act(() => onEvent({ kind: "delta", text, turn: 12, at: i * 4 }))
    expect(parsed).toEqual([])
    frame()
    expect(parsed).toEqual(["one two three"])
  })

  it("draws a waiting piece with the event after it, and never late", async () => {
    await open()
    const onEvent = await send()
    act(() => onEvent({ kind: "delta", text: "First.", turn: 12, at: 0 }))
    act(() =>
      onEvent({
        kind: "toolStarted",
        id: "c1",
        tool: "search",
        args: "{}",
        turn: 13,
      })
    )
    expect(screen.getByText("First.")).toBeTruthy()
    reset()
    frame()
    expect(parsed).toEqual([])
  })

  it("draws each piece at once in a hidden page, which has no frames", async () => {
    await open()
    const onEvent = await send()
    vi.spyOn(document, "hidden", "get").mockReturnValue(true)
    act(() => onEvent({ kind: "delta", text: "unseen", turn: 12, at: 0 }))
    expect(screen.getByText("unseen")).toBeTruthy()
  })

  it("draws no message when a read brings the same rows, and one that changed", async () => {
    await open()
    const { queryKey } = threadMessagesQueryOptions("t1")
    const put = (records: ReturnType<typeof stored>) =>
      act(async () => {
        client.setQueryData(
          queryKey,
          (page) => page && { ...page, records: records as never }
        )
        await new Promise((done) => setTimeout(done, 5))
      })
    await put(stored())
    expect(parsed).toEqual([])
    expect(drawn.replies).toBe(0)
    const moved = stored()
    moved[4].properties.content = "reply 3, corrected"
    await put(moved)
    expect(parsed).toEqual(["reply 3, corrected"])
    expect(drawn).toMatchObject({ replies: 1, folds: 1 })
  })
})
