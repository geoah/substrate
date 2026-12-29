// @vitest-environment jsdom
/** The approval card: a waiting call shows which agent asks, what would run
 * with exactly what, and Approve and Decline; approving sends the state
 * alone, against the version read. A decided call shows where it ended. A
 * chat shows an open one after its transcript and an ended one at its row,
 * and has one page for a proposed change, whatever its cards do. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { NuqsAdapter } from "nuqs/adapters/react"
import type { ReactNode } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { ApprovalCard, OpenApprovals } from "./approval-card"
import { ApprovalReview } from "./approval-review"
import { ApprovalsBelowContext } from "./approvals-below"
import type { SubstrateRecord } from "@/lib/api/types"
import { setDeclineWords } from "@/lib/decline-words"

const fetchMock = vi.fn<typeof fetch>()
beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock)
  setDeclineWords("a1", "")
  // No page is open yet, whatever the test before left open.
  window.history.replaceState(null, "", "/agents?thread=t1")
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  fetchMock.mockReset()
})

function approval(
  state: string,
  extra: Record<string, unknown> = {}
): SubstrateRecord {
  return {
    id: "a1",
    kind: "substrate.reamde.dev/llm/approval",
    properties: {
      state,
      tool: "gmail_send",
      agent: {
        ref: "substrate.reamde.dev/core/agent/substrate.reamde.dev/assistant/secretary",
      },
      function: {
        ref: "substrate.reamde.dev/core/function/providers.substrate.reamde.dev/google/sendmail",
      },
      arguments: {
        to: ["sam@example.com"],
        subject: "Dinner",
        body: "Friday at 8?",
      },
      ...extra,
    },
    labels: {},
    version: 4,
    createdAt: "2026-11-09T10:00:00Z",
    updatedAt: "2026-11-09T10:00:00Z",
  }
}

/** One approval, whatever id is asked for, and what a list of them holds. */
function serve(record: SubstrateRecord, listed: SubstrateRecord[] = []) {
  fetchMock.mockImplementation(async (input, init) => {
    const url = String(input)
    if (url.includes("filter="))
      return Response.json({ records: listed, head: 1 })
    if (init?.method === "PATCH")
      return Response.json({ ...record, version: 5 })
    if (url.includes("/core/function/")) {
      return Response.json({
        id: "providers.substrate.reamde.dev/google/sendmail",
        kind: "substrate.reamde.dev/core/function",
        properties: {
          description: "Send mail as the owner; it cannot be unsent. More.",
        },
        labels: {},
        version: 1,
        createdAt: "2026-11-09T10:00:00Z",
        updatedAt: "2026-11-09T10:00:00Z",
      })
    }
    return Response.json(record)
  })
}

function renderCard(card: ReactNode = <ApprovalCard id="a1" />) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <NuqsAdapter>
      <QueryClientProvider client={client}>
        {card}
        <ApprovalReview />
      </QueryClientProvider>
    </NuqsAdapter>
  )
  return client
}

/** The bodies of the decisions sent. */
const patches = () =>
  fetchMock.mock.calls
    .filter(([, init]) => init?.method === "PATCH")
    .map(([, init]) => JSON.parse(String(init?.body)))

function workerApproval(
  tool: string,
  args: Record<string, unknown>,
  sandbox = true
) {
  serve(
    approval("pending", {
      function: undefined,
      tool: "some_alias",
      mcp: {
        server: { ref: "substrate.reamde.dev/llm/mcpserver/worker" },
        sandbox,
        tool,
      },
      arguments: args,
    })
  )
  renderCard()
}

it.each(["desktop_start"])(
  "keeps a custom server's %s on the ordinary approval path",
  async (tool) => {
    workerApproval(tool, { environment: "local" }, false)
    const button = await screen.findByRole("button", { name: "Approve" })
    expect(button.hasAttribute("disabled")).toBe(false)
    expect(screen.queryByRole("alert")).toBeNull()
  }
)

it("explains desktop observation and separate approval of each input", async () => {
  workerApproval("desktop_start", { app: "editor" })
  expect(
    await screen.findByRole("button", { name: "Start desktop" })
  ).toBeTruthy()
  expect(screen.getByText("editor")).toBeTruthy()
  expect(screen.getByText(/agent can observe this app/)).toBeTruthy()
})

it.each([
  { action: "click", target: 3, label: "<b>File</b>" },
  { action: "type", text: "  <b>exact input</b>  " },
  { action: "key", key: "Enter" },
])("shows precise desktop $action details as plain text", async (action) => {
  workerApproval("desktop_action", {
    session: "session-id",
    observation: "seen-id",
    ...action,
  })
  expect(
    await screen.findByRole("button", { name: "Approve action" })
  ).toBeTruthy()
  expect(screen.getByText("seen-id")).toBeTruthy()
  expect(screen.getByText("session-id")).toBeTruthy()
  for (const [key, value] of Object.entries(action)) {
    const expected = ["text", "label"].includes(key)
      ? JSON.stringify(value)
      : String(value)
    const code = screen.getByText(expected, {
      selector: "code",
      normalizer: (s) => s,
    })
    expect(code.childElementCount).toBe(0)
  }
})

it("shows what would run and approves with the state alone", async () => {
  serve(approval("pending"))
  renderCard()
  expect(await screen.findByText("Waiting for your approval")).toBeTruthy()
  expect(screen.getByText("gmail_send")).toBeTruthy()
  expect(screen.getByText(/Secretary wants to run/)).toBeTruthy()
  expect(
    await screen.findByText("Send mail as the owner; it cannot be unsent.")
  ).toBeTruthy()
  expect(screen.getByText("To")).toBeTruthy()
  expect(screen.getByText("sam@example.com")).toBeTruthy()
  expect(screen.getByText("Friday at 8?")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  await waitFor(() =>
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === "PATCH")
    ).toBe(true)
  )
  const [url, init] = fetchMock.mock.calls.find(
    ([, i]) => i?.method === "PATCH"
  )!
  expect(String(url)).toContain("/api/v1/substrate.reamde.dev/llm/approval/a1")
  expect(JSON.parse(String(init?.body))).toEqual({
    properties: { state: "approved" },
    ifVersion: 4,
  })
})

it("shows an empty replacement and null arguments during review", async () => {
  workerApproval("workspace_edit", {
    path: "notes.txt",
    content: "",
    from: null,
  })
  expect(await screen.findByText("Content")).toBeTruthy()
  expect(screen.getByText('""')).toBeTruthy()
  expect(screen.getByText("null")).toBeTruthy()
})

it("keeps the exact sandbox script visible for review and the operation name under details", async () => {
  workerApproval("run_script", { script: "echo '<b>hello</b>'" })
  expect(
    await screen.findByText("Secretary wants to run a script.")
  ).toBeTruthy()
  const code = screen.getByText(/echo '/, { selector: "code" })
  expect(code.childElementCount).toBe(0)
  expect(code.closest("details")).toBeNull()
  const details = screen.getByText("Developer details").closest("details")!
  expect(details.open).toBe(false)
  expect(details.textContent).toContain("run_script")
})

it("leads with the line of an environment's call, and of no other server's", async () => {
  const line = {
    icon: "command",
    action: "Run “Make -C Web test”",
    doing: "Running “Make -C Web test”",
    done: "Ran “Make -C Web test”",
  }
  const ask = (sandbox: boolean) =>
    serve(
      approval("pending", {
        function: undefined,
        tool: "worker_exec",
        line,
        mcp: {
          server: { ref: "substrate.reamde.dev/llm/mcpserver/worker" },
          sandbox,
          tool: "workspace_exec",
        },
        arguments: { command: "Make -C Web test" },
      })
    )
  ask(true)
  renderCard()
  expect(
    await screen.findByText("Secretary wants to run “Make -C Web test”.")
  ).toBeTruthy()
  cleanup()
  ask(false)
  renderCard()
  await screen.findByRole("button", { name: "Approve" })
  expect(screen.queryByText(/wants to run “Make/)).toBeNull()
})

it("folds reviewed sandbox inputs into the completed card", async () => {
  serve(
    approval("done", {
      function: undefined,
      mcp: {
        sandbox: true,
        tool: "run_script",
        server: { ref: "substrate.reamde.dev/llm/mcpserver/worker" },
      },
      arguments: { script: "echo approved" },
    })
  )
  renderCard()
  const input = await screen.findByText("echo approved")
  expect(input.closest("details")?.open).toBe(false)
  fireEvent.click(screen.getByText("Developer details"))
  expect(input.closest("details")?.open).toBe(true)
})

it("shows the remote server, tool and exact script as plain text", async () => {
  const server = "substrate.reamde.dev/llm/mcpserver/worker-1"
  const script = 'for i in one two\ndo\n  echo "<b>$i</b>"\ndone\n'
  serve(
    approval("pending", {
      function: undefined,
      tool: "worker_run_script",
      mcp: { server: { ref: server }, tool: "run_script" },
      arguments: { script },
    })
  )
  renderCard()
  expect(await screen.findByText("run_script")).toBeTruthy()
  expect(screen.getByText(server)).toBeTruthy()
  const code = screen.getByText(/for i in one two/, { selector: "code" })
  expect(code.textContent).toBe(script)
  expect(code.childElementCount).toBe(0)
})

it("renders a worker's complete patch without interpreting the contents", async () => {
  const review = 'Base main at 123\n+ "<b>quoted</b>"\n'
  serve(
    approval("pending", {
      function: undefined,
      mcp: {
        server: { ref: "substrate.reamde.dev/llm/mcpserver/worker" },
        tool: "workspace_publish",
      },
      arguments: { review },
    })
  )
  renderCard()
  const code = await screen.findByText(/Base main at/, { selector: "code" })
  expect(code.textContent).toBe(review)
  expect(code.childElementCount).toBe(0)
})

/** The field that Decline opens on `where`, with `words` typed in it. */
async function startDecline(
  words = "",
  where: Pick<typeof screen, "findByRole" | "getByRole"> = screen
) {
  fireEvent.click(await where.findByRole("button", { name: "Decline" }))
  const field = where.getByRole<HTMLTextAreaElement>("textbox", {
    name: "What should change? (optional)",
  })
  if (words) fireEvent.change(field, { target: { value: words } })
  return field
}

const pressDecline = () =>
  fireEvent.click(screen.getByRole("button", { name: "Decline" }))

describe("a call of a chat that was stopped", () => {
  it("says that nobody goes on after it, only while it waits", async () => {
    const asked = approval("pending", {
      thread: { ref: "substrate.reamde.dev/llm/thread/t1" },
    })
    fetchMock.mockImplementation(async (input) => {
      const url = String(input)
      if (url.includes("/llm/thread/"))
        return Response.json({
          id: "t1",
          kind: "substrate.reamde.dev/llm/thread",
          properties: { status: "stopped" },
          labels: {},
          version: 3,
          createdAt: "2026-11-09T10:00:00Z",
          updatedAt: "2026-11-09T10:00:00Z",
        })
      if (url.includes("filter=")) return Response.json({ records: [] })
      return Response.json(asked)
    })
    renderCard()
    expect(
      await screen.findByText(
        "This chat was stopped. Approving runs this one call, and nobody goes on after it."
      )
    ).toBeTruthy()
  })
})

describe("declining", () => {
  it.each(["", "  \n "])(
    "sends the state alone without words",
    async (blank) => {
      serve(approval("pending"))
      renderCard()
      await startDecline(blank)
      expect(patches()).toEqual([])
      pressDecline()
      await waitFor(() =>
        expect(patches()).toEqual([
          { properties: { state: "denied" }, ifVersion: 4 },
        ])
      )
    }
  )

  it("sends what should change with the decline, and offers no yes beside it", async () => {
    serve(approval("pending"))
    renderCard()
    const field = await startDecline(" Send it to Bo as well.\n")
    expect(document.activeElement).toBe(field)
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
    pressDecline()
    await waitFor(() =>
      expect(patches()).toEqual([
        {
          properties: { state: "denied", reason: "Send it to Bo as well." },
          ifVersion: 4,
        },
      ])
    )
  })

  it.each([{ metaKey: true }, { ctrlKey: true }])(
    "sends on Enter with %o, and on no other Enter",
    async (modifier) => {
      serve(approval("pending"))
      renderCard()
      const field = await startDecline("Shorter.")
      fireEvent.keyDown(field, { key: "Enter" })
      fireEvent.keyDown(field, { key: "Enter", ...modifier, isComposing: true })
      await new Promise((resolve) => setTimeout(resolve, 20))
      expect(patches()).toEqual([])
      fireEvent.keyDown(field, { key: "Enter", ...modifier })
      await waitFor(() =>
        expect(patches()).toEqual([
          { properties: { state: "denied", reason: "Shorter." }, ifVersion: 4 },
        ])
      )
    }
  )

  it.each(["Cancel", "Escape"])(
    "goes back to both decisions on %s, and keeps what was typed",
    async (way) => {
      serve(approval("pending"))
      renderCard()
      const field = await startDecline("Shorter.")
      if (way === "Cancel")
        fireEvent.click(screen.getByRole("button", { name: way }))
      else fireEvent.keyDown(field, { key: way })
      expect(screen.queryByRole("textbox")).toBeNull()
      expect(screen.getByRole("button", { name: "Approve" })).toBeTruthy()
      expect(document.activeElement).toBe(
        screen.getByRole("button", { name: "Decline" })
      )
      expect(patches()).toEqual([])
      expect((await startDecline()).value).toBe("Shorter.")
    }
  )

  it("keeps what was typed when sending it fails", async () => {
    serve(approval("pending"))
    renderCard()
    const field = await startDecline("Shorter.")
    fetchMock.mockRejectedValue(new TypeError("Load failed"))
    pressDecline()
    expect((await screen.findByRole("alert")).textContent).toContain(
      "That didn’t go through"
    )
    expect(field.isConnected).toBe(true)
    expect(field.value).toBe("Shorter.")
    expect(field.disabled || field.readOnly).toBe(false)
    expect(document.activeElement).toBe(field)
  })

  it("refuses more than the record takes, and counts characters, not units", async () => {
    serve(approval("pending"))
    renderCard()
    const field = await startDecline("🙂".repeat(2001))
    const send = screen.getByRole("button", { name: "Decline" })
    expect(send.hasAttribute("disabled")).toBe(true)
    expect(screen.getByRole("alert").textContent).toBe(
      "Keep it to 2,000 characters."
    )
    fireEvent.keyDown(field, { key: "Enter", metaKey: true })
    fireEvent.change(field, { target: { value: "🙂".repeat(2000) } })
    expect(screen.queryByRole("alert")).toBeNull()
    expect(send.hasAttribute("disabled")).toBe(false)
    expect(patches()).toEqual([])
  })
})

it("keeps the card, and says what went wrong, when the network is gone", async () => {
  serve(approval("pending"))
  const client = renderCard()
  const approve = await screen.findByRole("button", { name: "Approve" })
  fetchMock.mockRejectedValue(new TypeError("Load failed"))
  fireEvent.click(approve)
  expect((await screen.findByRole("alert")).textContent).toContain(
    "That didn’t go through"
  )
  // Reading it again fails as well.
  await waitFor(() =>
    expect(
      client
        .getQueryCache()
        .getAll()
        .some((query) => query.state.status === "error")
    ).toBe(true)
  )
  expect(screen.getByRole("alert")).toBeTruthy()
  expect(
    screen.getByRole("button", { name: "Approve" }).hasAttribute("disabled")
  ).toBe(false)
})

it("sends one decision at a time", async () => {
  serve(approval("pending"))
  const answer = fetchMock.getMockImplementation()!
  let land = () => {}
  fetchMock.mockImplementation(async (input, init) => {
    if (init?.method === "PATCH")
      await new Promise<void>((resolve) => (land = resolve))
    return answer(input, init)
  })
  renderCard()
  const approve = await screen.findByRole("button", { name: "Approve" })
  const decline = screen.getByRole("button", { name: "Decline" })
  const held = () => [approve, decline].map((b) => b.hasAttribute("disabled"))
  expect(held()).toEqual([false, false])
  fireEvent.click(approve)
  await waitFor(() => expect(held()).toEqual([true, true]))
  fireEvent.click(decline)
  expect(screen.queryByRole("textbox")).toBeNull()
  land()
  await waitFor(() => expect(held()).toEqual([false, false]))
  expect(patches()).toEqual([
    { properties: { state: "approved" }, ifVersion: 4 },
  ])
})

it("reads an ended call once, and an open one again whenever it is asked to", async () => {
  const reads = () =>
    fetchMock.mock.calls.filter(([url]) =>
      String(url).includes("/llm/approval/a1")
    ).length
  serve(approval("running"))
  const client = renderCard()
  await screen.findByText("Approved, running")
  serve(approval("done"))
  await client.invalidateQueries()
  await screen.findByText("Approved and done")
  expect(reads()).toBe(2)
  await client.invalidateQueries()
  expect(reads()).toBe(2)
})

it("shows where a decided call ended, and offers nothing", async () => {
  serve(approval("failed", { error: "google answered HTTP 403" }))
  renderCard()
  expect(await screen.findByText("Approved, but it didn’t work")).toBeTruthy()
  expect(screen.getByText("google answered HTTP 403")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
})

const ACCOUNT_DIGEST = "a1b2c3d4".repeat(8)

function publication(state: string, extra: Record<string, unknown> = {}) {
  return approval(state, {
    function: undefined,
    thread: { ref: "substrate.reamde.dev/llm/thread/t1" },
    tool: "coder_workspace_publish",
    mcp: {
      server: { ref: "substrate.reamde.dev/llm/mcpserver/worker-1" },
      sandbox: true,
      tool: "workspace_publish",
    },
    arguments: {
      task: "task123",
      revision: 3,
      draft: true,
      title: "Add widget safety check",
      body: "**Checked** locally",
      githubAccount: `ada-github (${ACCOUNT_DIGEST})`,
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
        '+ "const unsafe = \\"<script>alert(1)</script>\\""',
      ].join("\n"),
    },
    ...extra,
  })
}

it("names a proposed pull request beside its decision, and keeps what pins the draft under the details", async () => {
  serve(publication("pending"))
  renderCard()
  expect(
    await screen.findByText("https://github.com/acme/widgets.git")
  ).toBeTruthy()
  expect(screen.getByText("Add widget safety check")).toBeTruthy()
  expect(screen.getByText("ada-github")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Open pull request" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Decline" })).toBeTruthy()
  // The change itself is a press away, never between the reader and the
  // decision.
  expect(screen.queryByText("src/app.ts")).toBeNull()
  const details = screen.getByText("Developer details").closest("details")!
  expect(details.open).toBe(false)
  expect(details.textContent).toContain("task123")
  expect(details.textContent).toContain(ACCOUNT_DIGEST)
  expect(details.textContent).toContain("Draft Yes")
  expect(details.textContent).not.toContain("Checked")

  fireEvent.click(screen.getByRole("button", { name: "Review the change" }))
  const page = within(await screen.findByRole("dialog"))
  expect(page.getByText("src/app.ts")).toBeTruthy()
  expect(page.getByText("Checked").tagName).toBe("STRONG")
  const injected = page.getByText(
    (_, el) =>
      el?.tagName === "TD" &&
      el.textContent?.trim() === 'const unsafe = "<script>alert(1)</script>"'
  )
  expect(injected.querySelector("script")).toBeNull()
})

describe("a publication of a draft that has a pull request already", () => {
  /** One that went through an hour before, for the revision before. */
  const earlier = (
    task = "task123",
    createdAt = "2026-11-09T09:00:00Z",
    revision = 2
  ) => {
    const record = publication("done", {
      output: JSON.stringify({
        number: 7,
        url: "https://github.com/acme/widgets/pull/7",
      }),
    })
    const args = record.properties.arguments as Record<string, unknown>
    return {
      ...record,
      id: "a0",
      createdAt,
      properties: {
        ...record.properties,
        arguments: { ...args, task, revision },
      },
    }
  }
  const lists = () =>
    fetchMock.mock.calls
      .map(([input]) => new URL(String(input), "https://example.test"))
      .filter((url) => url.searchParams.has("filter"))
      .map((url) => JSON.parse(url.searchParams.get("filter")!))
      .filter(({ kinds }) => kinds[0] === "substrate.reamde.dev/llm/approval")

  it("adds a commit to it, and says so on the card and on its page", async () => {
    serve(publication("pending"), [earlier("task456"), earlier()])
    renderCard()
    expect(await screen.findByText("Adds a commit to PR #7")).toBeTruthy()
    expect(screen.getByText(/wants to update a pull request/)).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Update pull request" })
    ).toBeTruthy()
    expect(lists()).toEqual([
      {
        kinds: ["substrate.reamde.dev/llm/approval"],
        referencing: {
          ref: "substrate.reamde.dev/llm/thread/t1",
          property: "thread",
        },
        properties: {
          state: { eq: "done" },
          tool: { eq: "coder_workspace_publish" },
        },
      },
    ])

    fireEvent.click(screen.getByRole("button", { name: "Review the change" }))
    const page = within(await screen.findByRole("dialog"))
    expect(
      page.getByText(
        "Adds a commit to PR #7, which keeps its title and description."
      )
    ).toBeTruthy()
    expect(
      page.getByRole("button", { name: "Update pull request" })
    ).toBeTruthy()
  })

  it.each([
    {
      what: "a commit and new words",
      revision: 2,
      retitle: true,
      card: "Adds a commit to PR #7 and changes its title and description",
    },
    {
      what: "new words alone",
      revision: 3,
      retitle: true,
      card: "Changes the title and description of PR #7",
    },
    {
      what: "nothing new",
      revision: 3,
      retitle: undefined,
      card: "PR #7 has this change already",
    },
  ])("gives it $what", async ({ revision, retitle, card }) => {
    const pending = publication("pending")
    Object.assign(pending.properties.arguments as object, { retitle })
    serve(pending, [
      earlier("task123", "2026-11-09T09:30:00Z", revision),
      earlier("task123", undefined, 1),
    ])
    renderCard()
    expect(await screen.findByText(card)).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Update pull request" })
    ).toBeTruthy()
  })

  it.each([
    ["another draft's", earlier("task456")],
    ["one asked for later", earlier("task123", "2026-11-09T11:00:00Z")],
    [
      "one that opened none",
      {
        ...publication("done"),
        id: "a0",
        createdAt: "2026-11-09T09:00:00Z",
      },
    ],
  ])("opens its own beside %s", async (_, other) => {
    serve(publication("pending"), [other])
    renderCard()
    await waitFor(() => expect(lists()).toHaveLength(1))
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(screen.getByText(/wants to open a pull request/)).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Open pull request" })
    ).toBeTruthy()
    expect(screen.queryByText(/Adds a commit/)).toBeNull()
    expect(screen.queryByText(/title and description/)).toBeNull()
  })

  it("still says that it opens one after the decision", async () => {
    serve(publication("pending"))
    const client = renderCard()
    await waitFor(() => expect(lists()).toHaveLength(1))
    await waitFor(() => expect(client.isFetching()).toBe(0))
    serve(publication("done"))
    await act(() => client.invalidateQueries())
    expect(await screen.findByText("Approved and done")).toBeTruthy()
    expect(screen.getByText(/asked to open a pull request/)).toBeTruthy()
  })

  it("claims neither where that cannot be read", async () => {
    serve(publication("pending"))
    const answer = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input, init) =>
      String(input).includes("filter=")
        ? Response.json({ error: { code: "internal" } }, { status: 500 })
        : answer(input, init)
    )
    renderCard()
    expect(
      await screen.findByRole("button", { name: "Publish the change" })
    ).toBeTruthy()
    expect(screen.getByText(/wants to publish a change/)).toBeTruthy()
    expect(screen.queryByText(/title and description/)).toBeNull()
  })

  describe("which it gives new words", () => {
    const rewording = (state: string) => {
      const record = publication(state)
      Object.assign(record.properties.arguments as object, { retitle: true })
      return record
    }
    const words = "Gives the pull request this title and description"

    it("says so before it is known which one it is", async () => {
      serve(rewording("pending"), [earlier()])
      const answer = fetchMock.getMockImplementation()!
      let known = () => {}
      const read = new Promise<void>((resolve) => (known = resolve))
      fetchMock.mockImplementation(async (input, init) => {
        if (String(input).includes("filter=")) await read
        return answer(input, init)
      })
      renderCard()
      expect(await screen.findByText(words)).toBeTruthy()
      expect(screen.getByText(/wants to publish a change/)).toBeTruthy()
      expect(
        screen.getByRole("button", { name: "Publish the change" })
      ).toBeTruthy()
      fireEvent.click(screen.getByRole("button", { name: "Review the change" }))
      const page = within(await screen.findByRole("dialog"))
      expect(page.getByText(`${words}.`)).toBeTruthy()

      known()
      expect(
        await page.findByText(
          "Adds a commit to PR #7 and changes its title and description."
        )
      ).toBeTruthy()
      expect(page.queryByText(`${words}.`)).toBeNull()
    })

    it("says so where that cannot be read", async () => {
      serve(rewording("pending"))
      const answer = fetchMock.getMockImplementation()!
      fetchMock.mockImplementation(async (input, init) =>
        String(input).includes("filter=")
          ? Response.json({ error: { code: "internal" } }, { status: 500 })
          : answer(input, init)
      )
      const client = renderCard()
      await waitFor(() => expect(lists()).toHaveLength(1))
      await waitFor(() => expect(client.isFetching()).toBe(0))
      expect(screen.getByText(words)).toBeTruthy()
      expect(screen.getByText(/wants to publish a change/)).toBeTruthy()
    })

    it("still says so once the call has ended", async () => {
      serve(rewording("done"), [earlier()])
      renderCard()
      expect(await screen.findByText(/asked to publish a change/)).toBeTruthy()
      expect(screen.getByText(words)).toBeTruthy()
      expect(lists()).toEqual([])
    })
  })

  it("is not looked for once the call has ended", async () => {
    serve(publication("done"), [earlier()])
    renderCard()
    expect(await screen.findByText(/asked to publish a change/)).toBeTruthy()
    expect(lists()).toEqual([])
  })
})

/** A chat with the call's row in its transcript and the card after it. */
function renderChat() {
  return renderCard(
    <ApprovalsBelowContext.Provider value={new Set(["a1"])}>
      <div data-testid="row">
        <ApprovalCard id="a1" />
      </div>
      <OpenApprovals ids={new Set(["a1"])} />
    </ApprovalsBelowContext.Provider>
  )
}

it.each([
  ["pending", "Waiting for your approval"],
  ["approved", "Approved, starting"],
  ["running", "Approved, running"],
])("shows a %s call after the transcript alone", async (state, heading) => {
  serve(approval(state))
  renderChat()
  await screen.findByText(heading)
  const below = screen.getByRole("region", { name: "Approvals" })
  expect(within(below).getByText(heading)).toBeTruthy()
  expect(screen.getByTestId("row").textContent).toBe("")
})

it.each([
  ["done", "Approved and done"],
  ["failed", "Approved, but it didn’t work"],
  ["denied", "Declined"],
])("shows a %s call at its row alone", async (state, heading) => {
  serve(approval(state))
  renderChat()
  expect(await screen.findByText(heading)).toBeTruthy()
  expect(within(screen.getByTestId("row")).getByText(heading)).toBeTruthy()
  expect(screen.getByRole("region", { name: "Approvals" }).textContent).toBe("")
})

it("shows an ended call below while no row shows it", async () => {
  serve(approval("failed", { error: "the worker went away" }))
  renderCard(<OpenApprovals ids={new Set(["a1"])} kept={new Set(["a1"])} />)
  const below = await screen.findByRole("region", { name: "Approvals" })
  expect(
    await within(below).findByText("Approved, but it didn’t work")
  ).toBeTruthy()
  expect(screen.getAllByText("the worker went away")).toHaveLength(1)
})

it("shows an open call at its row where nothing shows it below", async () => {
  serve(approval("pending"))
  renderCard()
  expect(await screen.findByRole("button", { name: "Approve" })).toBeTruthy()
})

it("shows a PR link on decided sandbox workspace_publish and Background pill on background exec", async () => {
  serve(
    approval("done", {
      function: undefined,
      mcp: {
        server: { ref: "substrate.reamde.dev/llm/mcpserver/worker-1" },
        sandbox: true,
        tool: "workspace_publish",
      },
      arguments: { task: "task123", revision: 3 },
      output: JSON.stringify({
        answer: {
          number: 42,
          url: "https://github.com/acme/widgets/pull/42",
        },
      }),
    })
  )
  renderCard()
  const prLink = await screen.findByRole("link", { name: /PR #42/ })
  expect(prLink.getAttribute("href")).toBe(
    "https://github.com/acme/widgets/pull/42"
  )

  cleanup()
  serve(
    approval("pending", {
      function: undefined,
      mcp: {
        server: { ref: "substrate.reamde.dev/llm/mcpserver/worker-1" },
        sandbox: true,
        tool: "workspace_exec",
      },
      arguments: {
        task: "task123",
        revision: 4,
        command: "go test ./...",
        background: true,
      },
    })
  )
  renderCard()
  expect(
    await screen.findByText("Background", { selector: '[data-slot="pill"]' })
  ).toBeTruthy()
  expect(screen.getByRole("button", { name: "Run command" })).toBeTruthy()
  expect(screen.getByText("go test ./...")).toBeTruthy()
  expect(screen.getByText(/don’t become part of the draft/)).toBeTruthy()

  cleanup()
  serve(
    approval("pending", {
      function: undefined,
      mcp: {
        server: { ref: "substrate.reamde.dev/llm/mcpserver/worker-1" },
        sandbox: true,
        tool: "workspace_exec",
      },
      arguments: {
        task: "task123",
        revision: 5,
        command: "gofmt -w .",
        keep: true,
      },
    })
  )
  renderCard()
  expect(
    await screen.findByText(/takes the files it changes into the draft/)
  ).toBeTruthy()
  expect(screen.queryByText(/don’t become part of the draft/)).toBeNull()
})

it.each([
  ["docker", "Widgets on Workshop, Docker", false],
  ["host", "Widgets on Workshop, directly on the machine", true],
])(
  "says where a command on %s runs, and whether anything contains it",
  async (runtime, place, bare) => {
    const provider = "substrate.reamde.dev/llm/environmentprovider/shed"
    const row = { ...approval(""), kind: "" }
    serve(
      approval("pending", {
        function: undefined,
        mcp: {
          server: { ref: "substrate.reamde.dev/llm/mcpserver/widgets-2" },
          sandbox: true,
          tool: "workspace_exec",
        },
        arguments: { task: "task123", revision: 4, command: "make" },
      })
    )
    const answer = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input, init) =>
      String(input).includes("filter=")
        ? Response.json({
            records: [
              {
                ...row,
                id: "widgets-2",
                properties: {
                  label: "Widgets",
                  runtime,
                  repository: "acme/widgets",
                  base: "main",
                  environmentProvider: { ref: provider },
                },
              },
            ],
            included: {
              [provider]: {
                ...row,
                id: "shed",
                properties: { label: "Workshop" },
              },
            },
          })
        : answer(input, init)
    )
    renderCard()
    expect(await screen.findByText(new RegExp(place))).toBeTruthy()
    expect(screen.getByText("acme/widgets, branch main")).toBeTruthy()
    expect(screen.queryByText(/widgets-2$/, { selector: "span" })).toBeNull()
    expect(
      Boolean(screen.queryByText(/directly on Workshop: nothing contains it/))
    ).toBe(bare)
    // What pins the draft is not for the owner to read first.
    expect(screen.getByText("task123").closest("details")).toBeTruthy()
  }
)

it.each([
  [
    "workspace_exec",
    { variables: ["NODE_ENV"], secretVariables: ["NPM_TOKEN"] },
    "Runs with NODE_ENV, and with the secret NPM_TOKEN.",
  ],
  ["workspace_check", { variables: ["A", "B", "C"] }, "Runs with A, B and C."],
  [
    "workspace_exec",
    { secretVariables: ["A", "B"] },
    "Runs with the secrets A and B.",
  ],
  [
    "workspace_publish",
    { variables: ["NODE_ENV"], secretVariables: ["NPM_TOKEN"] },
    "The sandbox gets the secret NPM_TOKEN, to keep its value out of the pull request.",
  ],
])("names the variables that go with %s", async (tool, names, words) => {
  const call = {
    function: undefined,
    mcp: {
      server: { ref: "substrate.reamde.dev/llm/mcpserver/worker-1" },
      sandbox: true,
      tool,
      ...names,
    },
    arguments: { task: "t1", command: "npm publish --dry-run" },
  }
  serve(approval("pending", call))
  renderCard()
  const line = await screen.findByText(words)
  expect(line.closest("details")).toBeNull()

  cleanup()
  serve(approval("done", call))
  renderCard()
  expect((await screen.findByText(words)).closest("details")).toBeTruthy()

  cleanup()
  serve(
    approval("pending", {
      ...call,
      mcp: { ...call.mcp, variables: undefined, secretVariables: undefined },
    })
  )
  renderCard()
  await screen.findByText("Waiting for your approval")
  expect(screen.queryByText(/Runs with|The sandbox gets/)).toBeNull()
})

describe("the page of a proposed change", () => {
  /** The chat is one step after another page, as it is in a browser. */
  beforeEach(() => {
    window.history.pushState(null, "", "/before")
    window.history.pushState(null, "", "/agents?thread=t1")
  })
  const address = () => window.location.pathname + window.location.search
  /** One step back leaves the chat: nothing of the page is left behind. */
  async function backLeavesTheChat() {
    window.history.back()
    await waitFor(() => expect(address()).toBe("/before"))
  }

  async function open(name = "Review the change") {
    fireEvent.click(await screen.findByRole("button", { name }))
    const page = await screen.findByRole("dialog")
    await waitFor(() => expect(address()).toBe("/agents?thread=t1&review=a1"))
    return page
  }
  const closed = () =>
    waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull()
      expect(address()).toBe("/agents?thread=t1")
    })

  it("is a step in the address that closing takes back", async () => {
    serve(publication("pending"))
    renderCard()
    const page = await open()
    fireEvent.click(within(page).getByRole("button", { name: "Close" }))
    await closed()
    await backLeavesTheChat()
  })

  it("opens from a link without a card, and closing leaves no step behind", async () => {
    window.history.replaceState(null, "", "/agents?thread=t1&review=a1")
    serve(publication("done"))
    renderCard(null)
    const page = await screen.findByRole("dialog", { name: "The change" })
    fireEvent.click(within(page).getByRole("button", { name: "Close" }))
    await closed()
    await backLeavesTheChat()
  })

  it("is a step again when a card opens it after a link did", async () => {
    window.history.replaceState(null, "", "/agents?thread=t1&review=a1")
    serve(publication("pending"))
    renderCard()
    const linked = await screen.findByRole("dialog")
    fireEvent.click(within(linked).getByRole("button", { name: "Close" }))
    await closed()
    const page = await open()
    fireEvent.click(within(page).getByRole("button", { name: "Close" }))
    await closed()
    await backLeavesTheChat()
  })

  it.each([
    ["a call that proposes none", approval("pending")],
    [
      "another server's tool of the same name",
      publication("pending", {
        mcp: {
          server: { ref: "substrate.reamde.dev/llm/mcpserver/worker-1" },
          tool: "workspace_publish",
        },
      }),
    ],
  ])("stays closed for %s", async (_, record) => {
    window.history.replaceState(null, "", "/agents?thread=t1&review=a1")
    serve(record)
    renderCard()
    await screen.findByText("Waiting for your approval")
    expect(screen.queryByRole("dialog")).toBeNull()
  })

  it("sends the approval's state alone and closes", async () => {
    serve(publication("pending"))
    renderCard()
    const page = await open()
    fireEvent.click(
      within(page).getByRole("button", { name: "Open pull request" })
    )
    await closed()
    expect(patches()).toEqual([
      { properties: { state: "approved" }, ifVersion: 4 },
    ])
    await backLeavesTheChat()
  })

  it("declines with the words begun on the card, and closes", async () => {
    serve(publication("pending"))
    renderCard()
    await startDecline("Split it in two.")
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
    const page = await open()
    const field = await startDecline("", within(page))
    expect(field.value).toBe("Split it in two.")
    // Escape leaves the field, not the page.
    fireEvent.keyDown(field, { key: "Escape" })
    await startDecline("", within(page))
    fireEvent.click(within(page).getByRole("button", { name: "Decline" }))
    await closed()
    expect(patches()).toEqual([
      {
        properties: { state: "denied", reason: "Split it in two." },
        ifVersion: 4,
      },
    ])
    await backLeavesTheChat()
  })

  it("stays open and says why when the decision is refused, as the card does", async () => {
    serve(publication("pending"))
    refuse()
    renderCard()
    const page = await open()
    fireEvent.click(
      within(page).getByRole("button", { name: "Open pull request" })
    )
    expect((await within(page).findByRole("alert")).textContent).toContain(
      "it changed meanwhile"
    )
    expect(address()).toBe("/agents?thread=t1&review=a1")
    fireEvent.click(within(page).getByRole("button", { name: "Close" }))
    await closed()
    expect(screen.getByRole("alert").textContent).toContain(
      "it changed meanwhile"
    )
  })

  /** The PATCH, answered when the test says so. */
  function hold() {
    const answer = fetchMock.getMockImplementation()!
    let land = () => {}
    fetchMock.mockImplementation(async (input, init) => {
      if (init?.method === "PATCH")
        await new Promise<void>((resolve) => (land = resolve))
      return answer(input, init)
    })
    return () => land()
  }
  function refuse() {
    const answer = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input, init) =>
      init?.method === "PATCH"
        ? Response.json(
            { error: { code: "conflict", message: "it changed meanwhile" } },
            { status: 409 }
          )
        : answer(input, init)
    )
  }

  it("closes once when Back comes before the decision has landed", async () => {
    serve(publication("pending"))
    const land = hold()
    renderCard()
    const page = await open()
    fireEvent.click(
      within(page).getByRole("button", { name: "Open pull request" })
    )
    await waitFor(() => expect(patches()).toHaveLength(1))
    window.history.back()
    await closed()
    // The card knows that it is being sent.
    const card = await screen.findByRole("button", {
      name: /Open pull request$/,
    })
    expect(card.hasAttribute("disabled")).toBe(true)
    land()
    await waitFor(() => expect(card.hasAttribute("disabled")).toBe(false))
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(address()).toBe("/agents?thread=t1")
    await backLeavesTheChat()
  })

  it("stays open on one call when the decision on another lands", async () => {
    serve(publication("pending"))
    const answer = fetchMock.getMockImplementation()!
    let land = () => {}
    fetchMock.mockImplementation(async (input, init) => {
      if (init?.method === "PATCH")
        await new Promise<void>((resolve) => (land = resolve))
      const response = await answer(input, init)
      if (!String(input).includes("/a2")) return response
      return Response.json({ ...(await response.json()), id: "a2" })
    })
    renderCard(<OpenApprovals ids={new Set(["a1", "a2"])} />)
    const reviews = await waitFor(() => {
      const both = screen.getAllByRole("button", { name: "Review the change" })
      expect(both).toHaveLength(2)
      return both
    })
    fireEvent.click(reviews[0])
    const first = await screen.findByRole("dialog")
    await waitFor(() => expect(address()).toBe("/agents?thread=t1&review=a1"))
    fireEvent.click(
      within(first).getByRole("button", { name: "Open pull request" })
    )
    await waitFor(() => expect(patches()).toHaveLength(1))
    window.history.back()
    await closed()

    fireEvent.click(reviews[1])
    await waitFor(() => expect(address()).toBe("/agents?thread=t1&review=a2"))
    land()
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(address()).toBe("/agents?thread=t1&review=a2")
    const second = screen.getByRole("dialog")
    fireEvent.click(within(second).getByRole("button", { name: "Close" }))
    await closed()
    await backLeavesTheChat()
  })

  it("stays as it was left while the call ends and its card moves", async () => {
    serve(publication("running"))
    const client = renderChat()
    const page = await open("See the change")
    const file = within(page).getByRole("button", { name: "src/app.ts" })
    fireEvent.click(file)
    expect(file.getAttribute("aria-expanded")).toBe("false")

    serve(publication("done"))
    await client.invalidateQueries()
    await waitFor(() =>
      expect(screen.getByTestId("row").textContent).toContain(
        "Approved and done"
      )
    )
    expect(screen.getByRole("dialog")).toBe(page)
    expect(file.isConnected).toBe(true)
    expect(file.getAttribute("aria-expanded")).toBe("false")
    fireEvent.click(within(page).getByRole("button", { name: "Close" }))
    await closed()
    await backLeavesTheChat()
  })

  it("takes the decision away once the call was decided elsewhere", async () => {
    serve(publication("pending"))
    const client = renderCard()
    const page = await open()
    serve(publication("approved"))
    await client.invalidateQueries()
    await waitFor(() =>
      expect(
        within(page).queryByRole("button", { name: "Open pull request" })
      ).toBeNull()
    )
    expect(within(page).getByText("The change")).toBeTruthy()
    expect(within(page).getByText("src/app.ts")).toBeTruthy()
  })

  it("says that it updates a pull request that is open already", async () => {
    const args = publication("pending").properties.arguments as {
      review: string
    }
    const base = "0123456789abcdef0123456789abcdef01234567"
    serve(
      publication("pending", {
        arguments: {
          ...args,
          review: args.review.replace(
            "\n\nFile",
            `\nUpdate PR #7 at ${"d".repeat(40)}, merging base ${base} (previous base ${"e".repeat(40)})\n\nFile`
          ),
        },
      })
    )
    renderCard()
    expect(
      await screen.findByText(/wants to update a pull request/)
    ).toBeTruthy()
    expect(screen.getByText(/Updates PR #7/)).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Update pull request" })
    ).toBeTruthy()
    const page = await open()
    expect(
      within(page).getByRole("button", { name: "Update pull request" })
    ).toBeTruthy()
  })
})

it("distinguishes a task search from consent to run it", async () => {
  serve(
    approval("pending", {
      function: {
        ref: "substrate.reamde.dev/core/function/substrate.reamde.dev/core/query",
      },
      tool: "query",
      arguments: {
        filter: { kinds: ["example.org/tasks/task"], search: "meeting" },
      },
    })
  )
  renderCard()
  await screen.findByText("Search tasks for “meeting”")
  const inspect = screen.getByRole("button", { name: "Details" })
  expect(inspect.getAttribute("aria-expanded")).toBe("false")
  fireEvent.click(inspect)
  expect(inspect.getAttribute("aria-expanded")).toBe("true")
  expect(patches()).toHaveLength(0)
  fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  await waitFor(() =>
    expect(patches()).toEqual([
      { ifVersion: 4, properties: { state: "approved" } },
    ])
  )
})
