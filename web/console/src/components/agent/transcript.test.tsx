// @vitest-environment jsdom
/** The conversation's shape: your messages as bubbles, the agent's
 * consecutive turns as ONE reply under one mark, its prose rendered with the
 * records it names as their marks, and the substrate's own decisions as a
 * quiet line. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"
import type { ReactNode } from "react"
import { afterEach, describe, expect, it, vi } from "vitest"

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    to,
    params,
    children,
    ...rest
  }: {
    to: string
    params?: Record<string, string>
    children: ReactNode
  } & React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a data-to={to} data-params={JSON.stringify(params ?? {})} {...rest}>
      {children}
    </a>
  ),
}))

const prefs = vi.hoisted(() => ({ technical: false }))
vi.mock("@/hooks/use-console-preferences", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/hooks/use-console-preferences")>()),
  useTechnicalDetails: () => [prefs.technical, () => {}],
}))

import type { TurnView } from "@/lib/api/transcript"
import { SandboxIdsContext } from "./sandbox-calls"
import { Transcript } from "./transcript"

const turn = (over: Partial<TurnView>): TurnView => ({
  key: "t0",
  role: "user",
  content: "",
  tools: [],
  ...over,
})

afterEach(() => {
  cleanup()
  prefs.technical = false
})

describe("the transcript", () => {
  it("folds consecutive agent turns into one reply under one mark", () => {
    const { container } = render(
      <Transcript
        agentId="ada.localhost/llm/substrate"
        turns={[
          turn({ content: "What is left?" }),
          turn({
            key: "a1",
            role: "assistant",
            tools: [
              { id: "c1", name: "query", arguments: '{"q":"left"}', ok: true },
            ],
          }),
          turn({ key: "a2", role: "assistant", content: "Two things." }),
        ]}
      />
    )
    expect(
      container.querySelectorAll('[data-slot="user-message"]')
    ).toHaveLength(1)
    expect(
      container.querySelectorAll('[data-slot="agent-message"]')
    ).toHaveLength(1)
    expect(container.querySelectorAll('[data-actor="agent"]')).toHaveLength(1)
    expect(screen.getByText("Searched your records for “left”")).toBeTruthy()
    expect(screen.getByText("Two things.")).toBeTruthy()
  })

  it("collapses consecutive single-tool assistant turns into one Checked N steps disclosure", () => {
    render(
      <Transcript
        agentId="ada.localhost/llm/substrate"
        turns={[
          turn({ content: "Check my week" }),
          turn({
            key: "a1",
            role: "assistant",
            tools: [
              {
                id: "c1",
                name: "query",
                arguments: '{"q":"events"}',
                ok: true,
              },
            ],
          }),
          turn({
            key: "a2",
            role: "assistant",
            tools: [
              { id: "c2", name: "query", arguments: '{"q":"tasks"}', ok: true },
            ],
          }),
          turn({
            key: "a3",
            role: "assistant",
            tools: [
              { id: "c3", name: "query", arguments: '{"q":"notes"}', ok: true },
            ],
            content: "You have three items.",
          }),
        ]}
      />
    )
    const disclosure = screen.getByRole("button", { name: /Checked 3 steps/ })
    expect(disclosure).toBeTruthy()
    expect(screen.queryByText("Searched your records for “events”")).toBeNull()
    fireEvent.click(disclosure)
    expect(screen.getByText("Searched your records for “events”")).toBeTruthy()
    expect(screen.getByText("Searched your records for “tasks”")).toBeTruthy()
    expect(screen.getByText("Searched your records for “notes”")).toBeTruthy()
    expect(screen.getByText("You have three items.")).toBeTruthy()
  })

  it("keeps function changes and live and stored writes outside the read summary", () => {
    const kind = "ada.localhost/tasks/task"
    const saved = (id: string) => ({
      id,
      name: "write",
      arguments: JSON.stringify({ op: "put", kind }),
      output: JSON.stringify({ record: { kind, id } }),
      ok: true,
    })
    const { container } = render(
      <Transcript
        turns={[
          turn({
            key: "reads",
            role: "assistant",
            tools: ["a", "b"].map((id) => ({
              id,
              name: "query",
              arguments: "{}",
              ok: true,
            })),
          }),
          turn({
            key: "writes",
            role: "assistant",
            tools: [
              {
                id: "c",
                name: "save_item",
                arguments: "{}",
                ok: true,
                output: '{"effects":1}',
                changes: [{ kind, id: "c", op: "put", seq: 1 }],
              },
              {
                ...saved("d"),
                changes: [{ kind, id: "d", op: "put", seq: 2 }],
              },
            ],
          }),
          turn({ key: "live", role: "assistant", tools: [saved("e")] }),
          turn({ key: "answer", role: "assistant", content: "Done." }),
        ]}
      />
    )
    expect(screen.getByRole("button", { name: /Checked 2 steps/ })).toBeTruthy()
    const links = container.querySelectorAll(
      'a[data-to="/data/$authority/$pkg/$name/$id"]'
    )
    expect(
      Array.from(
        links,
        (link) => JSON.parse(link.getAttribute("data-params") ?? "{}").id
      )
    ).toEqual(["c", "d", "e"])
  })

  it("keeps what was scheduled outside the read summary, and a look at it inside", () => {
    const did = (id: string, args: object, output: object) =>
      turn({
        key: id,
        role: "assistant",
        tools: [
          {
            id,
            name: "schedule",
            arguments: JSON.stringify(args),
            output: JSON.stringify(output),
            ok: true,
          },
        ],
      })
    render(
      <Transcript
        turns={[
          did("a", { op: "list" }, { actions: [], count: 0 }),
          did("b", { op: "list" }, { actions: [], count: 0 }),
          did("c", { op: "create", label: "Say what is due" }, { id: "s1" }),
          turn({ key: "answer", role: "assistant", content: "Done." }),
        ]}
      />
    )
    screen.getByRole("button", { name: /Checked 2 steps/ })
    screen.getByText("Scheduled “Say what is due”")
    expect(
      screen
        .getByText("See what is scheduled")
        .closest("a")
        ?.getAttribute("data-to")
    ).toBe("/scheduled")
  })

  it("renders the records a reply names as their marks", () => {
    const { container } = render(
      <Transcript
        turns={[
          turn({
            key: "a1",
            role: "assistant",
            content: "- ada.localhost/tasks/task/x052 is **late**",
          }),
        ]}
      />
    )
    const mark = container.querySelector(
      'a[data-to="/data/$authority/$pkg/$name/$id"]'
    )
    expect(JSON.parse(mark?.getAttribute("data-params") ?? "{}")).toEqual({
      authority: "ada.localhost",
      pkg: "tasks",
      name: "task",
      id: "x052",
    })
    expect(container.querySelector("li strong")?.textContent).toBe("late")
  })

  it("says a background job's end as a quiet line, by the sub-agent's name", () => {
    render(
      <Transcript
        turns={[
          turn({
            key: "s2",
            role: "system",
            content: JSON.stringify({
              event: "toolCompleted",
              toolCallId: "c1",
              name: "librarian",
              callable: "agent:substrate.reamde.dev:assistant:librarian",
              ok: true,
              output: "{}",
            }),
          }),
          turn({
            key: "s3",
            role: "system",
            content: JSON.stringify({
              event: "toolCompleted",
              toolCallId: "c2",
              name: "librarian",
              callable: "agent:substrate.reamde.dev:assistant:librarian",
              ok: false,
              output: '{"error":"interrupted"}',
            }),
          }),
        ]}
      />
    )
    expect(
      screen.getByText("Librarian finished in the background")
    ).toBeTruthy()
    expect(
      screen.getByText("Librarian didn’t finish in the background")
    ).toBeTruthy()
    // Decoded, so never shown as the raw envelope.
    expect(screen.queryByText(/toolCompleted/)).toBeNull()
  })

  it("says that the work went on by itself, and never the words the model got", () => {
    render(
      <Transcript
        agentId="substrate.reamde.dev/assistant/moss"
        turns={[
          turn({
            key: "s4",
            role: "system",
            content: JSON.stringify({
              event: "workContinued",
              reason: "deadline",
              next: "Do the open steps of the plan.",
              openSteps: 2,
            }),
          }),
        ]}
      />
    )
    expect(
      screen.getByText(
        "This run reached its limit. Moss goes on by itself with 2 steps left."
      )
    ).toBeTruthy()
    expect(screen.queryByText(/Do the open steps/)).toBeNull()
  })

  it("tells news of a pull request as a sentence that links it", () => {
    render(
      <Transcript
        agentId="substrate.reamde.dev/assistant/moss"
        turns={[
          turn({
            key: "s5",
            role: "system",
            content: JSON.stringify({
              event: "workspaceWatchEvent",
              kind: "githubci",
              reason: "pr_merged",
              prNumber: 12,
              prUrl: "https://github.com/org/project/pull/12",
              next: "Finish the plan.",
            }),
          }),
        ]}
      />
    )
    const link = screen.getByRole("link", { name: /PR #12/ })
    expect(link.getAttribute("href")).toBe(
      "https://github.com/org/project/pull/12"
    )
    expect(link.closest("[data-slot=watch]")?.textContent).toMatch(
      /^PR #12.* was merged$/
    )
    expect(screen.queryByText(/Finish the plan|workspaceWatchEvent/)).toBeNull()
  })

  it("says a decision in words", () => {
    render(
      <Transcript
        turns={[
          turn({
            key: "s1",
            role: "system",
            content: JSON.stringify({
              event: "proposalDecision",
              request: "substrate.reamde.dev/core/recordpatchrequest/cr1",
              decision: "rejected",
              op: "patch",
              target: "ada.localhost/tasks/task/x052",
            }),
          }),
        ]}
      />
    )
    expect(screen.getByText("You dismissed the change to")).toBeTruthy()
  })

  it("shows a summary as one folded line that opens to the summary text", () => {
    const { container } = render(
      <Transcript
        agentId="ada.localhost/llm/substrate"
        turns={[
          turn({ content: "What is left?" }),
          turn({ key: "a1", role: "assistant", content: "Two things." }),
          turn({
            key: "s1",
            role: "summary",
            content: "## Goal\nShip the **report**.",
            compaction: { from: "m1", through: "m9", tokensBefore: 180000 },
          }),
          turn({ key: "a2", role: "assistant", content: "Next one." }),
        ]}
      />
    )
    const toggle = screen.getByRole("button", {
      name: "Earlier conversation compacted",
    })
    expect(screen.queryByText("report")).toBeNull()
    // The summary splits the agent's turns: it is not something it said.
    expect(
      container.querySelectorAll('[data-slot="agent-message"]')
    ).toHaveLength(2)
    // Everyday mode says nothing about ranges or tokens.
    expect(screen.queryByText(/tokens/)).toBeNull()
    fireEvent.click(toggle)
    expect(container.querySelector("strong")?.textContent).toBe("report")
  })

  it("shows a live compaction as the same line, with nothing to open", () => {
    render(
      <Transcript
        turns={[
          turn({
            key: "live-c1",
            role: "summary",
            compaction: { tokensBefore: 900, covered: 6 },
          }),
        ]}
      />
    )
    expect(screen.getByText("Earlier conversation compacted")).toBeTruthy()
    expect(screen.queryByRole("button")).toBeNull()
  })

  it("says what a compaction covered and cost in technical mode", () => {
    prefs.technical = true
    render(
      <Transcript
        turns={[
          turn({
            key: "s1",
            role: "summary",
            content: "Summary.",
            compaction: {
              from: "m1",
              through: "m9",
              tokensBefore: 180000,
              model: "claude-opus-5",
              promptTokens: 2000,
              completionTokens: 400,
            },
          }),
        ]}
      />
    )
    expect(
      screen.getByText(
        `The conversation had reached ${(180000).toLocaleString()} tokens. claude-opus-5 wrote the summary with ${(2400).toLocaleString()} tokens.`
      )
    ).toBeTruthy()
    expect(screen.getByText("m1")).toBeTruthy()
    expect(screen.getByText("m9")).toBeTruthy()
  })

  it("puts a turn's thinking above its text, and none on a turn without", () => {
    const { container } = render(
      <Transcript
        turns={[
          turn({ content: "hi" }),
          turn({
            key: "a1",
            role: "assistant",
            content: "Hello.",
            reasoning: "greet back",
            reasoningMillis: 2000,
          }),
          turn({ key: "u2", content: "again" }),
          turn({ key: "a2", role: "assistant", content: "Hello again." }),
        ]}
      />
    )
    const disclosures = container.querySelectorAll('[data-slot="reasoning"]')
    expect(disclosures).toHaveLength(1)
    expect(screen.getByText("Thought for 2 s")).toBeTruthy()
    const reply = container.querySelector('[data-slot="agent-message"]')!
    expect(reply.textContent?.indexOf("Thought for 2 s")).toBeLessThan(
      reply.textContent?.indexOf("Hello.") ?? 0
    )
  })

  it("shows the records a message is about as chips above it", () => {
    const { container } = render(
      <Transcript
        turns={[
          turn({
            content: "What is due?",
            contextRecords: [{ kind: "ada.example.com/tasks/task", id: "q4" }],
          }),
        ]}
      />
    )
    const chips = container.querySelector('[data-slot="context-records"]')
    expect(chips?.textContent).toContain("About")
    expect(
      container.querySelector('[data-slot="user-message"]')?.textContent
    ).toBe("What is due?")
  })

  it("shows what the owner said with a declined call, as plain text", () => {
    const declined = (key: string, over = {}) =>
      turn({
        key,
        role: "system",
        content: JSON.stringify({
          event: "approvalDecided",
          approval: `substrate.reamde.dev/llm/approval/${key}`,
          decision: "denied",
          tool: "gmail_send",
          ...over,
        }),
      })
    const words = "Send it to Bo.\nAnd <b>shorter</b>, please."
    render(
      <Transcript
        turns={[declined("a1", { ownerSaid: words }), declined("a2")]}
      />
    )
    expect(screen.getByText("You declined Gmail send:")).toBeTruthy()
    expect(screen.getByText("You declined Gmail send")).toBeTruthy()
    const said = screen.getByText(/^Send it to Bo/)
    expect(said.textContent).toBe(words)
    expect(said.childElementCount).toBe(0)
  })

  it("keeps a command that went on in the background out of the finished steps", () => {
    const step = (id: string, running: boolean) =>
      turn({
        key: id,
        role: "assistant",
        tools: [
          {
            id,
            name: "shop_workspace_exec",
            callable: "mcp:shop/workspace_exec",
            arguments: "{}",
            output: JSON.stringify({
              output: `<mcp-tool-result server="Shop" tool="workspace_exec">\n${JSON.stringify({ running, exitCode: 0 })}\n</mcp-tool-result>`,
            }),
            ok: true,
          },
        ],
      })
    render(
      <SandboxIdsContext.Provider value={new Set(["shop"])}>
        <Transcript turns={[step("a1", false), step("a2", false)]} />
      </SandboxIdsContext.Provider>
    )
    expect(screen.getByText("Checked 2 steps")).toBeTruthy()
    cleanup()
    render(
      <SandboxIdsContext.Provider value={new Set(["shop"])}>
        <Transcript turns={[step("a1", false), step("a2", true)]} />
      </SandboxIdsContext.Provider>
    )
    expect(screen.queryByText("Checked 2 steps")).toBeNull()
  })

  it("draws a row again when any of what it was given changes", () => {
    const reply = (over: Partial<TurnView> = {}) =>
      turn({ key: "a1", role: "assistant", content: "Done.", ...over })
    const said = (over: Partial<TurnView> = {}) =>
      turn({ key: "u1", content: "Hello", ...over })
    const view = render(<Transcript turns={[said(), reply()]} />)
    const show = (props: Parameters<typeof Transcript>[0]) =>
      view.rerender(<Transcript {...props} />)

    show({ turns: [said(), reply({ content: "Done now." })] })
    expect(screen.getByText("Done now.")).toBeTruthy()
    show({ turns: [said({ queued: "waiting" }), reply()] })
    expect(screen.getByText("Queued")).toBeTruthy()
    show({ turns: [said(), reply()], liveKey: "a1" })
    expect(screen.getByLabelText("Still writing")).toBeTruthy()
    expect(screen.queryByText("Queued")).toBeNull()
    show({ turns: [said(), reply()] })
    expect(screen.queryByLabelText("Still writing")).toBeNull()

    const call = (over = {}) => ({
      id: "c1",
      name: "lookup",
      arguments: "{}",
      ...over,
    })
    show({ turns: [said(), reply({ tools: [call()] })] })
    expect(screen.queryByLabelText("Done")).toBeNull()
    show({
      turns: [said(), reply({ tools: [call({ ok: true, output: "{}" })] })],
    })
    expect(screen.getByLabelText("Done")).toBeTruthy()
  })

  it("names the tools of an environment, and only of one", () => {
    const decided = (server: string, over = {}) =>
      turn({
        key: `d-${server}-${JSON.stringify(over)}`,
        role: "system",
        content: JSON.stringify({
          event: "approvalDecided",
          approval: "substrate.reamde.dev/llm/approval/a1",
          decision: "approved",
          tool: `mcp_${server}_workspace_exec`,
          callable: `mcp:${server}/workspace_exec`,
          ok: true,
          ...over,
        }),
      })
    const call = (server: string, tool: string, ok?: boolean) => ({
      id: `${server}-${tool}`,
      name: `mcp_${server}_${tool}`,
      callable: `mcp:${server}/${tool}`,
      arguments: "{}",
      ok,
    })
    render(
      <SandboxIdsContext.Provider value={new Set(["site"])}>
        <Transcript
          turns={[
            decided("site"),
            decided("site", { ok: false, error: "no answer" }),
            decided("site", {
              output:
                '<mcp-tool-result server="Site" tool="workspace_exec">\n{"running":true}\n</mcp-tool-result>',
            }),
            decided("other"),
            turn({
              key: "a1",
              role: "assistant",
              content: "Done.",
              tools: [call("site", "workspace_open", false)],
            }),
            turn({
              key: "a2",
              role: "assistant",
              tools: [call("site", "workspace_check")],
            }),
            turn({
              key: "a3",
              role: "assistant",
              tools: [
                call("site", "workspace_exec", true),
                call("other", "workspace_exec", true),
              ],
            }),
          ]}
        />
      </SandboxIdsContext.Provider>
    )
    expect(
      screen.getByText("You approved “Run a command”, and it ran")
    ).toBeTruthy()
    expect(
      screen.getByText(
        "You approved “Run a command”, but it didn’t work: no answer"
      )
    ).toBeTruthy()
    expect(
      screen.getByText(
        "You approved “Run a command”, and it went on in the background"
      )
    ).toBeTruthy()
    expect(
      screen.getByText("You approved Mcp other workspace exec, and it ran")
    ).toBeTruthy()
    expect(screen.getByText("Open a draft")).toBeTruthy()
    expect(screen.getByText("Running the check")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: /2 steps|Used 2/ }))
    expect(screen.getByText("Ran a command")).toBeTruthy()
    expect(screen.getByText("Workspace exec")).toBeTruthy()
  })

  it("quotes the line of the call that a notice is about", () => {
    const line = (what: string) => ({
      icon: "command",
      action: `Run “${what}”`,
      doing: `Running “${what}”`,
      done: `Ran “${what}”`,
    })
    const call = (id: string, over = {}) => ({
      id,
      name: "exec",
      arguments: "{}",
      ok: true,
      ...over,
    })
    const notice = (key: string, content: object) =>
      turn({ key, role: "system", content: JSON.stringify(content) })
    render(
      <NuqsTestingAdapter>
        <QueryClientProvider client={new QueryClient()}>
          <Transcript
            turns={[
              turn({
                key: "a1",
                role: "assistant",
                tools: [
                  call("c1", { line: line("make test") }),
                  call("c2", {
                    line: line("make lint"),
                    changes: [
                      {
                        seq: 1,
                        op: "put",
                        kind: "substrate.reamde.dev/llm/approval",
                        id: "a2",
                      },
                    ],
                  }),
                ],
              }),
              notice("n1", {
                event: "toolCompleted",
                toolCallId: "c1",
                name: "exec",
                status: "completed",
              }),
              notice("n2", {
                event: "approvalDecided",
                approval: "a2",
                decision: "approved",
                tool: "exec",
                ok: true,
              }),
              notice("n3", {
                event: "approvalDecided",
                approval: "a9",
                decision: "approved",
                tool: "exec",
                ok: true,
              }),
            ]}
          />
        </QueryClientProvider>
      </NuqsTestingAdapter>
    )
    expect(screen.getByText(/“Run ‘make test’”/)).toBeTruthy()
    expect(
      screen.getByText("You approved “Run ‘make lint’”, and it ran")
    ).toBeTruthy()
    // Its call is not among the loaded turns.
    expect(screen.getByText("You approved Exec, and it ran")).toBeTruthy()
  })
})
