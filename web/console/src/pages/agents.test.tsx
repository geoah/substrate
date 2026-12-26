// @vitest-environment jsdom
/** A new chat is new: once a new chat's run has named its thread, starting
 * another chat with the same agent opens a fresh conversation rather than the
 * one the first run adopted. The chats column's narrowing follows `?agent=`,
 * outlives reading one of its chats, and names New chat's agent. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"
import { useState, type ReactNode } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

let mounts = 0

vi.mock("@/components/agent/conversation", () => ({
  Conversation: (props: {
    thread: string
    agentId?: string
    startEnvironment?: string
    onThread: (thread: string) => void
    leading?: ReactNode
    actions?: ReactNode
  }) => {
    const [mount] = useState(() => ++mounts)
    return (
      <div data-testid="conversation" data-mount={mount}>
        {props.leading}
        <span data-testid="thread">{props.thread}</span>
        <span data-testid="agent">{props.agentId}</span>
        <span data-testid="environment">{props.startEnvironment}</span>
        <button type="button" onClick={() => props.onThread("t-1")}>
          Mint
        </button>
        {props.actions}
      </div>
    )
  },
}))
vi.mock("@/components/agent/thread-list", () => ({
  ThreadList: (props: {
    agent: string
    onAgent: (agent: string) => void
    onSelect: (thread: string) => void
    onNewChat: () => void
    onCollapse?: () => void
  }) => (
    <div>
      <span data-testid="narrowed">{props.agent}</span>
      <button type="button" onClick={() => props.onNewChat()}>
        New chat
      </button>
      {props.onCollapse && (
        <button type="button" onClick={props.onCollapse}>
          Hide chats
        </button>
      )}
      <button type="button" onClick={() => props.onSelect("t-9")}>
        Open t-9
      </button>
      <button type="button" onClick={() => props.onAgent("")}>
        All agents
      </button>
      <button type="button" onClick={() => props.onAgent("other")}>
        Pick other
      </button>
    </div>
  ),
}))
vi.mock("@/components/agent/agent-panel", () => ({ AgentPanel: () => null }))

import { ASSISTANT_AGENT } from "@/lib/core-kinds"
import { AgentsPage } from "./agents"

beforeEach(() => {
  mounts = 0
  vi.stubGlobal(
    "matchMedia",
    (query: string) =>
      ({
        matches: true,
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }) as unknown as MediaQueryList
  )
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      // The minted thread, read on its own once the address names it.
      if (String(url).endsWith("/llm/thread/t-1"))
        return new Response(
          JSON.stringify({
            id: "t-1",
            kind: "substrate.reamde.dev/llm/thread",
            properties: {
              agent: { ref: "substrate.reamde.dev/core/agent/helper" },
            },
            labels: {},
            version: 1,
            createdAt: "2026-09-25T10:00:00Z",
            updatedAt: "2026-09-25T10:00:00Z",
          }),
          { status: 200 }
        )
      return new Response(JSON.stringify({ records: [] }), { status: 200 })
    })
  )
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function renderPage(searchParams: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const onUrlUpdate = vi.fn()
  render(
    <QueryClientProvider client={client}>
      <NuqsTestingAdapter
        searchParams={searchParams}
        hasMemory
        onUrlUpdate={onUrlUpdate}
      >
        <AgentsPage />
      </NuqsTestingAdapter>
    </QueryClientProvider>
  )
  return onUrlUpdate
}

describe("AgentsPage", () => {
  it("opens a fresh new chat on bare /agents even when recent threads exist", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (String(url).includes("filter=")) {
          return new Response(
            JSON.stringify({
              records: [
                {
                  id: "t-existing",
                  kind: "substrate.reamde.dev/llm/thread",
                  properties: {
                    mode: "chat",
                    status: "ok",
                    subject: "Recent conversation",
                    agent: { ref: "substrate.reamde.dev/core/agent/helper" },
                  },
                  labels: {},
                  version: 1,
                  createdAt: "2026-09-25T10:00:00Z",
                  updatedAt: "2026-09-25T10:00:00Z",
                },
              ],
            }),
            { status: 200 }
          )
        }
        return new Response(JSON.stringify({ records: [] }), { status: 200 })
      })
    )
    renderPage("")
    await act(() => new Promise((r) => setTimeout(r, 10)))
    expect(screen.getByTestId("thread").textContent).toBe("")
  })

  it("moves New chat to the conversation header when the desktop Chats rail is hidden", async () => {
    renderPage("?agent=helper")
    expect(screen.getAllByRole("button", { name: /New chat/ })).toHaveLength(1)
    fireEvent.click(screen.getByRole("button", { name: "Hide chats" }))
    expect(screen.getAllByRole("button", { name: /New chat/ })).toHaveLength(1)
    expect(screen.getByRole("button", { name: "Show chats" })).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Show chats" }))
    expect(screen.getAllByRole("button", { name: /New chat/ })).toHaveLength(1)
  })

  it("leaves the one main landmark to the shell and avoids duplicate New chat buttons", () => {
    renderPage("?agent=helper")
    expect(screen.queryByRole("main")).toBeNull()
    expect(screen.getAllByRole("button", { name: /New chat/ })).toHaveLength(1)
  })

  it("moves New chat into the conversation header on narrow viewports", () => {
    vi.stubGlobal(
      "matchMedia",
      (query: string) =>
        ({
          matches: false,
          media: query,
          addEventListener: () => {},
          removeEventListener: () => {},
        }) as unknown as MediaQueryList
    )
    renderPage("?agent=helper")
    expect(screen.getAllByRole("button", { name: /New chat/ })).toHaveLength(1)
  })

  it("narrows the chats to the addressed agent and starts New chat with it", async () => {
    const onUrlUpdate = renderPage("?agent=helper")
    expect(screen.getByTestId("narrowed").textContent).toBe("helper")

    await act(async () => fireEvent.click(screen.getByText("Open t-9")))
    expect(screen.getByTestId("thread").textContent).toBe("t-9")
    // Reading one of its chats keeps the narrowing.
    expect(screen.getByTestId("narrowed").textContent).toBe("helper")

    await act(async () =>
      fireEvent.click(screen.getByRole("button", { name: /New chat/ }))
    )
    expect(onUrlUpdate.mock.lastCall?.[0].queryString).toBe("?agent=helper")
    expect(screen.getByTestId("agent").textContent).toBe("helper")
  })

  it("picking an agent narrows and opens a chat with it; All agents only widens", async () => {
    const onUrlUpdate = renderPage("?thread=t-9")
    expect(screen.getByTestId("narrowed").textContent).toBe("")

    await act(async () => fireEvent.click(screen.getByText("Pick other")))
    expect(screen.getByTestId("narrowed").textContent).toBe("other")
    expect(onUrlUpdate.mock.lastCall?.[0].queryString).toBe("?agent=other")

    const calls = onUrlUpdate.mock.calls.length
    await act(async () => fireEvent.click(screen.getByText("All agents")))
    expect(screen.getByTestId("narrowed").textContent).toBe("")
    // The conversation open stays open.
    expect(onUrlUpdate.mock.calls.length).toBe(calls)
    expect(screen.getByTestId("agent").textContent).toBe("other")
  })

  it("opens a fresh conversation for a new chat after the last one adopted its thread", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <NuqsTestingAdapter searchParams="?agent=helper" hasMemory>
          <AgentsPage />
        </NuqsTestingAdapter>
      </QueryClientProvider>
    )

    const first = screen.getByTestId("conversation").dataset.mount
    await act(async () => fireEvent.click(screen.getByText("Mint")))
    // The run's thread is adopted without remounting the conversation.
    expect(screen.getByTestId("thread").textContent).toBe("t-1")
    expect(screen.getByTestId("conversation").dataset.mount).toBe(first)
    // The thread's own read lands, naming its agent: the same one.
    await act(() => new Promise((r) => setTimeout(r, 20)))

    await act(async () =>
      fireEvent.click(screen.getByRole("button", { name: /New chat/ }))
    )
    expect(screen.getByTestId("thread").textContent).toBe("")
    expect(screen.getByTestId("conversation").dataset.mount).not.toBe(first)
  })

  describe("the agent a new chat opens with", () => {
    const coder = "substrate.reamde.dev/assistant/coder"

    const row = (kind: string, id: string, properties: object) => ({
      id,
      kind,
      properties,
      labels: {},
      version: 1,
      createdAt: "2026-09-25T10:00:00Z",
      updatedAt: "2026-09-25T10:00:00Z",
    })

    /** The two primary agents every repository has, the newest first, and
     * the chats there are, each with the agent named. */
    function serve(...chattedWith: string[]) {
      vi.stubGlobal(
        "fetch",
        vi.fn(async (url: string) => {
          const asked = String(url)
          const records = asked.includes("core%2Fagent%22")
            ? [coder, ASSISTANT_AGENT].map((id) =>
                row("substrate.reamde.dev/core/agent", id, {
                  purpose: "primary",
                })
              )
            : asked.includes("llm%2Fthread%22")
              ? chattedWith.map((id, i) =>
                  row("substrate.reamde.dev/llm/thread", `t-${i}`, {
                    mode: "chat",
                    status: "ok",
                    subject: "Earlier",
                    agent: { ref: `substrate.reamde.dev/core/agent/${id}` },
                  })
                )
              : []
          return new Response(JSON.stringify({ records }), { status: 200 })
        })
      )
    }

    it("is Moss for someone who has not chatted yet", async () => {
      serve()
      renderPage("")
      await act(() => new Promise((r) => setTimeout(r, 20)))
      expect(screen.getByTestId("agent").textContent).toBe(ASSISTANT_AGENT)
    })

    it("is the one last chatted with, once there is a chat", async () => {
      serve(coder)
      renderPage("")
      await act(() => new Promise((r) => setTimeout(r, 20)))
      expect(screen.getByTestId("agent").textContent).toBe(coder)
    })

    it("is Moss for New chat beside a chat whose agent is not known", async () => {
      serve()
      const onUrlUpdate = renderPage("?thread=t-gone")
      await act(() => new Promise((r) => setTimeout(r, 20)))
      expect(screen.getByTestId("agent").textContent).toBe("")
      await act(async () =>
        fireEvent.click(screen.getByRole("button", { name: /New chat/ }))
      )
      expect(onUrlUpdate.mock.lastCall?.[0].searchParams.get("agent")).toBe(
        ASSISTANT_AGENT
      )
    })
  })

  it("hands the addressed environment to the new chat, and to no later one", async () => {
    renderPage("?agent=helper&environment=shop")
    expect(screen.getByTestId("environment").textContent).toBe("shop")
    await act(async () => fireEvent.click(screen.getByText("Mint")))
    await act(async () =>
      fireEvent.click(screen.getByRole("button", { name: /New chat/ }))
    )
    expect(screen.getByTestId("agent").textContent).toBe("helper")
    expect(screen.getByTestId("environment").textContent).toBe("")
  })

  it("skips openingMessages reads for threads that already have a subject", async () => {
    const fetchMock = vi.fn(async (url: string) => {
      if (
        String(url).includes("filter=") &&
        String(url).includes("llm%2Fthread")
      ) {
        return new Response(
          JSON.stringify({
            records: [
              {
                id: "t-subject",
                kind: "substrate.reamde.dev/llm/thread",
                properties: {
                  mode: "chat",
                  status: "ok",
                  subject: "Has a subject already",
                  agent: { ref: "substrate.reamde.dev/core/agent/helper" },
                },
                labels: {},
                version: 1,
                createdAt: "2026-09-25T10:00:00Z",
                updatedAt: "2026-09-25T10:00:00Z",
              },
            ],
          }),
          { status: 200 }
        )
      }
      return new Response(JSON.stringify({ records: [] }), { status: 200 })
    })
    vi.stubGlobal("fetch", fetchMock)
    renderPage("")
    await act(() => new Promise((r) => setTimeout(r, 20)))
    const messageCalls = fetchMock.mock.calls.filter(([u]) =>
      String(u).includes("llm%2Fmessage")
    )
    expect(messageCalls).toHaveLength(0)
  })

  it("keeps the split pane and both columns clipped flex containers outside overlays", () => {
    renderPage("?agent=helper")
    const conv = screen.getByTestId("conversation")
    const convWrap = conv.parentElement!
    const paneRoot = convWrap.parentElement!
    const aside = paneRoot.querySelector("aside")!

    expect(Array.from(paneRoot.classList)).toEqual(
      expect.arrayContaining(["flex", "min-h-0", "flex-1", "overflow-hidden"])
    )
    expect(aside).toBeTruthy()
    expect(Array.from(aside.classList)).toEqual(
      expect.arrayContaining(["flex", "min-h-0", "flex-col", "overflow-hidden"])
    )
    expect(Array.from(convWrap.classList)).toEqual(
      expect.arrayContaining([
        "flex",
        "min-h-0",
        "min-w-0",
        "flex-1",
        "flex-col",
        "overflow-hidden",
      ])
    )

    expect(Array.from(paneRoot.children)).toEqual([aside, convWrap])
  })
})
