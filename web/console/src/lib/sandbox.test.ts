import { describe, expect, it } from "vitest"

import type { SubstrateRecord } from "@/lib/api/types"
import {
  backgroundRun,
  inBackground,
  isSandboxCall,
  liveWorkspace,
  sandboxCall,
  sandboxStanding,
  taskStatus,
  watchStatus,
  watchSummary,
  withoutWrapper,
  workStatus,
} from "@/lib/sandbox"

const record = (
  id: string,
  properties: Record<string, unknown>
): SubstrateRecord => ({
  id,
  kind: "",
  version: 1,
  labels: {},
  createdAt: "2030-01-01T10:00:00Z",
  updatedAt: "2030-01-01T10:00:00Z",
  properties,
})
const ref = (kind: string, id: string) => ({
  ref: `substrate.reamde.dev/llm/${kind}/${id}`,
})
const thread = ref("thread", "chat")
const watch = (lastSummary: string, more: Record<string, unknown> = {}) =>
  record("w1", {
    kind: "sandboxexec",
    state: "active",
    thread,
    task: ref("task", "command"),
    lastSummary,
    ...more,
  })
const draft = record("draft", {
  operation: "workspace_open",
  phase: "opened",
  thread,
})
const command = record("command", {
  operation: "workspace_exec",
  phase: "checking",
  thread,
})

describe("work that waits in line", () => {
  const waits = watch("Waiting in line (poll 3)")
  const runs = watch("Running in background (poll 4)")

  it("is said in the same words of the chat, the draft, the command and the watch", () => {
    for (const [now, words] of [
      [waits, "Waiting in line"],
      [runs, "Running"],
    ] as const) {
      expect(sandboxStanding(command, [now], 0)?.words).toBe(words)
      expect(workStatus(draft, [now]).words).toBe(words)
      expect(workStatus(command, [now]).words).toBe(words)
      expect(watchStatus(now)[0]).toBe(words)
      expect(watchSummary(now, 0)).toBeNull()
    }
  })

  it("belongs to its own command and to the draft of its chat alone", () => {
    const earlier = record("earlier", {
      operation: "workspace_exec",
      phase: "completed",
      thread,
    })
    expect(workStatus(earlier, [waits]).words).toBe("Completed")
    const another = record("another", {
      ...draft.properties,
      thread: ref("thread", "other"),
    })
    expect(workStatus(another, [waits]).words).toBe("Opened")
  })

  it("gives way to what runs beside it, and to the phase once it is over", () => {
    expect(sandboxStanding(command, [waits, runs], 0)?.words).toBe("Running")
    expect(sandboxStanding(draft, [], 0)?.words).toBe("Opened")
    expect(workStatus(command, []).words).toBe("Running")
  })

  it("leaves a check a check, and a pull request followed", () => {
    const check = watch("Running in background", { kind: "sandboxcheck" })
    expect(sandboxStanding(draft, [check], 0)?.words).toBe("Checking")
    const pull = watch("1/2 checks passing", { kind: "githubci" })
    expect(workStatus(draft, [pull]).words).toBe("Opened")
    expect(watchStatus(pull)[0]).toBe("Watching")
    expect(watchSummary(pull, 0)).toBe("1/2 checks passing")
  })
})

describe("backgroundRun", () => {
  const answer = {
    task: "t1",
    revision: 2,
    running: true,
    waiting: "This command waits in line.",
    watch: "w1",
  }
  const wrapped = `<mcp-tool-result server="Shop > tests" tool="workspace_exec">\n${JSON.stringify(answer)}\n</mcp-tool-result>`

  it("reads the answer of a call's row, of its approval and of an older worker", () => {
    const run = { watch: "w1", waits: true }
    expect(backgroundRun(JSON.stringify({ output: wrapped }))).toEqual(run)
    expect(backgroundRun(wrapped)).toEqual(run)
    expect(backgroundRun(JSON.stringify({ answer }))).toEqual(run)
  })

  it("finds none in a command that is over, whatever it printed", () => {
    for (const output of [
      undefined,
      "",
      "running",
      JSON.stringify({ exitCode: 0, output: JSON.stringify(answer) }),
      JSON.stringify({ running: false }),
    ])
      expect(backgroundRun(output)).toBeUndefined()
  })
})

describe("a draft that Moss took", () => {
  it("reads Taken over and is no longer open", () => {
    expect(taskStatus("taken")).toEqual(["Taken over", "ok"])
    expect(taskStatus("closed")[0]).toBe("Discarded")
    expect(taskStatus("someday")[0]).toBe("Outcome unconfirmed")
    const draft = (phase: string) =>
      record("d1", {
        operation: "workspace_open",
        phase,
        expiresAt: "2030-01-02T10:00:00Z",
      })
    const now = Date.parse("2030-01-01T12:00:00Z")
    expect(liveWorkspace(draft("edited"), now)).toBe(true)
    expect(liveWorkspace(draft("taken"), now)).toBe(false)
  })
})

describe("withoutWrapper", () => {
  it("leaves the words of a failed call without the engine's tags", () => {
    expect(
      withoutWrapper(
        '<mcp-tool-result server="Shop > tests" tool="workspace_open">\nworker at task capacity\n</mcp-tool-result>'
      )
    ).toBe("worker at task capacity")
    expect(
      withoutWrapper(
        'tool failed: <mcp-tool-result server="shop" tool="workspace_open"> no room'
      )
    ).toBe("tool failed: no room")
    expect(withoutWrapper("plain words")).toBe("plain words")
  })
})

describe("a call to an environment", () => {
  const sandboxes = new Set(["shop"])

  it("is known by its connection, whatever the tool", () => {
    expect(isSandboxCall("mcp:shop/workspace_exec", sandboxes)).toBe(true)
    expect(isSandboxCall("mcp:other/workspace_exec", sandboxes)).toBe(false)
    // One this console has no words for is still an environment's.
    expect(isSandboxCall("mcp:shop/a_later_tool", sandboxes)).toBe(true)
    expect(sandboxCall("mcp:shop/a_later_tool", sandboxes)).toBeUndefined()
  })

  it("says in its line that it goes on in the background", () => {
    const line = {
      icon: "command",
      action: "Run “make test”",
      doing: "Running “make test”",
      done: "Ran “make test”",
    }
    expect(inBackground(line, true)).toEqual({
      ...line,
      doing: "Waiting in line to run “make test”",
      done: "Asked to run “make test” in the background",
    })
    expect(inBackground(line, false).doing).toBe(
      "Running “make test” in the background"
    )
  })
})
