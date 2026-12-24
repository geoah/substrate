// @vitest-environment jsdom
import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  act,
  cleanup,
  fireEvent,
  waitFor,
  render,
  screen,
  within,
} from "@testing-library/react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"
import { afterEach, expect, it, vi } from "vitest"

import { SandboxesPage } from "./sandboxes"
import { useLiveRecords } from "@/hooks/use-live-records"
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

/** What a change of a record on the page makes it read again. */
let hear: () => Promise<unknown>

function show(rows: Record<string, unknown[]> = {}, revision = 11) {
  const requests: URL[] = []
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      if (url.pathname.endsWith("server.json"))
        return Response.json({ features: [{ name: "agents", revision }] })
      requests.push(url)
      if (url.pathname.endsWith("/close")) {
        expect(init?.method).toBe("POST")
        expect(JSON.parse(String(init?.body))).toEqual({ ifVersion: 7 })
        rows.task = []
        return Response.json({ discarded: true })
      }
      if (url.pathname.endsWith("/artifact/result"))
        return Response.json(
          row("result", {
            task: ref("task", "calculation"),
            exitCode: 0,
            output: "<em>450 grams</em>",
            truncated: true,
          })
        )
      if (url.pathname.includes("/llm/approval/"))
        return Response.json(rows.approval[0])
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
          [thread.ref]: row("chat", {
            subject: "Dinner for six",
            environmentBinding: "pinned",
          }),
        },
      })
    }
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  hear = () =>
    Promise.all(
      vi
        .mocked(useLiveRecords)
        .mock.lastCall![1].map((queryKey) =>
          client.invalidateQueries({ queryKey })
        )
    )
  render(
    <NuqsTestingAdapter hasMemory>
      <QueryClientProvider client={client}>
        <SandboxesPage />
      </QueryClientProvider>
    </NuqsTestingAdapter>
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
      row("merged", {
        agent,
        thread: ref("thread", "child"),
        workspace,
        phase: "merged",
        operation: "workspace_open",
        goal: "Set the table",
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
  expect(screen.getByText("Merged")).toBeTruthy()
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

it("tells two helpers' requests apart by the goal of each draft", async () => {
  const held = { agent, thread, state: "pending" }
  show({
    approval: [
      row("open", {
        ...held,
        arguments: { goal: "Write the soup recipe" },
        mcp: { server, sandbox: true, tool: "workspace_open" },
      }),
      row("check", {
        ...held,
        arguments: { task: "w-2", revision: 3 },
        mcp: { server, sandbox: true, tool: "workspace_check" },
      }),
    ],
    task: [
      row("salad", {
        workspace,
        thread,
        goal: "Write the salad recipe",
        operation: "workspace_open",
        phase: "edited",
        remoteId: "w-2",
      }),
    ],
  })
  const section = within(
    await screen.findByRole("region", { name: "Current requests" })
  )
  expect(section.getByText("Write the soup recipe")).toBeTruthy()
  expect(await section.findByText("Write the salad recipe")).toBeTruthy()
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

it("shows the clone URL, branch, folder and runtime on connected sandbox rows", async () => {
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
  expect(
    screen
      .getByRole("link", {
        name: "https://github.com/team/project.git (opens in a new tab)",
      })
      .getAttribute("href")
  ).toBe("https://github.com/team/project")
  expect(screen.getByText(/Branch main · Folder pkg\/service/)).toBeTruthy()
})

it("says which environment works directly on its machine", async () => {
  show({
    mcpserver: [
      row("worker", { label: "Site", preset: "sandbox" }),
      row("other", { label: "Docs", preset: "sandbox" }),
    ],
    environment: [
      row("worker", { label: "Site", runtime: "host" }),
      row("other", { label: "Docs", runtime: "docker" }),
    ],
    approval: ["worker", "other"].map((id) =>
      row(`asks-${id}`, {
        agent,
        thread,
        state: "pending",
        mcp: {
          server: ref("mcpserver", id),
          sandbox: true,
          tool: "workspace_exec",
        },
      })
    ),
  })
  const section = within(
    await screen.findByRole("region", { name: "Current requests" })
  )
  expect(
    await section.findByText(/ Site, directly on the machine /)
  ).toBeTruthy()
  expect(section.getByText(/ Docs /).textContent).not.toContain("directly")
})

it("expands an inline approval card on Review & decide and manages active watches on rev 13", async () => {
  const held = {
    thread,
    agent,
    state: "pending",
    arguments: { script: "echo inline-review-script" },
  }
  const calls: Array<{ url: string; method: string; body?: string }> = []
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      const method = init?.method ?? "GET"
      calls.push({
        url: url.pathname + url.search,
        method,
        body: init?.body ? String(init.body) : undefined,
      })
      if (url.pathname.endsWith("server.json")) {
        return Response.json({ features: [{ name: "agents", revision: 13 }] })
      }
      if (method === "PATCH") {
        return Response.json({ id: "w1", version: 8 })
      }
      if (url.pathname.includes("/approval/real")) {
        return Response.json({
          id: "real",
          kind: `${LLM_PACKAGE}/approval`,
          version: 4,
          properties: {
            ...held,
            mcp: { server, sandbox: true, tool: "run_script" },
          },
          updatedAt: "2026-12-13T13:45:00Z",
        })
      }
      const kind = JSON.parse(url.searchParams.get("filter") ?? "{}")
        .kinds[0].split("/")
        .pop()
      if (kind === "approval") {
        return Response.json({
          records: [
            {
              id: "real",
              version: 4,
              properties: {
                ...held,
                mcp: { server, sandbox: true, tool: "run_script" },
              },
              updatedAt: "2026-12-13T13:45:00Z",
            },
          ],
          head: 1,
        })
      }
      if (kind === "watch") {
        return Response.json({
          records: [
            {
              id: "w1",
              version: 7,
              properties: {
                kind: "githubci",
                state: "active",
                agent,
                server,
                rootThread: thread,
                repository: "acme/widgets",
                prNumber: 42,
                prUrl: "https://github.com/acme/widgets/pull/42",
                lastSummary: "Waiting on build",
              },
              updatedAt: "2026-12-13T13:45:00Z",
            },
            {
              id: "w2",
              version: 2,
              properties: {
                kind: "sandboxcheck",
                state: "active",
                agent,
                server,
                rootThread: thread,
                lastSummary: "Running in background",
                failures: 4,
                failingSince: new Date(Date.now() - 180_000).toISOString(),
              },
              updatedAt: "2026-12-13T13:45:00Z",
            },
          ],
          head: 1,
        })
      }
      return Response.json({ records: [], head: 1 })
    }
  )

  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <NuqsTestingAdapter hasMemory>
      <QueryClientProvider client={client}>
        <SandboxesPage />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  )

  const reviewBtn = await screen.findByRole("button", {
    name: "Review & decide",
  })
  expect(screen.queryByText("echo inline-review-script")).toBeNull()
  fireEvent.click(reviewBtn)
  expect(await screen.findByText("echo inline-review-script")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Hide review" })).toBeTruthy()

  const watchesRegion = within(
    screen.getByRole("region", { name: "Active watches" })
  )
  expect(watchesRegion.getByText("Pull request")).toBeTruthy()
  expect(watchesRegion.getByText("Waiting on build")).toBeTruthy()
  expect(
    watchesRegion
      .getByText("https://github.com/acme/widgets.git")
      .getAttribute("href")
  ).toBe("https://github.com/acme/widgets")
  expect(
    watchesRegion.getByRole("link", { name: /PR #42/ }).getAttribute("href")
  ).toBe("https://github.com/acme/widgets/pull/42")
  // A summary from before the sandbox stopped answering would mislead.
  expect(watchesRegion.queryByText("Running in background")).toBeNull()
  expect(
    watchesRegion.getByText(
      "No answer from the sandbox for 3 min. It tries again by itself."
    )
  ).toBeTruthy()
  expect(watchesRegion.getByRole("button", { name: "Cancel" })).toBeTruthy()
  fireEvent.click(watchesRegion.getByRole("button", { name: "Stop following" }))
  await vi.waitFor(() =>
    expect(calls.some((c) => c.method === "PATCH")).toBe(true)
  )
  const patch = calls.find((c) => c.method === "PATCH")
  expect(patch?.url).toContain("/llm/watch/w1")
  expect(JSON.parse(patch?.body ?? "{}")).toEqual({
    properties: { cancelRequested: true },
    ifVersion: 7,
  })

  // Below revision 13, SandboxesPage must not request llm/watch.
  cleanup()
  const oldCalls = show({}, 12)
  expect(await screen.findByText(/No work recorded/)).toBeTruthy()
  expect(oldCalls.some((u) => u.search.includes("/watch"))).toBe(false)
})

it("opens the change a request proposes on a page of its own", async () => {
  const review = [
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
  ].join("\n")
  const request = (state: string) => ({
    ...row("pub", {
      thread,
      agent,
      state,
      mcp: { server, sandbox: true, tool: "workspace_publish" },
      arguments: { title: "Count to two", review },
    }),
    version: 4,
  })
  const rows = { approval: [request("pending")] }
  const requests = show(rows)
  const lists = () =>
    requests.filter((url) =>
      url.searchParams.get("filter")?.includes(`"${LLM_PACKAGE}/approval"`)
    ).length
  fireEvent.click(
    await screen.findByRole("button", { name: "Review & decide" })
  )
  fireEvent.click(
    await screen.findByRole("button", { name: "Review the change" })
  )
  const page = within(await screen.findByRole("dialog"))
  expect(page.getByText("src/app.ts")).toBeTruthy()
  expect(page.getByRole("button", { name: "Open pull request" })).toBeTruthy()

  // Somebody declines it in the chat meanwhile.
  const read = lists()
  rows.approval = [request("denied")]
  await act(hear)
  expect(lists()).toBeGreaterThan(read)
  await waitFor(() =>
    expect(page.queryByRole("button", { name: "Open pull request" })).toBeNull()
  )
  expect(page.getByText("src/app.ts")).toBeTruthy()
})

it("separates catalog management from activity and confirms the exact private workspace before discarding", async () => {
  const draft = {
    ...row("checkout", {
      thread,
      workspace,
      agent,
      goal: "Finish report",
      operation: "workspace_open",
      phase: "edited",
      revision: 4,
      expiresAt: "2099-01-01T00:00:00Z",
    }),
    version: 7,
  }
  const requests = show(
    {
      task: [
        draft,
        {
          ...draft,
          id: "expired",
          properties: {
            ...draft.properties,
            expiresAt: "2000-01-01T00:00:00Z",
          },
        },
        {
          ...draft,
          id: "merged",
          properties: { ...draft.properties, phase: "merged" },
        },
      ],
    },
    17
  )
  const workspaces = within(
    await screen.findByRole("region", { name: "Thread workspaces" })
  )
  const end = await workspaces.findByRole("button", { name: "End sandbox" })
  expect(
    screen.getByRole("link", { name: "Machines" }).getAttribute("href")
  ).toBe("/sandboxes/machines")
  expect(workspaces.getByText("Dinner for six")).toBeTruthy()
  fireEvent.click(end)
  expect(await screen.findByText(/permanently discards/)).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
  expect(requests.filter((r) => r.pathname.endsWith("/close"))).toHaveLength(0)
  fireEvent.click(end)
  fireEvent.click(
    await screen.findByRole("button", { name: "Discard workspace" })
  )
  await waitFor(() =>
    expect(
      requests.filter((r) => r.pathname.endsWith("/task/checkout/close"))
    ).toHaveLength(1)
  )
  expect(await workspaces.findByText(/No active workspaces/)).toBeTruthy()
})

it("says of recent work, of its draft and of what is active that it waits in line", async () => {
  const work = (id: string, operation: string, phase: string) =>
    row(id, {
      agent,
      thread,
      workspace,
      operation,
      phase,
      expiresAt: "2999-01-01T00:00:00Z",
    })
  show(
    {
      mcpserver: [
        row("worker", {
          label: "Home",
          preset: "sandbox",
          status: "connected",
        }),
      ],
      environment: [row("worker", { enabled: true })],
      task: [
        work("command", "workspace_exec", "checking"),
        work("draft", "workspace_open", "opened"),
      ],
      watch: [
        row("w1", {
          kind: "sandboxexec",
          state: "active",
          server,
          thread,
          rootThread: thread,
          task: ref("task", "command"),
          lastSummary: "Waiting in line (poll 2)",
        }),
      ],
    },
    17
  )
  const recent = within(
    await screen.findByRole("region", { name: "Recent work" })
  )
  expect(await recent.findAllByText("Waiting in line")).toHaveLength(2)
  expect(recent.queryByText("Checking")).toBeNull()
  // Once for the draft, once for the command, and no count of the asking.
  expect(screen.getAllByText("Waiting in line").length).toBeGreaterThan(3)
  expect(screen.queryByText(/poll 2/)).toBeNull()
})
