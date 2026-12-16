// @vitest-environment jsdom
import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { SandboxesPage } from "./sandboxes"
import { LLM_PACKAGE } from "@/lib/core-kinds"

vi.mock("@/hooks/use-live-records", () => ({ useLiveRecords: vi.fn() }))
vi.mock("@tanstack/react-router", () => ({
  Link: ({
    to,
    children,
    search,
    params,
  }: {
    to: string
    children: ReactNode
    search?: { thread?: string; preset?: string }
    params?: { id: string }
  }) => (
    <a
      href={
        to.replace("$id", params?.id ?? "") +
        (search ? "?" + new URLSearchParams(search).toString() : "")
      }
    >
      {children}
    </a>
  ),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const ref = (kind: string, id: string) => ({
  ref: `${LLM_PACKAGE}/${kind}/${id}`,
})
const server = ref("mcpserver", "worker")
const thread = ref("thread", "chat")
const workspace = ref("workspace", "files")
const agent = {
  ref: "substrate.reamde.dev/core/agent/substrate.reamde.dev/assistant/moss",
}
function row(id: string, properties: Record<string, unknown>) {
  return { id, properties, updatedAt: "2026-12-13T13:45:00Z" }
}

function show(rows: Record<string, unknown[]> = {}, revision = 11) {
  const requests: URL[] = []
  vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
    const url = new URL(String(input), "https://example.test")
    if (url.pathname.endsWith("server.json"))
      return Response.json({ features: [{ name: "agents", revision }] })
    requests.push(url)
    if (url.pathname.endsWith("/artifact/result"))
      return Response.json(
        row("result", {
          task: ref("task", "calculation"),
          exitCode: 0,
          output: "<em>450 grams</em>",
          truncated: true,
        })
      )
    const kind = JSON.parse(url.searchParams.get("filter") ?? "{}")
      .kinds[0].split("/")
      .pop()
    return Response.json({
      records: rows[kind] ?? [],
      head: 1,
      included: {
        [workspace.ref]: row("files", {
          environment: ref("environment", "worker"),
          thread,
        }),
        [thread.ref]: row("chat", { subject: "Dinner for six" }),
      },
    })
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <SandboxesPage />
    </QueryClientProvider>
  )
  return requests
}

it("shows the chat and outcome, loading only the requested result on expansion", async () => {
  const requests = show({
    mcpserver: [
      row("worker", {
        label: "Home",
        preset: "sandbox",
        status: "connected",
        url: "https://private.test",
        policy: { mode: "readwrite" },
      }),
    ],
    environment: [row("worker", { enabled: false })],
    task: [
      row("calculation", {
        agent,
        thread,
        workspace,
        phase: "completed",
        operation: "run_script",
        remoteId: "worker-secret-id",
        result: ref("artifact", "result"),
      }),
      row("draft", {
        agent,
        thread: ref("thread", "child"),
        workspace,
        phase: "edited",
        operation: "workspace_open",
        goal: "Prepare the menu",
      }),
      row("checking", {
        agent,
        thread: ref("thread", "child"),
        workspace,
        phase: "checking",
        operation: "workspace_check",
        goal: "Verify recipes",
      }),
      row("interrupted", {
        agent,
        workspace,
        phase: "interrupted",
        operation: "workspace_run",
        goal: "workspace_run",
      }),
      row("command", {
        agent,
        workspace,
        phase: "completed",
        operation: "workspace_exec",
        goal: "workspace_exec",
      }),
    ],
  })
  expect(await screen.findByText("Dinner for six")).toBeTruthy()
  expect(screen.getByText("alpha")).toBeTruthy()
  expect(screen.getAllByText("Completed")).toHaveLength(2)
  expect(screen.getByText("Changes saved")).toBeTruthy()
  expect(screen.getByText("Checking")).toBeTruthy()
  expect(screen.getByText("Interrupted")).toBeTruthy()
  expect(screen.getByText("Run against repository")).toBeTruthy()
  expect(screen.getByText(/Repository script/)).toBeTruthy()
  expect(screen.getByText("Run a command")).toBeTruthy()
  expect(screen.getByText(/Workspace command/)).toBeTruthy()
  expect(screen.getByText("Paused")).toBeTruthy()
  expect(screen.getByText("Manage").getAttribute("href")).toBe(
    "/providers/mcp/worker"
  )
  for (const chat of screen.getAllByText("Open chat"))
    expect(chat.getAttribute("href")).toBe("/agents?thread=chat")
  const task = requests.find(
    (url) => url.searchParams.get("expand") === "workspace,thread"
  )
  expect(JSON.parse(task!.searchParams.get("filter")!)).toMatchObject({
    properties: { workspace: { exists: true } },
  })
  expect(
    screen.queryByText(/run_script|worker-secret-id|private\.test/)
  ).toBeNull()
  expect(requests.every((url) => !url.pathname.includes("/artifact/"))).toBe(
    true
  )
  const details = screen.getAllByRole("button", {
    name: "Developer details",
  })[0]
  fireEvent.click(details)
  const output = await screen.findByText("<em>450 grams</em>")
  expect(output.childElementCount).toBe(0)
  expect(screen.getByText(/Only part of the output/)).toBeTruthy()
  expect(screen.getByText("worker-secret-id")).toBeTruthy()
  fireEvent.click(details)
  expect(details.getAttribute("aria-expanded")).toBe("false")
})

it("links only engine-stamped sandbox requests back to the approving conversation", async () => {
  const held = {
    agent,
    thread,
    state: "pending",
    arguments: { script: "unreviewed input" },
  }
  show({
    approval: [
      row("real", {
        ...held,
        mcp: { server, sandbox: true, tool: "run_script" },
      }),
      row("other", {
        ...held,
        mcp: { server, sandbox: false, tool: "workspace_publish" },
      }),
      row("active", {
        ...held,
        state: "running",
        mcp: { server, sandbox: true, tool: "workspace_check" },
      }),
    ],
  })
  const section = within(
    await screen.findByRole("region", { name: "Current requests" })
  )
  expect(section.getByText("Needs approval")).toBeTruthy()
  expect(section.getByText("Running")).toBeTruthy()
  expect(section.getByText("Run a script")).toBeTruthy()
  expect(section.getByText("Review in chat").getAttribute("href")).toBe(
    "/agents?thread=chat"
  )
  expect(section.queryByText(/unreviewed input|Open a pull request/)).toBeNull()
})

it("offers setup for an empty repository and makes no activity requests on old servers", async () => {
  const requests = show({}, 10)
  expect(
    await screen.findByText(/doesn’t support sandbox activity/)
  ).toBeTruthy()
  expect(requests).toHaveLength(0)
  cleanup()
  show()
  expect(await screen.findByText(/No work recorded/)).toBeTruthy()
  expect(screen.getByText("Connect sandbox").getAttribute("href")).toBe(
    "/providers/mcp/new?preset=sandbox"
  )
})

it("shows repository binding and runtime pills on connected sandbox rows", async () => {
  show({
    mcpserver: [
      row("worker", {
        label: "Worker A",
        preset: "sandbox",
        enabled: true,
        status: "connected",
        policy: { mode: "readwrite" },
      }),
    ],
    environment: [
      row("worker", {
        label: "Worker A",
        enabled: true,
        lifecycle: "ondemand",
        runtime: "agentsubstrate",
        repository: "team/project",
        base: "main",
        directory: "pkg/service",
      }),
    ],
  })
  expect(await screen.findByText("Worker A")).toBeTruthy()
  expect(screen.getByText("Agent Substrate")).toBeTruthy()
  expect(screen.getByText("team/project@main · pkg/service")).toBeTruthy()
})
