// @vitest-environment jsdom
/** The approval card: a waiting call shows which agent asks, what would run
 * with exactly what, and Approve and Decline; approving sends the state
 * alone, against the version read. A decided call shows where it ended. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { ApprovalCard } from "./approval-card"
import type { SubstrateRecord } from "@/lib/api/types"

const fetchMock = vi.fn<typeof fetch>()
beforeEach(() => vi.stubGlobal("fetch", fetchMock))
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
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

function serve(record: SubstrateRecord) {
  fetchMock.mockImplementation(async (input, init) => {
    const url = String(input)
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

function renderCard() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ApprovalCard id="a1" />
    </QueryClientProvider>
  )
}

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

it("declines with the state alone", async () => {
  serve(approval("pending"))
  renderCard()
  fireEvent.click(await screen.findByRole("button", { name: "Decline" }))
  await waitFor(() =>
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === "PATCH")
    ).toBe(true)
  )
  const [, init] = fetchMock.mock.calls.find(([, i]) => i?.method === "PATCH")!
  expect(JSON.parse(String(init?.body))).toEqual({
    properties: { state: "denied" },
    ifVersion: 4,
  })
})

it("shows where a decided call ended, and offers nothing", async () => {
  serve(approval("failed", { error: "google answered HTTP 403" }))
  renderCard()
  expect(await screen.findByText("Approved, but it didn’t work")).toBeTruthy()
  expect(screen.getByText("google answered HTTP 403")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
})
