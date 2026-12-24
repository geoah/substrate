// @vitest-environment jsdom
/** A command that goes on in the background after its call was answered: the
 * line of the call and the card of its approval say that it waits or runs,
 * from its watch, until that has ended. */
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { act, cleanup, render, screen } from "@testing-library/react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { ApprovalCard } from "./approval-card"
import { SandboxIdsContext } from "./sandbox-calls"
import { ToolCallCard } from "./tool-call"

let watch: Record<string, unknown>
const output = (more: Record<string, unknown> = { watch: "w1" }) =>
  `<mcp-tool-result server="Shop" tool="workspace_exec">\n${JSON.stringify({ task: "t1", revision: 2, running: true, ...more })}\n</mcp-tool-result>`

beforeEach(() => {
  watch = {
    kind: "sandboxexec",
    state: "active",
    attempts: 2,
    lastSummary: "Waiting in line (poll 2)",
  }
  vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
    const path = decodeURIComponent(String(input))
    if (path.includes("/llm/watch/w1"))
      return Response.json({ id: "w1", version: 1, properties: watch })
    if (path.includes("/llm/approval/a1"))
      return Response.json({
        id: "a1",
        kind: "substrate.reamde.dev/llm/approval",
        version: 1,
        properties: {
          state: "done",
          tool: "workspace_exec",
          arguments: { command: "make test" },
          mcp: {
            server: { ref: "substrate.reamde.dev/llm/mcpserver/shop" },
            sandbox: true,
            tool: "workspace_exec",
          },
          output: output(),
        },
      })
    return Response.json({ records: [], head: 1 })
  })
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function show(card: React.ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <NuqsTestingAdapter>
      <QueryClientProvider client={client}>
        <SandboxIdsContext.Provider value={new Set(["shop"])}>
          {card}
        </SandboxIdsContext.Provider>
      </QueryClientProvider>
    </NuqsTestingAdapter>
  )
  return async (next: Record<string, unknown>) => {
    watch = { ...watch, ...next }
    await act(() => client.invalidateQueries())
  }
}
const call = (more?: Record<string, unknown>) => (
  <ToolCallCard
    call={{
      id: "c1",
      name: "shop_exec",
      callable: "mcp:shop/workspace_exec",
      arguments: "{}",
      output: JSON.stringify({ output: output(more) }),
      ok: true,
    }}
  />
)

it("follows a command from the line to its end on the line of its call", async () => {
  const becomes = show(call())
  await screen.findByText("Waiting in line to run a command…")
  expect(screen.queryByLabelText("Done")).toBeNull()
  await becomes({ lastSummary: "Running in background (poll 3)" })
  await screen.findByText("Running a command in the background…")
  expect(screen.queryByLabelText("Done")).toBeNull()
  await becomes({ state: "completed", lastSummary: "Finished" })
  await screen.findByText("Ran a command")
  expect(screen.getByLabelText("Done")).toBeTruthy()
})

it("claims no success for a command that was canceled or did not run", async () => {
  const becomes = show(call())
  await screen.findByText("Waiting in line to run a command…")
  await becomes({ state: "failed", lastSummary: "Did not run" })
  await screen.findByText("Didn’t work")
  cleanup()
  watch.state = "canceled"
  show(call())
  await screen.findByText("Canceled")
})

it("does not call a command finished that nothing watches", async () => {
  show(call({ note: "Check it yourself." }))
  await screen.findByText("Asked to run a command in the background")
  expect(screen.queryByText("Ran a command")).toBeNull()
})

it("says on the card of its approval where the command stands", async () => {
  const becomes = show(<ApprovalCard id="a1" />)
  await screen.findByText("Approved, waiting in line")
  await becomes({ lastSummary: "Running in background (poll 3)" })
  await screen.findByText("Approved, running in the background")
  await becomes({ state: "completed" })
  await screen.findByText("Approved and done")
})
