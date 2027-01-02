// @vitest-environment jsdom
/** The tool line: what the call did in words and whether it worked; opened,
 * what came back. A settled `propose` did not change anything — it landed a
 * row somebody has to decide — so the line carries the suggestion card with
 * its live state and its decisions, open or not. Technical mode names the
 * callable in full and shows the payloads. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"
import type { ReactNode } from "react"
import { afterEach, describe, expect, it, vi } from "vitest"

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    to,
    params,
    search,
    children,
    ...rest
  }: {
    to: string
    params?: Record<string, string>
    search?: Record<string, string>
    children: ReactNode
  } & React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a
      data-to={to}
      data-params={JSON.stringify(params ?? {})}
      data-search={JSON.stringify(search ?? {})}
      {...rest}
    >
      {children}
    </a>
  ),
}))

import { ConsolePreferencesContext } from "@/hooks/use-console-preferences"
import {
  approvalQueryOptions,
  subagentApprovalsQueryOptions,
} from "@/lib/api/approvals"
import type { SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import type { ToolCallView } from "@/lib/api/transcript"
import { ToolCallCard } from "./tool-call"

function call(over: Partial<ToolCallView> = {}): ToolCallView {
  return {
    id: "c1",
    name: "propose",
    arguments: '{"kind":"crew.test.dev/crew/widget","target":"w-1"}',
    output: '{"id":"cr7abc4def6k"}',
    ok: true,
    ...over,
  }
}

/** The card resolves the request it links, so the tests seed the query cache
 * with the row — the card then renders its live state without a network. */
function renderCard(
  view: ToolCallView,
  requests: SubstrateRecord | SubstrateRecord[] = [],
  technical = false,
  agent?: SubstrateRecord,
  asked?: SubstrateRecord[],
  approval?: SubstrateRecord
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  for (const request of [requests].flat()) {
    client.setQueryData(
      [
        "record",
        "substrate.reamde.dev",
        "core",
        "recordpatchrequest",
        request.id,
      ],
      request
    )
  }
  if (approval)
    client.setQueryData(approvalQueryOptions(approval.id).queryKey, approval)
  if (asked && view.child) {
    client.setQueryData(
      subagentApprovalsQueryOptions(view.child.thread).queryKey,
      { records: asked, cursor: "" } as never
    )
  }
  return render(
    <ConsolePreferencesContext.Provider
      value={{
        preferences: {
          collapsed: [],
          favorites: [],
          sidebarOpen: true,
          ...DEFAULT_SETTINGS,
          technicalDetails: technical,
        },
        busy: false,
        change: () => {},
        set: () => {},
      }}
    >
      <QueryClientProvider client={client}>
        <NuqsTestingAdapter>
          <ToolCallCard call={view} agent={agent} />
        </NuqsTestingAdapter>
      </QueryClientProvider>
    </ConsolePreferencesContext.Provider>
  )
}

const request: SubstrateRecord = {
  id: "cr7abc4def6k",
  kind: "substrate.reamde.dev/core/recordpatchrequest",
  properties: {
    op: "patch",
    decision: "proposed",
    rationale: "tidy",
    diff: { properties: { name: "better" } },
  },
  labels: {},
  version: 1,
  createdAt: "2026-08-13T00:00:00Z",
  updatedAt: "2026-08-13T00:00:00Z",
}

afterEach(cleanup)

/** The router's Link is stubbed to an anchor carrying its route and params, so
 * the assertion is about WHERE the card points, not how the router renders. */
function reviewLink(container: HTMLElement): HTMLAnchorElement | null {
  return container.querySelector('a[data-to="/change-requests/$id"]')
}

describe("the tool line", () => {
  it("pages long responses without splitting a character or running the tool", () => {
    renderCard(
      call({
        name: "fetch",
        arguments: "{}",
        output: "x".repeat(4095) + "🌍end",
      }),
      undefined,
      true
    )
    fireEvent.click(screen.getByRole("button", { name: /Fetch/ }))
    expect(screen.getByText(/🌍$/)).toBeTruthy()
    expect(screen.queryByText("end")).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Next page" }))
    expect(screen.getByText("end")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Previous page" }))
    expect(screen.getByText(/🌍$/)).toBeTruthy()
  })
  it("shows the line and the icon the server gave the call, by its state", () => {
    const line = {
      icon: "files",
      action: "List pull request 12’s files",
      doing: "Listing pull request 12’s files",
      done: "Listed pull request 12’s files",
    }
    const shows = (over: Partial<ToolCallView>) => {
      cleanup()
      const { container } = renderCard(
        call({ name: "pr_files", output: "{}", line, ...over })
      )
      return container
    }
    const done = shows({})
    expect(screen.getByText(line.done)).toBeTruthy()
    expect(done.querySelector('[data-icon="files"]')).toBeTruthy()
    shows({ ok: undefined, output: undefined })
    expect(screen.getByText(line.doing)).toBeTruthy()
    shows({ ok: false })
    expect(screen.getByText(line.action)).toBeTruthy()
    // A word this console does not know draws the plain tool.
    const later = shows({ line: { ...line, icon: "rocket" } })
    expect(later.querySelector('[data-icon="tool"]')).toBeTruthy()
  })

  it("never reports a canceled deletion as completed", () => {
    renderCard(
      call({
        name: "write",
        arguments:
          '{"op":"delete","kind":"crew.test.dev/crew/widget","id":"w1"}',
        ok: true,
        job: "canceled",
        output: '{"status":"canceled"}',
      })
    )
    expect(screen.getByText("Delete a widget")).toBeTruthy()
    expect(screen.getByText("Canceled")).toBeTruthy()
    expect(screen.queryByLabelText("Done")).toBeNull()
  })

  it("uses present tense until a background call has a result", () => {
    renderCard(
      call({
        name: "query",
        arguments: '{"q":"lemon cake"}',
        job: "working",
        ok: true,
        output: '{"status":"working"}',
      })
    )
    expect(screen.getByRole("status").textContent).toContain(
      "Searching your records for “lemon cake”"
    )
    expect(screen.getByText("Working in the background")).toBeTruthy()
    expect(screen.queryByLabelText("Done")).toBeNull()
  })
  describe("a helper that works in the background", () => {
    const helper = (over: Partial<ToolCallView> = {}) =>
      call({
        name: "helper",
        callable: "agent:substrate.reamde.dev:assistant:helper",
        arguments: '{"input":"Fix the clock."}',
        job: "working",
        output: '{"job":"c1","status":"working"}',
        subagentWrites: { thread: "t-9", records: 0, kinds: [], moreKinds: 0 },
        child: { thread: "t-9", from: "2026-08-13T10:00:00Z" },
        ...over,
      })
    const asked = (
      id: string,
      state: string,
      createdAt: string,
      over: Record<string, unknown> = {}
    ): SubstrateRecord => ({
      id,
      kind: "substrate.reamde.dev/llm/approval",
      properties: {
        state,
        tool: "sendmail",
        requestedIn: { ref: "substrate.reamde.dev/llm/thread/t-9" },
        ...over,
      },
      labels: {},
      version: 1,
      createdAt,
      updatedAt: createdAt,
    })

    it("says that it waits for the owner while a call of its is not decided", () => {
      renderCard(helper(), undefined, false, undefined, [
        asked("a1", "pending", "2026-08-13T10:01:00Z"),
      ])
      expect(screen.getByText("Waiting for you")).toBeTruthy()
      expect(screen.queryByText("Working in the background")).toBeNull()
      // What it wrote is known only at its end.
      expect(screen.queryByText(/Wrote no records/)).toBeNull()
    })

    it("works on after the decision, and keeps a line of what was decided", () => {
      renderCard(helper(), undefined, false, undefined, [
        asked("a3", "denied", "2026-08-13T10:03:00Z", {
          reason: "Send it on Monday.",
        }),
        asked("a2", "failed", "2026-08-13T10:02:00Z", { error: "no answer" }),
        asked("a1", "done", "2026-08-13T10:01:00Z", {
          tool: "helper_mcp",
          mcp: {
            server: { ref: "substrate.reamde.dev/llm/mcpserver/box" },
            tool: "workspace_open",
            sandbox: true,
          },
        }),
      ])
      expect(screen.getByText("Working in the background")).toBeTruthy()
      expect(
        screen.getAllByText(/^You /).map((line) => line.textContent)
      ).toEqual([
        "You approved “Open a draft”, and it ran",
        "You approved Send mail, but it didn’t work: no answer",
        "You declined Send mail: Send it on Monday.",
      ])
    })

    it("leaves out what the same conversation asked in another call", () => {
      renderCard(
        helper({
          job: "completed",
          output: '{"reply":"Fixed.","status":"ok"}',
          child: {
            thread: "t-9",
            from: "2026-08-13T10:00:00Z",
            to: "2026-08-13T11:00:00Z",
          },
        }),
        undefined,
        false,
        undefined,
        [
          asked("a3", "pending", "2026-08-13T12:00:00Z"),
          asked("a2", "done", "2026-08-13T10:30:00Z"),
          asked("a1", "denied", "2026-08-13T09:00:00Z"),
        ]
      )
      expect(screen.getByLabelText("Done")).toBeTruthy()
      expect(screen.queryByText("Waiting for you")).toBeNull()
      expect(screen.getAllByText(/^You /)).toHaveLength(1)
    })
  })

  describe("a call held for the owner's approval", () => {
    const line = {
      icon: "message",
      action: "Send mail to ada@example.com",
      doing: "Sending mail to ada@example.com",
      done: "Sent mail to ada@example.com",
    }
    const heldLine = (state?: string) => {
      const { container } = renderCard(
        call({
          name: "sendmail",
          callable: "function:test.example:mail:sendmail",
          arguments: '{"to":"ada@example.com"}',
          output: '{"approval":"ap1","status":"waiting"}',
          changes: [
            {
              seq: 1,
              kind: "substrate.reamde.dev/llm/approval",
              id: "ap1",
              op: "put",
            },
          ],
          line,
        }),
        undefined,
        false,
        undefined,
        undefined,
        state
          ? {
              id: "ap1",
              kind: "substrate.reamde.dev/llm/approval",
              properties: { state, tool: "sendmail" },
              labels: {},
              version: 1,
              createdAt: "2026-08-13T10:00:00Z",
              updatedAt: "2026-08-13T10:00:00Z",
            }
          : undefined
      )
      const shown = container.querySelector(".rounded-lg.border")
      const done = shown?.querySelector('[aria-label="Done"]') ? " (done)" : ""
      return (shown?.textContent ?? "") + done
    }

    it.each([
      [undefined, `${line.action}Asked for your approval`],
      ["pending", `${line.action}Asked for your approval`],
      ["approved", line.doing],
      ["running", line.doing],
      ["done", `${line.done} (done)`],
      ["failed", `${line.action}Didn’t work`],
      ["denied", `${line.action}Declined`],
    ])("says where it is when its approval is %s", (state, want) => {
      expect(heldLine(state)).toBe(want)
    })
  })

  it("carries a settled propose's suggestion: the change in words and its decisions", () => {
    const { container } = renderCard(call(), request)
    expect(screen.getByText("Suggested a change to a widget")).toBeTruthy()
    expect(screen.getByLabelText("Done")).toBeTruthy()
    // The change itself, in words: the property's label and its new value.
    expect(screen.getByText("tidy")).toBeTruthy()
    expect(screen.getByText("Name")).toBeTruthy()
    expect(screen.getByText("better")).toBeTruthy()
    expect(screen.getByRole("button", { name: "Apply" })).toBeTruthy()
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeTruthy()
    // Review is the full review of this very request.
    const link = reviewLink(container)
    expect(link?.textContent).toContain("Review")
    expect(JSON.parse(link?.getAttribute("data-params") ?? "{}")).toEqual({
      id: "cr7abc4def6k",
    })
  })

  it("withholds the decisions once the suggestion is decided", () => {
    const { container } = renderCard(call(), {
      ...request,
      properties: { ...request.properties, decision: "accepted" },
    })
    expect(screen.getByText("Applied")).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Apply" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Dismiss" })).toBeNull()
    expect(reviewLink(container)?.textContent).toBe("See the change")
  })

  it("prefers the engine-stamped request id over the payload sniff", () => {
    const { container } = renderCard(
      call({
        name: "file",
        output: "created it",
        changes: [
          {
            seq: 4,
            op: "put",
            kind: "substrate.reamde.dev/core/recordpatchrequest",
            id: "cr7abc4def6k",
          },
        ],
      }),
      request
    )
    expect(reviewLink(container)).toBeTruthy()
  })

  it("waits for every change a policy held of one call, the first three in full", () => {
    const held = (n: number) =>
      call({
        name: "control_devices",
        ok: false,
        output: '{"error":"held for review"}',
        changes: Array.from({ length: n }, (_, i) => ({
          seq: i,
          op: "put",
          kind: "substrate.reamde.dev/core/recordpatchrequest",
          id: `cr${i}`,
        })),
      })
    const cards = (container: HTMLElement) =>
      [...container.querySelectorAll('a[data-to="/change-requests/$id"]')].map(
        (a) => JSON.parse(a.getAttribute("data-params") ?? "{}").id
      )
    const seed = (n: number) =>
      Array.from({ length: n }, (_, i) => ({ ...request, id: `cr${i}` }))

    const two = renderCard(held(2), seed(2))
    expect(screen.getByText("Waiting for you")).toBeTruthy()
    expect(cards(two.container)).toEqual(["cr0", "cr1"])
    expect(screen.getAllByRole("button", { name: "Apply" })).toHaveLength(2)
    expect(screen.queryByRole("button", { name: /more change/ })).toBeNull()
    cleanup()

    const five = renderCard(held(5), seed(5))
    expect(cards(five.container)).toEqual(["cr0", "cr1", "cr2"])
    fireEvent.click(screen.getByRole("button", { name: "Show 2 more changes" }))
    expect(cards(five.container)).toEqual(["cr0", "cr1", "cr2", "cr3", "cr4"])
  })

  it("offers no suggestion while the call is still out, or when it failed", () => {
    const running = renderCard(call({ ok: undefined, output: undefined }))
    expect(reviewLink(running.container)).toBeNull()
    cleanup()

    const failed = renderCard(
      call({ ok: false, output: '{"error":"refused"}' })
    )
    expect(reviewLink(failed.container)).toBeNull()
    expect(screen.getByText("Didn’t work")).toBeTruthy()
    // Opened, it says why in words.
    fireEvent.click(
      screen.getByRole("button", { name: /Suggest a change to a widget/ })
    )
    expect(screen.getByText("It didn’t work: refused")).toBeTruthy()
  })

  it("offers no suggestion for another tool, whatever its payload says", () => {
    const { container } = renderCard(
      call({ name: "query", arguments: '{"q":"handover"}' })
    )
    expect(reviewLink(container)).toBeNull()
    expect(
      screen.getByText("Searched your records for “handover”")
    ).toBeTruthy()
  })

  it("links a single change immediately and still opens its raw details", () => {
    const { container } = renderCard(
      call({
        name: "write",
        arguments:
          '{"op":"patch","kind":"crew.test.dev/crew/widget","id":"w1","input":{"properties":{"name":"w"}}}',
        output: '{"record":{"id":"w1","kind":"crew.test.dev/crew/widget"}}',
        changes: [
          {
            seq: 202,
            op: "patch",
            kind: "crew.test.dev/crew/widget",
            id: "w1",
          },
        ],
      })
    )
    // The answer carried no heading, and the read for it has not come back:
    // the line says the field and the kind.
    expect(screen.getByText("Changed the name of a widget")).toBeTruthy()
    const mark = () =>
      container.querySelector('a[data-to="/data/$authority/$pkg/$name/$id"]')
    expect(screen.getByText("Changed")).toBeTruthy()
    expect(mark()).toBeTruthy()
    fireEvent.click(
      screen.getByRole("button", { name: /Changed the name of a widget/ })
    )
    expect(
      screen.getByRole("button", { name: "Show raw details" })
    ).toBeTruthy()
    expect(JSON.parse(mark()?.getAttribute("data-params") ?? "{}")).toEqual({
      authority: "crew.test.dev",
      pkg: "crew",
      name: "widget",
      id: "w1",
    })
    // The seq is technical.
    expect(screen.queryByText(/seq 202/)).toBeNull()
  })

  it("links the page of what is scheduled under a schedule it made", () => {
    const { container } = renderCard(
      call({
        name: "schedule",
        arguments: '{"op":"create","label":"Say what is due"}',
        output: '{"id":"s1","state":"scheduled"}',
        changes: [
          {
            seq: 203,
            op: "create",
            kind: "substrate.reamde.dev/core/scheduledaction",
            id: "s1",
          },
        ],
      })
    )
    screen.getByText("Scheduled “Say what is due”")
    expect(
      screen
        .getByText("See what is scheduled")
        .closest("a")
        ?.getAttribute("data-to")
    ).toBe("/scheduled")
    // The engine's own record of it is not shown beside that link.
    expect(
      container.querySelector('a[data-to="/data/$authority/$pkg/$name/$id"]')
    ).toBeNull()
    expect(screen.queryByText("Added")).toBeNull()
  })

  it("links nothing under a schedule that was refused, or a look at them", () => {
    const { container } = renderCard(
      call({
        name: "schedule",
        arguments: '{"op":"create","label":"Say what is due"}',
        output: '{"error":"runAt is required"}',
        ok: false,
      })
    )
    screen.getByText("Schedule “Say what is due”")
    expect(container.querySelector("a")).toBeNull()
    cleanup()
    const looked = renderCard(
      call({
        name: "schedule",
        arguments: '{"op":"list"}',
        output: '{"actions":[],"count":0}',
      })
    )
    screen.getByText("Checked what is scheduled, found 0")
    expect(looked.container.querySelector("a")).toBeNull()
  })

  it("says what a live write changed before the row is stamped", () => {
    const { container } = renderCard(
      call({
        name: "write",
        arguments: '{"op":"create","kind":"crew.test.dev/crew/widget"}',
        output: '{"record":{"id":"w2","kind":"crew.test.dev/crew/widget"}}',
      })
    )
    expect(screen.getByText("Changed a record")).toBeTruthy()
    expect(screen.getByText("Saved")).toBeTruthy()
    const mark = container.querySelector(
      'a[data-to="/data/$authority/$pkg/$name/$id"]'
    )
    expect(JSON.parse(mark?.getAttribute("data-params") ?? "{}")).toMatchObject(
      { id: "w2" }
    )
  })

  it("shows what a search found under the line, and says when nothing matched", () => {
    const found = renderCard(
      call({
        name: "query",
        arguments: '{"q":"cups"}',
        output:
          '{"records":[{"kind":"crew.test.dev/crew/widget","id":"w1"},{"kind":"crew.test.dev/crew/widget","id":"w2"}]}',
      })
    )
    // Unopened: the records are under the line, and there is nothing more
    // to open.
    expect(
      screen.getByText("Searched your records for “cups”, found 2")
    ).toBeTruthy()
    expect(
      found.container.querySelectorAll(
        'a[data-to="/data/$authority/$pkg/$name/$id"]'
      )
    ).toHaveLength(2)
    expect(screen.queryByRole("button", { name: /Searched/ })).toBeNull()
    cleanup()

    renderCard(
      call({
        name: "query",
        arguments: '{"q":"cups"}',
        output: '{"records":[]}',
      })
    )
    fireEvent.click(screen.getByRole("button", { name: /found 0/ }))
    expect(screen.getByText("Nothing matched.")).toBeTruthy()
  })

  it("shows the first three records a search found and the rest on asking", () => {
    const records = ["Mug", "Cup", "Bowl", "Plate", "Jug"].map((title, i) => ({
      kind: "crew.test.dev/crew/widget",
      id: `w${i}`,
      properties: { title },
    }))
    const { container } = renderCard(
      call({
        name: "query",
        arguments: '{"q":"kitchen"}',
        output: JSON.stringify({ records }),
      })
    )
    const marks = () =>
      [
        ...container.querySelectorAll(
          'a[data-to="/data/$authority/$pkg/$name/$id"]'
        ),
      ].map((a) => a.textContent)
    expect(marks()).toEqual(["Mug", "Cup", "Bowl"])
    fireEvent.click(screen.getByRole("button", { name: "and 2 more" }))
    expect(marks()).toEqual(["Mug", "Cup", "Bowl", "Plate", "Jug"])
  })

  it("names the one record a write changed, and the fields, in its line", () => {
    renderCard(
      call({
        name: "write",
        arguments:
          '{"op":"patch","kind":"crew.test.dev/crew/author","id":"a1","input":{"properties":{"description":"…"}}}',
        output:
          '{"record":{"id":"a1","kind":"crew.test.dev/crew/author","properties":{"title":"Hannu Rajaniemi"}}}',
      })
    )
    expect(
      screen.getByText(
        "Changed the description of an author, “Hannu Rajaniemi”"
      )
    ).toBeTruthy()
  })

  it("shows the records a function kept under its own words, unopened", () => {
    const { container } = renderCard(
      call({
        name: "web_scrape",
        callable:
          "substrate.reamde.dev/core/function/providers.example.com/web/scrape",
        arguments: '{"url":"https://example.com/"}',
        output:
          '{"output":{"document":"d1","url":"https://example.com/","content":"# Hi"},"effects":1}',
        changes: [
          {
            seq: 9,
            op: "put",
            kind: "providers.example.com/web/page",
            id: "d1",
          },
        ],
      })
    )
    expect(screen.getByText("Saved")).toBeTruthy()
    expect(
      container.querySelectorAll('a[data-to="/data/$authority/$pkg/$name/$id"]')
    ).toHaveLength(1)
  })

  it("stays open when its answer lands without a heading to read", () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    })
    const tree = (view: ToolCallView) => (
      <ConsolePreferencesContext.Provider
        value={{
          preferences: {
            collapsed: [],
            favorites: [],
            sidebarOpen: true,
            ...DEFAULT_SETTINGS,
            technicalDetails: true,
          },
          busy: false,
          change: () => {},
          set: () => {},
        }}
      >
        <QueryClientProvider client={client}>
          <ToolCallCard call={view} />
        </QueryClientProvider>
      </ConsolePreferencesContext.Provider>
    )
    const running = call({
      name: "write",
      arguments:
        '{"op":"patch","kind":"crew.test.dev/crew/widget","id":"w1","input":{"properties":{"name":"w"}}}',
      output: undefined,
      ok: undefined,
    })
    const { rerender } = render(tree(running))
    fireEvent.click(screen.getByRole("button", { name: /Changing / }))
    expect(screen.getByText("Waiting for the result")).toBeTruthy()
    // The answer names its record without a heading, so the card reads one.
    rerender(
      tree({
        ...running,
        output: '{"record":{"id":"w1","kind":"crew.test.dev/crew/widget"}}',
        ok: true,
      })
    )
    expect(screen.getByText("Response")).toBeTruthy()
  })

  it("does not open a call whose check mark already said everything", () => {
    renderCard(
      call({
        name: "write",
        arguments: '{"op":"patch","kind":"crew.test.dev/crew/widget"}',
        output: '{"record":null}',
      })
    )
    expect(screen.getByText("Changed a widget")).toBeTruthy()
    expect(screen.getByLabelText("Done")).toBeTruthy()
    expect(screen.queryByRole("button")).toBeNull()
    expect(screen.queryByText(/It worked/)).toBeNull()
  })

  it("shows a sub-agent's reply and a function's output once opened", () => {
    const agent: SubstrateRecord = {
      id: "crew.test.dev/crew/lead",
      kind: "substrate.reamde.dev/core/agent",
      properties: {
        subagents: [
          { ref: "substrate.reamde.dev/core/agent/crew.test.dev/crew/scout" },
        ],
        tools: [
          {
            function: {
              ref: "substrate.reamde.dev/core/function/crew.test.dev/crew/fetch",
            },
          },
        ],
      },
      labels: {},
      version: 1,
      createdAt: "2026-08-13T00:00:00Z",
      updatedAt: "2026-08-13T00:00:00Z",
    }
    const { container } = renderCard(
      call({
        name: "scout",
        arguments: '{"input":"look around"}',
        output:
          '{"reply":"Two widgets are overdue.","thread":"t1","status":"ok"}',
      }),
      undefined,
      false,
      agent
    )
    fireEvent.click(screen.getByRole("button", { name: /Asked Scout/ }))
    expect(screen.getByText("Scout replied")).toBeTruthy()
    expect(screen.getByText("Two widgets are overdue.")).toBeTruthy()
    const link = container.querySelector('a[data-to="/agents"]')
    expect(link?.textContent).toBe("Open its conversation")
    cleanup()

    renderCard(
      call({
        name: "fetch",
        arguments: '{"url":"https://example.com"}',
        output: '{"output":"<title>Example</title>","effects":0}',
      }),
      undefined,
      false,
      agent
    )
    fireEvent.click(screen.getByRole("button", { name: /Fetch/ }))
    expect(screen.getByText("What it returned")).toBeTruthy()
    expect(screen.getByText("<title>Example</title>")).toBeTruthy()
  })

  describe("a sub-agent chain's writes", () => {
    const scoutCall = (over: Partial<ToolCallView> = {}) =>
      call({
        name: "scout",
        callable: "substrate.reamde.dev/core/agent/crew.test.dev/crew/scout",
        arguments: '{"input":"file it"}',
        output: '{"reply":"Filed.","thread":"th1","status":"ok"}',
        subagentWrites: {
          thread: "th1",
          records: 3,
          kinds: ["crew.test.dev/crew/task", "crew.test.dev/crew/note"],
          moreKinds: 0,
        },
        ...over,
      })
    const links = (container: HTMLElement) =>
      Array.from(container.querySelectorAll('a[data-to="/agents"]'))

    it("says what the chain wrote in a sentence, linking the child thread once", () => {
      const { container } = renderCard(scoutCall())
      fireEvent.click(screen.getByRole("button", { name: /Asked Scout/ }))
      expect(screen.getByText("Wrote 3 records across task, note")).toBeTruthy()
      // The reply still reads, and the one link into the child thread rides
      // the writes line.
      expect(screen.getByText("Filed.")).toBeTruthy()
      const found = links(container)
      expect(found).toHaveLength(1)
      expect(found[0].textContent).toBe("Open its conversation")
      expect(JSON.parse(found[0].getAttribute("data-search") ?? "{}")).toEqual({
        thread: "th1",
      })
    })

    it("names each kind by its full reference in technical mode", () => {
      const { container } = renderCard(
        scoutCall({
          subagentWrites: {
            thread: "th1",
            records: 30,
            kinds: ["crew.test.dev/crew/task", "crew.test.dev/crew/note"],
            moreKinds: 5,
          },
        }),
        undefined,
        true
      )
      fireEvent.click(screen.getByRole("button", { name: /Asked Scout/ }))
      const line = links(container)[0].parentElement
      expect(line?.textContent).toContain(
        "Wrote 30 records across crew.test.dev/crew/task, crew.test.dev/crew/note and 5 more kinds"
      )
    })

    it("says a chain that wrote nothing wrote nothing", () => {
      renderCard(
        scoutCall({
          subagentWrites: {
            thread: "th1",
            records: 0,
            kinds: [],
            moreKinds: 0,
          },
        })
      )
      fireEvent.click(screen.getByRole("button", { name: /Asked Scout/ }))
      expect(screen.getByText("Wrote no records")).toBeTruthy()
    })

    it("still says what a failed chain wrote, and where", () => {
      const { container } = renderCard(
        scoutCall({
          ok: false,
          output: '{"error":"llm: scripted failure 500"}',
          subagentWrites: {
            thread: "th1",
            records: 1,
            kinds: ["crew.test.dev/crew/memo"],
            moreKinds: 0,
          },
        })
      )
      fireEvent.click(screen.getByRole("button", { name: /Ask Scout/ }))
      expect(screen.getByText(/It didn’t work/)).toBeTruthy()
      expect(screen.getByText("Wrote 1 record of memo")).toBeTruthy()
      expect(links(container)).toHaveLength(1)
    })
  })

  it("names the callable and shows the payloads in technical mode", () => {
    renderCard(
      call({
        name: "write",
        arguments: '{"op":"patch"}',
        output: '{"ok":1}',
        changes: [
          {
            seq: 202,
            op: "patch",
            kind: "crew.test.dev/crew/widget",
            id: "w1",
          },
        ],
      }),
      undefined,
      true
    )
    // No stamp: the name resolves, spelled as the rows spell a callable.
    expect(
      screen.getByText(
        "substrate.reamde.dev/core/function/substrate.reamde.dev/core/write"
      )
    ).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: /Changed / }))
    expect(screen.getByText("patch · seq 202")).toBeTruthy()
    expect(screen.getByText("Request")).toBeTruthy()
    expect(screen.getByText("Response")).toBeTruthy()
  })

  it("reads a stamped callable over an alias the agent no longer carries", () => {
    const agent: SubstrateRecord = {
      id: "crew.test.dev/crew/lead",
      kind: "substrate.reamde.dev/core/agent",
      properties: {
        tools: [
          {
            function: {
              ref: "substrate.reamde.dev/core/function/crew.test.dev/crew/fetch",
            },
          },
        ],
      },
      labels: {},
      version: 1,
      createdAt: "2026-08-13T00:00:00Z",
      updatedAt: "2026-08-13T00:00:00Z",
    }
    const stamped =
      "substrate.reamde.dev/core/function/substrate.reamde.dev/core/query"
    renderCard(
      call({
        name: "lookup",
        callable: stamped,
        arguments: '{"q":"cups"}',
        output: '{"records":[]}',
      }),
      undefined,
      true,
      agent
    )
    // The words come from what ran, and the callable is shown whole.
    expect(
      screen.getByText("Searched your records for “cups”, found 0")
    ).toBeTruthy()
    expect(screen.getByText(stamped)).toBeTruthy()
    expect(screen.queryByText("lookup")).toBeNull()
  })
})

describe("a tool whose result has a known shape", () => {
  const search = call({
    name: "web_search",
    callable:
      "substrate.reamde.dev/core/function/providers.substrate.reamde.dev/firecrawl/websearch",
    arguments: '{"query":"quiet robot vacuum"}',
    output: JSON.stringify({
      effects: 0,
      output: {
        results: [
          {
            title: "The Best Robot Vacuums",
            url: "https://uk.pcmag.com/robot-vacuums/74630",
            snippet: "We tested them.",
          },
          { title: "Sneaky", url: "javascript:alert(1)" },
        ],
      },
    }),
  })

  it("says the search in words and draws its hits as pills that open a new tab", () => {
    const { container } = renderCard(search)
    expect(
      screen.getByText("Searched for “quiet robot vacuum”, 1 result")
    ).toBeTruthy()
    const results = screen.getByRole("list", { name: "Results" })
    const links = results.querySelectorAll("a")
    expect(links).toHaveLength(1)
    expect(links[0].getAttribute("href")).toBe(
      "https://uk.pcmag.com/robot-vacuums/74630"
    )
    expect(links[0].getAttribute("target")).toBe("_blank")
    expect(links[0].textContent).toContain("uk.pcmag.com")
    expect(links[0].textContent).toContain("The Best Robot Vacuums")
    expect(links[0].querySelector("[data-external-link-mark]")).not.toBeNull()
    // The address no browser should follow is never a link.
    expect(container.innerHTML).not.toContain("javascript:")
  })

  it("does not show the raw payload again when opened", () => {
    renderCard(search)
    expect(screen.queryByText("What it returned")).toBeNull()
  })
})

describe("external subagent tool calls", () => {
  it("prefers arguments.role and arguments.title as the card label", () => {
    renderCard(
      call({
        name: "delegate_task",
        callable: "substrate.reamde.dev/core/agent/ext.test.dev/ext/t3",
        arguments: JSON.stringify({ role: "Codebase Researcher" }),
        output: JSON.stringify({ ok: true }),
      })
    )
    expect(screen.getByText("Codebase Researcher")).toBeTruthy()
  })
})
